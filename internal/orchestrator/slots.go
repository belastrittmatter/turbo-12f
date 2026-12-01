package orchestrator

import (
	"runtime"
	"slices"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/project"
)

type Capacity struct {
	AgentSlots, CheckSlots int
}

const (
	agentSlot = "agent"
	checkSlot = "check"
)

func slotOf(step string) string {
	switch step {
	case Analyze, Engineer, CodeReview, QA:
		return agentSlot
	}
	return checkSlot
}

type priority struct {
	fix   bool
	chain int
}

func (p priority) before(q priority) bool {
	if p.fix != q.fix {
		return p.fix
	}
	return p.chain > q.chain
}

type waiter struct {
	kind  string
	prio  priority
	seq   int
	ready chan struct{}
}

type SlotState struct {
	Kind    string
	Free    int
	Total   int
	Waiting int
	Event   string
}

type slots struct {
	mu       sync.Mutex
	free     map[string]int
	total    map[string]int
	waiting  []*waiter
	seq      int
	onChange func(SlotState)
}

func newSlots(c Capacity, onChange func(SlotState)) *slots {
	c = c.withDefaults()
	return &slots{free: map[string]int{agentSlot: c.AgentSlots, checkSlot: c.CheckSlots},
		total: map[string]int{agentSlot: c.AgentSlots, checkSlot: c.CheckSlots}, onChange: onChange}
}

func (s *slots) waitingCount(kind string) int {
	n := 0
	for _, w := range s.waiting {
		if w.kind == kind {
			n++
		}
	}
	return n
}

func (s *slots) stateLocked(kind, event string) SlotState {
	return SlotState{Kind: kind, Free: s.free[kind], Total: s.total[kind], Waiting: s.waitingCount(kind), Event: event}
}

func (s *slots) emit(fn func(SlotState), states ...SlotState) {
	if fn == nil {
		return
	}
	for _, st := range states {
		fn(st)
	}
}

func (c Capacity) withDefaults() Capacity {
	if c.AgentSlots < 1 {
		c.AgentSlots = project.DefaultAgentSlots
	}
	if c.CheckSlots < 1 {
		c.CheckSlots = max(1, runtime.NumCPU()/2)
	}
	return c
}

func (s *slots) resize(c Capacity) {
	fn, events := s.resizeLocked(c.withDefaults())
	s.emit(fn, events...)
}

func (s *slots) resizeLocked(c Capacity) (func(SlotState), []SlotState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var events []SlotState
	for kind, n := range map[string]int{agentSlot: c.AgentSlots, checkSlot: c.CheckSlots} {
		s.free[kind] += n - s.total[kind]
		s.total[kind] = n
		for s.free[kind] > 0 {
			w := s.next(kind)
			if w == nil {
				break
			}
			s.free[kind]--
			s.waiting = slices.DeleteFunc(s.waiting, func(x *waiter) bool { return x == w })
			close(w.ready)
		}
		events = append(events, s.stateLocked(kind, "resize"))
	}
	return s.onChange, events
}

func (s *slots) acquire(kind string, p priority) {
	fn, st, ready := s.acquireLocked(kind, p)
	s.emit(fn, st)
	if ready != nil {
		<-ready
	}
}

func (s *slots) acquireLocked(kind string, p priority) (func(SlotState), SlotState, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	if s.free[kind] > 0 && s.next(kind) == nil {
		s.free[kind]--
		return s.onChange, s.stateLocked(kind, "acquired"), nil
	}
	w := &waiter{kind: kind, prio: p, seq: s.seq, ready: make(chan struct{})}
	s.waiting = append(s.waiting, w)
	return s.onChange, s.stateLocked(kind, "waiting"), w.ready
}

func (s *slots) release(kind string) {
	fn, st := s.releaseLocked(kind)
	s.emit(fn, st)
}

func (s *slots) releaseLocked(kind string) (func(SlotState), SlotState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.free[kind] < 0 {
		s.free[kind]++
		return s.onChange, s.stateLocked(kind, "released")
	}
	if w := s.next(kind); w != nil {
		for i, x := range s.waiting {
			if x == w {
				s.waiting = append(s.waiting[:i], s.waiting[i+1:]...)
				break
			}
		}
		close(w.ready)
		return s.onChange, s.stateLocked(kind, "granted")
	}
	s.free[kind]++
	return s.onChange, s.stateLocked(kind, "released")
}

func (s *slots) next(kind string) *waiter {
	var best *waiter
	for _, w := range s.waiting {
		if w.kind != kind {
			continue
		}
		if best == nil || w.prio.before(best.prio) || (!best.prio.before(w.prio) && w.seq < best.seq) {
			best = w
		}
	}
	return best
}
