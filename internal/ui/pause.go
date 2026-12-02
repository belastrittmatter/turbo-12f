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

// A conversation that waits on a person for longer than its project's limit (Budgets.WaitHours) is paused: see
// rollup.WaitPaused. It is derived on every read from the log's last event, the clock and the limit, so nothing is
// written to pause it and any new event ends the pause.

// waitLimitTTL is how long a project's limit is kept: it is read from the project's preferences, which are a row in
// the cloud and a file on a self-hosted server, and every page of every conversation of the project asks for it.
const waitLimitTTL = 5 * time.Minute

// pausedPageBucket is how long the version of a paused conversation's page lasts. A paused conversation changes only
// with an event (the version follows those) or with the limit, which is read again every waitLimitTTL.
const pausedPageBucket = time.Hour

type waitLimitAt struct {
	limit time.Duration
	at    time.Time
}

type waitLimits struct {
	mu        sync.Mutex
	byProject map[string]waitLimitAt
	// paused holds, per conversation, the limit it was last built as paused under; the page version reads it.
	paused sync.Map
}

// clock is the time pages are built at; tests set it through the conditional state's clock.
func (s *Server) clock() time.Time {
	if s.cond.now != nil {
		return s.cond.now()
	}
	return time.Now()
}

// waitLimit is how long a conversation of project may wait on a person before it is paused; 0 means never. A
// conversation with no project, or whose preferences cannot be read, gets the default.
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

// readBudgets reads a project's budgets the way every other page reads its preferences (see maxIssues).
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

// staleLine is what a conversation says once its last event (Unix seconds) is older than its project's limit, "" until
// then. It does not know whether the conversation waits on a person: the callers ask that, cheapest check last.
func (s *Server) staleLine(name string, updated int64) string {
	limit := s.waitLimit(name)
	if !rollup.WaitPaused(true, updated, s.clock(), limit) {
		return ""
	}
	return rollup.PausedNow(limit)
}

// entryPause is what a conversation read from its cached summary says while it is paused, "" when it is not. inbox is
// whether the release gate or a part holds an item in the person's inbox for it, which the log's state does not show
// (a sign-off); active says whether somebody is acting on it (see halted) and is asked last.
func (s *Server) entryPause(name string, e *homeReqEntry, inbox bool, active func() bool) string {
	line := s.staleLine(name, e.updated)
	if line == "" || !(inbox || rollup.WaitsOnPerson(e.state, e.tasks, false)) || (active != nil && active()) {
		return ""
	}
	return line
}

// halted reports whether somebody is acting on a conversation: a job runs on it, or a person paused or stopped one,
// which the pages already say in their own words.
func (c controlView) halted() bool {
	return c.Working || c.Job != "" || c.Paused != nil || c.Stopped != nil
}

// pauseOfLog is entryPause for the page of one conversation, which has its log. The release gate is asked only when
// the log does not already say the conversation waits. The pages' version reads which conversations were last built
// as paused.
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

// waitsForSignOff is whether the conversation is on the test site and the release gate holds it for a person's
// sign-off: the one wait the log's states do not show.
func (s *Server) waitsForSignOff(id string, tasks []rollup.Task, events []record.Event) bool {
	if !slices.ContainsFunc(tasks, func(t rollup.Task) bool { return t.State == rollup.StateOnTest }) ||
		slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == record.EvDelivered }) {
		return false
	}
	g, carried, _, err := s.gateOf(context.Background(), id)
	return err == nil && signOffPending(gateEntry{gate: g, carried: carried}, id)
}
