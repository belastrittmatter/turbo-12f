package orchestrator_test

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
)

func agentSteps() []string {
	return []string{orchestrator.Analyze, orchestrator.Engineer, orchestrator.CodeReview}
}

type slotLog struct {
	mu     sync.Mutex
	events []orchestrator.SlotState
	notify chan struct{}
	next   int
}

func newSlotLog(cfg *orchestrator.Config) *slotLog {
	l := &slotLog{notify: make(chan struct{}, 1)}
	cfg.OnSlot = func(st orchestrator.SlotState) {
		l.mu.Lock()
		l.events = append(l.events, st)
		l.mu.Unlock()
		select {
		case l.notify <- struct{}{}:
		default:
		}
	}
	return l
}

func (l *slotLog) wait(t *testing.T, msg string, pred func(orchestrator.SlotState) bool) {
	t.Helper()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		l.mu.Lock()
		for l.next < len(l.events) {
			st := l.events[l.next]
			l.next++
			if pred(st) {
				l.mu.Unlock()
				return
			}
		}
		l.mu.Unlock()
		select {
		case <-l.notify:
		case <-timer.C:
			t.Fatal(msg)
		}
	}
}

func fastLiveCapacity(t *testing.T) {
	t.Helper()
	every := orchestrator.LiveCapacityEvery
	orchestrator.LiveCapacityEvery = 5 * time.Millisecond
	t.Cleanup(func() { orchestrator.LiveCapacityEvery = every })
}

func TestAShrunkAgentCapacityHoldsBackWaitersUntilEnoughSessionsHaveEnded(t *testing.T) {
	cfg, _ := setup(t,
		strategist.Task{ID: "a", Type: "feature", Criteria: []string{"R1"}},
		strategist.Task{ID: "b", Type: "feature", Criteria: []string{"R2"}},
		strategist.Task{ID: "c", Type: "feature", Criteria: []string{"R3"}})
	cfg.Capacity = orchestrator.Capacity{AgentSlots: 2, CheckSlots: 3}
	fastLiveCapacity(t)
	var live atomic.Int32
	live.Store(2)
	cfg.LiveCapacity = func() (orchestrator.Capacity, error) {
		return orchestrator.Capacity{AgentSlots: int(live.Load()), CheckSlots: 3}, nil
	}
	s := &script{}
	steps := s.steps()
	var mu sync.Mutex
	holders, window := 0, false
	var startedInWindow []string
	gates := [2]chan struct{}{make(chan struct{}), make(chan struct{})}
	both := make(chan struct{}, 2)
	for _, step := range agentSteps() {
		inner := steps[step]
		steps[step] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
			mu.Lock()
			if step == orchestrator.Analyze && holders < 2 {
				gate := gates[holders]
				holders++
				mu.Unlock()
				both <- struct{}{}
				select {
				case <-gate:
				case <-time.After(10 * time.Second):
					t.Error("a held session was never released")
				}
				return inner(c)
			}
			if window {
				startedInWindow = append(startedInWindow, c.Lane+"/"+step)
			}
			mu.Unlock()
			return inner(c)
		}
	}
	slots := newSlotLog(&cfg)
	done := make(chan error, 1)
	go func() { done <- orchestrator.Run(cfg, steps) }()
	for range 2 {
		select {
		case <-both:
		case <-time.After(10 * time.Second):
			t.Fatal("two agent sessions never ran at once")
		}
	}
	slots.wait(t, "third lane never queued on agent slot", func(st orchestrator.SlotState) bool {
		return st.Kind == "agent" && st.Event == "waiting" && st.Waiting >= 1
	})
	live.Store(1)
	slots.wait(t, "the shrunk capacity was never applied", func(st orchestrator.SlotState) bool {
		return st.Kind == "agent" && st.Event == "resize" && st.Total == 1
	})
	mu.Lock()
	window = true
	mu.Unlock()
	close(gates[0])
	slots.wait(t, "released slot never returned", func(st orchestrator.SlotState) bool {
		return st.Kind == "agent" && st.Event == "released" && st.Free == 0 && st.Total == 1
	})
	slots.wait(t, "released holder never re-queued on shrunk slot", func(st orchestrator.SlotState) bool {
		return st.Kind == "agent" && st.Event == "waiting" && st.Waiting >= 2 && st.Total == 1
	})
	mu.Lock()
	window = false
	started := append([]string(nil), startedInWindow...)
	mu.Unlock()
	close(gates[1])
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(started) != 0 {
		t.Fatalf("%v started while one session still held the only slot of the shrunk capacity", started)
	}
	if count(s.calls, "a/merge")+count(s.calls, "b/merge")+count(s.calls, "c/merge") != 3 {
		t.Fatalf("calls %v", s.calls)
	}
}

func TestWaitingAgentStepsStartLongestDependencyChainFirst(t *testing.T) {
	const others = 3
	valid := 0
	for attempt := 0; valid < 2 && attempt < 8; attempt++ {
		var tasks []strategist.Task
		for i := range others {
			tasks = append(tasks, strategist.Task{ID: fmt.Sprintf("short%d", i), Type: "feature", Criteria: []string{fmt.Sprintf("R%d", i+1)}})
		}
		tasks = append(tasks,
			strategist.Task{ID: "long", Type: "feature", Criteria: []string{"R0"}},
			strategist.Task{ID: "after", Type: "feature", Criteria: []string{"R99"}, DependsOn: []string{"long"}})
		cfg, _ := setup(t, tasks...)
		cfg.Capacity = orchestrator.Capacity{AgentSlots: 1, CheckSlots: 3}
		s := &script{}
		steps := s.steps()
		var mu sync.Mutex
		holder, released := "", false
		first := ""
		hold, started := make(chan struct{}), make(chan struct{}, 1)
		for _, step := range agentSteps() {
			inner := steps[step]
			steps[step] = func(c orchestrator.Ctx) (orchestrator.Outcome, error) {
				mu.Lock()
				if holder == "" {
					holder = c.Lane
					mu.Unlock()
					started <- struct{}{}
					select {
					case <-hold:
					case <-time.After(10 * time.Second):
						t.Error("the held session was never released")
					}
					return inner(c)
				}
				if released && first == "" {
					first = c.Lane
				}
				mu.Unlock()
				return inner(c)
			}
		}
		slots := newSlotLog(&cfg)
		done := make(chan error, 1)
		go func() { done <- orchestrator.Run(cfg, steps) }()
		select {
		case <-started:
		case <-time.After(10 * time.Second):
			t.Fatal("no agent session started")
		}
		slots.wait(t, "competing lanes never queued on agent slot", func(st orchestrator.SlotState) bool {
			return st.Kind == "agent" && st.Event == "waiting" && st.Waiting >= others
		})
		mu.Lock()
		released = true
		mu.Unlock()
		close(hold)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if holder == "long" {
			continue
		}
		valid++
		if first != "long" {
			t.Fatalf("attempt %d: %q started before the lane that two tasks wait on", attempt, first)
		}
	}
	if valid < 2 {
		t.Fatalf("only %d usable attempts", valid)
	}
}
