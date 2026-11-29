package ui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

// The home page keeps what it derives from a conversation's log (its summary) and from the release ledger (a gate) as
// documents, so a server that has just started shows the page without reading every log again. A stored summary is
// used only when its stamp (see uistate.Stamp and gateStamp) is the current one, and only when it was written by the
// same build of the code: a different build may compute the summary differently. Any of them can be deleted
// (uistate.DropSummaries); the pages then build them again.

// summaryVersion changes when the stored shapes change.
const summaryVersion = 2

func (s *Server) summaryBuild() string { return fmt.Sprintf("%d/%s", summaryVersion, s.BuildCommit) }

// summaryOn says whether summaries are stored: always, unless Server.NoSummaryStore opts out (tests of the
// computation itself, or an operator rebuilding them).
func (s *Server) summaryOn() bool { return !s.NoSummaryStore }

// savedSummaries reads the stored summaries, or none when they are off or cannot be read.
func (s *Server) savedSummaries() map[string]json.RawMessage {
	if !s.summaryOn() {
		return nil
	}
	saved, err := s.state().Summaries(s.ctx())
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: stored summaries: %v\n", err)
		return nil
	}
	return saved
}

func (s *Server) saveSummary(key string, v any) {
	if !s.summaryOn() {
		return
	}
	go func() {
		if err := s.state().SaveSummary(s.ctx(), key, v); err != nil {
			fmt.Fprintf(s.Log, "t12 ui: store summary %s: %v\n", key, err)
		}
	}()
}

// entryDoc is the stored form of a conversation's summary.
type entryDoc struct {
	Build        string          `json:"build"`
	Stamp        uistate.Stamp   `json:"stamp"`
	Title        string          `json:"title"`
	FullTitle    string          `json:"fullTitle"`
	Now          string          `json:"now"`
	Source       *sourceView     `json:"source,omitempty"`
	Sources      []sourceView    `json:"sources,omitempty"`
	Repository   *repositoryView `json:"repository,omitempty"`
	State        string          `json:"state"`
	Opener       string          `json:"opener"`
	BoundRepo    string          `json:"boundRepo"`
	StateProject string          `json:"stateProject"`
	Draft        string          `json:"draft,omitempty"`
	Tasks        []rollup.Task   `json:"tasks"`
	TasksDone    int             `json:"tasksDone"`
	TasksTotal   int             `json:"tasksTotal"`
	Updated      int64           `json:"updated"`
	Delivered    bool            `json:"delivered"`
}

func (s *Server) entryDocOf(e *homeReqEntry) entryDoc {
	return entryDoc{Build: s.summaryBuild(), Stamp: e.stamp, Title: e.title, FullTitle: e.fullTitle, Now: e.now,
		Source: e.source, Sources: e.sources, Repository: e.repository, State: e.state, Opener: e.opener,
		BoundRepo: e.boundRepo, StateProject: e.stateProject, Draft: e.draft, Tasks: e.tasks, TasksDone: e.tasksDone,
		TasksTotal: e.tasksTotal, Updated: e.updated, Delivered: e.delivered}
}

// savedEntry is the stored summary of a conversation, if there is one for exactly the stamp c carries.
func (s *Server) savedEntry(saved map[string]json.RawMessage, c uistate.Conversation) (*homeReqEntry, bool) {
	raw, ok := saved[c.ID]
	if !ok {
		return nil, false
	}
	var d entryDoc
	if json.Unmarshal(raw, &d) != nil || d.Build != s.summaryBuild() || d.Stamp != c.Stamp {
		return nil, false
	}
	return &homeReqEntry{id: c.ID, stamp: d.Stamp, meta: c.Meta, title: d.Title, fullTitle: d.FullTitle, now: d.Now,
		source: d.Source, sources: d.Sources, repository: d.Repository, state: d.State, opener: d.Opener,
		boundRepo: d.BoundRepo, stateProject: d.StateProject, draft: d.Draft, tasks: d.Tasks, tasksDone: d.TasksDone,
		tasksTotal: d.TasksTotal, updated: d.Updated, delivered: d.Delivered}, true
}

// gateDoc is the stored form of a release gate.
type gateDoc struct {
	Build   string             `json:"build"`
	Stamp   string             `json:"stamp"`
	Gate    release.GateResult `json:"gate"`
	Carried []release.Carried  `json:"carried"`
}

func gateSummaryKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return "gate:" + hex.EncodeToString(sum[:8])
}

func (s *Server) savedGate(saved map[string]json.RawMessage, key, stamp string) (gateEntry, bool) {
	raw, ok := saved[gateSummaryKey(key)]
	if !ok {
		return gateEntry{}, false
	}
	var d gateDoc
	if json.Unmarshal(raw, &d) != nil || d.Build != s.summaryBuild() || d.Stamp != stamp {
		return gateEntry{}, false
	}
	return gateEntry{gate: d.Gate, carried: d.Carried}, true
}

func (s *Server) saveGate(key, stamp string, e gateEntry) {
	s.saveSummary(gateSummaryKey(key), gateDoc{Build: s.summaryBuild(), Stamp: stamp, Gate: e.gate, Carried: e.carried})
}
