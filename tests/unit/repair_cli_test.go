package unit

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

func TestRepairIsTheCommandThatRecoversARecordNewerThanItsLog(t *testing.T) {
	t.Parallel()
	home, run := newRun(t)
	appendEvents(t, home, run, "prepared")
	run["phase"] = "tdd"
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, loadedProblems(t, home), "state digest mismatch")

	code, stdout, stderr := t12(home, newFakeGit(""), "repair", "--home", home.Dir, "--task-id", "chain-1")
	if code != 0 || !strings.Contains(stdout, "recovered event 2 after event 1") {
		t.Fatalf("repair: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if problems := loadedProblems(t, home); len(problems) > 0 {
		t.Errorf("chain after repair: %v", problems)
	}
	if code, stdout, _ := t12(home, newFakeGit(""), "repair", "--home", home.Dir, "--task-id", "chain-1"); code != 0 || !strings.Contains(stdout, "nothing to repair") {
		t.Errorf("second repair: exit %d, stdout %q", code, stdout)
	}
}

func TestRepairRefusesAnEditedLogWithExitOne(t *testing.T) {
	t.Parallel()
	home, run := newRun(t)
	appendEvents(t, home, run, "prepared", "probed")
	rewriteEvents(t, home, func(events []model.Event) []model.Event {
		events[0]["type"] = "stopped"
		return events
	})
	code, _, stderr := t12(home, newFakeGit(""), "repair", "--home", home.Dir, "--task-id", "chain-1")
	if code != 1 || !strings.Contains(stderr, "not repaired") {
		t.Errorf("repair of an edited log: exit %d, stderr %q; want exit 1 and the refusal", code, stderr)
	}
}
