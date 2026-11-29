package runner

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/runnerfix"
)

var tddRoles = []string{"analyzer", "red", "green", "refactor", "red", "verifier", "reviewer-bugs", "reviewer-quality"}

// reviewersTogether sorts each run of consecutive reviewer roles: both reviewers start at once, so
// which of them reaches the model's log first is no order.
func reviewersTogether(roles []string) []string {
	out := slices.Clone(roles)
	for i := 0; i < len(out); {
		j := i
		for j < len(out) && strings.HasPrefix(out[j], "reviewer-") {
			j++
		}
		slices.Sort(out[i:j])
		i = max(j, i+1)
	}
	return out
}

// defaultRun is one drive of the default task. The tests that only read its outcome share it.
var defaultRun runnerfix.Shared

func theDefaultRun(t *testing.T) *runnerfix.Fixture {
	t.Helper()
	return sharedRun(t, &defaultRun, runnerfix.Options{}, runnerfix.Drive{})
}

func contains(list []string, want string) bool { return slices.Contains(list, want) }

// freshRoles are the roles of the sessions' first calls: a reviewer that is still working when the other
// asks for changes finds the run out of QC, and its refused call is retried in its session.
func freshRoles(f *runnerfix.Fixture) []string {
	var roles []string
	for _, c := range f.Calls() {
		if !c.Retry {
			roles = append(roles, c.Role)
		}
	}
	return roles
}

func TestAQueuedTaskReachesLocalVerifiedThroughTheTDDRoles(t *testing.T) {
	t.Parallel()
	f := theDefaultRun(t)
	if phase := f.Run("demo-1")["phase"]; phase != "local-verified" {
		t.Fatalf("phase = %v, want local-verified\n%s", phase, f.Last.Out())
	}
	calls := f.Calls()
	if got := reviewersTogether(f.Roles()); !slices.Equal(got, tddRoles) {
		t.Errorf("roles = %v, want %v", got, tddRoles)
	}
	if n := len(f.Sessions()); n != len(tddRoles) {
		t.Errorf("%d omp sessions, want %d", n, len(tddRoles))
	}
	ids := map[string]bool{}
	for _, c := range calls {
		ids[c.Session] = true
	}
	if len(ids) != len(tddRoles) {
		t.Errorf("%d distinct sessions, want %d: each role gets its own", len(ids), len(tddRoles))
	}
	if !contains(f.NoteLines(), "waiting demo-1: human: merge") {
		t.Errorf("notes = %q, want one saying the run waits for a human to merge", f.NoteLines())
	}
	if strings.Contains(f.Last.Stdout, "did not move the run") {
		t.Errorf("the runner reported a step that did not move the run:\n%s", f.Last.Stdout)
	}
	events := f.EventTypes("demo-1")
	for _, want := range []string{"tdd-list", "tdd-red", "tdd-green", "tdd-refactor", "tdd-no-cheat", "tdd-final",
		"static-passed", "static-cleared", "verification-skipped", "reviewed", "verified"} {
		if !contains(events, want) {
			t.Errorf("events %v lack %s", events, want)
		}
	}
}

func TestEachWorkerRunsInAnIsolatedOmpSessionWithItsRolesTools(t *testing.T) {
	t.Parallel()
	f := theDefaultRun(t)
	tools := map[string]string{"analyzer": "",
		"red":           "read,grep,glob,edit,write,bash",
		"green":         "read,grep,glob,edit,write",
		"refactor":      "read,grep,glob,edit,write",
		"verifier":      "read,grep,glob,edit,write,bash",
		"reviewer-bugs": "read,grep,glob,bash", "reviewer-quality": "read,grep,glob,bash"}
	host := map[string]string{"analyzer": "test_list_ready", "red": "red_test_ready", "green": "green_ready",
		"refactor": "refactor_done", "verifier": "verification_done", "reviewer-bugs": "review", "reviewer-quality": "review"}
	prompt, err := factory.Files.ReadFile("prompts/omp-worker.md")
	if err != nil {
		t.Fatal(err)
	}
	guard, err := factory.Files.ReadFile("adapters/omp/guard.ts")
	if err != nil {
		t.Fatal(err)
	}
	sessions := f.Sessions()
	if len(sessions) != len(tddRoles) {
		t.Fatalf("%d sessions, want %d", len(sessions), len(tddRoles))
	}
	for _, s := range sessions {
		role := s.Role
		if want := tools[role]; want == "" {
			if !slices.Contains(s.Argv, "--no-tools") {
				t.Errorf("%s: no --no-tools in %v", role, s.Argv)
			}
			if slices.Contains(s.Argv, "--tools") {
				t.Errorf("%s: --tools in %v", role, s.Argv)
			}
		} else if got, _ := s.Flag("--tools"); got != want {
			t.Errorf("%s: --tools = %q, want %q", role, got, want)
		}
		if got, _ := s.Flag("--profile"); got != "t12-worker" {
			t.Errorf("%s: --profile = %q", role, got)
		}
		promptPath, _ := s.Flag("--system-prompt")
		guardPath, _ := s.Flag("-e")
		if filepath.Base(promptPath) != "omp-worker.md" || filepath.Base(guardPath) != "guard.ts" {
			t.Errorf("%s: --system-prompt %q and -e %q should name omp-worker.md and guard.ts", role, promptPath, guardPath)
		}
		for _, path := range []string{promptPath, guardPath} {
			if _, err := os.Stat(path); err == nil {
				t.Errorf("%s: %s still exists after the run", role, path)
			}
		}
		session := s.ID
		if got, ok := f.Snapshot(session, "--system-prompt"); !ok || got != string(prompt) {
			t.Errorf("%s: the system prompt file held %d bytes (found %v), want the %d of prompts/omp-worker.md", role, len(got), ok, len(prompt))
		}
		if got, ok := f.Snapshot(session, "-e"); !ok || got != string(guard) {
			t.Errorf("%s: the extension file held %d bytes (found %v), want the %d of adapters/omp/guard.ts", role, len(got), ok, len(guard))
		}
		var mounted []map[string]any
		for _, frame := range s.Frames {
			if frame["type"] == "set_host_tools" {
				mounted = append(mounted, frame)
			}
		}
		if len(mounted) != 1 {
			t.Fatalf("%s: %d set_host_tools frames, want 1", role, len(mounted))
		}
		var names []string
		for _, tool := range model.List(mounted[0]["tools"]) {
			names = append(names, model.Str(model.Obj(tool)["name"]))
		}
		if !contains(names, host[role]) {
			t.Errorf("%s: host tools %v lack %s", role, names, host[role])
		}
	}
	for _, e := range f.Events("demo-1") {
		if !strings.HasPrefix(model.Str(e["type"]), "worker-output") {
			continue
		}
		detail := model.Obj(e["detail"])
		if detail["parsed_by"] != "host-tool" {
			t.Errorf("%s parsed_by = %v, want host-tool", e["type"], detail["parsed_by"])
		}
		raw := model.Obj(detail["raw"])
		transcript, err := evidence.Read(f.H, "demo-1", raw)
		if err != nil {
			t.Fatalf("transcript of %s: %v", e["type"], err)
		}
		var sawCall bool
		for _, line := range strings.Split(string(transcript), "\n") {
			if strings.Contains(line, `"dir":"out"`) && strings.Contains(line, `"type":"host_tool_call"`) {
				sawCall = true
			}
		}
		if !sawCall {
			t.Errorf("transcript %v holds no host_tool_call sent by omp", raw["path"])
		}
	}
}

func guardKeys(g map[string]any) []string {
	keys := make([]string, 0, len(g))
	for k := range g {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func TestGuardPoliciesFollowTheRoleKind(t *testing.T) {
	t.Parallel()
	f := theDefaultRun(t)
	guard := map[string]map[string]any{}
	for _, c := range f.Calls() {
		guard[c.Role] = c.Guard
	}
	if g := guard["analyzer"]; len(model.List(g["writable"])) != 0 || g["bash"] != "deny" || !slices.Equal(guardKeys(g), []string{"allowed_tools", "bash", "writable"}) {
		t.Errorf("analyzer guard = %v, want writable [], bash deny and the allowed tools", g)
	}
	for _, role := range []string{"reviewer-bugs", "reviewer-quality"} {
		if g := guard[role]; len(model.List(g["writable"])) != 0 || g["no_tests"] != true || g["bash"] != nil ||
			!slices.Equal(guardKeys(g), []string{"allowed_tools", "approvals", "no_tests", "test_commands", "writable"}) {
			t.Errorf("%s guard = %v, want writable [], no_tests true, test_commands, the allowed tools and the approvals session", role, g)
		}
	}
	if g := guard["verifier"]; g["confine"] != true || g["no_tests"] != true || g["bash"] != nil || g["read_only"] != nil || g["hidden"] != nil {
		t.Errorf("verifier guard = %v, want confine and no_tests, with nothing read-only or hidden", g)
	}
	readOnly := func(role string) []string {
		var paths []string
		for _, p := range model.List(guard[role]["read_only"]) {
			paths = append(paths, model.Str(p))
		}
		return paths
	}
	if !contains(readOnly("red"), ".t12/**") {
		t.Errorf("red read_only = %v, want .t12/** in it", readOnly("red"))
	}
	if _, has := guard["red"]["hidden"]; has {
		t.Errorf("red guard has a hidden list: %v", guard["red"])
	}
	for _, role := range []string{"green", "refactor"} {
		g := guard[role]
		if g["bash"] != "deny" || g["confine"] != true {
			t.Errorf("%s guard = %v, want bash deny and confine", role, g)
		}
		if _, has := g["hidden"]; has {
			t.Errorf("%s guard has a hidden list: %v", role, g)
		}
		for _, want := range []string{"**/*_test.go", ".t12/**"} {
			if !contains(readOnly(role), want) {
				t.Errorf("%s read_only = %v, want %s in it", role, readOnly(role), want)
			}
		}
	}
}

func TestGreenAndRefactorRunInABlindWorktreeThatIsRemovedAfterwards(t *testing.T) {
	t.Parallel()
	f := theDefaultRun(t)
	worktree := f.Run("demo-1")["worktree"].(string)
	real := func(p string) string {
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			return p
		}
		return r
	}
	for _, role := range []string{"green", "refactor"} {
		calls := f.RoleCalls(role)
		if len(calls) != 1 {
			t.Fatalf("%s: %d calls, want 1", role, len(calls))
		}
		c := calls[0]
		if real(c.Cwd) == real(worktree) {
			t.Errorf("%s ran in the run's worktree %s", role, c.Cwd)
		}
		if !strings.HasPrefix(filepath.Base(c.Cwd), "blind-") {
			t.Errorf("%s cwd %s is not a blind-* folder", role, c.Cwd)
		}
		if _, err := os.Stat(c.Cwd); err == nil {
			t.Errorf("%s: %s still exists", role, c.Cwd)
		}
		if !contains(c.Files, "greet.go") {
			t.Errorf("%s saw %v, want greet.go among them", role, c.Files)
		}
		for _, name := range c.Files {
			if strings.HasSuffix(name, "_test.go") {
				t.Errorf("%s saw the test file %s", role, name)
			}
		}
		if c.PromptNamesTest {
			t.Errorf("the %s prompt names a test", role)
		}
		for _, hidden := range []string{"test_globs", "protected_paths", "worktree"} {
			if contains(c.Keys, hidden) {
				t.Errorf("the %s prompt's context shows %s: %v", role, hidden, c.Keys)
			}
		}
	}
	for _, role := range []string{"analyzer", "red", "reviewer-bugs", "reviewer-quality"} {
		for _, c := range f.RoleCalls(role) {
			if real(c.Cwd) != real(worktree) {
				t.Errorf("%s ran in %s, want the run's worktree %s", role, c.Cwd, worktree)
			}
			if !contains(c.Keys, "worktree") {
				t.Errorf("the %s context lacks worktree: %v", role, c.Keys)
			}
		}
	}
	listed, err := gitOutput(f.Repo, "worktree", "list")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(listed, "blind-") {
		t.Errorf("a blind worktree is still registered:\n%s", listed)
	}
}

func TestGreenAndRefactorChangeReachesTheRunThroughThePatchOnly(t *testing.T) {
	t.Parallel()
	f := theDefaultRun(t)
	worktree := f.Run("demo-1")["worktree"].(string)
	text, err := os.ReadFile(filepath.Join(worktree, "greet.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), `"Hello, " + name`) {
		t.Errorf("greet.go in the run's worktree:\n%s", text)
	}
	if _, err := os.Stat(filepath.Join(worktree, "greet_test.go")); err != nil {
		t.Errorf("the red's test file is not in the run's worktree: %v", err)
	}
}

// smallGreenRun is one drive of a task with two static checks and no refactor_skip_max_lines of its own, so a
// small green skips the refactor; the tests of the skip and of the static checks share it.
var smallGreenRun runnerfix.Shared

func theSmallGreenRun(t *testing.T) *runnerfix.Fixture {
	t.Helper()
	sh := sharedHomeOf(t, &smallGreenRun)
	return smallGreenRun.Get(t, func(rt runnerfix.T) *runnerfix.Fixture {
		slot(t)
		f := runnerfix.New(rt, sh.root, bins, runnerfix.Options{Home: sh.h})
		f.WriteTask("demo-1", func(task map[string]any) {
			delete(task, "refactor_skip_max_lines")
			task["static"] = append(task["static"].([]any), map[string]any{"name": "again", "command": []any{"go", "test", "-count=1", "./..."}})
		})
		f.Drive(runnerfix.Drive{})
		return f
	})
}

func TestASmallGreenSkipsTheRefactorSession(t *testing.T) {
	t.Parallel()
	f := theSmallGreenRun(t)
	wantPhase(t, f, "local-verified")
	if got, want := f.Roles(), []string{"analyzer", "red", "green", "red", "verifier", "reviewer-bugs", "reviewer-quality"}; !slices.Equal(reviewersTogether(got), want) {
		t.Errorf("roles = %v, want %v", got, want)
	}
	if strings.Contains(f.Last.Stdout, "did not move the run") {
		t.Errorf("a step did not move the run:\n%s", f.Last.Stdout)
	}
	events := f.EventTypes("demo-1")
	if !slices.Contains(events, "tdd-refactor-skipped") || slices.Contains(events, "tdd-refactor") {
		t.Errorf("events %v: want tdd-refactor-skipped and no tdd-refactor", events)
	}
	if cycle := model.Int(model.Obj(f.Run("demo-1")["tdd"])["cycle"]); cycle != 1 {
		t.Errorf("tdd.cycle = %d, want 1", cycle)
	}
}

func TestEveryStaticCheckRunsWhenTheTaskHasSeveral(t *testing.T) {
	t.Parallel()
	f := theSmallGreenRun(t)
	wantPhase(t, f, "local-verified")
	if strings.Contains(f.Last.Stdout, "did not move the run") {
		t.Errorf("a step did not move the run:\n%s", f.Last.Stdout)
	}
	passed := 0
	for _, e := range f.EventTypes("demo-1") {
		if e == "static-passed" {
			passed++
		}
	}
	if passed != 2 {
		t.Errorf("%d static-passed events, want 2", passed)
	}
}

func TestAnEscalationIsNotifiedAndNeverAnswered(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{Mode: "escalate"})
	wantPhase(t, f, "paused")
	notes := f.NoteLines()
	if len(notes) != 1 || !strings.HasPrefix(notes[0], "waiting demo-1: human: ") {
		t.Errorf("notes = %q, want one 'waiting demo-1: human: ...'", notes)
	}
	if n := len(f.Calls()); n != 1 {
		t.Errorf("the model was called %d times, want 1: nothing answers an escalation", n)
	}
}

func TestARejectedCallIsFixedInTheSameSession(t *testing.T) {
	t.Parallel()
	f := driven(t, runnerfix.Options{}, runnerfix.Drive{OmpMode: "bad-then-good"})
	wantPhase(t, f, "local-verified")
	var want []string
	for range tddRoles {
		want = append(want, "worker-output-rejected", "worker-output")
	}
	// the two reviewers run at once, so their rejections and outputs interleave: compare as a multiset
	got := workerEvents(f)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("worker events = %v, want %v", got, want)
	}
	for i, s := range f.Sessions() {
		role := s.Role
		var errs []bool
		for _, r := range s.Results() {
			errs = append(errs, r["isError"] == true)
		}
		if !slices.Equal(errs, []bool{true, false}) {
			t.Errorf("session %d (%s): tool results isError = %v, want [true false]", i, role, errs)
		}
	}
}
