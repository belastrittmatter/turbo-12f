package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// repairRun is a saved run with two events; the log and the record agree.
func repairRun(t *testing.T) (string, model.Run) {
	t.Helper()
	home := t.TempDir()
	run := model.Run{"version": model.Version, "task_id": "t", "phase": "ready"}
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{"prepared", "probed"} {
		if _, err := model.AppendEvent(home, run, typ, nil); err != nil {
			t.Fatal(err)
		}
	}
	return home, run
}

func wantProblemContaining(t *testing.T, problems []string, fragment string) {
	t.Helper()
	for _, p := range problems {
		if strings.Contains(p, fragment) {
			return
		}
	}
	t.Errorf("no problem mentions %q: %q", fragment, problems)
}

func TestRepairRecordsARecordSavedBeforeItsEventWasLogged(t *testing.T) {
	t.Parallel()
	home, run := repairRun(t)
	before, err := model.ReadEvents(model.EventsPath(home, "t"), "t")
	if err != nil {
		t.Fatal(err)
	}
	// SaveRun landed, the kill came before AppendEvent.
	run["phase"] = "tdd"
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	problems := model.VerifyChain(home, run)
	wantProblemContaining(t, problems, "state digest mismatch")
	wantProblemContaining(t, problems, "t12 repair --task-id t")

	got, err := model.Repair(home, run)
	if err != nil {
		t.Fatal(err)
	}
	if got.Event == nil || got.Event["type"] != "recovered" || got.TornBytes != 0 {
		t.Fatalf("repair = %+v, want one recovered event and no torn bytes", got)
	}
	if problems := model.VerifyChain(home, run); len(problems) > 0 {
		t.Errorf("chain after repair: %v", problems)
	}
	after, err := model.ReadEvents(model.EventsPath(home, "t"), "t")
	if err != nil || len(after) != len(before)+1 {
		t.Fatalf("events %d (%v), want %d", len(after), err, len(before)+1)
	}
	detail := model.Obj(after[len(after)-1]["detail"])
	if detail["previous_state_sha"] != before[len(before)-1]["state_sha"] || detail["state_sha"] != after[len(after)-1]["state_sha"] ||
		model.Int(detail["last_seq"]) != len(before) {
		t.Errorf("recovered detail %v does not name the previous digest, the current one and seq %d", detail, len(before))
	}
	if again, err := model.Repair(home, run); err != nil || again.Event != nil || again.TornBytes != 0 {
		t.Errorf("a second repair = %+v, %v; want nothing to do", again, err)
	}
}

func TestRepairRefusesAnEditedEarlierEventAndLeavesTheLogAlone(t *testing.T) {
	t.Parallel()
	home, run := repairRun(t)
	path := model.EventsPath(home, "t")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(data), `"type":"prepared"`, `"type":"stopped"`, 1)
	if edited == string(data) {
		t.Fatal("the edit changed nothing")
	}
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	run["phase"] = "tdd"
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	_, err = model.Repair(home, run)
	if err == nil || !strings.Contains(err.Error(), "hash mismatch") {
		t.Fatalf("repair of an edited log: %v; want the hash mismatch refused", err)
	}
	if now, _ := os.ReadFile(path); string(now) != edited {
		t.Errorf("a refused repair changed the log")
	}
}

func TestRepairDropsATornTailAndTheChainVerifiesAgain(t *testing.T) {
	t.Parallel()
	home, run := repairRun(t)
	path := model.EventsPath(home, "t")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"seq":3,"ty`); err != nil {
		t.Fatal(err)
	}
	f.Close()
	wantProblemContaining(t, model.VerifyChain(home, run), "t12 repair --task-id t")

	got, err := model.Repair(home, run)
	if err != nil {
		t.Fatal(err)
	}
	if got.TornBytes != len(`{"seq":3,"ty`) || got.Event != nil {
		t.Errorf("repair = %+v, want the torn bytes dropped and no recovered event (the record matches the log)", got)
	}
	if problems := model.VerifyChain(home, run); len(problems) > 0 {
		t.Errorf("chain after repair: %v", problems)
	}
}

func TestRepairRefusesABrokenPrevLinkAndASeqGap(t *testing.T) {
	t.Parallel()
	home, run := repairRun(t)
	path := model.EventsPath(home, "t")
	events, err := model.ReadEvents(path, "t")
	if err != nil {
		t.Fatal(err)
	}
	line, err := store.Canonical(events[1])
	if err != nil {
		t.Fatal(err)
	}
	// Only the second event: the first is deleted, so seq starts at 2 and prev skips a link.
	if err := os.WriteFile(path, append(line, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := model.Repair(home, run); err == nil || !strings.Contains(err.Error(), "seq is 2, expected 1") {
		t.Errorf("repair of a log with a deleted event: %v; want the seq gap refused", err)
	}
}

func TestVerifyNamesPrepareSupersedeForARunWhoseLogWasMovedByAnInterruptedArchive(t *testing.T) {
	t.Parallel()
	home, run := repairRun(t)
	run["phase"] = "stopped"
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	if _, err := model.AppendEvent(home, run, "stopped", nil); err != nil {
		t.Fatal(err)
	}
	// ArchiveRun moved the log, and was killed before it moved the record.
	archived := filepath.Join(home, "runs", "t.superseded-1.events.jsonl")
	if err := os.Rename(model.EventsPath(home, "t"), archived); err != nil {
		t.Fatal(err)
	}
	wantProblemContaining(t, model.VerifyChain(home, run), "prepare --supersede again")
	if _, err := model.Repair(home, run); err == nil || !strings.Contains(err.Error(), "prepare --supersede again") {
		t.Errorf("repair with no live log: %v; want the retry named", err)
	}
}
