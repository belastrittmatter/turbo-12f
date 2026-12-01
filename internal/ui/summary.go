package ui

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/huyle-gradion/turbo-12f/internal/project"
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

// gateOf is releaseGateFor for the pages a conversation polls (overview and conversation). The gate reads every
// conversation's log, the release ledger and the staging tree, so a process that starts cold would read them all to
// answer one page. The gate is kept, in memory and as a stored summary, under a stamp of everything it was computed
// from, and computed again only when the stamp changes. A stamp that cannot be had (a repository that is not on this
// machine's disk) means no keeping.
func (s *Server) gateOf(ctx context.Context, id string) (release.GateResult, []release.Carried, release.Bound, error) {
	stamp, key, b := s.pageGateStamp(id)
	if stamp == "" {
		return s.releaseGateFor(ctx, id)
	}
	if e, ok := s.gates.get(key, stamp); ok {
		return e.gate, e.carried, b, nil
	}
	if raw, ok, err := s.state().Summary(ctx, gateSummaryKey(key)); err == nil && ok {
		if e, ok := s.savedGate(map[string]json.RawMessage{gateSummaryKey(key): raw}, key, stamp); ok {
			s.gates.put(key, stamp, e)
			return e.gate, e.carried, b, nil
		}
	}
	g, carried, b, err := s.releaseGateFor(ctx, id)
	if err == nil {
		e := gateEntry{gate: g, carried: carried}
		s.gates.put(key, stamp, e)
		s.saveGate(key, stamp, e)
	}
	return g, carried, b, err
}

// pageGateStamp is the stamp, the key and the binding of the gate of conversation id; the stamp is "" when the gate
// is not to be kept.
func (s *Server) pageGateStamp(id string) (stamp, key string, b release.Bound) {
	if !s.summaryOn() {
		return "", "", b
	}
	var ok bool
	if s.Cloud != nil {
		if b, ok = s.cloudBound(id); !ok {
			return "", "", b
		}
	} else {
		var err error
		if b, err = release.BoundOf(s.Home, id); err != nil {
			return "", "", b
		}
	}
	convs, err := s.state().Conversations(s.ctx())
	if err != nil {
		return "", "", b
	}
	ledger, convsSum := s.ledgerStamp(), convsStamp(convs)
	key = "page:" + cmp.Or(b.Repo, b.GitHub, "req:"+id)
	if s.Cloud == nil {
		return s.gateStamp(ledger, convsSum, b.Repo), key, b
	}
	tree, err := s.Cloud.StagingTree(s.ctx(), s.Home, b.Project.Name, b.GitHub, cmp.Or(b.Project.Branches.Staging, project.DefaultStagingBranch))
	if err != nil || tree == "" || ledger == "" {
		return "", "", b
	}
	return fmt.Sprintf("cloud|%s|%s|%s|%s", ledger, convsSum, b.Project.Name, tree), key, b
}

// qualityOf is the conversation's quality, from the stored facts of the conversations that share its repository
// (rollup.QualityCached) unless stored summaries are off.
func (s *Server) qualityOf(id string) (rollup.Quality, error) {
	if !s.summaryOn() {
		return rollup.QualityOf(s.Home, id)
	}
	return rollup.QualityCached(s.Home, id, s.summaryBuild())
}

// progressOf, graphOf and briefOf are the rollups the polled pages show, kept as stored values while the conversation's
// log has not moved (rollup.derived) unless stored summaries are off.
func (s *Server) progressOf(id string) (rollup.Progress, error) {
	if !s.summaryOn() {
		return rollup.ProgressOf(s.Home, id)
	}
	return rollup.ProgressCached(s.Home, id, s.summaryBuild())
}

func (s *Server) graphOf(id string, detailed bool) (rollup.FlowGraph, error) {
	if !s.summaryOn() {
		return rollup.GraphOf(s.Home, id, detailed)
	}
	return rollup.GraphCached(s.Home, id, detailed, s.summaryBuild())
}

func (s *Server) briefOf(id string, q rollup.Quality) (rollup.BriefGlance, error) {
	if !s.summaryOn() {
		b, err := rollup.BriefWithQuality(s.Home, id, q)
		return rollup.BriefGlance{Outcomes: b.Outcomes, Authorship: b.Authorship, Warnings: b.Warnings, Slop: b.Focus.Slop}, err
	}
	return rollup.BriefGlanceCached(s.Home, id, q, s.summaryBuild())
}
