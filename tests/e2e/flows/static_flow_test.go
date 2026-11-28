package flows

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// A static check runs a real command in the real sandbox, in a detached checkout of the candidate,
// with the verification home that persists across the runs of a task. The unit tier plays the same
// flow over fakes; these tests are what a fake cannot say: the process, its environment, its files.

func gtStatic(checks ...map[string]any) toyrepo.Options {
	list := make([]any, len(checks))
	for i, c := range checks {
		list[i] = c
	}
	return toyrepo.Options{Task: map[string]any{"static": list}}
}

func gtShell(name, script string) map[string]any {
	return map[string]any{"name": name, "command": []any{"sh", "-c", script}}
}

// gtToQC runs the whole tdd loop for real up to phase qc, the candidate pinned.
func gtToQC(t *testing.T, r *toyrepo.Repo) {
	t.Helper()
	toRed(t, r)
	redOK(t, r)
	green := r.Diff(map[string]*string{"app.sh": new("greet() { echo v2; }\n")})
	if res := r.CallPatch("green", "green_ready", map[string]any{"summary": "v2"}, green); res.Code != 0 {
		t.Fatalf("green exited %d:\n%s", res.Code, res.Out())
	}
	refactor := r.Diff(map[string]*string{"app.sh": new("# says v2\ngreet() { echo v2; }\n")})
	if res := r.CallPatch("refactor", "refactor_done", map[string]any{"summary": "comment", "changed": true}, refactor); res.Code != 0 {
		t.Fatalf("refactor exited %d:\n%s", res.Code, res.Out())
	}
	finish(t, r)
	if phase := r.Run()["phase"]; phase != "qc" || model.QCStepOf(r.Run()) != "static" {
		t.Fatalf("phase %v, QC step %s, want qc, static", phase, model.QCStepOf(r.Run()))
	}
}

func gtQC(r *toyrepo.Repo, extra ...string) toyrepo.Result {
	r.T.Helper()
	return r.T12(append([]string{"qc"}, append(r.Flags(), extra...)...)...)
}

func gtStaticStatus(r *toyrepo.Repo, name string) string {
	for _, s := range model.List(model.Obj(r.Run()["qc"])["static"]) {
		if model.Obj(s)["name"] == name {
			return model.Str(model.Obj(s)["status"])
		}
	}
	return ""
}

func gtRepairs(r *toyrepo.Repo) int { return model.Int(model.Obj(r.Run()["budgets"])["repairs_used"]) }

func gtEvents(r *toyrepo.Repo) string { return strings.Join(r.Events(), ",") }

// The host's XDG_CONFIG_HOME must not reach git inside the sandbox: the cage denies the operator's
// config, and git takes an unreadable config as fatal. The verification environment moves the XDG
// folders under its own HOME.
func TestGtStaticChecksRunGitWhenTheHostSetsXDGConfigHome(t *testing.T) {
	hostConfig := filepath.Join(t.TempDir(), "host-config")
	if err := os.MkdirAll(filepath.Join(hostConfig, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hostConfig, "git", "config"), []byte("[user]\n\tname = Host\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", hostConfig)
	script := `case "$XDG_CONFIG_HOME" in "$HOME"/*) ;; *) echo "XDG_CONFIG_HOME=$XDG_CONFIG_HOME is outside HOME=$HOME" >&2; exit 1;; esac; git init -q "$(mktemp -d)"`
	r := flowRepo(t, gtStatic(gtShell("git", script)))
	gtToQC(t, r)
	res := gtQC(r)
	if res.Code != 0 {
		t.Fatalf("the git static check exited %d:\n%s", res.Code, res.Out())
	}
	if gtStaticStatus(r, "git") != "passed" || model.QCStepOf(r.Run()) != "verification" {
		t.Errorf("static %s, QC step %s", gtStaticStatus(r, "git"), model.QCStepOf(r.Run()))
	}
}

// Every pending static check runs in order, each a real process in a fresh checkout; the step ends
// when the last one passes.
func TestGtEveryStaticCheckRunsInOrderAndTheStepMovesToVerification(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, gtStatic(gtShell("first", `echo one >> "$HOME/order"`), gtShell("second", `echo two >> "$HOME/order"`)))
	gtToQC(t, r)
	res := gtQC(r)
	if res.Code != 0 {
		t.Fatalf("qc exited %d:\n%s", res.Code, res.Out())
	}
	commit := model.Str(model.Obj(r.Run()["candidate"])["commit"])[:12]
	for _, want := range []string{"static first: passed", "static second: passed", "static: every check passed on " + commit + "; verification next"} {
		if !strings.Contains(res.Stdout, want) {
			t.Errorf("qc printed %q, want %q", res.Stdout, want)
		}
	}
	if order, _ := os.ReadFile(filepath.Join(r.Home, "verify-home", r.ID, "order")); string(order) != "one\ntwo\n" {
		t.Errorf("the checks ran in the order %q", order)
	}
	if model.QCStepOf(r.Run()) != "verification" || !strings.Contains(gtEvents(r), "static-cleared") {
		t.Errorf("QC step %s, events %s", model.QCStepOf(r.Run()), gtEvents(r))
	}
}

// A failing static check ends the step, sends the run back to green in repair mode and spends one
// repair; the checks after it are not run.
func TestGtAFailingStaticCheckSendsTheRunBackToGreenAndSpendsOneRepair(t *testing.T) {
	t.Parallel()
	script := `echo x >> "$HOME/runs"; echo "failing run" >&2; exit 1`
	r := flowRepo(t, gtStatic(gtShell("unit", script), gtShell("later", `echo x >> "$HOME/later"`)))
	gtToQC(t, r)
	before := gtRepairs(r)
	res := gtQC(r)
	if res.Code != 1 || !strings.Contains(res.Stderr, "back to tdd at green") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	if _, err := os.Stat(filepath.Join(r.Home, "verify-home", r.ID, "later")); err == nil {
		t.Error("the check after the failing one ran")
	}
	run := r.Run()
	if run["phase"] != "tdd" || r.TDD()["step"] != "green" || r.TDD()["mode"] != "repair" || gtRepairs(r)-before != 1 {
		t.Errorf("phase %v step %v mode %v repairs spent %d", run["phase"], r.TDD()["step"], r.TDD()["mode"], gtRepairs(r)-before)
	}
	if text := r.Evidence("static-unit-failed-1.txt"); !strings.Contains(text, "failing run") || !strings.Contains(text, "exit=1") {
		t.Errorf("failure evidence:\n%s", text)
	}
	events := gtEvents(r)
	if !strings.Contains(events, "static-failed") || !strings.Contains(events, "tdd-repair") {
		t.Errorf("events %s, want static-failed and tdd-repair", events)
	}
}

// A static failure whose output names a tracked test file is the test's fault, not green's: the
// analyzer plans a tier fix.
func TestGtAStaticFailureNamingATestFileGoesBackToTheAnalyzer(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, gtStatic(gtShell("style", `echo "`+greetTestFile+`:3: style problem" >&2; exit 1`)))
	gtToQC(t, r)
	res := gtQC(r)
	if res.Code != 1 || !strings.Contains(res.Stderr, "back to tdd at analyzer") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	if r.Run()["phase"] != "tdd" || r.TDD()["step"] != "analyzer" || r.TDD()["mode"] != "tier-fix" {
		t.Errorf("phase %v step %v mode %v", r.Run()["phase"], r.TDD()["step"], r.TDD()["mode"])
	}
	if findings := model.Obj(r.TDD()["findings"]); findings["source"] != "static-test" {
		t.Errorf("findings %v, want source static-test", findings)
	}
}

// The static check runs on the committed candidate in a fresh checkout. A file the worktree has
// but git does not carry is not there.
func TestGtAStaticCheckSeesTheCommittedCandidateNotTheWorktreesIgnoredFiles(t *testing.T) {
	t.Parallel()
	o := gtStatic(gtShell("clean-checkout", `test ! -e override.sh && grep -q "echo v2" app.sh`))
	o.Exclude = []string{"override.sh"}
	r := flowRepo(t, o)
	gtToQC(t, r)
	r.Write("override.sh", "greet() { echo tampered; }\n")
	if res := gtQC(r); res.Code != 0 {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	if gtStaticStatus(r, "clean-checkout") != "passed" {
		t.Errorf("static %s", gtStaticStatus(r, "clean-checkout"))
	}
	if _, err := os.Stat(filepath.Join(r.Home, "verify", r.ID)); err == nil {
		t.Error("the detached checkout was left behind")
	}
}
