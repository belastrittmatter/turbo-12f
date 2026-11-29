package core

import (
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func TestArchivedEvidenceSurvivesTheNextRunReusingItsName(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	run := model.Run{"task_id": "t", "phase": "tdd"}
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	old, err := evidence.Write(home, "t", "worker-output-2.json", []byte("old"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.AppendEvent(home, run, "worker-output", map[string]any{"output": old}); err != nil {
		t.Fatal(err)
	}
	base, err := model.ArchiveRun(home, run)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := evidence.Write(home, "t", "worker-output-2.json", []byte("new")); err != nil {
		t.Fatal(err)
	}
	sum, err := home.FileSum(model.RunScope(base), "worker-output-2.json")
	if err != nil || sum != old["sha256"] {
		t.Errorf("archived evidence is %q, %v; want the old bytes %v", sum, err, old["sha256"])
	}
}

// Appends that race each other (two commands on one run's log) land one after the other: nothing is lost, nothing
// forks, the chain verifies. The file store needed a lock and a cut-off of a killed write's partial line for this.
func TestConcurrentEventAppendsKeepOneUnbrokenChain(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	run := model.Run{"task_id": "t", "phase": "tdd"}
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	if _, err := model.AppendEvent(home, run, "prepared", nil); err != nil {
		t.Fatal(err)
	}
	const writers = 6
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := model.AppendEvent(home, run, "next", nil)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("a racing append failed: %v", err)
		}
	}
	events, err := model.ReadEvents(home, "t")
	if err != nil || len(events) != writers+1 {
		t.Fatalf("events %d, %v; want %d", len(events), err, writers+1)
	}
	if problems := model.VerifyChain(home, run); len(problems) > 0 {
		t.Errorf("chain after racing appends: %v", problems)
	}
}

// `prepare` writes the new run's first evidence under the task's scope before it archives the old run: only what the
// old record and log refer to moves, the rest stays with the new run.
func TestArchivingTheOldRunLeavesEvidenceTheNewRunAlreadyWrote(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	run := model.Run{"task_id": "t", "phase": "tdd"}
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	old, err := evidence.Write(home, "t", "red.txt", []byte("old"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.AppendEvent(home, run, "worker-output", map[string]any{"output": old}); err != nil {
		t.Fatal(err)
	}
	fresh, err := evidence.Write(home, "t", "prepare-unit.txt", []byte("new run"))
	if err != nil {
		t.Fatal(err)
	}
	base, err := model.ArchiveRun(home, run)
	if err != nil {
		t.Fatal(err)
	}
	if err := evidence.VerifyRef(home, base, old); err != nil {
		t.Errorf("the old run's evidence must move with it: %v", err)
	}
	if err := evidence.VerifyRef(home, "t", fresh); err != nil {
		t.Errorf("the new run's evidence must stay: %v", err)
	}
	if _, err := home.FileSum(model.RunScope("t"), "red.txt"); err == nil {
		t.Error("the archived run's evidence is still under the live task")
	}
}
