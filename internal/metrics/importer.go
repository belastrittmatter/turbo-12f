package metrics

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() { importer.Register("metrics", importer.OrderMetrics, importMetrics) }

// chunk is how many statements one import transaction carries.
const chunk = 200

// importMetrics replays the event log of every conversation (and every run) that is in the database through the
// derivation the live hook uses, so history has spans, waits and samples too. It reads the database, not the home:
// run it after the events and conversations steps. It is idempotent: every row has the natural key the live
// recording gives it (a session's id within its conversation; a wait by the event that opened it; a sample by
// conversation, lane and metric), so a re-run upserts the same rows. Conversations go in the order they began,
// so the file churn of a later conversation sees the files of the earlier ones.
func importMetrics(ctx context.Context, e *importer.Env) error {
	streams, err := e.DB.Query(ctx, `SELECT stream FROM events WHERE stream LIKE 'request:%' OR stream LIKE 'run:%'
GROUP BY stream ORDER BY min((doc ->> 'ts')::float8), stream`)
	if err != nil {
		return err
	}
	var names []string
	if err := streams.Each(func(r db.Row) error {
		var s string
		if err := r.Scan(&s); err != nil {
			return err
		}
		names = append(names, s)
		return nil
	}); err != nil {
		return err
	}
	for _, stream := range names {
		var err error
		if req, ok := strings.CutPrefix(stream, "request:"); ok {
			err = importConversation(ctx, e, req)
		} else {
			err = importRunSessions(ctx, e, strings.TrimPrefix(stream, "run:"))
		}
		if err != nil {
			return fmt.Errorf("%s: %w", stream, err)
		}
	}
	return nil
}

type eventDoc struct {
	Seq    int            `json:"seq"`
	TS     float64        `json:"ts"`
	Lane   string         `json:"lane"`
	Role   string         `json:"role"`
	Step   string         `json:"step"`
	Type   string         `json:"type"`
	Detail map[string]any `json:"detail"`
}

func readStream(ctx context.Context, c *db.Client, stream string) ([]Event, error) {
	res, err := c.Query(ctx, `SELECT doc FROM events WHERE stream = $1 ORDER BY seq`, stream)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, func(r db.Row) (Event, error) {
		var d eventDoc
		if err := r.Scan(&d); err != nil {
			return Event{}, err
		}
		if d.Type == "product-bound" {
			d.Type = "project-bound"
		}
		return Event{Seq: d.Seq, TS: d.TS, Lane: d.Lane, Role: d.Role, Step: d.Step, Type: d.Type, Detail: d.Detail}, nil
	})
}

// roleReports reads the role reports a conversation's role-report events point at.
func roleReports(ctx context.Context, e *importer.Env, req string, events []Event) []Report {
	var out []Report
	for _, ev := range events {
		if ev.Type != EvRoleReport {
			continue
		}
		ref, _ := ev.Detail["ref"].(map[string]any)
		sha := str(ref["sha256"])
		if sha == "" {
			continue
		}
		data, err := e.DB.GetBlob(ctx, sha)
		if err != nil {
			e.Warnf("%s: role report of event %d is unreadable: %v", req, ev.Seq, err)
			continue
		}
		var r struct {
			Role     string `json:"role"`
			Lane     string `json:"lane"`
			Step     string `json:"step"`
			Verdict  string `json:"verdict"`
			Started  time.Time
			Ended    time.Time
			Checks   []struct{ Name, Status, Detail string }        `json:"checks"`
			Findings []struct{ ID, Severity, Rule, Message string } `json:"findings"`
		}
		if err := json.Unmarshal(data, &r); err != nil {
			e.Warnf("%s: role report of event %d is not JSON: %v", req, ev.Seq, err)
			continue
		}
		rep := Report{Role: r.Role, Lane: r.Lane, Step: r.Step, Verdict: r.Verdict, Started: r.Started, Ended: r.Ended}
		for _, c := range r.Checks {
			rep.Checks = append(rep.Checks, Check{Name: c.Name, Status: c.Status, Detail: c.Detail})
		}
		for _, f := range r.Findings {
			rep.Findings = append(rep.Findings, Finding{ID: f.ID, Severity: f.Severity, Rule: f.Rule, Message: f.Message})
		}
		out = append(out, rep)
	}
	return out
}

func importConversation(ctx context.Context, e *importer.Env, req string) error {
	events, err := readStream(ctx, e.DB, "request:"+req)
	if err != nil {
		return err
	}
	project := ResolveProject(ctx, e.DB, req)
	var spans []Span
	for _, ev := range events {
		if ev.Type != EvSession {
			continue
		}
		if s, ok := SpanFromSession(req, ev.Lane, ev.Role, ev.Step, ev.Detail); ok {
			s.Project = project
			spans = append(spans, s)
		}
	}
	snap := Snapshot{Conversation: req, Project: project, Events: events, Reports: roleReports(ctx, e, req, events)}
	stmts, err := observeStmts(ctx, e.DB, snap)
	if err != nil {
		return err
	}
	for _, s := range spans {
		stmts = append(stmts, spanStmt(s))
	}
	e.Count("conversations", 1)
	e.Count("spans", len(spans))
	e.Count("rows", len(stmts))
	return execChunks(ctx, e, stmts)
}

// importRunSessions records the session events a run's log carries, as spans of the run. A run log written by the
// runner holds none today (its sessions are recorded as they happen), so this is usually a no-op.
func importRunSessions(ctx context.Context, e *importer.Env, run string) error {
	events, err := readStream(ctx, e.DB, "run:"+run)
	if err != nil {
		return err
	}
	var stmts []db.Stmt
	for _, ev := range events {
		if ev.Type != EvSession {
			continue
		}
		s, ok := SpanFromSession("", ev.Lane, ev.Role, ev.Step, ev.Detail)
		if !ok {
			continue
		}
		s.ID, s.Run = "run:"+run+":"+str(ev.Detail["id"]), run
		stmts = append(stmts, spanStmt(s))
	}
	e.Count("spans", len(stmts))
	return execChunks(ctx, e, stmts)
}

func execChunks(ctx context.Context, e *importer.Env, stmts []db.Stmt) error {
	for len(stmts) > 0 {
		n := min(chunk, len(stmts))
		if err := e.Exec(ctx, stmts[:n]...); err != nil {
			return err
		}
		stmts = stmts[n:]
	}
	return nil
}
