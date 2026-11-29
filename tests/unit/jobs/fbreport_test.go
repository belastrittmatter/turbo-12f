package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/fbreport"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

type execCall struct {
	argv    []string
	dir     string
	timeout time.Duration
}

// fakeExec is the factorybench, git and omp commands without processes.
type fakeExec struct {
	mu     sync.Mutex
	calls  []execCall
	answer func(argv []string) (string, error)
}

func (f *fakeExec) Run(argv []string, dir string, timeout time.Duration) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, execCall{argv, dir, timeout})
	f.mu.Unlock()
	if f.answer == nil {
		return "", nil
	}
	return f.answer(argv)
}

// emitted is the factorybench events: kind, attempt, key, the decoded payload and the --ts given.
type emitted struct {
	kind, attempt, key string
	payload            map[string]any
	ts                 string
}

func (f *fakeExec) emitted(t *testing.T) []emitted {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	var events []emitted
	for _, c := range f.calls {
		if c.argv[0] != "factorybench" {
			continue
		}
		if len(c.argv) < 9 || c.argv[1] != "emit" || c.argv[3] != "--attempt" || c.argv[5] != "--key" || c.argv[7] != "--json" {
			t.Fatalf("unexpected factorybench call %v", c.argv)
		}
		ts := ""
		switch len(c.argv) {
		case 9:
		case 11:
			if c.argv[9] != "--ts" {
				t.Fatalf("unexpected factorybench call %v", c.argv)
			}
			ts = c.argv[10]
		default:
			t.Fatalf("unexpected factorybench call %v", c.argv)
		}
		if c.timeout != 30*time.Second {
			t.Errorf("factorybench ran with limit %v, want 30s", c.timeout)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(c.argv[8]), &payload); err != nil {
			t.Fatalf("payload %q: %v", c.argv[8], err)
		}
		events = append(events, emitted{c.argv[2], c.argv[4], c.argv[6], payload, ts})
	}
	return events
}

// kinds are "kind key" of each event, in the order sent.
func kinds(events []emitted) []string {
	var out []string
	for _, e := range events {
		out = append(out, e.kind+" "+e.key)
	}
	return out
}

func getenvOf(vars map[string]string) func(string) string {
	return func(key string) string { return vars[key] }
}

var reporting = map[string]string{"FACTORYBENCH_URL": "http://bench", "FACTORYBENCH_TOKEN": "secret"}

func issueRun(ref string) map[string]any {
	return map[string]any{"source": map[string]any{"adapter": "github-issues", "ref": ref}}
}

// bench is a sender over a fake factorybench; settle waits until every queued event was sent.
type bench struct {
	x *fakeExec
	s *fbreport.Sender
}

func newBench(t *testing.T) *bench {
	x := &fakeExec{}
	return &bench{x, fbreport.NewSender(x, dbtest.New(t))}
}

func (b *bench) settle(t *testing.T) []emitted {
	t.Helper()
	b.s.Wait(10 * time.Second)
	return b.x.emitted(t)
}

// eventLog is a run's event log as the Attempt reads it: one JSON object per line, oldest first.
type eventLog struct {
	t     *testing.T
	mu    sync.Mutex
	lines [][]byte
	n     int
}

func newEventLog(t *testing.T) *eventLog { return &eventLog{t: t} }

// read is the fbreport.EventLog of the log.
func (l *eventLog) read() [][]byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.lines)
}

// add logs an event; its time is 1700000000.25 seconds, plus one second for each event before it.
func (l *eventLog) add(kind string, detail map[string]any) {
	l.t.Helper()
	line, err := json.Marshal(map[string]any{"seq": l.n + 1, "ts": 1700000000.25 + float64(l.n), "task_id": "t",
		"type": kind, "detail": detail})
	if err != nil {
		l.t.Fatal(err)
	}
	l.n++
	l.raw(string(line))
}

// raw logs text as one line, whatever it holds.
func (l *eventLog) raw(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, []byte(text))
}

type obj = map[string]any

// startedAttempt is an attempt on acme/web#7 that has started, its start event already taken off
// the bench.
func startedAttempt(t *testing.T, b *bench, log *eventLog) *fbreport.Attempt {
	t.Helper()
	a := fbreport.NewAttempt(issueRun("acme/web#7"), "v", log.read, b.s)
	a.Start()
	if got := kinds(b.settle(t)); !reflect.DeepEqual(got, []string{"attempt.started started"}) {
		t.Fatalf("start sent %v", got)
	}
	b.x.mu.Lock()
	b.x.calls = nil
	b.x.mu.Unlock()
	return a
}

// gates are the gate events sent so far, as "key" and payload.
func gates(events []emitted) []emitted {
	var out []emitted
	for _, e := range events {
		if e.kind == "gate" {
			e.ts = ""
			out = append(out, e)
		}
	}
	return out
}

func TestEnabledFollowsFactorybenchURL(t *testing.T) {
	t.Parallel()
	if fbreport.Enabled(getenvOf(nil)) || fbreport.Enabled(getenvOf(map[string]string{"FACTORYBENCH_URL": ""})) {
		t.Fatal("enabled without a URL")
	}
	if !fbreport.Enabled(getenvOf(reporting)) {
		t.Fatal("not enabled with a URL")
	}
}

func TestConfigVersionNamesTheGitCommitAndTheOmpVersion(t *testing.T) {
	t.Parallel()
	x := &fakeExec{answer: func(argv []string) (string, error) {
		if argv[0] == "git" {
			return "1a2b3c4\n", nil
		}
		return "omp/14.2.0\n", nil
	}}
	got := fbreport.ConfigVersion(x, []string{"omp", "--profile", "x"}, "/root")
	if got != "turbo-12f@1a2b3c4+omp@14.2.0" {
		t.Fatalf("version %q", got)
	}
	want := []execCall{
		{[]string{"git", "rev-parse", "--short", "HEAD"}, "/root", 10 * time.Second},
		{[]string{"omp", "--profile", "x", "--version"}, "/root", 10 * time.Second},
	}
	if !reflect.DeepEqual(x.calls, want) {
		t.Fatalf("calls %v", x.calls)
	}
}

func TestConfigVersionEndsWithTheSettingsGiven(t *testing.T) {
	t.Parallel()
	got := fbreport.ConfigVersion(&fakeExec{}, []string{"omp"}, "/root", "profile:p", "models:m,red=n")
	if got != "turbo-12f@unknown+omp@unknown+profile:p+models:m,red=n" {
		t.Fatalf("version %q", got)
	}
}

func TestConfigVersionSaysUnknownForWhatCannotBeRead(t *testing.T) {
	t.Parallel()
	for name, answer := range map[string]func([]string) (string, error){
		"commands fail": func([]string) (string, error) { return "partial", errors.New("timeout") },
		"empty output":  func([]string) (string, error) { return "  \n", nil },
		"omp fails only": func(a []string) (string, error) {
			if a[0] == "omp" {
				return "", errors.New("no omp")
			}
			return "abc", nil
		},
	} {
		got := fbreport.ConfigVersion(&fakeExec{answer: answer}, []string{"omp"}, "/root")
		want := map[string]string{
			"commands fail":  "turbo-12f@unknown+omp@unknown",
			"empty output":   "turbo-12f@unknown+omp@unknown",
			"omp fails only": "turbo-12f@abc+omp@unknown",
		}[name]
		if got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestConfigVersionWithHarnessNamesAgyAndSettings(t *testing.T) {
	t.Parallel()
	x := &fakeExec{answer: func(argv []string) (string, error) {
		if argv[0] == "git" {
			return "c43a2d6\n", nil
		}
		return "agy/2.0.4\n", nil
	}}
	got := fbreport.ConfigVersionWithHarness(x, "agy", []string{"agy"}, "/root", "models:gemini-4-carbon-medium")
	if got != "turbo-12f@c43a2d6+agy@2.0.4+models:gemini-4-carbon-medium" {
		t.Fatalf("version %q", got)
	}
}

func TestConfigVersionWithHarnessKeepsOnlyClaudeCodesVersionNumber(t *testing.T) {
	t.Parallel()
	x := &fakeExec{answer: func(argv []string) (string, error) {
		if argv[0] == "git" {
			return "c43a2d6\n", nil
		}
		return "2.1.329 (Claude Code)\n", nil
	}}
	got := fbreport.ConfigVersionWithHarness(x, "claude", []string{"claude"}, "/root", "model:claude-sonnet-5-5")
	if got != "turbo-12f@c43a2d6+claude@2.1.329+model:claude-sonnet-5-5" {
		t.Fatalf("version %q", got)
	}
}

func TestStartReportsTheWorkItemAndTheConfigVersionOnce(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	a := fbreport.NewAttempt(issueRun("acme/web#042"), "turbo-12f@x+omp@y", newEventLog(t).read, b.s)
	a.Start()
	a.Start()
	events := b.settle(t)
	if len(events) != 1 {
		t.Fatalf("events %v", events)
	}
	e := events[0]
	item := e.payload["work_item"].(map[string]any)
	if e.kind != "attempt.started" || e.key != "started" || e.attempt != a.ID || !strings.HasPrefix(a.ID, "t12-") ||
		item["repo"] != "acme/web" || item["issue"] != float64(42) || e.payload["factory_config_version"] != "turbo-12f@x+omp@y" {
		t.Fatalf("event %+v", e)
	}
}

func TestEachAttemptHasItsOwnID(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	a := fbreport.NewAttempt(issueRun("acme/web#1"), "v", nil, b.s)
	c := fbreport.NewAttempt(issueRun("acme/web#1"), "v", nil, b.s)
	if a.ID == c.ID || len(a.ID) != len("t12-")+36 {
		t.Fatalf("ids %q %q", a.ID, c.ID)
	}
}

func TestRunWithoutAnIssueSourceNeverReportsAnything(t *testing.T) {
	t.Parallel()
	log := newEventLog(t)
	log.add("static-failed", obj{"static": "unit", "exit_code": 1, "output": "https://github.com/acme/web/pull/7"})
	for _, run := range []map[string]any{
		{}, {"source": nil}, {"source": map[string]any{"ref": "no-issue-number"}}, issueRun("acme/web#abc"),
		issueRun("group/sub/web#3"), issueRun("web#3"), issueRun("acme/web app#3"),
	} {
		b := newBench(t)
		a := fbreport.NewAttempt(run, "v", log.read, b.s)
		a.Start()
		a.Usage("s", "red", time.Second, []fbreport.Usage{{Model: "m", Input: 1, Output: 1}})
		a.ReportChecks()
		a.Human("human: question")
		a.Finish("ok", "")
		if got := b.settle(t); len(got) != 0 {
			t.Errorf("run %v reported %v", run, got)
		}
	}
}

func TestNothingIsReportedBeforeTheAttemptStarts(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	log := newEventLog(t)
	log.add("static-failed", obj{"static": "unit", "exit_code": 1})
	a := fbreport.NewAttempt(issueRun("acme/web#5"), "v", log.read, b.s)
	a.Usage("s", "red", time.Second, []fbreport.Usage{{Model: "m", Input: 1, Output: 1}})
	a.ReportChecks()
	a.Human("human: question")
	a.Finish("done", "")
	if got := b.settle(t); len(got) != 0 {
		t.Fatalf("events %v", got)
	}
}

func TestFinishLinksTheRepoPullRequestThenReportsTheStatus(t *testing.T) {
	t.Parallel()
	log := newEventLog(t)
	log.raw("see https://github.com/other/web/pull/9 and https://github.com/acme/web/pull/12 and https://github.com/acme/web/pull/13")
	b := newBench(t)
	a := fbreport.NewAttempt(issueRun("acme/web#5"), "v", log.read, b.s)
	a.Start()
	a.Finish("failed", "budget")
	got := b.settle(t)[1:]
	want := []emitted{
		{"pr.linked", a.ID, "pr", map[string]any{"pr_url": "https://github.com/acme/web/pull/12"}, ""},
		{"attempt.finished", a.ID, "finished", map[string]any{"status": "failed", "reason": "budget"}, ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events %+v", got)
	}
}

func TestFinishWithoutAPullRequestOrReasonReportsOnlyTheStatus(t *testing.T) {
	t.Parallel()
	absent := newEventLog(t)
	other := newEventLog(t)
	other.raw("https://github.com/other/web/pull/9 and https://github.com/acXme/web/pull/1")
	for name, log := range map[string]*eventLog{"missing file": absent, "another repo's PR": other} {
		b := newBench(t)
		a := fbreport.NewAttempt(issueRun("ac.me/web#5"), "v", log.read, b.s)
		a.Start()
		a.Finish("done", "")
		got := b.settle(t)[1:]
		want := []emitted{{"attempt.finished", a.ID, "finished", map[string]any{"status": "done"}, ""}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: events %+v", name, got)
		}
	}
}

func TestAFailingFactorybenchNeverStopsTheAttempt(t *testing.T) {
	t.Parallel()
	x := &fakeExec{answer: func([]string) (string, error) { return "", errors.New("factorybench: not found") }}
	s := fbreport.NewSender(x, dbtest.New(t))
	log := newEventLog(t)
	log.raw("https://github.com/acme/web/pull/1")
	a := fbreport.NewAttempt(issueRun("acme/web#5"), "v", log.read, s)
	a.Start()
	a.Usage("s", "red", time.Second, []fbreport.Usage{{Model: "m", Input: 1, Output: 1}})
	a.Finish("done", "")
	s.Wait(10 * time.Second)
	if len(x.emitted(t)) != 4 {
		t.Fatalf("calls %v", x.calls)
	}
}

func TestReportingNeverWaitsForFactorybench(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	x := &fakeExec{answer: func([]string) (string, error) { <-release; return "", nil }}
	c := dbtest.New(t)
	s := fbreport.NewSender(x, c)
	log := newEventLog(t)
	a := fbreport.NewAttempt(issueRun("acme/web#5"), "v", log.read, s)
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		a.Start()
		log.add("static-failed", obj{"static": "unit", "exit_code": 1})
		a.ReportChecks()
		a.Usage("s", "red", time.Second, []fbreport.Usage{{Model: "m", Input: 1, Output: 1}})
		a.Human("human: question")
		a.Finish("failed", "x")
	}()
	select {
	case <-returned:
	case <-time.After(10 * time.Second):
		t.Fatal("a report waited for factorybench")
	}
	began := time.Now()
	s.Wait(50 * time.Millisecond)
	if took := time.Since(began); took > 5*time.Second {
		t.Fatalf("Wait(50ms) took %v", took)
	}
	close(release)
	s.Wait(10 * time.Second)
	if got := kinds(x.emitted(t)); !reflect.DeepEqual(got, []string{"attempt.started started"}) {
		t.Errorf("sent %v; only the event already running when the limit passed should have gone out", got)
	}
	// The events that did not go out are not lost: they wait in the outbox, and another sender (a later process)
	// delivers them, each once.
	row, err := c.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE done_at IS NULL), count(*) FROM outbox WHERE topic = 'factorybench'`)
	if err != nil {
		t.Fatal(err)
	}
	var pending, total int
	if err := row.Scan(&pending, &total); err != nil {
		t.Fatal(err)
	}
	if pending == 0 || total != pending+1 {
		t.Fatalf("outbox holds %d pending of %d, want every event but the sent one pending", pending, total)
	}
	y := &fakeExec{}
	later := fbreport.NewSender(y, c)
	later.Resume()
	later.Wait(10 * time.Second)
	if got := len(y.emitted(t)); got != pending {
		t.Fatalf("a later sender delivered %d events, want %d", got, pending)
	}
	if again := (&fakeExec{}); true {
		next := fbreport.NewSender(again, c)
		next.Resume()
		next.Wait(10 * time.Second)
		if len(again.emitted(t)) != 0 {
			t.Fatalf("delivered events were sent again: %v", again.calls)
		}
	}
}

func TestAnEventReportedTwiceIsQueuedOnce(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	a := fbreport.NewAttempt(issueRun("acme/web#5"), "v", nil, b.s)
	a.Start()
	b.s.Emit("usage", a.ID, "usage:s:m", map[string]any{"model": "m"}, time.Time{})
	b.s.Emit("usage", a.ID, "usage:s:m", map[string]any{"model": "m"}, time.Time{})
	if got := kinds(b.settle(t)); !reflect.DeepEqual(got, []string{"attempt.started started", "usage usage:s:m"}) {
		t.Fatalf("sent %v", got)
	}
}

func TestEventsGoOutInTheOrderTheyWereReported(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	log := newEventLog(t)
	a := fbreport.NewAttempt(issueRun("acme/web#5"), "v", log.read, b.s)
	a.Start()
	for i := range 20 {
		a.Usage(fmt.Sprint("s", i), "red", 0, []fbreport.Usage{{Model: "m", Input: 1, Output: 1}})
	}
	a.Finish("completed", "")
	got := kinds(b.settle(t))
	if len(got) != 22 || got[0] != "attempt.started started" || got[1] != "usage usage:s0:m" ||
		got[20] != "usage usage:s19:m" || got[21] != "attempt.finished finished" {
		t.Fatalf("sent %v", got)
	}
}

func TestUsageIsOneEventPerModelKeyedByTheSession(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	a := startedAttempt(t, b, newEventLog(t))
	a.Usage("red-0001", "red", 42*time.Second+500*time.Millisecond, []fbreport.Usage{
		{Model: "claude-opus-4-5", Input: 100, Output: 50, CacheRead: 400, CacheWrite: 20, Reasoning: 30, CostUSD: 0.125},
		{Model: "gpt-5", Input: 7, Output: 3},
	})
	a.Usage("red-0001", "red", 42*time.Second, []fbreport.Usage{{Model: "gpt-5", Input: 7, Output: 3}})
	got := b.settle(t)
	want := []emitted{
		{"usage", a.ID, "usage:red-0001:claude-opus-4-5", obj{"model": "claude-opus-4-5", "input": 100.0, "output": 50.0,
			"cache_read": 400.0, "cache_write": 20.0, "reasoning": 30.0, "reported_cost_usd": 0.125, "phase": "implement",
			"duration_ms": 42500.0}, ""},
		{"usage", a.ID, "usage:red-0001:gpt-5", obj{"model": "gpt-5", "input": 7.0, "output": 3.0, "phase": "implement"}, ""},
	}
	// The repeat of a session's usage has the same key: the outbox holds one row for it, so it is not sent again.
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events\n%+v\nwant\n%+v", got, want)
	}
}

func TestUsagePhaseFollowsTheRoleKind(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	a := startedAttempt(t, b, newEventLog(t))
	roles := []string{"analyzer", "red", "green", "refactor", "engineer", "review", "planner"}
	for _, kind := range roles {
		a.Usage("s-"+kind, kind, 0, []fbreport.Usage{{Model: "m", Input: 1, Output: 1}})
	}
	phases := map[string]any{}
	for i, e := range b.settle(t) {
		phases[roles[i]] = e.payload["phase"]
	}
	want := map[string]any{"analyzer": "implement", "red": "implement", "green": "implement", "refactor": "implement",
		"engineer": "implement", "review": "review", "planner": nil}
	if !reflect.DeepEqual(phases, want) {
		t.Fatalf("phases %v, want %v", phases, want)
	}
}

func TestEachStaticAndVerificationResultIsOneEventAndARerunGetsANewKey(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	log := newEventLog(t)
	log.add("static-passed", obj{"static": "old"}) // before the attempt: not reported
	a := startedAttempt(t, b, log)
	log.add("static-failed", obj{"static": "unit", "exit_code": 1, "output": "..\nFAILED (failures=2)\n"})
	a.ReportChecks()
	log.add("static-passed", obj{"static": "unit"})
	log.add("static-passed", obj{"static": "vet"})
	log.add("verification-failed", obj{"exit_code": 2, "output": "FAIL\n"})
	log.add("verification-passed", obj{})
	a.ReportChecks()
	a.ReportChecks()
	want := []emitted{
		{"gate", a.ID, "gate:unit:1", obj{"name": "unit", "passed": false, "reason": "exit 1"}, ""},
		{"gate", a.ID, "gate:unit:2", obj{"name": "unit", "passed": true}, ""},
		{"gate", a.ID, "gate:vet:1", obj{"name": "vet", "passed": true}, ""},
		{"gate", a.ID, "gate:verification:1", obj{"name": "verification", "passed": false, "reason": "exit 2"}, ""},
		{"gate", a.ID, "gate:verification:2", obj{"name": "verification", "passed": true}, ""},
	}
	if got := gates(b.settle(t)); !reflect.DeepEqual(got, want) {
		t.Fatalf("gates %+v", got)
	}
}

func TestAStaticEventWithoutAStaticNameReportsNothing(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	log := newEventLog(t)
	a := startedAttempt(t, b, log)
	log.add("static-passed", obj{})
	log.add("static-failed", obj{"exit_code": 1})
	a.ReportChecks()
	if got := gates(b.settle(t)); len(got) != 0 {
		t.Fatalf("gates %+v, want none", got)
	}
}

func TestTheTddChecksAndTheQCChecksMapToTheirGates(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	log := newEventLog(t)
	a := startedAttempt(t, b, log)
	log.add("tdd-list-failed", obj{"step": "analyzer", "check": "list-empty", "message": "the list is empty\nmore"})
	log.add("worker-output-rejected", obj{"role": "analyzer", "error": "bad list"})
	log.add("worker-output-rejected", obj{"role": "red", "error": "not a gate"})
	log.add("tdd-list", obj{"items": 3})
	log.add("red-failed", obj{"step": "red", "check": "red-tautology", "message": "tautology: the new test passes"})
	log.add("tdd-red", obj{"item": "i1"})
	log.add("tdd-green-failed", obj{"step": "green", "check": "unit", "message": "unit failed on the new commit"})
	log.add("tdd-green", obj{"item": "i1"})
	log.add("tdd-refactor-failed", obj{"step": "refactor", "check": "empty-patch", "message": "no patch"})
	log.add("tdd-refactor-skipped", obj{"item": "i1"})
	log.add("tdd-refactor", obj{"changed": true})
	log.add("tdd-final-failed", obj{"step": "green", "check": "final-slow", "message": "the unit tier ran past its limit"})
	log.add("tdd-final", obj{"commit": "abc"})
	log.add("static-passed", obj{"static": "vet"})
	log.add("static-failed", obj{"static": "lint", "exit_code": 2, "output": "secret.go:1: code"})
	log.add("verification-failed", obj{"exit_code": 3, "output": "stack trace"})
	log.add("verification-passed", obj{"commit": "abc"})
	log.add("mutation-survived", obj{"mutant": "app.go:3: x > 0 -> x >= 0\nmore"})
	log.add("verification-skipped", obj{"reason": "the profile has no e2e tier"})
	log.add("gate-failed", obj{"step": "lint", "exit_code": 2}) // retired event names report nothing
	log.add("qc-failed", obj{"step": "qc", "exit_code": 3})
	log.add("reviewed", obj{"role": "reviewer-bugs", "verdict": "approve"})
	a.ReportChecks()
	want := []emitted{
		{"gate", a.ID, "gate:tdd-list:1", obj{"name": "tdd-list", "passed": false, "reason": "the list is empty"}, ""},
		{"gate", a.ID, "gate:tdd-list:2", obj{"name": "tdd-list", "passed": false, "reason": "bad list"}, ""},
		{"gate", a.ID, "gate:tdd-list:3", obj{"name": "tdd-list", "passed": true}, ""},
		{"gate", a.ID, "gate:red:1", obj{"name": "red", "passed": false, "reason": "tautology: the new test passes"}, ""},
		{"gate", a.ID, "gate:red:2", obj{"name": "red", "passed": true}, ""},
		{"gate", a.ID, "gate:green:1", obj{"name": "green", "passed": false, "reason": "unit failed on the new commit"}, ""},
		{"gate", a.ID, "gate:green:2", obj{"name": "green", "passed": true}, ""},
		{"gate", a.ID, "gate:refactor:1", obj{"name": "refactor", "passed": false, "reason": "no patch"}, ""},
		{"gate", a.ID, "gate:refactor:2", obj{"name": "refactor", "passed": true}, ""},
		{"gate", a.ID, "gate:final:1", obj{"name": "final", "passed": false, "reason": "the unit tier ran past its limit"}, ""},
		{"gate", a.ID, "gate:final:2", obj{"name": "final", "passed": true}, ""},
		{"gate", a.ID, "gate:vet:1", obj{"name": "vet", "passed": true}, ""},
		{"gate", a.ID, "gate:lint:1", obj{"name": "lint", "passed": false, "reason": "exit 2"}, ""},
		{"gate", a.ID, "gate:verification:1", obj{"name": "verification", "passed": false, "reason": "exit 3"}, ""},
		{"gate", a.ID, "gate:verification:2", obj{"name": "verification", "passed": true}, ""},
		{"gate", a.ID, "gate:mutation:1", obj{"name": "mutation", "passed": false, "reason": "app.go:3: x > 0 -> x >= 0"}, ""},
	}
	if got := gates(b.settle(t)); !reflect.DeepEqual(got, want) {
		for i := range got {
			t.Logf("got  %+v", got[i])
		}
		t.Fatalf("gates differ, want %d events", len(want))
	}
}

func TestEachLanesChecksAreCountedApartAndAMergeConflictFailsIntegration(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	log := newEventLog(t)
	a := startedAttempt(t, b, log)
	log.add("red-failed", obj{"unit": "U1", "step": "red", "message": "m1"})
	log.add("red-failed", obj{"unit": "U2", "step": "red", "message": "m2"})
	log.add("tdd-red", obj{"unit": "U1"})
	log.add("tdd-lane-final", obj{"unit": "U1", "commit": "a"})
	log.add("tdd-integration-conflict", obj{"unit": "U1", "files": []any{"a.go"}})
	log.add("tdd-integration-failed", obj{"unit": "U1", "check": "unit", "route": "own-tests"})
	log.add("tdd-integrated", obj{"unit": "U1", "via": "merge"})
	log.add("tdd-final", obj{"commit": "b"})
	a.ReportChecks()
	want := []emitted{
		{"gate", a.ID, "gate:red@U1:1", obj{"name": "red", "passed": false, "reason": "m1"}, ""},
		{"gate", a.ID, "gate:red@U2:1", obj{"name": "red", "passed": false, "reason": "m2"}, ""},
		{"gate", a.ID, "gate:red@U1:2", obj{"name": "red", "passed": true}, ""},
		{"gate", a.ID, "gate:final@U1:1", obj{"name": "final", "passed": true}, ""},
		{"gate", a.ID, "gate:integration@U1:1", obj{"name": "integration", "passed": false, "reason": "conflict"}, ""},
		{"gate", a.ID, "gate:integration@U1:2", obj{"name": "integration", "passed": false, "reason": "unit failed on the merge"}, ""},
		{"gate", a.ID, "gate:integration@U1:3", obj{"name": "integration", "passed": true}, ""},
		{"gate", a.ID, "gate:final:1", obj{"name": "final", "passed": true}, ""},
	}
	if got := gates(b.settle(t)); !reflect.DeepEqual(got, want) {
		for i := range got {
			t.Logf("got  %+v", got[i])
		}
		t.Fatalf("gates differ, want %d events", len(want))
	}
}

func TestAGateEventCarriesTheTimeItWasLoggedAndAReasonIsOneShortLine(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	log := newEventLog(t)
	a := startedAttempt(t, b, log)
	log.add("red-failed", obj{"step": "red", "message": strings.Repeat("é", 300) + "\nsecond line"})
	log.add("tdd-red", obj{})
	a.ReportChecks()
	got := b.settle(t)
	if len(got) != 2 || got[0].ts != "2023-11-14T22:13:20.250Z" || got[1].ts != "2023-11-14T22:13:21.250Z" {
		t.Fatalf("events %+v", got)
	}
	if reason, _ := got[0].payload["reason"].(string); reason != strings.Repeat("é", 200) {
		t.Errorf("reason has %d characters, want the first line cut to 200", len([]rune(reason)))
	}
}

func TestALineThatIsNotAnEventKeepsItsPlaceInTheLog(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	log := newEventLog(t)
	a := startedAttempt(t, b, log)
	log.add("tdd-red", obj{})
	log.raw(`{"type":"tdd-green","ts":1700000009.5,"detail":{"item"`)
	a.ReportChecks()
	if got := kinds(b.settle(t)); !reflect.DeepEqual(got, []string{"gate gate:red:1"}) {
		t.Fatalf("sent %v", got)
	}
	log.add("tdd-red", obj{})
	a.ReportChecks()
	if got := kinds(b.settle(t)); !reflect.DeepEqual(got, []string{"gate gate:red:1", "gate gate:red:2"}) {
		t.Fatalf("sent %v", got)
	}
}

func TestAHumanWaitIsReportedOnceAndItsEndOnce(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	a := startedAttempt(t, b, newEventLog(t))
	for _, next := range []string{"red: write", "human: answer the question\nplease", "human: answer the question",
		"stopped: gave up", "human: answer the question", "green: pass it", "green: pass it", "human: again", "gate"} {
		a.Human(next)
	}
	want := []emitted{
		{"human.waiting", a.ID, "wait:1", obj{"reason": "answer the question"}, ""},
		{"human.resumed", a.ID, "resume:1", obj{}, ""},
		{"human.waiting", a.ID, "wait:2", obj{"reason": "again"}, ""},
		{"human.resumed", a.ID, "resume:2", obj{}, ""},
	}
	if got := b.settle(t); !reflect.DeepEqual(got, want) {
		t.Fatalf("events %+v", got)
	}
}

// A Context creator attempt's factory_config_version names the hash of every prompt and tool schema it used and the
// model: the benchmark records it with the attempt, so a result names the exact prompts it came from.
func TestContextConfigVersionNamesThePromptHashAndTheModel(t *testing.T) {
	t.Parallel()
	if got := fbreport.ContextConfigVersion("0123456789ab", "anthropic/claude-sonnet-5-5"); got != "t12-cc@0123456789ab/anthropic/claude-sonnet-5-5" {
		t.Errorf("with a model: %q", got)
	}
	if got := fbreport.ContextConfigVersion("0123456789ab", ""); got != "t12-cc@0123456789ab/default" {
		t.Errorf("with no model: %q", got)
	}
	if fbreport.ContextConfigVersion("aaaaaaaaaaaa", "m") == fbreport.ContextConfigVersion("bbbbbbbbbbbb", "m") {
		t.Error("two hashes gave one version")
	}
}
