package record_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func TestASessionEventKeepsItsUsageToolsAndAnUnknownCostApart(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if _, err := h.Create("r-1", nil); err != nil {
		t.Fatal(err)
	}
	cost := 0.25
	s := record.Session{ID: "s1", Harness: "omp", Model: "m", Started: 1, Ended: 2, Status: "accepted", Turns: 3,
		Usage: []record.SessionUsage{{Model: "m", Input: 10, Output: 5, CacheRead: 7, CostUSD: &cost}, {Model: "g", Input: 1, Output: 1}},
		Tools: []record.SessionTool{{Name: "bash", At: 1.5, MS: 20}, {Name: "edit", Failed: true, At: 1.7}}}
	if err := h.SessionDone("r-1", "t1", "engineer", "engineer", s); err != nil {
		t.Fatal(err)
	}
	if err := h.SessionDone("r-1", "", "context", "context", record.Session{ID: "s2", Harness: "agy"}); err != nil {
		t.Fatal(err)
	}
	if err := h.SessionDone("r-1", "t1", "", "x", record.Session{ID: "s3"}); err == nil {
		t.Error("a session without a role was logged")
	}
	events, err := h.Sessions("r-1")
	if err != nil || len(events) != 2 {
		t.Fatalf("sessions %v %v", events, err)
	}
	if v := h.Verify("r-1"); len(v) != 0 {
		t.Fatalf("chain broken: %v", v)
	}
	e := events[0]
	if e.Lane != "t1" || e.Role != "engineer" || e.Step != "engineer" || e.Type != record.EvSession {
		t.Errorf("event %+v", e)
	}
	raw, _ := json.Marshal(e.Detail)
	var got record.Session
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Usage[0].CostUSD == nil || *got.Usage[0].CostUSD != 0.25 || got.Usage[1].CostUSD != nil || len(got.Tools) != 2 || !got.Tools[1].Failed {
		t.Errorf("detail %+v", got)
	}
	var none record.Session
	raw, _ = json.Marshal(events[1].Detail)
	_ = json.Unmarshal(raw, &none)
	if none.Usage == nil || none.Tools != nil {
		t.Errorf("an agy session with no usage and no tool data: %+v", none)
	}
	if record.Unix(time.Time{}) != 0 || record.Unix(time.Unix(2, 500000000)) != 2.5 {
		t.Error("Unix")
	}
}

func TestSessionOfKeepsAgyCostUnknownAndNilToolsNil(t *testing.T) {
	t.Parallel()
	out := omprpc.Outcome{Status: "accepted", Turns: 1, Usage: []omprpc.ModelUsage{{Model: "gem", Input: 3, Output: 2, CostUSD: 0.1}}}
	s := omprpc.SessionOf("x", "agy", "", time.Unix(1, 0), time.Unix(3, 0), out)
	if s.Model != "gem" || s.Started != 1 || s.Ended != 3 || len(s.Usage) != 1 || s.Usage[0].CostUSD != nil || s.Tools != nil {
		t.Errorf("agy session %+v", s)
	}
	out.Usage[0].CostUSD, out.ToolCalls = 0, []omprpc.ToolCall{}
	s = omprpc.SessionOf("x", "omp", "m", time.Time{}, time.Time{}, out)
	if s.Model != "m" || s.Usage[0].CostUSD != nil || s.Tools == nil || len(s.Tools) != 0 {
		t.Errorf("omp session with a zero cost and no tools %+v", s)
	}
}
