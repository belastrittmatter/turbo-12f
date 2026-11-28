package wizard_test

import (
	"reflect"
	"strings"
	"testing"
)

// gitCalls are the git calls as "dir: args".
func (w *world) gitCalls() []string {
	var out []string
	for _, c := range callsOf(w.log(), "git") {
		out = append(out, strings.TrimPrefix(c.Cwd, w.wd+"/")+": "+strings.Join(c.Args, " "))
	}
	return out
}

func TestSyncWithLocalRulesPullsBothAndRebasesTheTrunkOntoMain(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("local", nil)
	r := w.wizard("sync")
	if r.code != 0 || r.out != "synced\n" {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	want := []string{
		"factory: pull --ff-only",
		"product: checkout main",
		"product: pull --ff-only",
		"product: checkout t12-trunk",
		"product: rebase main",
	}
	if got := w.gitCalls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("git calls = %q, want %q", got, want)
	}
}

func TestSyncWithMainRulesDoesNoRebase(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	r := w.wizard("sync")
	if r.code != 0 || r.out != "synced\n" {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	want := []string{"factory: pull --ff-only", "product: checkout main", "product: pull --ff-only"}
	if got := w.gitCalls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("git calls = %q, want %q", got, want)
	}
}

func TestARebaseConflictAbortsReturnsToMainAndExplains(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("local", nil)
	w.env["FAKE_CONFLICT"] = "1"
	r := w.wizard("sync")
	if r.code != 1 || r.out != "" {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	want := []string{
		"factory: pull --ff-only",
		"product: checkout main",
		"product: pull --ff-only",
		"product: checkout t12-trunk",
		"product: rebase main",
		"product: rebase --abort",
		"product: checkout main",
	}
	if got := w.gitCalls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("git calls = %q, want %q", got, want)
	}
	for _, s := range []string{"the product changed under the profile: rebasing t12-trunk onto main conflicted.",
		"CONFLICT (content): Merge conflict in .t12/project.json",
		"The rebase was aborted and the product clone is on main.",
		"`git checkout t12-trunk`, `git rebase main`", "rerun `t12-wizard sync`"} {
		if !strings.Contains(r.errOut, s) {
			t.Fatalf("stderr lacks %q:\n%s", s, r.errOut)
		}
	}
}

func TestSyncStopsAtTheFirstPullThatFails(t *testing.T) {
	t.Parallel()
	cases := []struct{ fail, want, last string }{
		{"git pull --ff-only", "could not pull the factory clone: boom from git pull --ff-only", "factory: pull --ff-only"},
		{"git checkout main", "could not pull the product's main branch: boom from git checkout main", "product: checkout main"},
	}
	for _, tc := range cases {
		w := newWorld(t)
		w.workspace("local", nil)
		w.env["FAKE_FAIL"] = tc.fail
		r := w.wizard("sync")
		got := w.gitCalls()
		if r.code != 1 || !strings.Contains(r.errOut, tc.want) || got[len(got)-1] != tc.last {
			t.Fatalf("%s: code %d, calls %q: %s", tc.fail, r.code, got, r.all())
		}
	}
	w := newWorld(t)
	w.workspace("local", nil)
	w.env["FAKE_FAIL"] = "git checkout t12-trunk"
	r := w.wizard("sync")
	got := w.gitCalls()
	if r.code != 1 || !strings.Contains(r.errOut, "the product changed under the profile") ||
		!strings.HasSuffix(strings.Join(got, "|"), "product: rebase --abort|product: checkout main") ||
		strings.Contains(strings.Join(got, "|"), "rebase main") {
		t.Fatalf("a trunk checkout failure must abort and return to main without rebasing: code %d, calls %q", r.code, got)
	}
}
