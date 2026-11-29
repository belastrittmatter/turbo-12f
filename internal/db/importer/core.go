package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// FileScope names the namespace of a folder's files in table files.
func RequestScope(id string) string { return "request:" + id }
func RunScope(id string) string     { return "run:" + id }

// ImportTree copies every regular file under dir (relative to the home) into blobs and files as scope, with paths
// relative to dir and '/' separators. skip, if given, names files (relative to dir) to leave out. A symlink is
// skipped with a warning. Re-importing an unchanged file changes nothing.
func (e *Env) ImportTree(ctx context.Context, scope, dir string, skip func(rel string) bool) error {
	root := e.Path(dir)
	if _, err := os.Lstat(root); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if skip != nil && skip(rel) {
			return nil
		}
		if !d.Type().IsRegular() {
			e.Warnf("%s/%s is not a regular file, skipped", dir, rel)
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return e.ImportFile(ctx, scope, rel, data)
	})
}

// ImportFile stores data as a blob and points scope/path at it. The file's revision grows only if its content changed.
func (e *Env) ImportFile(ctx context.Context, scope, path string, data []byte) error {
	e.Count("files", 1)
	e.Count("bytes", len(data))
	if e.DryRun {
		return nil
	}
	sum, err := e.DB.PutBlob(ctx, data)
	if err != nil {
		return fmt.Errorf("%s %s: %w", scope, path, err)
	}
	return e.Exec(ctx, db.Idem(`
INSERT INTO files (scope, path, sha256, bytes) VALUES ($1, $2, $3, $4)
ON CONFLICT (scope, path) DO UPDATE SET sha256 = EXCLUDED.sha256, bytes = EXCLUDED.bytes, rev = files.rev + 1, updated_at = now()
WHERE files.sha256 <> EXCLUDED.sha256`, scope, path, sum, int64(len(data))))
}

func importFiles(ctx context.Context, e *Env) error {
	requests, err := e.ReadDir("requests")
	if err != nil {
		return err
	}
	var errs []string
	for _, d := range requests {
		if !d.IsDir() || !idPattern.MatchString(d.Name()) {
			continue
		}
		err := e.ImportTree(ctx, RequestScope(d.Name()), "requests/"+d.Name(), func(rel string) bool {
			return rel == "events.jsonl" || strings.HasSuffix(rel, ".lock")
		})
		if err != nil {
			errs = append(errs, err.Error())
		}
	}
	evidence, err := e.ReadDir("evidence")
	if err != nil {
		return err
	}
	for _, d := range evidence {
		if !d.IsDir() || !runNamePattern.MatchString(d.Name()) {
			continue
		}
		if err := e.ImportTree(ctx, RunScope(d.Name()), "evidence/"+d.Name(), nil); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%d folders were not imported:\n  %s", len(errs), strings.Join(errs, "\n  "))
	}
	return nil
}

// importRuns loads run records (runs/<id>.json), their lanes (runs/<id>/lanes/<unit>.json) and the home's
// config.json. These are open-ended JSON; the whole document is kept.
func importRuns(ctx context.Context, e *Env) error {
	entries, err := e.ReadDir("runs")
	if err != nil {
		return err
	}
	var errs []string
	for _, f := range entries {
		id, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok || f.IsDir() || !runNamePattern.MatchString(id) {
			continue
		}
		if err := e.importRun(ctx, id); err != nil {
			errs = append(errs, err.Error())
		}
	}
	for _, d := range entries {
		if !d.IsDir() || !runNamePattern.MatchString(d.Name()) {
			continue
		}
		lanes, err := e.ReadDir("runs/" + d.Name() + "/lanes")
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		for _, l := range lanes {
			unit, ok := strings.CutSuffix(l.Name(), ".json")
			if !ok || l.IsDir() {
				continue
			}
			if err := e.importLane(ctx, d.Name(), unit, "runs/"+d.Name()+"/lanes/"+l.Name()); err != nil {
				errs = append(errs, err.Error())
			}
		}
	}
	var cfg any
	if found, err := e.ReadJSON("config.json", &cfg); err != nil {
		errs = append(errs, err.Error())
	} else if found {
		if err := e.putDoc(ctx, "home-config", "", cfg); err != nil {
			errs = append(errs, err.Error())
		}
		e.Count("config", 1)
	}
	if len(errs) > 0 {
		return fmt.Errorf("%d run files were not imported:\n  %s", len(errs), strings.Join(errs, "\n  "))
	}
	return nil
}

func (e *Env) importRun(ctx context.Context, id string) error {
	rel := "runs/" + id + ".json"
	data, err := e.ReadFile(rel)
	if err != nil {
		return err
	}
	var run map[string]any
	if err := store.Decode(data, &run); err != nil || run == nil {
		return fmt.Errorf("%s is not a JSON object", rel)
	}
	version, _ := strconv.Atoi(fmt.Sprint(run["version"]))
	phase, _ := run["phase"].(string)
	project, _ := run["project"].(string)
	e.Count("runs", 1)
	return e.Exec(ctx, db.Idem(`
INSERT INTO runs (id, version, phase, project, doc) VALUES ($1, $2, $3, $4, $5::jsonb)
ON CONFLICT (id) DO UPDATE SET version = EXCLUDED.version, phase = EXCLUDED.phase, project = EXCLUDED.project,
  doc = EXCLUDED.doc, rev = runs.rev + 1, updated_at = now()
WHERE runs.doc IS DISTINCT FROM EXCLUDED.doc`, id, version, phase, project, json.RawMessage(data)))
}

func (e *Env) importLane(ctx context.Context, owner, unit, rel string) error {
	data, err := e.ReadFile(rel)
	if err != nil {
		return err
	}
	var lane map[string]any
	if err := store.Decode(data, &lane); err != nil || lane == nil {
		return fmt.Errorf("%s is not a JSON object", rel)
	}
	e.Count("lanes", 1)
	return e.Exec(ctx, db.Idem(`
INSERT INTO lanes (owner, unit, doc) VALUES ($1, $2, $3::jsonb)
ON CONFLICT (owner, unit) DO UPDATE SET doc = EXCLUDED.doc, rev = lanes.rev + 1, updated_at = now()
WHERE lanes.doc IS DISTINCT FROM EXCLUDED.doc`, owner, unit, json.RawMessage(data)))
}

func (e *Env) putDoc(ctx context.Context, kind, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return e.Exec(ctx, db.Idem(`
INSERT INTO documents (kind, key, doc) VALUES ($1, $2, $3::jsonb)
ON CONFLICT (kind, key) DO UPDATE SET doc = EXCLUDED.doc, rev = documents.rev + 1, updated_at = now()
WHERE documents.doc IS DISTINCT FROM EXCLUDED.doc`, kind, key, json.RawMessage(raw)))
}

// PutDoc upserts the document kind/key from v; the revision grows only if the content changed.
func (e *Env) PutDoc(ctx context.Context, kind, key string, v any) error {
	e.Count(kind, 1)
	return e.putDoc(ctx, kind, key, v)
}

// ImportLog copies the JSON-lines file rel into log_entries as stream. It is idempotent through a marker document:
// a stream already imported from identical bytes is left alone, a half-written import is cleared and redone, and a
// stream that has entries but no marker (written by the live factory) is refused rather than mixed with.
func (e *Env) ImportLog(ctx context.Context, stream, rel string) error {
	data, err := e.ReadFile(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	lines := e.splitLines(rel, data)
	for i, line := range lines {
		if !json.Valid(line) {
			e.Warnf("%s line %d is not JSON, left out", rel, i+1)
			lines[i] = nil
		}
	}
	good := lines[:0]
	for _, l := range lines {
		if l != nil {
			good = append(good, l)
		}
	}
	sum := store.SHA256(data)
	type marker struct {
		SHA256 string `json:"sha256"`
		State  string `json:"state"`
		Lines  int    `json:"lines"`
	}
	const kind = "import-log"
	if m, err := e.DB.GetDoc(ctx, kind, stream); err == nil {
		var have marker
		_ = m.Decode(&have)
		if have.State == "done" && have.SHA256 == sum {
			return nil
		}
	} else if !errors.Is(err, db.ErrNotFound) {
		return err
	} else if existing, err := e.DB.ReadLog(ctx, stream, 0, 1); err != nil {
		return err
	} else if len(existing) > 0 {
		return fmt.Errorf("%s: log %s already has entries the importer did not write; refusing to mix", rel, stream)
	}
	e.Count("log lines", len(good))
	if e.DryRun {
		return nil
	}
	if _, err := e.DB.PutDoc(ctx, kind, stream, marker{SHA256: sum, State: "importing", Lines: len(good)}, db.Any); err != nil {
		return err
	}
	if _, err := e.DB.ExecIdem(ctx, `DELETE FROM log_entries WHERE stream = $1`, stream); err != nil {
		return err
	}
	const batchBytes = 4 << 20
	var stmts []db.Stmt
	size := 0
	flush := func() error {
		if len(stmts) == 0 {
			return nil
		}
		_, err := e.DB.Batch(ctx, stmts...)
		stmts, size = nil, 0
		return err
	}
	for _, line := range good {
		stmts = append(stmts, db.S(`INSERT INTO log_entries (stream, line) VALUES ($1, $2::jsonb)`, stream, json.RawMessage(line)))
		if size += len(line); size >= batchBytes {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := flush(); err != nil {
		return err
	}
	_, err = e.DB.PutDoc(ctx, kind, stream, marker{SHA256: sum, State: "done", Lines: len(good)}, db.Any)
	return err
}
