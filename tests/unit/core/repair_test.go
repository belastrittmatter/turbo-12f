package core

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

// repairRun is a saved run with two events; the log and the record agree.
func repairRun(t *testing.T) (record.Home, model.Run) {
	t.Helper()
	home := recordtest.New(t)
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
	before, err := model.ReadEvents(home, "t")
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
	if got.Event == nil || got.Event["type"] != "recovered" {
		t.Fatalf("repair = %+v, want one recovered event", got)
	}
	if problems := model.VerifyChain(home, run); len(problems) > 0 {
		t.Errorf("chain after repair: %v", problems)
	}
	after, err := model.ReadEvents(home, "t")
	if err != nil || len(after) != len(before)+1 {
		t.Fatalf("events %d (%v), want %d", len(after), err, len(before)+1)
	}
	detail := model.Obj(after[len(after)-1]["detail"])
	if detail["previous_state_sha"] != before[len(before)-1]["state_sha"] || detail["state_sha"] != after[len(after)-1]["state_sha"] ||
		model.Int(detail["last_seq"]) != len(before) {
		t.Errorf("recovered detail %v does not name the previous digest, the current one and seq %d", detail, len(before))
	}
	if again, err := model.Repair(home, run); err != nil || again.Event != nil {
		t.Errorf("a second repair = %+v, %v; want nothing to do", again, err)
	}
}

func eventLines(t *testing.T, home record.Home) [][]byte {
	t.Helper()
	rows, err := home.DB.ReadEvents(context.Background(), model.RunStream("t"), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	lines := make([][]byte, len(rows))
	for i, r := range rows {
		lines[i] = r.Line
	}
	return lines
}

func TestRepairRefusesAnEditedEarlierEventAndLeavesTheLogAlone(t *testing.T) {
	t.Parallel()
	home, run := repairRun(t)
	lines := eventLines(t, home)
	edited := bytes.Replace(lines[0], []byte(`"type":"prepared"`), []byte(`"type":"stopped"`), 1)
	if bytes.Equal(edited, lines[0]) {
		t.Fatal("the edit changed nothing")
	}
	tampered := [][]byte{edited, lines[1]}
	dbtest.RewriteEvents(t, home.DB, model.RunStream("t"), tampered)
	run["phase"] = "tdd"
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	_, err := model.Repair(home, run)
	if err == nil || !strings.Contains(err.Error(), "hash mismatch") {
		t.Fatalf("repair of an edited log: %v; want the hash mismatch refused", err)
	}
	now := eventLines(t, home)
	if len(now) != 2 || !bytes.Equal(now[0], edited) || !bytes.Equal(now[1], lines[1]) {
		t.Errorf("a refused repair changed the log")
	}
}

func TestRepairRefusesABrokenPrevLinkAndASeqGap(t *testing.T) {
	t.Parallel()
	home, run := repairRun(t)
	lines := eventLines(t, home)
	// Only the second event: the first is deleted, so seq starts at 2 and prev skips a link.
	dbtest.RewriteEvents(t, home.DB, model.RunStream("t"), lines[1:])
	if _, err := model.Repair(home, run); err == nil || !strings.Contains(err.Error(), "seq is 2, expected 1") {
		t.Errorf("repair of a log with a deleted event: %v; want the seq gap refused", err)
	}
}

// The database refuses to rewrite or delete an event, the way only dbtest.Tamper can: the event log of a run is
// append-only even for the factory itself.
func TestTheDatabaseRefusesToEditAnEvent(t *testing.T) {
	t.Parallel()
	home, _ := repairRun(t)
	_, err := home.DB.Exec(context.Background(), `UPDATE events SET hash = 'x' WHERE stream = $1`, model.RunStream("t"))
	if err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Errorf("update of an event: %v; want it refused as append-only", err)
	}
	_, err = home.DB.Exec(context.Background(), `DELETE FROM events WHERE stream = $1`, model.RunStream("t"))
	if err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Errorf("delete of an event: %v; want it refused as append-only", err)
	}
}
