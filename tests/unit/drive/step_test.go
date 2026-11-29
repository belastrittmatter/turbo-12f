package drive_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/drive"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

func TestTheDeterministicStepsRunT12WithNoRoleAndNoSession(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	if want := []string{"tdd-step", "check", "qc"}; !reflect.DeepEqual(drive.Deterministic, want) {
		t.Fatalf("Deterministic = %v, want %v", drive.Deterministic, want)
	}
	for _, next := range drive.Deterministic {
		if line := r.d.Step(row(next)).Line; line != "ok" {
			t.Errorf("%s: line %q", next, line)
		}
	}
	var want [][]string
	for _, c := range drive.Deterministic {
		want = append(want, []string{c, "--home", r.home, "--task-id", "demo-1"})
	}
	if got := r.cmd.of(bin + "/t12"); !reflect.DeepEqual(got, want) {
		t.Errorf("t12 calls = %v, want %v", got, want)
	}
	if len(r.specs) != 0 {
		t.Errorf("%d omp sessions for deterministic steps", len(r.specs))
	}
}

func TestADeterministicStepWithTheVerbAfterTheColonStillRunsTheCommand(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.d.Step(row("tdd-step: integrate"))
	if got := r.cmd.of(bin + "/t12"); !reflect.DeepEqual(got, [][]string{{"tdd-step", "--home", r.home, "--task-id", "demo-1"}}) {
		t.Errorf("t12 calls = %v", got)
	}
}

func TestALaneRowAimsEveryCommandAtItsLane(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.cmd.handle = func([]string, string) (drive.Result, error) { return drive.Result{Stdout: "merged\n"}, nil }
	lane := row(drive.BoardNextIntegrateLane)
	lane.Unit = "U2"
	if line := r.d.Step(lane).Line; line != "merged" {
		t.Errorf("line = %q", line)
	}
	want := [][]string{{"tdd-step", "--home", r.home, "--task-id", "demo-1", "--unit", "U2"}}
	if got := r.cmd.of(bin + "/t12"); !reflect.DeepEqual(got, want) {
		t.Errorf("t12 calls = %v, want %v", got, want)
	}
}

func TestAStepsLineIsItsOutputOrElseItsError(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.cmd.handle = func([]string, string) (drive.Result, error) {
		return drive.Result{Stderr: " refused: no \n", Code: 1}, nil
	}
	if line := r.d.Step(row("qc")).Line; line != "refused: no" {
		t.Errorf("line = %q", line)
	}
	r.cmd.handle = func([]string, string) (drive.Result, error) {
		return drive.Result{Stdout: "out\n", Stderr: "err\n", Code: 1}, nil
	}
	if line := r.d.Step(row("qc")).Line; line != "out" {
		t.Errorf("line = %q", line)
	}
	r.cmd.handle = func([]string, string) (drive.Result, error) { return drive.Result{}, errors.New("no such file") }
	if line := r.d.Step(row("qc")).Line; line != "no such file" {
		t.Errorf("a t12 that could not start: line = %q", line)
	}
}

func TestABoardThatFailsIsAnError(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.cmd.handle = func([]string, string) (drive.Result, error) { return drive.Result{Stderr: "no home\n", Code: 1}, nil }
	if _, err := r.d.Rows(); err == nil || err.Error() != "board failed: no home" {
		t.Errorf("Rows error = %v", err)
	}
	r.cmd.handle = func(argv []string, _ string) (drive.Result, error) {
		return drive.Result{Stdout: `[{"task_id":"a","unit":null,"phase":"qc","candidate":null,"tdd_step":"red","cycle":0,` +
			`"qc_step":"review","static_passed":2,"time_left_s":5,"ops_left":null,"repairs_left":1,"busy":false,"next":"red: red","waiting":null,` +
			`"max_lanes":2}]`}, nil
	}
	rows, err := r.d.Rows()
	if err != nil || len(rows) != 1 || rows[0].TaskID != "a" || rows[0].OpsLeft != nil || *rows[0].TimeLeftS != 5 ||
		*rows[0].RepairsLeft != 1 || rows[0].MaxLanes != 2 || rows[0].Unit != "" ||
		rows[0].QCStep != "review" || rows[0].StaticPassed != 2 {
		t.Errorf("Rows = %+v, %v", rows, err)
	}
}

func TestAWorkerStepAsksForTheContextThePhaseAndTheToolsOfItsRole(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	lane := row("red: red")
	lane.Unit = "U1"
	r.d.Step(lane)
	want := [][]string{
		{"context", "--home", r.home, "--task-id", "demo-1", "--role", "red", "--phase", "tdd", "--unit", "U1"},
		{"tool-schema", "--home", r.home, "--task-id", "demo-1", "--role", "red", "--host-tools", "--unit", "U1"},
	}
	if got := r.cmd.of(bin + "/t12"); !reflect.DeepEqual(got, want) {
		t.Errorf("t12 calls = %v, want %v", got, want)
	}
	spec := r.onlySpec()
	if want := []map[string]any{{"name": "tool"}}; !reflect.DeepEqual(spec.HostTools, want) {
		t.Errorf("host tools = %v", spec.HostTools)
	}
}

func TestAContextOrToolSchemaThatFailsEndsTheStepWithTheError(t *testing.T) {
	t.Parallel()
	for _, failing := range []string{"context", "tool-schema"} {
		r := newRig(t)
		r.writeRun("demo-1", nil)
		inner := r.cmd.handle
		r.cmd.handle = func(argv []string, dir string) (drive.Result, error) {
			if argv[1] == failing {
				return drive.Result{Stderr: "boom\n", Code: 1}, nil
			}
			return inner(argv, dir)
		}
		if line := r.d.Step(row("red: red")).Line; line != failing+" failed: boom" || len(r.specs) != 0 {
			t.Errorf("%s: line %q, %d sessions", failing, line, len(r.specs))
		}
	}
}

func TestARoleKindWithNoToolPolicyIsRefused(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", obj{"role_map": obj{"docs": obj{"kind": "wizard"}}})
	line := r.d.Step(row("docs: write")).Line
	if line != "docs step failed: no omp tool policy for role kind 'wizard'" || len(r.specs) != 0 {
		t.Errorf("line %q, %d sessions", line, len(r.specs))
	}
}

func TestEachWorkerRunsInItsOwnOmpSessionWithItsRolesToolsAndTheEmbeddedFiles(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	cost := 2.5
	r.d.Omp.MaxCost = &cost
	r.d.Omp.Cmd = []string{"bunx", "omp"}
	row := row("red: red")
	row.TimeLeftS = new(300.0)
	r.d.Step(row)
	spec := r.onlySpec()
	overlay := filepath.Join(r.d.Scratch, "demo-1-red-0000000000000001.omp.yml")
	wantArgv := []string{"bunx", "omp", "--mode", "rpc", "--no-ui", "--no-skills", "--no-rules",
		"--no-extensions", "--tools", "read,grep,glob,edit,write,bash", "--profile", "t12-worker",
		"--system-prompt", "/scratch/omp-worker.md", "--session-dir", filepath.Join(r.d.Scratch, "sessions", "red-0000000000000001"),
		"--max-time", "300", "--config", overlay, "-e", "/scratch/guard.ts"}
	if !reflect.DeepEqual(spec.Argv, wantArgv) {
		t.Errorf("argv = %v\nwant   %v", spec.Argv, wantArgv)
	}
	if spec.MaxCost == nil || *spec.MaxCost != 2.5 {
		t.Errorf("the spec's cost cap = %v, want 2.5: the runner enforces it, omp has no flag", spec.MaxCost)
	}
	if spec.Dir != r.worktree || spec.MaxTurns != 20 || spec.Timeout.Seconds() != 300 ||
		spec.MaxRejections != omprpc.DefaultMaxRejections {
		t.Errorf("dir %q turns %d timeout %v rejections %d", spec.Dir, spec.MaxTurns, spec.Timeout, spec.MaxRejections)
	}
	if !strings.HasPrefix(spec.Prompt, "the prompt\n--- context (JSON) ---\n") || !strings.Contains(spec.Prompt, r.worktree) {
		t.Errorf("a non-blind role gets the context as printed: %q", spec.Prompt)
	}
	wantTranscript := filepath.Join(r.d.Scratch, "demo-1-red-0000000000000001.transcript.jsonl")
	if spec.Transcript != wantTranscript {
		t.Errorf("transcript = %q, want %q", spec.Transcript, wantTranscript)
	}
	if len(r.trees.blind) != 0 {
		t.Errorf("red is not blind, but %v", r.trees.blind)
	}
}

func TestTheSessionEnvironmentIsTheProcessEnvironmentPlusTheTaskVariables(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	lane := row("red: red")
	lane.Unit = "U1"
	r.d.Step(lane)
	spec := r.onlySpec()
	got := envOf(spec)
	base := filepath.Join(r.d.Scratch, "demo-1@U1-red-0000000000000001")
	want := map[string]string{"PATH": "/usr/bin", "T12_TASK_ID": "demo-1", "T12_ROLE": "red",
		"T12_SESSION": "red-0000000000000001", "T12_WORKTREE": r.worktree, "T12_GUARD_POLICY": base + ".guard.json"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("env = %v, want %v", got, want)
	}
	if n := len(spec.Env); n != len(want) {
		t.Errorf("%d entries for %d variables: an inherited T12_ROLE must be replaced", n, len(want))
	}
	if spec.Transcript != base+".transcript.jsonl" {
		t.Errorf("a lane's files are named task@unit-session: %q", spec.Transcript)
	}
}

func TestTheSessionDoesNotInheritTheOperatorsCredentials(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.d.Environ = []string{"PATH=/usr/bin", "GITHUB_TOKEN=ghp_x", "SSH_AUTH_SOCK=/tmp/agent", "GITLAB_TOKEN=glpat_x"}
	r.d.Step(row("red: red"))
	got := envOf(r.onlySpec())
	for _, k := range []string{"GITHUB_TOKEN", "SSH_AUTH_SOCK", "GITLAB_TOKEN"} {
		if v, ok := got[k]; ok {
			t.Errorf("%s=%s reached the worker", k, v)
		}
	}
	if got["PATH"] != "/usr/bin" || got["T12_ROLE"] != "red" {
		t.Errorf("PATH and the task variables must stay: %v", got)
	}
}

func readMeta(t *testing.T, spec omprpc.Spec) map[string]any {
	t.Helper()
	data, err := os.ReadFile(spec.Transcript)
	if err != nil {
		t.Fatal(err)
	}
	line, _, _ := strings.Cut(string(data), "\n")
	var meta map[string]any
	if err := json.Unmarshal([]byte(line), &meta); err != nil {
		t.Fatalf("first transcript line %q: %v", line, err)
	}
	return meta
}

func TestTheModelAndThinkingOfARoleReachOmpAndTheMetaLine(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		role, next      string
		model, thinking any
	}{
		{"reviewer-bugs", "reviewer-bugs: review", "big/opus", "xhigh"},
		{"red", "red: red", "base/m", nil},
	} {
		r := newRig(t)
		r.writeRun("demo-1", obj{"role_map": roleMap()})
		r.d.Omp.Model = "base/m"
		r.d.Omp.RoleModels = map[string]string{"reviewer-bugs": "big/opus"}
		r.d.Omp.RoleThinking = map[string]string{"reviewer-bugs": "xhigh"}
		r.d.Step(row(c.next))
		spec := r.onlySpec()
		want := map[string]any{"dir": "meta", "skills": []any{}, "model": c.model, "thinking": c.thinking}
		if got := readMeta(t, spec); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: meta = %v, want %v", c.role, got, want)
		}
		if got, _ := flagValue(spec.Argv, "--model"); got != c.model {
			t.Errorf("%s: --model %q", c.role, got)
		}
		got, set := flagValue(spec.Argv, "--thinking")
		if set != (c.thinking != nil) || (set && got != c.thinking) {
			t.Errorf("%s: --thinking %q (set %v)", c.role, got, set)
		}
	}
}

func TestWhenTheProfileDecidesTheMetaLineIsNullAndOmpGetsNoModelFlag(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.d.Step(row("red: red"))
	spec := r.onlySpec()
	want := map[string]any{"dir": "meta", "skills": []any{}, "model": nil, "thinking": nil}
	if got := readMeta(t, spec); !reflect.DeepEqual(got, want) {
		t.Errorf("meta = %v", got)
	}
	if has(spec.Argv, "--model") || has(spec.Argv, "--thinking") {
		t.Errorf("argv = %v", spec.Argv)
	}
}

func TestAPinnedSkillIsMountedExactlyAndRecordedBeforeTheSession(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	pin := makeSkill(t, r.d.Omp.SkillsCache)
	r.ctx["skills"] = []any{pin}
	r.d.Step(row("red: red"))
	spec := r.onlySpec()
	mount := filepath.Join(r.d.Omp.SkillsCache, "ponytail@"+strings.Repeat("1", 40))
	if has(spec.Argv, "--no-skills") {
		t.Errorf("a session that mounts a skill drops --no-skills: %v", spec.Argv)
	}
	overlay, ok := flagValue(spec.Argv, "--config")
	if !ok || !strings.HasSuffix(overlay, ".omp.yml") {
		t.Fatalf("--config %q in %v", overlay, spec.Argv)
	}
	text, err := os.ReadFile(overlay)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := omprpc.Overlay(nil)
	if err != nil {
		t.Fatal(err)
	}
	want := string(plain) + "skills:\n  customDirectories: [\"" + mount + "\"]\n  includeSkills: [\"ponytail\"]\n" +
		"  enableAgentsUser: false\n  enableAgentsProject: false\n  enableClaudeUser: false\n" +
		"  enableClaudeProject: false\n  enablePiUser: false\n  enablePiProject: false\n"
	if string(text) != want {
		t.Errorf("overlay:\n%s\nwant:\n%s", text, want)
	}
	meta := readMeta(t, spec)
	if !reflect.DeepEqual(meta["skills"], []any{map[string]any{"name": "ponytail", "rev": pin["rev"], "sha256": pin["sha256"]}}) {
		t.Errorf("meta skills = %v", meta["skills"])
	}
}

func TestASkillThatIsMissingOrChangedRefusesTheStepWithTheSyncHint(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"missing", "changed"} {
		r := newRig(t)
		r.writeRun("demo-1", obj{"repo": "/work/project"})
		pin := makeSkill(t, r.d.Omp.SkillsCache)
		if change == "changed" {
			dir := filepath.Join(r.d.Omp.SkillsCache, "ponytail@"+pin["rev"].(string), "ponytail", "SKILL.md")
			if err := os.WriteFile(dir, []byte("tampered"), 0o644); err != nil {
				t.Fatal(err)
			}
		} else {
			pin["rev"] = strings.Repeat("2", 40)
		}
		r.ctx["skills"] = []any{pin}
		line := r.d.Step(row("red: red")).Line
		hint := "; run t12-adapter skills sync --profile-json /work/project/.t12/project.json --cache " + r.d.Omp.SkillsCache
		if !strings.HasPrefix(line, "red step refused: skill ponytail@") || !strings.HasSuffix(line, hint) || len(r.specs) != 0 {
			t.Errorf("%s: line %q, %d sessions", change, line, len(r.specs))
		}
	}
}

func TestTheSkillsCacheDefaultsToSkillsUnderTheStateHome(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.d.Omp.SkillsCache = ""
	pin := makeSkill(t, filepath.Join(r.home, "skills"))
	r.ctx["skills"] = []any{pin}
	r.d.Step(row("red: red"))
	spec := r.onlySpec()
	if got, _ := flagValue(spec.Argv, "--config"); got == "" {
		t.Errorf("no skills overlay in %v", spec.Argv)
	}
}

func TestGreenAndRefactorRunInABlindWorktreeThatIsRemovedAfterwards(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"green", "refactor"} {
		r := newRig(t)
		r.writeRun("demo-1", nil)
		r.ctx["test_globs"] = []any{"tests/**"}
		r.ctx["protected_paths"] = []any{".t12"}
		r.ctx["current_item"] = obj{"id": "T1"}
		var inside bool
		r.session = func(spec omprpc.Spec) omprpc.Outcome {
			r.trees.mu.Lock()
			inside = len(r.trees.blind) == 1 && len(r.trees.gone) == 0
			r.trees.mu.Unlock()
			return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: "x"}
		}
		r.d.Step(row(role + ": " + role))
		spec := r.onlySpec()
		dest := filepath.Join(r.d.Scratch, "blind-"+role+"-0000000000000001")
		if want := []string{r.worktree + " -> " + dest}; !reflect.DeepEqual(r.trees.blind, want) {
			t.Errorf("%s: blind = %v, want %v", role, r.trees.blind, want)
		}
		if !reflect.DeepEqual(r.trees.hidden, [][]string{{"tests/**"}}) {
			t.Errorf("%s: hidden = %v", role, r.trees.hidden)
		}
		if !inside || !reflect.DeepEqual(r.trees.gone, []string{dest}) {
			t.Errorf("%s: the worktree must exist during the session (%v) and be removed after: %v", role, inside, r.trees.gone)
		}
		if spec.Dir != dest || envOf(spec)["T12_WORKTREE"] != dest {
			t.Errorf("%s: session dir %q, T12_WORKTREE %q, want %q", role, spec.Dir, envOf(spec)["T12_WORKTREE"], dest)
		}
		for _, hidden := range []string{"test_globs", "protected_paths", r.worktree} {
			if strings.Contains(spec.Prompt, hidden) {
				t.Errorf("%s: the blind prompt shows %q", role, hidden)
			}
		}
		if !strings.Contains(spec.Prompt, `"current_item"`) {
			t.Errorf("%s: the blind prompt lost the rest of the context: %q", role, spec.Prompt)
		}
	}
}

func TestABlindWorktreeThatCannotBeMadeRefusesTheStepAndStartsNothing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.ctx["test_globs"] = []any{"tests/**"}
	r.trees.blindErr = errors.New("worktree is dirty")
	line := r.d.Step(row("green: green")).Line
	if line != "green step failed: no blind worktree: worktree is dirty" || len(r.specs) != 0 || len(r.trees.gone) != 0 {
		t.Errorf("line %q, %d sessions, removed %v", line, len(r.specs), r.trees.gone)
	}
}

func TestABlindWorktreeThatCannotBeRemovedIsAWarningNotAFailure(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.ctx["test_globs"] = []any{"tests/**"}
	r.trees.removeErr = errors.New("busy")
	r.d.Step(row("green: green"))
	if got := r.err.String(); !strings.Contains(got, "warning: blind worktree ") || !strings.Contains(got, " not removed: busy\n") {
		t.Errorf("stderr = %q", got)
	}
}

func TestTheWorktreeIsRemovedEvenWhenTheSessionPanics(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.ctx["test_globs"] = []any{"tests/**"}
	r.session = func(omprpc.Spec) omprpc.Outcome { panic("omp exploded") }
	func() {
		defer func() { _ = recover() }()
		r.d.Step(row("green: green"))
	}()
	if len(r.trees.gone) != 1 {
		t.Errorf("removed %v", r.trees.gone)
	}
}

// call plays one host tool call into the session's OnCall.
func call(t *testing.T, spec omprpc.Spec, tool string, args map[string]any) (bool, string, bool) {
	t.Helper()
	return spec.OnCall(tool, args)
}

func TestAnAcceptedCallGoesToActWithItsSessionRawTranscriptAndRunIDAndEndsTheSession(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	var acts [][]string
	r.act = func(args []string) drive.Result {
		acts = append(acts, args)
		return drive.Result{Stdout: "red recorded\n"}
	}
	var ok, final bool
	var message string
	r.session = func(spec omprpc.Spec) omprpc.Outcome {
		ok, message, final = call(t, spec, "red_ready", map[string]any{"tests": []any{"T1"}})
		return omprpc.Outcome{Status: omprpc.StatusAccepted}
	}
	lane := row("red: red")
	lane.Unit = "U1"
	result := r.d.Step(lane)
	spec := r.onlySpec()
	if !ok || !final || message != "red recorded" || result != (drive.StepResult{Line: "red recorded"}) {
		t.Errorf("ok %v final %v message %q result %+v", ok, final, message, result)
	}
	base := filepath.Join(r.d.Scratch, "demo-1@U1-red-0000000000000001")
	want := []string{"--home", r.home, "--task-id", "demo-1", "--role", "red", "--session", "red-0000000000000001",
		"--input", base + "-call1.json", "--parsed-by", "host-tool", "--raw", spec.Transcript, "--unit", "U1", "--run-id", "RID"}
	if len(acts) != 1 || !reflect.DeepEqual(acts[0], want) {
		t.Errorf("act = %v\nwant %v", acts, want)
	}
	data, err := os.ReadFile(base + "-call1.json")
	if err != nil || string(data) != `{"args":{"tests":["T1"]},"tool":"red_ready"}` {
		t.Errorf("call file %q, %v", data, err)
	}
}

func TestACallActRefusesGoesBackToTheModelUnlessTheRunWasSuperseded(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		stderr string
		final  bool
	}{{"the tests do not fail\n", false}, {"run RID " + drive.Superseded + "\n", true}} {
		r := newRig(t)
		r.writeRun("demo-1", nil)
		r.act = func([]string) drive.Result { return drive.Result{Stderr: c.stderr, Code: 1} }
		var ok, final bool
		var message string
		r.session = func(spec omprpc.Spec) omprpc.Outcome {
			ok, message, final = call(t, spec, "red_ready", nil)
			return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: "refused"}
		}
		result := r.d.Step(row("red: red"))
		if ok || final != c.final || message != strings.TrimSpace(c.stderr) || result.Line != "red rejected: refused" {
			t.Errorf("%q: ok %v final %v message %q line %q", c.stderr, ok, final, message, result.Line)
		}
	}
}

// Two reviewers run at once. When one asks for changes the run leaves QC, and the other one's
// call, approve or escalate alike, is about a step that is gone: it is not recorded and the
// session ends, so a late reviewer can never pause the run.
func TestAReviewerWhoseRunLeftTheReviewStepEndsWithoutActing(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", obj{"phase": "tdd", "role_map": roleMap()})
	var ok, final bool
	var message string
	r.session = func(spec omprpc.Spec) omprpc.Outcome {
		ok, message, final = call(t, spec, "escalate", obj{"question": "was my review dropped?"})
		return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: "moved on"}
	}
	before := len(r.cmd.of(bin + "/t12"))
	r.d.Step(row("reviewer-bugs: review"))
	if ok || !final || !strings.Contains(message, "the run moved on") || !strings.Contains(message, "escalate was not recorded") {
		t.Errorf("ok %v final %v message %q", ok, final, message)
	}
	for _, c := range r.cmd.of(bin + "/t12")[before:] {
		if len(c) > 1 && c[1] == "act" {
			t.Errorf("t12 act ran for a stale reviewer: %v", c)
		}
	}
}

func TestAReviewerWhoseReviewIsStillPendingActs(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", obj{"phase": "qc", "qc": obj{"step": "review"}, "candidate": obj{"commit": "abc"}, "role_map": roleMap(),
		"required_reviews": []any{"reviewer-bugs", "reviewer-quality"}})
	acted := false
	r.act = func([]string) drive.Result { acted = true; return drive.Result{Stdout: "review recorded\n"} }
	r.session = func(spec omprpc.Spec) omprpc.Outcome {
		call(t, spec, "review", obj{"verdict": "approve"})
		return omprpc.Outcome{Status: omprpc.StatusAccepted}
	}
	r.d.Step(row("reviewer-bugs: review"))
	if !acted {
		t.Error("a reviewer whose review is pending was not recorded")
	}
}

func TestACallIsRefusedWithoutActWhenTheRunHasNoOperationsLeft(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", obj{"budgets": obj{"op_limit": 5, "ops_used": 5}})
	var ok, final bool
	var message string
	r.session = func(spec omprpc.Spec) omprpc.Outcome {
		ok, message, final = call(t, spec, "red_ready", nil)
		return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: "x"}
	}
	r.d.Step(row("red: red"))
	if ok || final || message != "no operations left in this run's budget; red_ready was not recorded" {
		t.Errorf("ok %v final %v message %q", ok, final, message)
	}
	if acts := r.cmd.of(bin + "/t12"); len(acts) != 2 {
		t.Errorf("t12 was called for the call: %v", acts)
	}
}

func TestTheOperationBudgetIsReadFromTheRunRecordAtEveryCall(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	var first, second bool
	r.session = func(spec omprpc.Spec) omprpc.Outcome {
		first, _, _ = call(t, spec, "red_ready", nil)
		r.writeRun("demo-1", obj{"budgets": obj{"op_limit": 10, "ops_used": 10}})
		second, _, _ = call(t, spec, "red_ready", nil)
		return omprpc.Outcome{Status: omprpc.StatusRejected}
	}
	r.d.Step(row("red: red"))
	if !first || second {
		t.Errorf("first call ok %v, second ok %v; want true then false", first, second)
	}
}

func TestAPatchCallExportsTheBlindWorktreesChangeAndHandsItToAct(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ role, tool string }{{"green", "green_ready"}, {"refactor", "refactor_done"}} {
		r := newRig(t)
		r.writeRun("demo-1", nil)
		r.ctx["test_globs"] = []any{"tests/**", "**/test_*.py"}
		r.trees.patch = "diff --git a/x b/x\n"
		var acts [][]string
		var patchBody string
		r.act = func(args []string) drive.Result {
			acts = append(acts, args)
			if path, ok := flagValue(args, "--patch"); ok {
				data, _ := os.ReadFile(path)
				patchBody = string(data)
			}
			return drive.Result{Stdout: "recorded\n"}
		}
		r.session = func(spec omprpc.Spec) omprpc.Outcome {
			call(t, spec, "read_note", nil)
			call(t, spec, c.tool, nil)
			return omprpc.Outcome{Status: omprpc.StatusAccepted}
		}
		r.d.Step(row(c.role + ": " + c.role))
		dest := filepath.Join(r.d.Scratch, "blind-"+c.role+"-0000000000000001")
		if want := []string{dest + " basecommit tests/**,**/test_*.py"}; !reflect.DeepEqual(r.trees.exports, want) {
			t.Errorf("%s: exports = %v, want %v", c.role, r.trees.exports, want)
		}
		if len(acts) != 2 || has(acts[0], "--patch") || !has(acts[1], "--patch") || patchBody != r.trees.patch {
			t.Errorf("%s: only the patch call carries --patch: %v (patch %q)", c.role, acts, patchBody)
		}
		base := filepath.Join(r.d.Scratch, "demo-1-"+c.role+"-0000000000000001")
		if got, _ := flagValue(acts[1], "--patch"); got != base+"-call2.patch" {
			t.Errorf("%s: patch path %q, want %q", c.role, got, base+"-call2.patch")
		}
	}
}

func TestAPatchThatTouchesAHiddenPathIsRefusedInTheSessionWithoutAct(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.ctx["test_globs"] = []any{"tests/**"}
	r.trees.exportErr = errors.New("patch touches hidden path tests/test_extra.py")
	var ok, final bool
	var message string
	r.session = func(spec omprpc.Spec) omprpc.Outcome {
		ok, message, final = call(t, spec, "green_ready", nil)
		return omprpc.Outcome{Status: omprpc.StatusRejected}
	}
	r.d.Step(row("green: green"))
	if ok || final || message != "patch touches hidden path tests/test_extra.py" {
		t.Errorf("ok %v final %v message %q", ok, final, message)
	}
	if got := r.cmd.of(bin + "/t12"); len(got) != 2 {
		t.Errorf("t12 calls = %v; act must not run", got)
	}
}

func TestASessionTheProviderRefusedForLoadIsRateLimitedAndOtherEndsAreNot(t *testing.T) {
	t.Parallel()
	for status, limited := range map[string]bool{omprpc.StatusRateLimited: true, omprpc.StatusTurnCap: false,
		omprpc.StatusTimeout: false, omprpc.StatusCostCap: false, omprpc.StatusNoCall: false, omprpc.StatusError: false} {
		r := newRig(t)
		r.writeRun("demo-1", nil)
		r.session = func(omprpc.Spec) omprpc.Outcome { return omprpc.Outcome{Status: status, Detail: "429 too many"} }
		got := r.d.Step(row("red: red"))
		if want := (drive.StepResult{Line: "red " + status + ": 429 too many", RateLimited: limited}); got != want {
			t.Errorf("%s: %+v, want %+v", status, got, want)
		}
	}
}

func TestAnAcceptedSessionWithNoAcceptedCallIsNotAnAcceptance(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.session = func(omprpc.Spec) omprpc.Outcome { return omprpc.Outcome{Status: omprpc.StatusAccepted, Detail: "d"} }
	if got := r.d.Step(row("red: red")).Line; got != "red accepted: d" {
		t.Errorf("line = %q", got)
	}
}

func TestAStepWhoseTimeIsSpentStillGetsOneSecond(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	spent := row("red: red")
	spent.TimeLeftS = new(0.0)
	r.d.Step(spent)
	spec := r.onlySpec()
	if got, _ := flagValue(spec.Argv, "--max-time"); got != "1" || spec.Timeout.Seconds() != 1 {
		t.Errorf("--max-time %q, timeout %v", got, spec.Timeout)
	}
}

func TestBlindWorktreesAreMadeAndRemovedOneAtATime(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.ctx["test_globs"] = []any{"tests/**"}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.d.Step(row("green: green"))
		}()
	}
	wg.Wait()
	if len(r.trees.blind) != 8 || len(r.trees.gone) != 8 {
		t.Fatalf("%d worktrees made and %d removed, want 8 each", len(r.trees.blind), len(r.trees.gone))
	}
	if r.trees.overlapped.Load() {
		t.Error("two worktree operations ran at once: concurrent `git worktree add` and `prune` race")
	}
}

func TestEverySessionGetsTheOneOverlayThatSwitchesTheContextProvidersOff(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.d.Step(row("red: red"))
	spec := r.onlySpec()
	overlay, ok := flagValue(spec.Argv, "--config")
	if !ok || !strings.HasSuffix(overlay, ".omp.yml") || !has(spec.Argv, "--no-skills") {
		t.Fatalf("argv %v, want --no-skills and one --config <...>.omp.yml", spec.Argv)
	}
	text, err := os.ReadFile(overlay)
	if err != nil {
		t.Fatal(err)
	}
	want, err := omprpc.Overlay(nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(text) != string(want) || !strings.HasPrefix(string(text), `disabledProviders: ["native",`) {
		t.Errorf("overlay:\n%s\nwant:\n%s", text, want)
	}
	if spec.MaxCost != nil {
		t.Errorf("cost cap %v without --omp-max-cost, want none", *spec.MaxCost)
	}
}

func TestASessionOverTheCostCapRefusesTheStepNamingTheCapAndTheSpend(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.session = func(omprpc.Spec) omprpc.Outcome {
		return omprpc.Outcome{Status: omprpc.StatusCostCap, Detail: "spent $0.7000, over the --omp-max-cost cap of $0.5"}
	}
	got := r.d.Step(row("red: red"))
	if want := (drive.StepResult{Line: "red cost-cap: spent $0.7000, over the --omp-max-cost cap of $0.5"}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
}

func TestTheVerifierRunsInAScratchWorktreeWithNothingHiddenAndTheFullPrompt(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.ctx["test_globs"] = []any{"tests/**"}
	r.ctx["protected_paths"] = []any{".t12"}
	r.ctx["skill_folders"] = []any{".claude/skills/verify"}
	r.session = func(omprpc.Spec) omprpc.Outcome { return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: "x"} }
	r.d.Step(row("verifier: verify"))
	spec := r.onlySpec()
	dest := filepath.Join(r.d.Scratch, "scratch-verifier-0000000000000001")
	if want := []string{r.worktree + " -> " + dest}; !reflect.DeepEqual(r.trees.blind, want) {
		t.Errorf("worktrees = %v, want %v", r.trees.blind, want)
	}
	if len(r.trees.hidden) != 1 || len(r.trees.hidden[0]) != 0 {
		t.Errorf("hidden = %v: the verifier sees every file, tests included", r.trees.hidden)
	}
	if spec.Dir != dest || !reflect.DeepEqual(r.trees.gone, []string{dest}) {
		t.Errorf("session dir %q, removed %v, want %q removed after", spec.Dir, r.trees.gone, dest)
	}
	for _, shown := range []string{"test_globs", "protected_paths", "skill_folders"} {
		if !strings.Contains(spec.Prompt, shown) {
			t.Errorf("the verifier's prompt lost %q: a blind prompt hides test_globs and protected_paths, this one must not", shown)
		}
	}
}

func TestTheVerifiersPatchIsTheChangeInsideTheSkillFoldersOnly(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	r.ctx["skill_folders"] = []any{".claude/skills/verify", ".claude/skills/run-chain"}
	r.trees.patch = "diff --git a/.claude/skills/verify/SKILL.md b/.claude/skills/verify/SKILL.md\n"
	var patchBody string
	r.act = func(args []string) drive.Result {
		if path, ok := flagValue(args, "--patch"); ok {
			data, _ := os.ReadFile(path)
			patchBody = string(data)
		}
		return drive.Result{Stdout: "recorded\n"}
	}
	r.session = func(spec omprpc.Spec) omprpc.Outcome {
		call(t, spec, "verification_done", nil)
		return omprpc.Outcome{Status: omprpc.StatusAccepted}
	}
	r.d.Step(row("verifier: verify"))
	dest := filepath.Join(r.d.Scratch, "scratch-verifier-0000000000000001")
	if want := []string{dest + " basecommit in .claude/skills/verify,.claude/skills/run-chain"}; !reflect.DeepEqual(r.trees.exports, want) {
		t.Errorf("exports = %v, want %v", r.trees.exports, want)
	}
	if patchBody != r.trees.patch {
		t.Errorf("act got the patch %q, want %q", patchBody, r.trees.patch)
	}
}

func TestStepsOfOneRunTakeTheirReviewerFromTheParallelStepNotFromNext(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", nil)
	got := r.d.Step(drive.Row{TaskID: "demo-1", Phase: "qc", Next: "reviewer-bugs: review", Step: "reviewer-quality: review"})
	if got.Line == "" {
		t.Fatal("no result")
	}
	calls := r.cmd.of(bin + "/t12")
	if len(calls) == 0 || !has(calls[0], "context") || !hasPair(calls[0], "--role", "reviewer-quality") {
		t.Errorf("t12 calls %v: the step should have been for reviewer-quality", calls)
	}
}

func hasPair(args []string, flag, value string) bool {
	got, ok := flagValue(args, flag)
	return ok && got == value
}
