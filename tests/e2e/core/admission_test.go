package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// setTask rewrites the toy task file with one key set.
func setTask(t *testing.T, r *toyrepo.Repo, key string, value any) {
	t.Helper()
	data, err := os.ReadFile(r.TaskFile)
	if err != nil {
		t.Fatal(err)
	}
	var task map[string]any
	if err := json.Unmarshal(data, &task); err != nil {
		t.Fatal(err)
	}
	task[key] = value
	if data, err = json.Marshal(task); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.TaskFile, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Python test_touches_and_depends_on_are_checked_at_admission, through the real `prepare`.
func TestTouchesAndDependsOnAreCheckedAtAdmission(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		field string
		bad   any
		want  string
	}{
		{"touches", []any{"../x"}, "touches must be a non-empty list of relative paths"},
		{"touches", "app.sh", "touches must be a non-empty list of relative paths"},
		{"depends_on", []any{"no spaces"}, "depends_on must be a list of task ids"},
	} {
		r := flowRepo(t, toyrepo.Options{})
		setTask(t, r, c.field, c.bad)
		res := r.Prepare()
		if res.Code != 1 || !strings.Contains(res.Stderr, c.want) {
			t.Errorf("%s %v: exit %d, stderr %q; want exit 1 naming %s", c.field, c.bad, res.Code, res.Stderr, c.want)
		}
		if _, err := os.Stat(filepath.Join(r.Home, "runs", r.ID+".json")); err == nil {
			t.Errorf("%s %v: a refused task left a run record", c.field, c.bad)
		}
		if _, err := os.Stat(r.Worktree); err == nil {
			t.Errorf("%s %v: a refused task left a worktree", c.field, c.bad)
		}
	}
}

// Python test_runner_delivery.test_prepare_refuses_a_bad_delivery_key_in_the_profile, and the
// admitted half: a profile that names a forge puts it on the run record for the runner to read.
func TestPrepareRecordsTheProfilesDeliveryAdapterOnTheRun(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, toyrepo.Options{Profile: map[string]any{"delivery": map[string]any{"adapter": "gitlab"}}})
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	if got := r.Run()["delivery_adapter"]; got != "gitlab" {
		t.Errorf("delivery_adapter = %v, want gitlab", got)
	}
	none := flowRepo(t, toyrepo.Options{})
	if res := none.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	if _, has := none.Run()["delivery_adapter"]; has {
		t.Errorf("a profile with no delivery key left delivery_adapter = %v", none.Run()["delivery_adapter"])
	}
}
