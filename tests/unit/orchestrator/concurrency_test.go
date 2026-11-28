package orchestrator_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

func barrier(t *testing.T, n int) func() {
	var mu sync.Mutex
	arrived := 0
	all := make(chan struct{})
	return func() {
		mu.Lock()
		arrived++
		if arrived == n {
			close(all)
		}
		mu.Unlock()
		select {
		case <-all:
		case <-time.After(10 * time.Second):
			t.Error("the lanes did not run at the same time")
		}
	}
}

func TestIndependentTasksRunInParallelLanesAndADependentWaits(t *testing.T) {
	cfg, _ := setup(t,
		strategist.Task{ID: "a", Type: "feature", Criteria: []string{"R1"}},
		strategist.Task{ID: "b", Type: "feature", Criteria: []string{"R2"}},
		strategist.Task{ID: "c", Type: "feature", Criteria: []string{"R3"}, DependsOn: []string{"a"}})
	s := &script{}
	steps := s.steps()
	both := barrier(t, 2)
	analyze := steps[orchestrator.Analyze]
	steps[orchestrator.Analyze] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		if c.Lane != "c" {
			both()
		}
		return analyze(c)
	}
	if err := orchestrator.Run(cfg, steps); err != nil {
		t.Fatal(err)
	}
	if slices.Index(s.calls, "c/analyze") < slices.Index(s.calls, "a/merge") || s.calls[len(s.calls)-1] != "release/release" {
		t.Fatalf("calls %v: c starts only after a merged, and the release is last", s.calls)
	}
}

func TestAgentSlotsCapTheAgentSessionsAcrossLanes(t *testing.T) {
	cfg, _ := setup(t,
		strategist.Task{ID: "a", Type: "feature", Criteria: []string{"R1"}},
		strategist.Task{ID: "b", Type: "feature", Criteria: []string{"R2"}},
		strategist.Task{ID: "c", Type: "feature", Criteria: []string{"R3"}})
	cfg.Capacity = orchestrator.Capacity{AgentSlots: 1, CheckSlots: 3}
	slots := newSlotLog(&cfg)
	s := &script{}
	steps := s.steps()
	var mu sync.Mutex
	inFlight, most := 0, 0
	held := false
	firstEntered := make(chan struct{}, 1)
	releaseFirst := make(chan struct{})
	for _, step := range []string{orchestrator.Analyze, orchestrator.Engineer, orchestrator.CodeReview} {
		inner := steps[step]
		steps[step] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
			mu.Lock()
			inFlight++
			most = max(most, inFlight)
			holdHere := !held
			if holdHere {
				held = true
			}
			mu.Unlock()
			if holdHere {
				firstEntered <- struct{}{}
				<-releaseFirst
			}
			defer func() { mu.Lock(); inFlight--; mu.Unlock() }()
			return inner(c)
		}
	}
	done := make(chan error, 1)
	go func() { done <- orchestrator.Run(cfg, steps) }()
	<-firstEntered
	slots.wait(t, "two lanes never queued on agent slot", func(st orchestrator.SlotState) bool {
		return st.Kind == "agent" && st.Event == "waiting" && st.Waiting >= 2
	})
	close(releaseFirst)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if most != 1 || count(s.calls, "a/merge")+count(s.calls, "b/merge")+count(s.calls, "c/merge") != 3 {
		t.Fatalf("at most %d agent sessions ran at once, want 1; calls %v", most, s.calls)
	}
}

func planning(steps map[string]orchestrator.StepFunc, file string) {
	analyze := steps[orchestrator.Analyze]
	steps[orchestrator.Analyze] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		out, err := analyze(c)
		out.Detail = map[string]any{"files": []string{file}}
		return out, err
	}
}

func TestUnderOverlapWaitALaneThatPlansTheSameFileBuildsAfterTheOtherMerged(t *testing.T) {
	cfg, _ := setup(t,
		strategist.Task{ID: "a", Type: "feature", Criteria: []string{"R1"}},
		strategist.Task{ID: "b", Type: "feature", Criteria: []string{"R2"}})
	cfg.Overlap = orchestrator.OverlapWait
	s := &script{}
	steps := s.steps()
	planning(steps, "src/index.tsx")
	if err := orchestrator.Run(cfg, steps); err != nil {
		t.Fatal(err)
	}
	first, second := "a", "b"
	if slices.Index(s.calls, "b/engineer") < slices.Index(s.calls, "a/engineer") {
		first, second = "b", "a"
	}
	if slices.Index(s.calls, second+"/engineer") < slices.Index(s.calls, first+"/merge") {
		t.Fatalf("calls %v: %s built before %s merged", s.calls, second, first)
	}
}

func TestLiveCapacityRaisesTheAgentSlotsOfARunningRequest(t *testing.T) {
	cfg, _ := setup(t,
		strategist.Task{ID: "a", Type: "feature", Criteria: []string{"R1"}},
		strategist.Task{ID: "b", Type: "feature", Criteria: []string{"R2"}})
	cfg.Capacity = orchestrator.Capacity{AgentSlots: 1, CheckSlots: 2}
	fastLiveCapacity(t)
	var mu sync.Mutex
	reads := 0
	cfg.LiveCapacity = func() (orchestrator.Capacity, error) {
		mu.Lock()
		defer mu.Unlock()
		reads++
		return orchestrator.Capacity{AgentSlots: 2, CheckSlots: 2}, nil
	}
	s := &script{}
	steps := s.steps()
	both := barrier(t, 2)
	analyze := steps[orchestrator.Analyze]
	steps[orchestrator.Analyze] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
		both() // with one agent slot this waits forever; the live capacity's second slot lets the other lane in
		return analyze(c)
	}
	if err := orchestrator.Run(cfg, steps); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	gotReads := reads
	mu.Unlock()
	if count(s.calls, "a/merge")+count(s.calls, "b/merge") != 2 || gotReads == 0 {
		t.Fatalf("calls %v, live reads %d", s.calls, gotReads)
	}
}
