package core

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func TestArchivedEvidenceSurvivesTheNextRunReusingItsName(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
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
	sum, err := store.SHA256File(filepath.Join(evidence.Dir(home, base), "worker-output-2.json"))
	if err != nil || sum != old["sha256"] {
		t.Errorf("archived evidence is %q, %v; want the old bytes %v", sum, err, old["sha256"])
	}
}

func TestAnEventAppendDropsAKilledWritesPartialLine(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	run := model.Run{"task_id": "t", "phase": "tdd"}
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	if _, err := model.AppendEvent(home, run, "prepared", nil); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(model.EventsPath(home, "t"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"seq":2,"ty`); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := model.AppendEvent(home, run, "next", nil); err != nil {
		t.Fatalf("a torn last line must not block every later append: %v", err)
	}
	if problems := model.VerifyChain(home, run); len(problems) > 0 {
		t.Errorf("chain after the torn line was dropped: %v", problems)
	}
}
