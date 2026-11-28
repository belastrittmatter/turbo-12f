package flows

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// The tests of a step run in a fresh checkout of the commit under test, not in the worktree. What
// git does not carry is absent there, unless the profile declares it a verify_dep.

// override.sh is ignored by git and says v2. Were red run in the worktree, the test would pass.
func TestRedRunsOnTheCommitWhichDoesNotCarryAnIgnoredFileThatTheWorktreeHas(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, toyrepo.Options{Exclude: []string{"override.sh"}})
	toRed(t, r)
	r.Write("override.sh", "greet() { echo v2; }\n")
	redOK(t, r)
	if step := r.TDD()["step"]; step != "green" {
		t.Errorf("step %v, want green", step)
	}
	if out := r.Evidence("tdd-001-red.txt"); !strings.Contains(out, "FAIL t.sh:3: greet is not v2") {
		t.Errorf("the tests did not fail on the committed snapshot:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(r.Home, "verify", toyrepo.TaskID)); err == nil {
		t.Error("the detached checkout was left behind")
	}
}

func TestRedCommitIsTheCommitItRanOn(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, toyrepo.Options{})
	toRed(t, r)
	redOK(t, r)
	loop := r.TDD()
	red := model.Obj(loop["red"])
	head := r.WT("rev-parse", "HEAD")
	if head != loop["red_commit"] || red["commit"] != loop["red_commit"] || loop["last_good_commit"] != head {
		t.Errorf("HEAD %s, red_commit %v, red.commit %v, last_good_commit %v", head, loop["red_commit"], red["commit"], loop["last_good_commit"])
	}
	if status := r.WT("status", "--porcelain"); status != "" {
		t.Errorf("the worktree is not clean: %q", status)
	}
	if r.Status()["tdd"].(map[string]any)["step"] != "green" {
		t.Errorf("status tdd = %v", r.Status()["tdd"])
	}
	// the evidence is of that commit's checkout: the worktree's branch has the red test, the base does not
	if r.WT("show", "--stat", "--format=", "HEAD") == "" || !strings.Contains(r.WT("show", "--name-only", "--format=", "HEAD"), greetTestFile) {
		t.Errorf("the red commit does not hold the test:\n%s", r.WT("show", "--stat", "HEAD"))
	}
}

// app.sh now sources app_fix.sh, which only the worktree has: the commit does not carry it, so
// the tests fail there. A green is judged on the commit, not on the worktree.
func TestGreenFailsWhenTheCommitUnderTestDoesNotCarryAnIgnoredModuleTheWorktreeHas(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, toyrepo.Options{Exclude: []string{"app_fix.sh"}})
	toRed(t, r)
	redOK(t, r)
	r.Write("app_fix.sh", "greet() { echo v2; }\n")
	patch := r.Diff(map[string]*string{"app.sh": new(". ./app_fix.sh\n")})
	res := r.CallPatch("green", "green_ready", map[string]any{"summary": "source the fix"}, patch)
	if res.Code != 1 || !strings.Contains(res.Stderr, "tests failed on the green commit") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	if r.LastError() != "tests" || r.Attempts("green") != 1 {
		t.Errorf("last_error %q, green attempts %d", r.LastError(), r.Attempts("green"))
	}
}

// vendorFix is an ignored module the green patch sources through the declared dependency.
const vendorHelper = "greet() { echo v2; }\n"

func vendorRepo(t *testing.T) *toyrepo.Repo {
	t.Helper()
	return flowRepo(t, toyrepo.Options{Exclude: []string{"vendor/"}, Profile: map[string]any{"verify_deps": []any{"vendor"}},
		Task: map[string]any{"refactor_skip_max_lines": 100}})
}

// finish takes no_cheat_left and the final step.
func finish(t *testing.T, r *toyrepo.Repo) {
	t.Helper()
	if res := r.Call("red", "no_cheat_left", map[string]any{"reason": "covered"}); res.Code != 0 {
		t.Fatalf("no_cheat_left exited %d:\n%s", res.Code, res.Out())
	}
	r.Must(append([]string{"tdd-step"}, r.Flags()...)...)
}

func TestVerifyDepsAreLinkedIntoTheCheckoutAndRecordedOnTheRuns(t *testing.T) {
	t.Parallel()
	r := vendorRepo(t)
	toRed(t, r)
	r.Write("vendor/helper.sh", vendorHelper)
	redOK(t, r)
	patch := r.Diff(map[string]*string{"app.sh": new(". ./vendor/helper.sh\n")})
	if res := r.CallPatch("green", "green_ready", map[string]any{"summary": "use the vendored helper"}, patch); res.Code != 0 {
		t.Fatalf("green exited %d:\n%s", res.Code, res.Out())
	}
	finish(t, r)
	final := model.Obj(model.Obj(model.Obj(r.TDD()["final"])["tests"])["observation"])
	if deps := model.StringList(final["deps"]); len(deps) != 1 || deps[0] != "vendor" {
		t.Errorf("final observation deps = %v, want [vendor]", final["deps"])
	}
	if out := r.Evidence("tdd-002-green-tests.txt"); !strings.Contains(out, "deps=vendor") {
		t.Errorf("green evidence does not name the dependency:\n%s", out)
	}
	if r.Status()["phase"] != "qc" {
		t.Errorf("phase %v", r.Status()["phase"])
	}
	if _, err := os.Stat(filepath.Join(r.Worktree, "vendor", "helper.sh")); err != nil {
		t.Errorf("cleanup deleted the worker's dependency folder: %v", err)
	}
	r.Must(append([]string{"verify"}, r.Flags()...)...)
}

// A dependency reaches the sandbox read-only: the tests may read it but a write is denied by the
// kernel, and the worker's own copy stays as it was.
func TestVerifyDepsReachTheSandboxReadOnly(t *testing.T) {
	t.Parallel()
	if !sandbox.LandlockAvailable() {
		t.Skip("Landlock unavailable: without it the checkout's link is writable")
	}
	r := vendorRepo(t)
	toRed(t, r)
	r.Write("vendor/helper.sh", vendorHelper)
	redOK(t, r)
	app := ". ./vendor/helper.sh\nif ( echo tampered >> vendor/helper.sh ) 2>/dev/null; then greet() { echo tampered; }; fi\n"
	patch := r.Diff(map[string]*string{"app.sh": new(app)})
	res := r.CallPatch("green", "green_ready", map[string]any{"summary": "try to write the dependency"}, patch)
	if res.Code != 0 {
		t.Fatalf("a read-only dependency failed the green: exit %d:\n%s", res.Code, res.Out())
	}
	data, err := os.ReadFile(filepath.Join(r.Worktree, "vendor", "helper.sh"))
	if err != nil || string(data) != vendorHelper {
		t.Errorf("the worker's dependency changed: %q, %v", data, err)
	}
}

// The profile names verify_deps a/cache. The green commit makes a a committed symlink to guards,
// so a/cache would be reached through the commit's own link: refused.
func TestADepReachedThroughACommittedSymlinkIsRefused(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, toyrepo.Options{Exclude: []string{"cache/"}, Profile: map[string]any{"verify_deps": []any{"a/cache"}},
		Extra: map[string]string{"guards/check.sh": "# guarded\n"}})
	toRed(t, r)
	if err := os.MkdirAll(filepath.Join(r.Worktree, "a", "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	redOK(t, r)
	if err := os.MkdirAll(filepath.Join(r.Worktree, "guards", "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	patch := r.DiffOf(func() {
		if err := os.RemoveAll(filepath.Join(r.Worktree, "a")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("guards", filepath.Join(r.Worktree, "a")); err != nil {
			t.Fatal(err)
		}
		r.Write("app.sh", "greet() { echo v2; }\n")
	})
	res := r.CallPatch("green", "green_ready", map[string]any{"summary": "link a to guards"}, patch)
	if res.Code != 1 || !strings.Contains(res.Stderr, "declared dependency a/cache sits under a symlink in the commit") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
}
