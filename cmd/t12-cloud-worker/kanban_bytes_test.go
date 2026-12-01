package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/kanban"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// The live loop syncs every 20 seconds for as long as a build runs. A tick of a build that has not moved must cost a few
// small requests: reading the log and the role reports whole made each tick read as much as the conversation holds, which
// on a long build was the worker's whole transfer from the database. The labels must still follow the lanes at once.
func TestLiveKanbanTickOfAUnmovedBuildReadsNoLogAndNoReports(t *testing.T) {
	const reqID = "r-20261202-100000-bb01"
	board := newFakeBoard(t)
	plain := newPlannedRequest(t, reqID, "t1", "t2")
	// The worker is another process than the one that writes the log: its own client, so its own caches.
	c, err := plain.DB.WithSchema(plain.DB.Schema())
	if err != nil {
		t.Fatal(err)
	}
	opened, err := record.Open(c, plain.Dir)
	if err != nil {
		t.Fatal(err)
	}
	home := opened.WithLogCache()
	pad := strings.Repeat("the lane did a thing worth a line in the log; ", 40)
	for i := range 60 {
		appendEvents(t, plain, reqID, record.Event{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Analyze, Detail: map[string]any{"n": i, "text": pad}})
		if _, err := plain.WriteReport(record.RoleReport{Role: "analyzer", Request: reqID, Lane: "t1", Step: orchestrator.Analyze, Verdict: record.Pass,
			Did: []string{pad}, Next: "engineer"}); err != nil {
			t.Fatal(err)
		}
	}

	before := home.DB.Bytes()
	syncOnce(t, board, home, reqID)
	first := home.DB.Bytes() - before

	const ticks = 10
	before = home.DB.Bytes()
	calls := home.DB.Calls()
	for range ticks {
		syncOnce(t, board, home, reqID)
	}
	unmoved := home.DB.Bytes() - before
	if perTick := unmoved / ticks; perTick > first/50 || perTick > 8<<10 {
		t.Fatalf("a tick of an unmoved build read %d bytes; the first sync, which reads the log and the reports, read %d", perTick, first)
	}
	if perTick := (home.DB.Calls() - calls) / ticks; perTick > 6 {
		t.Fatalf("a tick of an unmoved build made %d requests", perTick)
	}

	// The lane moving is seen by the very next tick.
	appendEvents(t, plain, reqID, record.Event{Lane: "t2", Type: record.EvStepStarted, Step: orchestrator.QC})
	syncOnce(t, board, home, reqID)
	t2 := board.issueFor(t, "t2")
	board.mu.Lock()
	defer board.mu.Unlock()
	if !slices.Contains(t2.Labels, kanban.StatusInQC) {
		t.Fatalf("t2's issue did not follow the lane to QC: labels %v", t2.Labels)
	}
}
