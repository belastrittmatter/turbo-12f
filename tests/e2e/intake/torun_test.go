package intake

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

var (
	binsOnce sync.Once
	binsDir  string
	binsErr  error
)

// bins is a folder holding the built t12, t12-queue and t12-adapter: t12-queue starts runs with the t12 beside it.
func bins(t *testing.T) string {
	t.Helper()
	binsOnce.Do(func() {
		binsDir, binsErr = os.MkdirTemp("", "t12-bins-")
		for _, name := range []string{"t12", "t12-queue", "t12-adapter"} {
			if binsErr != nil {
				return
			}
			out, err := exec.Command("go", "build", "-o", filepath.Join(binsDir, name),
				"github.com/huyle-gradion/turbo-12f/cmd/"+name).CombinedOutput()
			if err != nil {
				binsErr = &buildError{name, string(out)}
			}
		}
	})
	if binsErr != nil {
		t.Fatal(binsErr)
	}
	return binsDir
}

type buildError struct{ name, out string }

func (e *buildError) Error() string { return "cannot build " + e.name + ": " + e.out }

// program runs a built program against the database of h.
func program(t *testing.T, h record.Home, name string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(filepath.Join(bins(t), name), args...)
	cmd.Env = append(append(os.Environ(), recordtest.Env(h)...), "GITHUB_TOKEN=t", "T12_TIMED_LOCK="+filepath.Join(t.TempDir(), "timed.lock"))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("%s %v: %v", name, args, err)
		}
		code = exit.ExitCode()
	}
	return code, stdout.String(), stderr.String()
}

// An issue is taken by intake, started by the queue through the real `t12 prepare`, and the
// run carries the issue as its source; a second intake leaves the task alone.
func TestAnIssueBecomesAPreparedRunThatCarriesItsSource(t *testing.T) {
	h := recordtest.New(t)
	repo := toyrepo.New(t, func(args ...string) (int, string, string) { return program(t, h, "t12", args...) }, toyrepo.Options{
		Home:  h,
		Files: map[string]string{"app.py": "x = 1\n"},
		Tiers: map[string]any{"unit": toyrepo.Tier([]string{"**/test_*.py"}, "true")},
		Profile: map[string]any{
			"static": []any{map[string]any{"name": "unit", "command": []any{"true"}}},
			"intake": map[string]any{"adapter": "github-issues", "repo": "o/r", "label": "factory"},
		},
	})
	base := serve(t, newIssues(issue(12, strings.Replace(goodBody, "greet.py", "app.py", 1)), issue(13, "no criteria")))
	queueDir := filepath.Join(repo.Root, "queue")
	config := filepath.Join(repo.Dir, ".t12", "project.json")
	intake := func() string {
		t.Helper()
		code, out, errs := program(t, h, "t12-adapter", "github-issues", "intake", "--out-dir", queueDir,
			"--repo-config", config, "--home", repo.Home, "--api-base", base)
		if code != 0 {
			t.Fatalf("intake exited %d: %s%s", code, out, errs)
		}
		return out
	}
	queue := func() []string {
		t.Helper()
		code, out, errs := program(t, h, "t12-queue", "--home", repo.Home, "--queue", queueDir, "--max", "3")
		if code != 0 {
			t.Fatalf("t12-queue exited %d: %s%s", code, out, errs)
		}
		return strings.Fields(out)
	}
	intake()
	if got := strings.TrimSpace(strings.Join(queue(), " ")); got != "started gh-12" {
		t.Fatalf("queue = %q, want started gh-12", got)
	}
	run, err := model.ReadRun(h, "gh-12")
	if err != nil {
		t.Fatalf("run record: %v", err)
	}
	if run["phase"] != "ready" || !reflect.DeepEqual(run["touches"], []any{"app.py"}) {
		t.Errorf("phase %v touches %v", run["phase"], run["touches"])
	}
	static, _ := run["static"].([]any)
	if len(static) != 1 || static[0].(map[string]any)["name"] != "unit" {
		t.Errorf("static = %v", run["static"])
	}
	want := map[string]any{"adapter": "github-issues", "ref": "o/r#12", "url": "https://github.example/o/r/issues/12"}
	if !reflect.DeepEqual(run["source"], want) {
		t.Errorf("source = %v, want %v", run["source"], want)
	}
	if out := intake(); !strings.Contains(out, "has-run gh-12") {
		t.Errorf("second intake: %s", out)
	}
	if got := queue(); len(got) != 0 {
		t.Errorf("second queue pass = %v, want nothing", got)
	}
}
