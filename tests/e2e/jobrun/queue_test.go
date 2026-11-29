package jobrun

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/jobfix"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanestate"
)

type queueEnv struct {
	t     *testing.T
	f     *jobfix.Fix
	queue string
}

func newQueue(t *testing.T, tasks map[string]map[string]any) *queueEnv {
	t.Helper()
	f := jobfix.New(t, map[string]any{})
	q := &queueEnv{t: t, f: f, queue: filepath.Join(f.Tmp, "queue")}
	if err := os.MkdirAll(q.queue, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, task := range tasks {
		data, _ := json.Marshal(task)
		if err := os.WriteFile(filepath.Join(q.queue, name+".json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return q
}

func (q *queueEnv) exec(bin string, args ...string) result {
	q.t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), recordtest.Env(q.f.H)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	code := 0
	if err := cmd.Run(); err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			q.t.Fatalf("t12-queue: %v", err)
		}
		code = exit.ExitCode()
	}
	return result{code, out.String(), errb.String()}
}

// pass runs t12-queue and returns {task id: [verdict, reason]}.
func (q *queueEnv) pass(max string) map[string][2]string {
	q.t.Helper()
	r := q.exec(queueBin, "--home", q.f.Home, "--queue", q.queue, "--max", max)
	if r.code != 0 {
		q.t.Fatalf("t12-queue exited %d: %s", r.code, r.stderr)
	}
	lines := map[string][2]string{}
	for line := range strings.SplitSeq(strings.TrimSpace(r.stdout), "\n") {
		if line == "" {
			continue
		}
		verdict, rest, _ := strings.Cut(line, " ")
		id, why, _ := strings.Cut(rest, ": ")
		lines[id] = [2]string{verdict, why}
	}
	return lines
}

func (q *queueEnv) editRun(id string, edit func(run map[string]any)) {
	q.t.Helper()
	run, err := model.ReadRun(q.f.H, id)
	if err != nil {
		q.t.Fatalf("no run record for %s: %v", id, err)
	}
	edit(run)
	if err := model.SaveRun(q.f.H, run); err != nil {
		q.t.Fatal(err)
	}
}

func expectPass(t *testing.T, got, want map[string][2]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("got %v, want %v", got, want)
		return
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: got %v, want %v (all: %v)", id, got[id], w, got)
		}
	}
}

func TestQueueStartsOnlyTasksThatCannotCollide(t *testing.T) {
	t.Parallel()
	q := newQueue(t, map[string]map[string]any{
		"a": {"id": "q-a", "touches": []string{"app.py", "tests"}},
		"b": {"id": "q-b", "touches": []string{"app.py"}},
		"c": {"id": "q-c", "touches": []string{"docs"}},
		"d": {"id": "q-d", "touches": []string{"lib"}, "depends_on": []string{"q-a"}},
		"e": {"id": "q-e", "touches": []string{"./app.py"}},
	})
	expectPass(t, q.pass("2"), map[string][2]string{
		"q-a": {"started", ""},
		"q-b": {"waiting", "touches overlap q-a"},
		"q-c": {"started", ""},
		"q-d": {"waiting", "depends on q-a, not merged yet"},
		"q-e": {"waiting", "touches overlap q-a"},
	})
	expectPass(t, q.pass("2"), map[string][2]string{
		"q-b": {"waiting", "touches overlap q-a"},
		"q-d": {"waiting", "depends on q-a, not merged yet"},
		"q-e": {"waiting", "touches overlap q-a"},
	})

	// q-a gets a candidate and is local-verified: still unmerged, so it still claims its touches.
	q.f.Git("checkout", "-q", "-b", "cand-a")
	q.f.WriteRepo("a.txt", "a")
	q.f.Git("add", "a.txt")
	q.f.Git("commit", "-qm", "q-a work")
	candidate := q.f.Git("rev-parse", "cand-a")
	q.f.Git("checkout", "-q", "main")
	q.editRun("q-a", func(run map[string]any) {
		run["phase"], run["candidate"] = "local-verified", map[string]any{"commit": candidate}
	})
	if got := q.pass("2")["q-b"]; got != [2]string{"waiting", "touches overlap q-a"} {
		t.Errorf("q-b before the merge: %v", got)
	}

	q.f.Git("merge", "--ff-only", "-q", candidate)
	expectPass(t, q.pass("2"), map[string][2]string{
		"q-b": {"started", ""},
		"q-d": {"waiting", "at capacity (2 active)"},
		"q-e": {"waiting", "touches overlap q-b"},
	})
	q.editRun("q-c", func(run map[string]any) { run["phase"] = "stopped" })
	expectPass(t, q.pass("2"), map[string][2]string{
		"q-d": {"started", ""},
		"q-e": {"waiting", "touches overlap q-b"},
	})
}

func TestAQueueRunPrintsTheRefusalOfAPrepareThatFailed(t *testing.T) {
	t.Parallel()
	q := newQueue(t, map[string]map[string]any{
		"a": {"id": "q-a", "touches": []string{"x"}, "refuse": true},
		"b": {"id": "q-b", "touches": []string{"x"}},
	})
	r := q.exec(queueBin, "--home", q.f.Home, "--queue", q.queue, "--max", "5")
	if r.code != 0 || r.stdout != "failed q-a: prepare refused q-a\nstarted q-b\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
}

func TestAQueuePassIgnoresASupersededRun(t *testing.T) {
	t.Parallel()
	q := newQueue(t, map[string]map[string]any{"b": {"id": "q-b", "touches": []string{"app.py"}}})
	superseded := model.Run{"version": 4, "task_id": "q-a.superseded-1700000000", "phase": "tdd", "base": "main", "touches": []any{"app.py"}}
	if err := model.SaveRun(q.f.H, superseded); err != nil {
		t.Fatal(err)
	}
	expectPass(t, q.pass("1"), map[string][2]string{"q-b": {"started", ""}})
}

func TestAQueuePassWithoutTheRequiredFlagsExits2(t *testing.T) {
	t.Parallel()
	q := newQueue(t, nil)
	for name, args := range map[string][]string{
		"no flags":         {},
		"no max":           {"--home", q.f.Home, "--queue", q.queue},
		"max not a number": {"--home", q.f.Home, "--queue", q.queue, "--max", "many"},
		"a stray word":     {"--home", q.f.Home, "--queue", q.queue, "--max", "1", "extra"},
		"an unknown flag":  {"--home", q.f.Home, "--queue", q.queue, "--max", "1", "--bogus"},
	} {
		if r := q.exec(queueBin, args...); r.code != 2 || r.stdout != "" || r.stderr == "" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, r.code, r.stdout, r.stderr)
		}
	}
}

func TestAQueuePassWhileAnotherPassHoldsTheLeaseExits1WithAnError(t *testing.T) {
	t.Parallel()
	q := newQueue(t, map[string]map[string]any{"a": {"id": "q-a", "touches": []string{"x"}}})
	lanestate.Hold(t, q.f.H, "queue:admission")
	r := q.exec(queueBin, "--home", q.f.Home, "--queue", q.queue, "--max", "5")
	if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "another t12-queue pass is running on this state home") {
		t.Errorf("exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
	if _, err := model.ReadRun(q.f.H, "q-a"); err == nil {
		t.Error("a task was started while the lock was held")
	}
}

func TestAQueuePassWithNoT12NextToItExits1InsteadOfCallingEveryTaskFailed(t *testing.T) {
	t.Parallel()
	q := newQueue(t, map[string]map[string]any{"a": {"id": "q-a", "touches": []string{"x"}}})
	r := q.exec(queueBinAlone, "--home", q.f.Home, "--queue", q.queue, "--max", "5")
	if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, "cannot run") {
		t.Errorf("exit %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
}
