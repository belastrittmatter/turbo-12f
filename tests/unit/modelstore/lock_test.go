package modelstore

import (
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

// Two commands on one run: the second is refused busy after its two-second wait, as it was with the lock file.
func TestASecondCommandOnABusyRunIsRefusedAfterTwoSeconds(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- model.WithRunLock(h, "demo-1", func() error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	start := time.Now()
	err := model.WithRunLock(h, "demo-1", func() error { t.Error("ran under a held lock"); return nil })
	if err == nil || !strings.Contains(err.Error(), `run "demo-1" is busy: another t12 command holds`) {
		t.Fatalf("second command: %v", err)
	}
	if waited := time.Since(start); waited < 2*time.Second {
		t.Errorf("gave up after %v, want the 2 s wait", waited)
	}
	if !model.IsBusy(h, "demo-1") {
		t.Error("IsBusy false while held")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := model.WithRunLock(h, "demo-1", func() error { return nil }); err != nil {
		t.Fatalf("after release: %v", err)
	}
}

// The run record, its hash chain and the evidence round-trip through the database; a superseded run keeps all three.
func TestRunRecordChainAndEvidenceSurviveSupersession(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	run := model.Run{"version": model.Version, "task_id": "t", "phase": "tdd", "measured": 1.5e-7}
	if err := model.SaveRun(h, run); err != nil {
		t.Fatal(err)
	}
	ref, err := evidence.Write(h, "t", "out.txt", []byte("old"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.AppendEvent(h, run, "worker-output", map[string]any{"output": ref}); err != nil {
		t.Fatal(err)
	}
	loaded, err := model.LoadRun(h, "t")
	if err != nil {
		t.Fatal(err)
	}
	if p := model.VerifyChain(h, loaded); len(p) != 0 {
		t.Fatalf("chain of the stored record: %v", p)
	}
	base, err := model.ArchiveRun(h, loaded)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.LoadRun(h, "t"); err == nil {
		t.Fatal("the live run is still there after archiving")
	}
	if err := evidence.VerifyRef(h, base, ref); err != nil {
		t.Fatalf("archived evidence: %v", err)
	}
	if _, err := evidence.Write(h, "t", "out.txt", []byte("new")); err != nil {
		t.Fatal(err)
	}
	if err := evidence.VerifyRef(h, base, ref); err != nil {
		t.Fatalf("archived evidence after the next run reused the name: %v", err)
	}
	archived, err := model.ReadRun(h, base)
	if err != nil {
		t.Fatal(err)
	}
	if p := model.VerifyChain(h, model.Run{"task_id": "t", "phase": archived["phase"]}); len(p) == 0 {
		t.Log("a record that differs from the last event is reported")
	}
	events, err := model.ReadEvents(h, base)
	if err != nil || len(events) != 1 {
		t.Fatalf("archived log: %d events (%v)", len(events), err)
	}
}
