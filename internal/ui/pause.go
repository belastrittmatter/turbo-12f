package ui

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

const waitLimitTTL = 5 * time.Minute

const pausedPageBucket = time.Hour

type waitLimitAt struct {
	limit time.Duration
	at    time.Time
}

type waitLimits struct {
	mu        sync.Mutex
	byProject map[string]waitLimitAt
	paused    sync.Map
}

func (s *Server) clock() time.Time {
	if s.cond.now != nil {
		return s.cond.now()
	}
	return time.Now()
}

func (s *Server) waitLimit(name string) time.Duration {
	if name == "" {
		return project.Budgets{}.WaitLimit()
	}
	now := s.clock()
	s.waits.mu.Lock()
	cached, ok := s.waits.byProject[name]
	s.waits.mu.Unlock()
	if ok && now.Sub(cached.at) < waitLimitTTL {
		return cached.limit
	}
	limit := s.readBudgets(name).WaitLimit()
	s.waits.mu.Lock()
	if s.waits.byProject == nil {
		s.waits.byProject = map[string]waitLimitAt{}
	}
	s.waits.byProject[name] = waitLimitAt{limit: limit, at: now}
	s.waits.mu.Unlock()
	return limit
}

func (s *Server) readBudgets(name string) project.Budgets {
	cp, found, err := s.Home.FindProjectByName(name)
	if err != nil {
		return project.Budgets{}
	}
	if s.Cloud != nil {
		if cfg, ok, err := s.Cloud.ReadProjectConfig(s.Home, name, cp.Repository, ""); err == nil && ok {
			return cfg.Preferences.Budgets
		}
		return project.Budgets{}
	}
	if !found || cp.RepoDir == "" {
		return project.Budgets{}
	}
	if _, prefs, err := project.LoadRepo(cp.RepoDir); err == nil {
		return prefs.Budgets
	}
	return project.Budgets{}
}

func (s *Server) staleLine(name string, updated int64) string {
	limit := s.waitLimit(name)
	if !rollup.WaitPaused(true, updated, s.clock(), limit) {
		return ""
	}
	return rollup.PausedNow(limit)
}

func (s *Server) entryPause(name string, e *homeReqEntry, inbox bool, active func() bool) string {
	line := s.staleLine(name, e.updated)
	if line == "" || !(inbox || rollup.WaitsOnPerson(e.state, e.tasks, false)) || (active != nil && active()) {
		return ""
	}
	return line
}

func (c controlView) halted() bool {
	return c.Working || c.Job != "" || c.Paused != nil || c.Stopped != nil
}

func (s *Server) pauseOfLog(id, name, state string, events []record.Event) string {
	var updated int64
	if n := len(events); n > 0 {
		updated = int64(events[n-1].TS)
	}
	line := s.staleLine(name, updated)
	if line == "" {
		s.waits.paused.Delete(id)
		return ""
	}
	tasks := rollup.TasksFromEvents(events)
	if !(rollup.WaitsOnPerson(state, tasks, false) || s.waitsForSignOff(id, tasks, events)) || s.controlOf(id).halted() {
		s.waits.paused.Delete(id)
		return ""
	}
	s.waits.paused.Store(id, s.waitLimit(name))
	return line
}

func (s *Server) waitsForSignOff(id string, tasks []rollup.Task, events []record.Event) bool {
	if !slices.ContainsFunc(tasks, func(t rollup.Task) bool { return t.State == rollup.StateOnTest }) ||
		slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == record.EvDelivered }) {
		return false
	}
	g, carried, _, err := s.gateOf(context.Background(), id)
	return err == nil && signOffPending(gateEntry{gate: g, carried: carried}, id)
}
