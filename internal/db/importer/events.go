package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Stream names: one hash chain per request and per run.
func RequestStream(id string) string { return "request:" + id }
func RunStream(id string) string     { return "run:" + id }

// RequestGenesis is the prev hash of a request log's first event (internal/record).
func RequestGenesis(request string) string {
	return store.SHA256([]byte("t12-request-genesis:" + request))
}

// RunGenesis is the prev hash of a run log's first event (internal/model.GenesisPrev).
func RunGenesis(task string) string { return store.SHA256([]byte("t12-genesis:" + task)) }

var idPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// runNamePattern also takes the archive name of a superseded run: <task>.superseded-<unix>.
var runNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*(\.superseded-[0-9]+)?$`)

func importEvents(ctx context.Context, e *Env) error {
	var errs []string
	requests, err := e.ReadDir("requests")
	if err != nil {
		return err
	}
	for _, d := range requests {
		if !d.IsDir() || !idPattern.MatchString(d.Name()) {
			continue
		}
		id := d.Name()
		if err := e.ImportEvents(ctx, RequestStream(id), RequestGenesis(id), "requests/"+id+"/events.jsonl"); err != nil {
			errs = append(errs, err.Error())
		}
	}
	runs, err := e.ReadDir("runs")
	if err != nil {
		return err
	}
	for _, f := range runs {
		name, ok := strings.CutSuffix(f.Name(), ".events.jsonl")
		if !ok || f.IsDir() || !runNamePattern.MatchString(name) {
			continue
		}
		rel := "runs/" + f.Name()
		task, err := e.runTaskID(rel, name)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		if err := e.ImportEvents(ctx, RunStream(name), RunGenesis(task), rel); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%d event logs were not imported:\n  %s", len(errs), strings.Join(errs, "\n  "))
	}
	return nil
}

// runTaskID is the task a run log chains on: its first event's task_id (an archived log has a different file name).
func (e *Env) runTaskID(rel, fallback string) (string, error) {
	lines, err := e.ReadLines(rel)
	if err != nil || len(lines) == 0 {
		return fallback, err
	}
	var first struct {
		Task string `json:"task_id"`
	}
	if err := json.Unmarshal(lines[0], &first); err != nil {
		return "", fmt.Errorf("%s: first line is not JSON: %v", rel, err)
	}
	if first.Task == "" {
		return fallback, nil
	}
	return first.Task, nil
}

// ImportEvents verifies the hash-chained log at rel (relative to the home) and copies it into events as stream,
// byte for byte. Re-running imports only the events the database does not have yet; a database whose events differ
// from the file, or hold more than it, is refused rather than overwritten. A log whose chain does not verify is
// not imported at all.
func (e *Env) ImportEvents(ctx context.Context, stream, genesis, rel string) error {
	lines, err := e.ReadLines(rel)
	if err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	if len(lines) == 0 {
		return nil
	}
	rows := make([]db.EventRow, len(lines))
	for i, line := range lines {
		var in struct {
			Seq  int64  `json:"seq"`
			Prev string `json:"prev"`
			Hash string `json:"hash"`
		}
		if err := json.Unmarshal(line, &in); err != nil {
			return fmt.Errorf("%s line %d: %v", rel, i+1, err)
		}
		rows[i] = db.EventRow{Seq: in.Seq, Prev: in.Prev, Hash: in.Hash, Line: line}
	}
	if problems := db.VerifyChain(rows, genesis); len(problems) > 0 {
		return fmt.Errorf("%s fails chain verification, not imported: %s", rel, strings.Join(problems, "; "))
	}
	head, err := e.DB.EventHead(ctx, stream)
	if err != nil {
		return err
	}
	if head.Seq > int64(len(rows)) {
		return fmt.Errorf("%s: the database already has %d events of %s, the file only %d; refusing to overwrite", rel, head.Seq, stream, len(rows))
	}
	if head.Seq > 0 {
		have, err := e.DB.ReadEvents(ctx, stream, 0, int(head.Seq))
		if err != nil {
			return err
		}
		for i, h := range have {
			if h.Hash != rows[i].Hash || !bytes.Equal(h.Line, rows[i].Line) {
				return fmt.Errorf("%s: event %d of %s differs from the database's; the two histories diverged", rel, h.Seq, stream)
			}
		}
	}
	fresh := rows[head.Seq:]
	e.Count("events", len(fresh))
	if len(fresh) > 0 {
		e.Count("logs", 1)
	}
	const batchBytes = 4 << 20
	var stmts []db.Stmt
	size := 0
	flush := func() error {
		err := e.Exec(ctx, stmts...)
		stmts, size = nil, 0
		return err
	}
	for _, r := range fresh {
		stmts = append(stmts, db.Idem(`
INSERT INTO events (stream, seq, prev_hash, hash, line, doc)
VALUES ($1, $2, $3, $4, $5::bytea, convert_from($5::bytea, 'UTF8')::jsonb)
ON CONFLICT (stream, seq) DO NOTHING`, stream, r.Seq, r.Prev, r.Hash, r.Line))
		if size += len(r.Line); size >= batchBytes {
			if err := flush(); err != nil {
				return fmt.Errorf("%s: %w", rel, err)
			}
		}
	}
	if err := flush(); err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	return nil
}
