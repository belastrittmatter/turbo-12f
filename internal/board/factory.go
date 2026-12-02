package board

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

const (
	LabelFactory = "t12:factory"
	LabelReady   = "t12:ready"
)

const (
	statusBacklog    = "status:backlog"
	statusInProgress = "status:in-progress"
	statusBlocked    = "status:blocked"
	statusInQC       = "status:in-qc"
	statusInReview   = "status:in-review"
	statusDone       = "status:done"
)

const maxCollectPerSync = 5

// HasLabel reports whether labels holds name. GitHub treats label names case-insensitively, and so does this.
func HasLabel(labels []string, name string) bool {
	return slices.ContainsFunc(labels, func(l string) bool { return strings.EqualFold(strings.TrimSpace(l), name) })
}

func (i Issue) Factory() bool { return HasLabel(i.Labels, LabelFactory) }

func (i Issue) Ready() bool {
	return HasLabel(i.Labels, LabelReady) && i.RequestID == "" && i.Column == Backlog && !i.Factory()
}

var kanbanMarkerRe = regexp.MustCompile(`<!--\s*t12-kanban\s+request:([\w.:-]+?)(?:\s+lane:([\w.:-]+?))?\s*-->`)

func FactoryMarker(body string) (request, lane string) {
	m := kanbanMarkerRe.FindStringSubmatch(body)
	if m == nil {
		return "", ""
	}
	return m[1], m[2]
}

func DisplayBody(body string) string {
	return strings.TrimSpace(kanbanMarkerRe.ReplaceAllString(body, ""))
}

func keepMarker(old, edited string) string {
	m := kanbanMarkerRe.FindString(old)
	if m == "" || kanbanMarkerRe.MatchString(edited) {
		return edited
	}
	if strings.TrimSpace(edited) == "" {
		return m
	}
	return strings.TrimRight(edited, "\n") + "\n\n" + m
}

func statusColumn(labels []string) (Column, bool) {
	best, found := Backlog, false
	for _, l := range labels {
		var col Column
		switch strings.ToLower(strings.TrimSpace(l)) {
		case statusBacklog:
			col = Backlog
		case statusInProgress, statusBlocked:
			col = Implement
		case statusInQC, statusInReview:
			col = Verify
		case statusDone:
			col = Done
		default:
			continue
		}
		if !found || slices.Index(Columns, col) > slices.Index(Columns, best) {
			best = col
		}
		found = true
	}
	return best, found
}

func factoryColumn(state string, labels []string, cur Column) Column {
	if state == "closed" {
		return Done
	}
	if col, ok := statusColumn(labels); ok {
		return col
	}
	if cur == "" || cur == Done {
		return Backlog
	}
	return cur
}

func (s *Service) linkRequest(ctx context.Context, p Project, iss Issue, body string) {
	req, lane := FactoryMarker(body)
	if req == "" || iss.RequestID != "" {
		return
	}
	if err := s.Store.SetRequest(ctx, iss.ID, req); err != nil {
		return
	}
	s.audit(ctx, p, Audit{By: "sync", Action: "request-linked", Issue: iss.ID, Number: iss.Number, Detail: map[string]any{"request": req, "lane": lane}})
}

func withoutLabel(labels []string, name string) []string {
	out := make([]string, 0, len(labels))
	for _, l := range labels {
		if !strings.EqualFold(strings.TrimSpace(l), name) {
			out = append(out, l)
		}
	}
	return out
}

type collectResult int

const (
	collectNone collectResult = iota
	collectStarted
	collectWaiting
)

func (s *Service) collectReady(ctx context.Context, p Project, actor Actor, iss Issue, res *SyncResult) collectResult {
	if !iss.Ready() || !s.enabled(ctx, p, AutoReady) {
		return collectNone
	}
	if s.Factory == nil {
		res.Warnings = append(res.Warnings, "Ready tasks need the factory, which is not connected to the board.")
		return collectNone
	}
	if !actor.CanRun {
		return collectWaiting
	}
	note, err := s.startConversation(ctx, p, actor, &iss, "ready")
	if err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("The factory could not collect #%d: %v", iss.Number, err))
		return collectNone
	}
	now := s.now()
	next := Content{Title: iss.Title, Body: iss.Body, Labels: withoutLabel(iss.Labels, LabelReady), Assignee: iss.Assignee, PRURL: iss.PRURL}
	if err := s.Store.SetContent(ctx, iss.ID, next, now); err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("Collected #%d, but could not take its ready mark off: %v", iss.Number, err))
	}
	s.audit(ctx, p, Audit{At: now, By: actor.Email, Action: "collected", Issue: iss.ID, Number: iss.Number, Detail: map[string]any{"request": iss.RequestID}})
	s.noteRun(ctx, p, AutoReady, fmt.Sprintf("Collected #%d", iss.Number))
	res.Notes = append(res.Notes, note)
	if fresh, err := s.Store.Get(ctx, p.Name, iss.ID); err == nil {
		out := Outcome{Issue: fresh}
		if err := s.push(ctx, p, &out); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("Could not take the ready mark off GitHub issue of #%d: %v", iss.Number, err))
		}
	}
	return collectStarted
}

func (s *Service) dropReady(ctx context.Context, p Project, iss Issue, res *SyncResult) {
	next := Content{Title: iss.Title, Body: iss.Body, Labels: withoutLabel(iss.Labels, LabelReady), Assignee: iss.Assignee, PRURL: iss.PRURL}
	if err := s.Store.SetContent(ctx, iss.ID, next, s.now()); err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("Could not take the ready mark off #%d: %v", iss.Number, err))
		return
	}
	if fresh, err := s.Store.Get(ctx, p.Name, iss.ID); err == nil {
		out := Outcome{Issue: fresh}
		if err := s.push(ctx, p, &out); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("Could not take the ready mark off #%d on GitHub: %v", iss.Number, err))
		}
	}
}

func (s *Service) settleReady(ctx context.Context, p Project, actor Actor, iss Issue, res *SyncResult) collectResult {
	switch {
	case iss.Ready():
		return s.collectReady(ctx, p, actor, iss, res)
	case iss.RequestID != "" && !iss.Factory() && HasLabel(iss.Labels, LabelReady):
		s.dropReady(ctx, p, iss, res)
	}
	return collectNone
}

func waitingNote(n int) string {
	if n == 1 {
		return "1 ready task waits for an Editor of the project to collect it."
	}
	return fmt.Sprintf("%d ready tasks wait for an Editor of the project to collect them.", n)
}

func (s *Service) MarkReady(ctx context.Context, p Project, actor Actor, id string, ready bool) (Outcome, error) {
	if !actor.CanRun {
		return Outcome{}, invalid("only an Editor of the project hands a task to the factory")
	}
	var out Outcome
	run := func(ctx context.Context) error {
		iss, err := s.Store.Get(ctx, p.Name, id)
		if err != nil {
			return err
		}
		switch {
		case iss.Factory():
			return invalid("the factory opened this task, so it is already the factory's")
		case iss.RequestID != "":
			return invalid("the factory already has a conversation for this task")
		case iss.Column != Backlog:
			return invalid("only a task in Backlog is handed to the factory")
		}
		out = Outcome{Issue: iss}
		if ready != HasLabel(iss.Labels, LabelReady) {
			labels := withoutLabel(iss.Labels, LabelReady)
			if ready {
				labels = append(labels, LabelReady)
			}
			now := s.now()
			next := Content{Title: iss.Title, Body: iss.Body, Labels: labels, Assignee: iss.Assignee, PRURL: iss.PRURL}
			if err := s.Store.SetContent(ctx, id, next, now); err != nil {
				return err
			}
			action := "marked-ready"
			if !ready {
				action = "unmarked-ready"
			}
			s.audit(ctx, p, Audit{At: now, By: actor.Email, Action: action, Issue: id, Number: iss.Number})
			if out, err = s.refresh(ctx, p, out); err != nil {
				return err
			}
			if err := s.push(ctx, p, &out); err != nil {
				out.Warnings = append(out.Warnings, "The mark is saved, but GitHub did not take it yet: "+err.Error())
			}
			if out, err = s.refresh(ctx, p, out); err != nil {
				return err
			}
		}
		if !ready {
			return nil
		}
		if !s.enabled(ctx, p, AutoReady) {
			out.Notes = append(out.Notes, "The task is marked ready. Collecting ready tasks is switched off for this project.")
			return nil
		}
		var res SyncResult
		s.collectReady(ctx, p, actor, out.Issue, &res)
		out.Notes = append(out.Notes, res.Notes...)
		out.Warnings = append(out.Warnings, res.Warnings...)
		out, err = s.refresh(ctx, p, out)
		return err
	}
	err := s.Store.db.WithLease(ctx, "board-sync:"+p.Name, 3*time.Minute, true, func(ctx context.Context, _ *db.Lease) error { return run(ctx) })
	return out, err
}
