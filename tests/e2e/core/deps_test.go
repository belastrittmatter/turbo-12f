package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

const vendorHelper = "greet() { echo v2; }\n"

// Python test_verify_deps_reach_the_sandbox_read_only: a declared dependency the worker kept out
// of git is linked into the candidate's checkout for the final tests and for a static check, both
// record it, and cleaning up never deletes the worker's own copy. (The kernel's read-only is
// integration/TestVerifyDepsReachTheSandboxReadOnly.)
func TestVerifyDepsReachTheFinalTestsAndTheStaticCheckAndTheWorkersCopyStays(t *testing.T) {
	t.Parallel()
	check := []any{"sh", "-c", `. ./app.sh && [ "$(greet)" = v2 ]`}
	r := flowRepo(t, toyrepo.Options{Exclude: []string{"vendor/"}, Profile: map[string]any{"verify_deps": []any{"vendor"}},
		Task: map[string]any{"static": []any{map[string]any{"name": "greets", "command": check}}}})
	toRed(t, r)
	r.Write("vendor/helper.sh", vendorHelper)
	redOK(t, r)
	patch := r.Diff(map[string]*string{"app.sh": new(". ./vendor/helper.sh\n")})
	if res := r.CallPatch("green", "green_ready", map[string]any{"summary": "use the vendored helper"}, patch); res.Code != 0 {
		t.Fatalf("green exited %d:\n%s", res.Code, res.Out())
	}
	if res := r.CallPatch("refactor", "refactor_done", map[string]any{"summary": "nothing to tidy", "changed": false}, ""); res.Code != 0 {
		t.Fatalf("refactor exited %d:\n%s", res.Code, res.Out())
	}
	if res := r.Call("red", "no_cheat_left", map[string]any{"reason": "covered"}); res.Code != 0 {
		t.Fatalf("no_cheat_left exited %d:\n%s", res.Code, res.Out())
	}
	r.Must(append([]string{"tdd-step"}, r.Flags()...)...)
	res := r.Must(append([]string{"qc"}, r.Flags()...)...)
	if !strings.Contains(res.Stdout, "static greets: passed") {
		t.Fatalf("qc said %q", res.Stdout)
	}

	run := r.Run()
	staticDeps := model.StringList(model.Obj(model.Obj(model.Obj(model.List(model.Obj(run["qc"])["static"])[0])["observation"])["observation"])["deps"])
	if len(staticDeps) != 1 || staticDeps[0] != "vendor" {
		t.Errorf("the static observation's deps = %v, want [vendor]", staticDeps)
	}
	final := model.Obj(model.Obj(model.Obj(model.Obj(run["tdd"])["final"])["tests"])["observation"])
	if deps := model.StringList(final["deps"]); len(deps) != 1 || deps[0] != "vendor" {
		t.Errorf("the final tests' deps = %v, want [vendor]", final["deps"])
	}
	if out := r.Evidence("static-greets-output.txt"); !strings.Contains(out, "deps=vendor") {
		t.Errorf("the static evidence does not name the dependency:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(r.Worktree, "vendor", "helper.sh")); err != nil {
		t.Errorf("cleanup deleted the worker's dependency folder: %v", err)
	}
	r.Must(append([]string{"verify"}, r.Flags()...)...)
}
