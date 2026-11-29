package unit

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// verifyAllPass is what `verify` prints for a run whose five checks pass and that issued no manifest.
const verifyAllPass = "PASS event-chain\nPASS evidence-refs\nPASS exit-codes\nPASS worktree\nPASS manifest (not issued yet)\n"

// runWithEvidence saves a run whose record holds an evidence ref nested the
// way later steps will store them, then logs one event. The run waits in phase
// ready on its branch, at its base commit, in a fake worktree the deps return.
func runWithEvidence(t *testing.T) (record.Home, evidence.Ref, cli.Deps) {
	t.Helper()
	home, run := newRun(t)
	ref, err := evidence.Write(home, "chain-1", "red.txt", []byte("FAIL: test_x\n"))
	if err != nil {
		t.Fatal(err)
	}
	w := newBaseWorld(map[string]string{"app.py": "x\n"})
	git := newFakeGit("")
	git.addRepo("/wt/chain-1", "task/chain-1")
	git.worktrees["/wt/chain-1"] = "task/chain-1"
	run["worktree"], run["branch"], run["base_commit"] = "/wt/chain-1", "task/chain-1", w.head
	run["tdd"] = map[string]any{"history": []any{map[string]any{"cycle": 1, "red": ref}}}
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	appendEvents(t, home, run, "prepared")
	return home, ref, cli.Deps{DB: home.DB, Git: git, Trees: func(string) tdd.Repo { return w }}
}

func TestVerifyPassesAnIntactRun(t *testing.T) {
	t.Parallel()
	home, _, deps := runWithEvidence(t)
	code, out, stderr := t12deps(deps, "verify", "--home", home.Dir, "--task-id", "chain-1")
	if code != 0 || out != verifyAllPass {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, stderr)
	}
}

func TestVerifyNamesEvidenceThatChanged(t *testing.T) {
	t.Parallel()
	home, _, deps := runWithEvidence(t)
	if _, err := home.WriteFile(model.RunScope("chain-1"), "red.txt", []byte("PASS: test_x\n")); err != nil {
		t.Fatal(err)
	}
	code, out, _ := t12deps(deps, "verify", "--home", home.Dir, "--task-id", "chain-1")
	if code != 1 || !strings.Contains(out, "PASS event-chain\nFAIL evidence-refs: tdd.history[0].red: evidence changed: red.txt") {
		t.Errorf("exit %d, stdout %q", code, out)
	}
}

func TestStatusPrintsThePhase(t *testing.T) {
	t.Parallel()
	home, _, deps := runWithEvidence(t)
	code, out, stderr := t12deps(deps, "status", "--home", home.Dir, "--task-id", "chain-1")
	var status map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &status) != nil || status["phase"] != "ready" || status["task_id"] != "chain-1" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, stderr)
	}
}

func TestStatusAndVerifyNameAMissingRun(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	for _, cmd := range []string{"status", "verify"} {
		code, _, stderr := t12(home, newFakeGit(""), cmd, "--home", home.Dir, "--task-id", "ghost")
		if code != 1 || !strings.Contains(stderr, `no run for task "ghost"`) {
			t.Errorf("%s: exit %d, stderr %q", cmd, code, stderr)
		}
	}
}
