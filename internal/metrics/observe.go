package metrics

import (
	"context"
	"errors"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// Derive is everything a conversation's events and reports say: its waits and its question and code samples.
// File churn is not here because it reads the project's other conversations; see observeStmts.
func Derive(snap Snapshot) (waits []Wait, samples []Sample) {
	waits = WaitsFromEvents(snap.Conversation, snap.Project, snap.Events)
	samples = append(QuestionSamples(snap.Conversation, snap.Project, snap.Events), CodeSamples(snap)...)
	return waits, samples
}

// ChurnWindowDays is how far back a file counts as re-touched.
const ChurnWindowDays = 7

// observeStmts derives a conversation's rows and adds its file churn: the share of the files it touched that
// another conversation of the same project touched in the ChurnWindowDays before it.
func observeStmts(ctx context.Context, c *db.Client, snap Snapshot) ([]db.Stmt, error) {
	if snap.Project == "" {
		snap.Project = ResolveProject(ctx, c, snap.Conversation)
	}
	waits, samples := Derive(snap)
	if sample, files, ok := touchedFiles(samples); ok {
		if churn, err := fileChurn(ctx, c, snap, sample, files); err == nil && churn != nil {
			samples = append(samples, *churn)
		}
	}
	stmts := make([]db.Stmt, 0, len(waits)+len(samples))
	for _, w := range waits {
		stmts = append(stmts, waitStmt(w))
	}
	for _, s := range samples {
		stmts = append(stmts, sampleStmt(s))
	}
	return stmts, nil
}

func fileChurn(ctx context.Context, c *db.Client, snap Snapshot, touched Sample, files []string) (*Sample, error) {
	project := snap.Project
	if project == "" {
		row, err := c.QueryRow(ctx, `SELECT project FROM conversations WHERE request_id = $1`, snap.Conversation)
		if errors.Is(err, db.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if err := row.Scan(&project); err != nil {
			return nil, err
		}
	}
	if project == "" {
		return nil, nil
	}
	res, err := c.Query(ctx, `SELECT DISTINCT f
FROM sloppiness_samples s
LEFT JOIN conversations c ON c.request_id = s.conversation_id
CROSS JOIN LATERAL jsonb_array_elements_text(s.dims -> 'files') AS f
WHERE s.metric = $1 AND s.conversation_id <> $2
  AND COALESCE(NULLIF(s.project, ''), NULLIF(c.project, ''), (SELECT doc -> 'project' ->> 'name' FROM documents WHERE kind = 'context-state' AND key = s.conversation_id), '') = $3
  AND s.observed_at <= $4 AND s.observed_at >= $4::timestamptz - make_interval(days => $5)`,
		CodeFilesTouched, snap.Conversation, project, touched.At, ChurnWindowDays)
	if err != nil {
		return nil, err
	}
	others := map[string]bool{}
	if err := res.Each(func(r db.Row) error {
		var f string
		if err := r.Scan(&f); err != nil {
			return err
		}
		others[f] = true
		return nil
	}); err != nil {
		return nil, err
	}
	again := 0
	for _, f := range files {
		if others[f] {
			again++
		}
	}
	s := touched
	s.Key, s.Metric, s.Unit = "c:"+snap.Conversation+":"+CodeFileChurn, CodeFileChurn, "ratio"
	s.Value = float64(again) / float64(len(files))
	s.Dims = map[string]any{"retouched": again, "touched": len(files), "windowDays": ChurnWindowDays}
	s.Project = project
	return &s, nil
}
