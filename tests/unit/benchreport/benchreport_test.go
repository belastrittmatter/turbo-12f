package benchreport_test

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/fbreport"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/benchreport"
	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

var update = flag.Bool("update", false, "rewrite the golden file")

// fakeFB records the `factorybench emit` calls instead of running them.
type fakeFB struct {
	mu    sync.Mutex
	calls [][]string
}

func (f *fakeFB) Run(argv []string, _ string, _ time.Duration) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, argv)
	return "", nil
}

// lines is each call as `<type> <attempt> <key> <payload>`, then `ts=<--ts>`.
func (f *fakeFB) lines(t *testing.T) []string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if len(c) != 11 || c[0] != "factorybench" || c[1] != "emit" || c[9] != "--ts" {
			t.Fatalf("unexpected call %v", c)
		}
		out = append(out, strings.Join([]string{c[2], c[4], c[6], c[8]}, " "))
	}
	return out
}

// smokeRequest is a home holding, as request r-1, a sanitized copy of a real request log (the first omp smoke run:
// Context creator turns and questions, confirm, every lane role, two send-backs, a block and its answer, a merge),
// with its source issue ref replaced by source ("" for none).
func smokeRequest(t *testing.T, source string) record.Home {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "request.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.Replace(data, []byte(`"source":{"ref":"t12-bench/bench#2"},`), []byte(source), 1)
	h, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(h.RequestDir("r-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.RequestDir("r-1"), "events.jsonl"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return h
}

const issue = `"source":{"ref":"acme/shop#042"},`

func TestARequestLogMapsToExactlyTheseFactoryBenchEvents(t *testing.T) {
	t.Parallel()
	h := smokeRequest(t, issue)
	// The smoke run never delivered; a delivery ends the attempt.
	if _, err := h.Append("r-1", record.Event{Type: record.EvDelivered}); err != nil {
		t.Fatal(err)
	}
	fb := &fakeFB{}
	send := fbreport.NewSender(fb)
	r := &benchreport.Reporter{Home: h, Request: "r-1", Version: "turbo-12f@abc+omp@1.2+model:sonnet", Send: send}
	r.Report()
	send.Wait(5 * time.Second)
	attempt := benchreport.AttemptID("r-1")
	got := strings.ReplaceAll(strings.Join(fb.lines(t), "\n")+"\n", attempt, "ATTEMPT")
	golden := filepath.Join("testdata", "request.golden")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("events differ from %s (go test -run %s -update)\ngot:\n%s\nwant:\n%s", golden, t.Name(), got, want)
	}
	// A usage event carries the session's end, a tool call its start; every session of the run has a phase.
	for _, c := range fb.calls {
		if c[2] == "usage" && c[6] == "e3-u0" && c[10] != "2026-11-23T10:30:56.739Z" {
			t.Fatalf("usage ts %s", c[10])
		}
		if c[2] == "activity" && c[6] == "e3-t0" && c[10] != "2026-11-23T10:30:56.622Z" {
			t.Fatalf("activity ts %s", c[10])
		}
		if (c[2] == "usage" || c[2] == "activity") && !strings.Contains(c[8], `"phase":`) {
			t.Fatalf("no phase: %v", c)
		}
	}
}

func TestAResendGivesTheSameAttemptAndKeysAndARunSendsOnlyWhatIsNew(t *testing.T) {
	t.Parallel()
	h := smokeRequest(t, `"source":{"ref":"acme/shop#7"},`)
	keys := func() []string {
		fb := &fakeFB{}
		send := fbreport.NewSender(fb)
		r := &benchreport.Reporter{Home: h, Request: "r-1", Version: "v", Send: send}
		r.Report()
		r.Report() // nothing new
		send.Wait(5 * time.Second)
		var out []string
		for _, l := range fb.lines(t) {
			f := strings.Fields(l)
			out = append(out, f[1]+":"+f[2])
		}
		return out
	}
	first, second := keys(), keys()
	fb := &fakeFB{}
	send := fbreport.NewSender(fb)
	r := &benchreport.Reporter{Home: h, Request: "r-1", Version: "v", Send: send}
	r.Report()
	send.Wait(5 * time.Second)
	sent := len(fb.lines(t))
	if _, err := h.Append("r-1", record.Event{Type: record.EvDelivered}); err != nil {
		t.Fatal(err)
	}
	r.Report()
	send.Wait(5 * time.Second)
	if got := fb.lines(t)[sent:]; len(got) != 1 || !strings.HasPrefix(got[0], "attempt.finished ") {
		t.Fatalf("a run sent %v after one new event", got)
	}
	late := &benchreport.Reporter{Home: h, Request: "r-1", Version: "v", Send: send, From: 1 << 30}
	late.Report()
	if fmt.Sprint(first) != fmt.Sprint(second) {
		t.Fatalf("a resend changed the ids:\n%v\n%v", first, second)
	}
	seen := map[string]bool{}
	for _, k := range first {
		if seen[k] {
			t.Fatalf("id %s sent twice in one run: %v", k, first)
		}
		seen[k] = true
	}
	if benchreport.AttemptID("r-1") == benchreport.AttemptID("r-2") {
		t.Fatal("two requests share an attempt")
	}
}

func TestARequestWithoutAnIssueReportsNothing(t *testing.T) {
	t.Parallel()
	for name, source := range map[string]string{
		"no source": "",
		"not issue": `"source":{"ref":"gitlab.com/a/b/c#1"},`,
	} {
		h := smokeRequest(t, source)
		fb := &fakeFB{}
		send := fbreport.NewSender(fb)
		(&benchreport.Reporter{Home: h, Request: "r-1", Version: "v", Send: send}).Report()
		send.Wait(5 * time.Second)
		if len(fb.calls) != 0 {
			t.Fatalf("%s: sent %v", name, fb.calls)
		}
	}
}

func TestAskRefusesASourceThatIsNotOwnerRepoNumber(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"acme/shop", "acme#1", "acme/shop#0", "acme/shop#x", "https://github.com/acme/shop/issues/1"} {
		home := t.TempDir()
		var out, errb bytes.Buffer
		if code := cli.Main([]string{"ask", "--home", home, "--source", source, "a blog"}, &out, &errb, cli.Deps{}); code != 2 ||
			!strings.Contains(errb.String(), "--source must be owner/repo#N") {
			t.Fatalf("%s: exit %d, %s", source, code, errb.String())
		}
		if entries, _ := os.ReadDir(filepath.Join(home, "requests")); len(entries) != 0 {
			t.Fatalf("%s: a request was opened", source)
		}
	}
}

// A send-back without from or to (no writer leaves them out today) falls back to the event's role and step, as
// role names; with neither, the field is left out rather than sent empty.
func TestASendBackWithoutFromOrToFallsBackToTheEventOrLeavesThemOut(t *testing.T) {
	t.Parallel()
	opened := record.Event{Seq: 1, Type: record.EvRequestOpened, Detail: map[string]any{"source": map[string]any{"ref": "acme/shop#1"}}}
	for _, c := range []struct {
		e    record.Event
		want string
	}{
		{record.Event{Seq: 2, Role: "qc", Step: "analyze", Type: "send-back", Detail: map[string]any{"resume": "x\ny"}},
			`map[from:qc reason:x to:analyzer]`},
		{record.Event{Seq: 2, Type: "send-back", Detail: map[string]any{"kind": "fix-attempt"}}, `map[kind:fix-attempt]`},
	} {
		got := benchreport.Map([]record.Event{opened, c.e}, "v")
		if len(got) != 2 || got[1].Type != "send_back" || got[1].Key != "e2" || fmt.Sprint(got[1].Payload) != c.want {
			t.Fatalf("got %+v, want %s", got, c.want)
		}
	}
}

func TestABlockIsOneWaitAndTheQuestionBeforeItIsTheSameWait(t *testing.T) {
	t.Parallel()
	opened := record.Event{Seq: 1, Type: record.EvRequestOpened, Detail: map[string]any{"source": map[string]any{"ref": "acme/shop#1"}}}
	block := record.Event{Seq: 3, Type: record.EvRequestBlocked, Detail: map[string]any{"reason": "stuck"}}
	question := record.Event{Seq: 2, Role: "engineer", Type: record.EvQuestion, Detail: map[string]any{"question": "which?"}}
	for _, c := range []struct {
		events []record.Event
		want   string
	}{
		{[]record.Event{opened, block}, "e3 map[kind:planning reason:stuck]"},
		{[]record.Event{opened, question, block}, "e2 map[kind:planning reason:which?]"},
	} {
		var waits []string
		for _, ev := range benchreport.Map(c.events, "v") {
			if ev.Type == "human.waiting" {
				waits = append(waits, ev.Key+" "+fmt.Sprint(ev.Payload))
			}
		}
		if len(waits) != 1 || waits[0] != c.want {
			t.Fatalf("waits %v, want [%s]", waits, c.want)
		}
	}
}

// The bench reads the attempt id from this line to send attempt.finished (contract 8).
func TestAReportingRunPrintsItsAttemptIDOnceAndOnlyWithBothSettingsAndAnIssue(t *testing.T) {
	t.Parallel()
	env := func(vars map[string]string) func(string) string { return func(k string) string { return vars[k] } }
	if !benchreport.Enabled(env(map[string]string{"FACTORYBENCH_URL": "http://bench", "FACTORYBENCH_TOKEN": "secret"})) {
		t.Fatal("not enabled with both settings")
	}
	for _, vars := range []map[string]string{{}, {"FACTORYBENCH_URL": "http://bench"}, {"FACTORYBENCH_TOKEN": "secret"}} {
		if benchreport.Enabled(env(vars)) {
			t.Fatalf("enabled with only %v", vars)
		}
	}
	events, err := smokeRequest(t, issue).Events("r-1")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	benchreport.Announce(&out, "r-1", events)
	if want := "factorybench attempt: " + benchreport.AttemptID("r-1") + "\n"; out.String() != want {
		t.Fatalf("printed %q, want %q", out.String(), want)
	}
	benchreport.Announce(nil, "r-1", events) // `t12 release merge` reports with no output
	noIssue, err := smokeRequest(t, "").Events("r-1")
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	benchreport.Announce(&out, "r-1", noIssue)
	if out.Len() != 0 {
		t.Fatalf("printed %q for a request without an issue", out.String())
	}
}

func TestWaitsOpenOnceAndCloseOnAPersonsOrTheObserversAnswerOrTheLanesNextStepOrApproval(t *testing.T) {
	t.Parallel()
	opened := record.Event{Seq: 1, Type: record.EvRequestOpened, Detail: map[string]any{"source": map[string]any{"ref": "acme/shop#1"}}}
	ev := func(seq int, typ, lane, step string, d map[string]any) record.Event {
		return record.Event{Seq: seq, Type: typ, Lane: lane, Step: step, Detail: d}
	}
	for _, c := range []struct {
		name   string
		events []record.Event
		want   string
	}{
		{"two questions, one wait", []record.Event{opened, ev(2, record.EvQuestion, "", "", nil), ev(3, record.EvQuestion, "", "", nil),
			ev(4, record.EvInput, "", "", nil)}, "human.waiting human.resumed:person"},
		{"factory answer is no resume", []record.Event{opened, ev(2, record.EvAnswer, "", "", map[string]any{"by": "factory"})}, ""},
		{"person answer without a wait", []record.Event{opened, ev(2, record.EvAnswer, "", "", nil)}, ""},
		{"factory answer keeps a block open", []record.Event{opened, ev(2, record.EvRequestBlocked, "l1", "engineer", nil),
			ev(3, record.EvAnswer, "", "", map[string]any{"by": "factory"})}, "human.waiting"},
		{"a block ends when its lane starts again", []record.Event{opened, ev(2, record.EvRequestBlocked, "l1", "engineer", nil),
			ev(3, record.EvStepStarted, "l2", "engineer", nil), ev(4, record.EvStepStarted, "l1", "engineer", nil),
			ev(5, record.EvRequestBlocked, "l1", "qc", nil)}, "human.waiting human.resumed:person human.waiting"},
		{"a parked lane waits until its policy step is done", []record.Event{opened, ev(2, orchestrator.EvParked, "l1", orchestrator.Policy, nil),
			ev(3, record.EvStepDone, "l1", orchestrator.Policy, nil)}, "human.waiting human.resumed:person"},
		{"a parked lane waits until the policy sends it back", []record.Event{opened, ev(2, orchestrator.EvParked, "l1", orchestrator.Policy, nil),
			ev(3, orchestrator.EvSendBack, "l1", "engineer", map[string]any{"from": orchestrator.Policy})}, "human.waiting send_back human.resumed:person"},
		{"a parked lane at engineer waits until engineer finishes", []record.Event{opened, ev(2, orchestrator.EvParked, "l1", orchestrator.Engineer, nil),
			ev(3, record.EvStepDone, "l1", orchestrator.Policy, nil), ev(4, record.EvStepDone, "l1", orchestrator.Engineer, nil)}, "human.waiting human.resumed:person"},
		{"a parked lane at engineer resumes when engineer sends it back", []record.Event{opened, ev(2, orchestrator.EvParked, "l1", orchestrator.Engineer, nil),
			ev(3, orchestrator.EvSendBack, "l1", orchestrator.Analyze, map[string]any{"from": orchestrator.Engineer})}, "human.waiting send_back human.resumed:person"},
		{"the Observer's input", []record.Event{opened, ev(2, record.EvQuestion, "", "", nil),
			ev(3, record.EvInput, "", "", map[string]any{"by": "observer"})}, "human.waiting human.resumed:observer"},
		{"the Observer's answer to a block", []record.Event{opened, ev(2, record.EvRequestBlocked, "l1", "engineer", nil),
			ev(3, record.EvAnswer, "", "", map[string]any{"by": "observer"}), ev(4, record.EvStepStarted, "l1", "engineer", nil)},
			"human.waiting human.resumed:observer"},
		{"the Observer sends a parked lane back", []record.Event{opened, ev(2, orchestrator.EvParked, "l1", orchestrator.Policy, nil),
			ev(3, orchestrator.EvSendBack, "l1", "analyze", map[string]any{"from": orchestrator.Policy, "by": "observer"})},
			"human.waiting send_back human.resumed:observer"},
	} {
		var got []string
		for _, e := range benchreport.Map(c.events, "v") {
			switch {
			case e.Type == "human.resumed":
				got = append(got, e.Type+":"+e.Payload["by"].(string))
			case strings.HasPrefix(e.Type, "human.") || e.Type == "send_back":
				got = append(got, e.Type)
			}
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: %v, want %q", c.name, got, c.want)
		}
	}
}

func TestACommandApprovalIsItsOwnWaitBesideAnOpenQuestion(t *testing.T) {
	t.Parallel()
	opened := record.Event{Seq: 1, Type: record.EvRequestOpened, Detail: map[string]any{"source": map[string]any{"ref": "acme/shop#1"}}}
	ev := func(seq int, typ string, d map[string]any) record.Event {
		return record.Event{Seq: seq, TS: 1e9, Type: typ, Detail: d}
	}
	events := []record.Event{opened,
		ev(2, record.EvQuestion, map[string]any{"question": "which?"}),
		ev(3, approvals.EvAsked, map[string]any{"ask": "a", "command": "make check", "at": "2026-11-25T10:00:00Z"}),
		ev(4, approvals.EvAsked, map[string]any{"ask": "b", "command": "ls"}),
		ev(5, approvals.EvDecided, map[string]any{"ask": "a", "outcome": "allowed", "by": "op@example.com", "at": "2026-11-25T10:05:00Z"}),
		ev(6, approvals.EvDecided, map[string]any{"ask": "a", "outcome": "allowed"}),
		ev(7, record.EvInput, nil),
		ev(8, approvals.EvDecided, map[string]any{"ask": "b", "outcome": "session-ended"}),
		ev(9, approvals.EvAsked, map[string]any{"ask": "c", "command": "npm test"}),
		ev(10, approvals.EvDecided, map[string]any{"ask": "c", "outcome": "denied", "by": "op@example.com", "observer": true}),
	}
	var got []string
	for _, e := range benchreport.Map(events, "v") {
		if strings.HasPrefix(e.Type, "human.") {
			got = append(got, fmt.Sprintf("%s %s %v %s", e.Key, e.Type, e.Payload, e.At.Format(time.RFC3339)))
		}
	}
	want := []string{
		"e2 human.waiting map[kind:planning reason:which?] 2001-09-09T01:46:40Z",
		"e3 human.waiting map[kind:blocking reason:command approval: make check] 2026-11-25T10:00:00Z",
		"e4 human.waiting map[kind:blocking reason:command approval: ls] 2001-09-09T01:46:40Z",
		"e5 human.resumed map[by:person] 2026-11-25T10:05:00Z",
		"e7 human.resumed map[by:person] 2001-09-09T01:46:40Z",
		"e8 human.resumed map[] 2001-09-09T01:46:40Z",
		"e9 human.waiting map[kind:blocking reason:command approval: npm test] 2001-09-09T01:46:40Z",
		"e10 human.resumed map[by:observer] 2001-09-09T01:46:40Z",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAskRefusesAnIssueForARequestThatExists(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	h, err := record.Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(h.RequestDir("r-9"), 0o700); err != nil {
		t.Fatal(err)
	}
	prodDir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(prodDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command("git", "init", "-q", prodDir).Run(); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := cli.Main([]string{"ask", "--home", home, "--id", "r-9", "--product-dir", prodDir, "--source", "acme/shop#1", "a blog"}, &out, &errb, cli.Deps{}); code != 2 ||
		!strings.Contains(errb.String(), "exists") {
		t.Fatalf("exit %d, %s", code, errb.String())
	}
}

func TestTheConfigVersionSettingsNameTheModelAndTheAutonomyLevelTheEnvWinning(t *testing.T) {
	t.Parallel()
	env := func(level string) func(string) string {
		return func(k string) string {
			if k == product.AutonomyEnv {
				return level
			}
			return ""
		}
	}
	prefs := product.Preferences{Roles: product.Roles{Default: product.RoleModel{Model: "sonnet"}}, Autonomy: product.AutonomyPrefs{Level: "auto"}}
	prefsHigh := product.Preferences{Roles: product.Roles{Default: product.RoleModel{Model: "gemini-4-neon", Thinking: "high"}}, Autonomy: product.AutonomyPrefs{Level: "auto"}}
	prefsMed := product.Preferences{Roles: product.Roles{Default: product.RoleModel{Model: "gemini-4-neon", Thinking: "medium"}}, Autonomy: product.AutonomyPrefs{Level: "auto"}}
	for _, c := range []struct {
		prefs product.Preferences
		env   string
		want  string
	}{
		{prefs, "", "[model:sonnet autonomy:auto]"},
		{prefs, "turbo", "[model:sonnet autonomy:turbo]"},
		{prefs, "bogus", "[model:sonnet autonomy:auto]"},
		{prefsHigh, "", "[model:gemini-4-neon thinking:high autonomy:auto]"},
		{prefsMed, "", "[model:gemini-4-neon thinking:medium autonomy:auto]"},
		{product.Preferences{}, "", "[model:default autonomy:default]"},
		{
			product.Preferences{
				Roles: product.Roles{
					Default: product.RoleModel{Harness: "agy", Model: "gemini-4-neon", Thinking: "medium"},
					Review:  product.RoleModel{Harness: "omp", Model: "anthropic/claude-sonnet-5-5"},
					Judge:   product.RoleModel{Harness: "claude", Model: "claude-opus-5-5", Thinking: "high"},
				},
				Autonomy: product.AutonomyPrefs{Level: "auto"},
			},
			"",
			"[model:gemini-4-neon thinking:medium autonomy:auto judge:claude/claude-opus-5-5:high review:omp/anthropic/claude-sonnet-5-5]",
		},
	} {
		if got := fmt.Sprint(benchreport.Settings(c.prefs, env(c.env))); got != c.want {
			t.Errorf("%+v %q: %s, want %s", c.prefs.Autonomy, c.env, got, c.want)
		}
	}
}

func TestUsageNamesTheStepRoleHarnessStatusTurnsAndLaneAndOtherEventsTheLane(t *testing.T) {
	t.Parallel()
	opened := record.Event{Seq: 1, Type: record.EvRequestOpened, Detail: map[string]any{"source": map[string]any{"ref": "acme/shop#1"}}}
	session := map[string]any{"id": "s", "harness": "claude", "status": "accepted", "turns": 3, "started": 1.0, "ended": 2.0,
		"usage": []any{map[string]any{"model": "m", "input": 1, "output": 2}}, "tools": []any{map[string]any{"name": "bash", "at": 1.5}}}
	got := benchreport.Map([]record.Event{opened,
		{Seq: 2, Type: record.EvSession, Role: "strategist", Step: "route-finding", Lane: "l1", Detail: session},
		{Seq: 3, Type: record.EvSession, Role: "context-creator", Detail: session},
		{Seq: 4, Type: record.EvRoleReport, Role: "qc", Lane: "l1", Detail: map[string]any{"verdict": "pass"}},
		{Seq: 5, Type: orchestrator.EvSendBack, Role: "qc", Step: "engineer", Lane: "l1"},
	}, "v")
	var lines []string
	for _, e := range got[1:] {
		lines = append(lines, e.Key+" "+fmt.Sprint(e.Payload))
	}
	want := []string{
		"e2-u0 map[duration_ms:1000 harness:claude input:1 lane:l1 model:m output:2 phase:plan role:strategist session:s status:accepted step:route-finding turns:3]",
		"e2-t0 map[failed:false lane:l1 phase:plan tool:bash]",
		"e3-u0 map[duration_ms:1000 harness:claude input:1 model:m output:2 phase:plan role:context-creator session:s status:accepted step:context-creator turns:3]",
		"e3-t0 map[failed:false phase:plan tool:bash]",
		"e4 map[lane:l1 name:qc passed:true]",
		"e5 map[from:qc lane:l1 to:engineer]",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

// FactoryBench's phase enum is plan, implement, verify and review: SRE checks a release, the observer has none.
func TestSREIsVerifyAndTheObserverHasNoPhaseButItsRole(t *testing.T) {
	t.Parallel()
	opened := record.Event{Seq: 1, Type: record.EvRequestOpened, Detail: map[string]any{"source": map[string]any{"ref": "acme/shop#1"}}}
	session := map[string]any{"id": "s", "usage": []any{map[string]any{"model": "m"}}}
	for role, want := range map[string]string{"sre": "verify", "sre-triage": "verify", "observer": ""} {
		got := benchreport.Map([]record.Event{opened, {Seq: 2, Type: record.EvSession, Role: role, Detail: session}}, "v")
		if len(got) != 2 || got[1].Payload["role"] != role {
			t.Fatalf("%s: %+v", role, got)
		}
		if phase, _ := got[1].Payload["phase"].(string); phase != want {
			t.Errorf("%s: phase %q, want %q", role, phase, want)
		}
	}
}

func TestARetriedStepIsASendBackToItselfAndStillEndsItsLanesWait(t *testing.T) {
	t.Parallel()
	opened := record.Event{Seq: 1, Type: record.EvRequestOpened, Detail: map[string]any{"source": map[string]any{"ref": "acme/shop#1"}}}
	got := benchreport.Map([]record.Event{opened,
		{Seq: 2, Type: record.EvRequestBlocked, Lane: "l1", Step: "analyze"},
		{Seq: 3, Type: orchestrator.EvRetried, Lane: "l1", Step: "analyze", Detail: map[string]any{"attempt": 1, "of": 2, "reason": "timed out\nmore"}},
		{Seq: 4, Type: orchestrator.EvRetried, Step: "qc", Detail: map[string]any{"kind": "flake"}},
	}, "v")
	var lines []string
	for _, e := range got[1:] {
		lines = append(lines, e.Type+" "+e.Key+" "+fmt.Sprint(e.Payload))
	}
	want := "human.waiting e2 map[kind:planning]\n" +
		"send_back e3 map[from:analyzer kind:retry lane:l1 reason:timed out to:analyzer]\n" +
		"human.resumed e3 map[by:person]\n" +
		"send_back e4 map[from:qc kind:flake to:qc]"
	if got := strings.Join(lines, "\n"); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
