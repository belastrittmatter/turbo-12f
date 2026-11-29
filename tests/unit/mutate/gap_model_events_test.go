package mutate_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanestate"
)

// gapModelBLog fills the run log called name with hand-made event rows: line is the row's bytes as stored,
// whatever they are (a log is rows now, so what a torn or edited file was is a row whose line is not an event).
func gapModelBLog(t *testing.T, h record.Home, name string, lines ...string) {
	t.Helper()
	for i, line := range lines {
		if _, err := h.DB.Exec(context.Background(), `INSERT INTO events (stream, seq, prev_hash, hash, line, doc) VALUES ($1, $2, '', '', $3::bytea, '{}'::jsonb)`,
			model.RunStream(name), i+1, []byte(line)); err != nil {
			t.Fatal(err)
		}
	}
}

func gapModelBRun() model.Run {
	return model.Run{"task_id": "t", "phase": "tdd"}
}

func TestReadRunReportsARecordThatIsNotAnObjectAndNoRun(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if err := model.SaveRun(h, gapModelBRun()); err != nil {
		t.Fatal(err)
	}
	if _, err := h.DB.Exec(context.Background(), `UPDATE runs SET doc = '[1]'::jsonb WHERE id = 't'`); err != nil {
		t.Fatal(err)
	}
	run, err := model.ReadRun(h, "t")
	if err == nil {
		t.Fatalf("a run record that is not an object was read as %v", run)
	}
	if run != nil || strings.Contains(err.Error(), "no run for task") {
		t.Errorf("got run %v, err %q; want no run and a decode error", run, err)
	}
}

func TestReadEventsReportsALogThatCannotBeReadAsADatabaseError(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if _, err := h.DB.Exec(context.Background(), `DROP TABLE events`); err != nil {
		t.Fatal(err)
	}
	events, err := model.ReadEvents(h, "t")
	if err == nil {
		t.Fatalf("a missing table was read as a log: %v", events)
	}
	if events != nil || strings.Contains(err.Error(), "no event log") {
		t.Errorf("got %v, %q; want no events and the read error", events, err)
	}
}

func TestReadEventsReadsALineLongerThanTheScannersDefault(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	run := gapModelBRun()
	big := strings.Repeat("x", 200<<10)
	if _, err := model.AppendEvent(h, run, "big", map[string]any{"blob": big}); err != nil {
		t.Fatal(err)
	}
	events, err := model.ReadEvents(h, "t")
	if err != nil {
		t.Fatalf("a 200 KiB event line was refused: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	if blob := events[0]["detail"].(map[string]any)["blob"]; blob != big {
		t.Errorf("the blob came back as %d bytes, want %d", len(blob.(string)), len(big))
	}
}

func TestReadEventsNamesTheBadEventByItsSeq(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	n := 0
	for name, c := range map[string]struct {
		lines []string
		want  string
	}{
		"first row is garbage":    {[]string{"garbage"}, "event 1 of %s is not a JSON object"},
		"second row is an array":  {[]string{`{"seq":1}`, `[1]`}, "event 2 of %s is not a JSON object"},
		"one-character row":       {[]string{`{"seq":1}`, `x`}, "event 2 of %s is not a JSON object"},
		"row is JSON null":        {[]string{`{"seq":1}`, `null`}, "event 2 of %s is not a JSON object"},
		"blank row":               {[]string{`{"seq":1}`, `   `}, "event 2 of %s is not a JSON object"},
		"bad row after good rows": {[]string{`{"seq":1}`, `{"seq":2}`, `{"seq":3}`, `[`}, "event 4 of %s is not a JSON object"},
	} {
		n++
		log := fmt.Sprintf("t%d", n)
		gapModelBLog(t, h, log, c.lines...)
		if _, err := model.ReadEvents(h, log); err == nil || err.Error() != fmt.Sprintf(c.want, log) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}

func TestAppendEventAfterAnUnreadableRowLinksToItAndLeavesItAlone(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	gapModelBLog(t, h, "t", "garbage")
	event, err := model.AppendEvent(h, gapModelBRun(), "x", nil)
	if err != nil || event == nil {
		t.Fatalf("got %v, %v", event, err)
	}
	if event["seq"] != 2 {
		t.Errorf("seq %v, want 2", event["seq"])
	}
	row, err := h.DB.QueryRow(context.Background(), `SELECT line FROM events WHERE stream = $1 AND seq = 1`, model.RunStream("t"))
	if err != nil {
		t.Fatal(err)
	}
	var line []byte
	if err := row.Scan(&line); err != nil || string(line) != "garbage" {
		t.Errorf("the unreadable row was changed: %q, %v", line, err)
	}
	if problems := model.VerifyChain(h, gapModelBRun()); len(problems) == 0 || problems[0] != "event 1 of t is not a JSON object" {
		t.Errorf("verify: %q", problems)
	}
}

func TestAppendEventOnAnEmptyLogStartsFromTheGenesisLink(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	run := gapModelBRun()
	event, err := model.AppendEvent(h, run, "first", nil)
	if err != nil {
		t.Fatal(err)
	}
	if event["prev"] != model.GenesisPrev("t") || event["seq"] != 1 {
		t.Errorf("got prev %v seq %v, want genesis and 1", event["prev"], event["seq"])
	}
	if problems := model.VerifyChain(h, run); len(problems) != 0 {
		t.Errorf("chain: %v", problems)
	}
}

func TestAppendEventReturnsTheEventItWrote(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	run := gapModelBRun()
	event, err := model.AppendEvent(h, run, "first", map[string]any{"k": "v"})
	if err != nil || event == nil {
		t.Fatalf("got %v, %v", event, err)
	}
	logged, err := model.ReadEvents(h, "t")
	if err != nil || len(logged) != 1 {
		t.Fatalf("got %v, %v", logged, err)
	}
	if event["type"] != "first" || event["hash"] != logged[0]["hash"] || event["phase"] != "tdd" {
		t.Errorf("returned %v, logged %v", event, logged[0])
	}
}

func TestAppendEventRefusesARunRecordThatCannotBeEncoded(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	run := gapModelBRun()
	run["c"] = make(chan int)
	event, err := model.AppendEvent(h, run, "x", nil)
	if err == nil || event != nil {
		t.Errorf("an unencodable run took an event: %v, %v", event, err)
	}
	if names, err := model.LogNames(h); err != nil || len(names) != 0 {
		t.Errorf("a log was created for it: %v, %v", names, err)
	}
}

func TestAppendEventRefusesADetailThatCannotBeEncoded(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	event, err := model.AppendEvent(h, gapModelBRun(), "x", map[string]any{"c": make(chan int)})
	if err == nil || event != nil {
		t.Errorf("an unencodable detail was logged: %v, %v", event, err)
	}
	if names, err := model.LogNames(h); err != nil || len(names) != 0 {
		t.Errorf("a log was created for it: %v, %v", names, err)
	}
}

func TestAppendEventToWritesTheNamedLogWithTheRunsGenesis(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	event, err := model.AppendEventTo(h, "t.superseded-100", gapModelBRun(), "x", nil)
	if err != nil || event == nil {
		t.Fatalf("got %v, %v", event, err)
	}
	if event["prev"] != model.GenesisPrev("t") || event["seq"] != 1 {
		t.Errorf("got prev %v seq %v, want the task's genesis and 1", event["prev"], event["seq"])
	}
	if logged, err := model.ReadEvents(h, "t.superseded-100"); err != nil || len(logged) != 1 {
		t.Errorf("the named log: %v, %v", logged, err)
	}
	if exists, err := h.DB.EventHead(context.Background(), model.RunStream("t")); err == nil && exists.Seq != 0 {
		t.Errorf("the live log took the event: %v", exists)
	}
}

func TestAppendEventToRefusesALogTheDatabaseCannotTake(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if _, err := h.DB.Exec(context.Background(), `DROP TABLE events`); err != nil {
		t.Fatal(err)
	}
	event, err := model.AppendEventTo(h, "t", gapModelBRun(), "x", nil)
	if err == nil || event != nil {
		t.Errorf("got %v, %v, want an error", event, err)
	}
}

func TestVerifyChainReportsAMissingLogAsTheOnlyProblem(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	problems := model.VerifyChain(h, gapModelBRun())
	if len(problems) != 1 || problems[0] != `no event log for task "t"` {
		t.Errorf("got %q", problems)
	}
}

func TestVerifyChainAcceptsAnIntactLog(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	run := gapModelBRun()
	for _, kind := range []string{"a", "b"} {
		if _, err := model.AppendEvent(h, run, kind, nil); err != nil {
			t.Fatal(err)
		}
	}
	if problems := model.VerifyChain(h, run); len(problems) != 0 {
		t.Errorf("got %q for an intact log", problems)
	}
}

func TestWithRunLockRefusesARunAnotherCommandHolds(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	lanestate.Hold(t, h, model.RunLease("t"))
	ran := false
	err := model.WithRunLock(h, "t", func() error { ran = true; return nil })
	if err == nil || ran || !strings.Contains(err.Error(), "busy") {
		t.Errorf("got %v (ran=%v), want the busy refusal without running fn", err, ran)
	}
	if !model.IsBusy(h, "t") {
		t.Error("the held run is not reported busy")
	}
}

func TestWithRunLockRefusesABadTaskIDWithoutRunningTheCommand(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	ran := false
	err := model.WithRunLock(h, "../escape", func() error { ran = true; return nil })
	if err == nil || ran {
		t.Errorf("got %v (ran=%v), want the id error without running fn", err, ran)
	}
}

func TestWithRunLockFreesTheLeaseWhenTheCommandEnds(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if err := model.WithRunLock(h, "t", func() error {
		if !h.LeaseHeld(model.RunLease("t")) {
			t.Error("the lease is not held while the command runs")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if h.LeaseHeld(model.RunLease("t")) {
		t.Error("the lease outlived the command")
	}
}
