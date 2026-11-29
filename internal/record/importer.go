package record

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() {
	importer.Register("projects", importer.OrderProjects, importProjects)
	importer.Register("conversations", importer.OrderConversations, importConversations)
}

// importProjects loads the project registry: projects.json, plus the entries of the older products.json that it
// lacks (a home that was never started after the project rename has only the old file, or both).
func importProjects(ctx context.Context, e *importer.Env) error {
	var current, legacy []ConnectedProject
	if _, err := e.ReadJSON("projects.json", &current); err != nil {
		return err
	}
	if _, err := e.ReadJSON("products.json", &legacy); err != nil {
		return err
	}
	seenName, seenRepo := map[string]bool{}, map[string]bool{}
	for _, p := range current {
		seenName[p.Name], seenRepo[strings.ToLower(p.Repository)] = true, true
	}
	for _, p := range legacy {
		if seenName[p.Name] || (p.Repository != "" && seenRepo[strings.ToLower(p.Repository)]) {
			continue
		}
		current = append(current, p)
	}
	var stmts []db.Stmt
	for _, p := range current {
		if p.Name == "" {
			e.Warnf("a project without a name was left out")
			continue
		}
		stmts = append(stmts, ProjectUpsert(p))
	}
	e.Count("projects", len(stmts))
	return e.Exec(ctx, stmts...)
}

// importConversations makes one conversation row per request folder (its last_seq and times from the log), the
// structured copies of its role reports and decisions, and the decisions made outside any request.
func importConversations(ctx context.Context, e *importer.Env) error {
	byDir := map[string]string{}
	if res, err := e.DB.Query(ctx, `SELECT repo_dir, name FROM projects WHERE repo_dir <> ''`); err == nil {
		_ = res.Each(func(r db.Row) error {
			var dir, name string
			if err := r.Scan(&dir, &name); err != nil {
				return err
			}
			byDir[filepath.Clean(dir)] = name
			return nil
		})
	}
	dirs, err := e.ReadDir("requests")
	if err != nil {
		return err
	}
	var errs []string
	for _, d := range dirs {
		if !d.IsDir() || !idPattern.MatchString(d.Name()) {
			continue
		}
		if err := importConversation(ctx, e, d.Name(), byDir); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if err := importHomeDecisions(ctx, e); err != nil {
		errs = append(errs, err.Error())
	}
	if len(errs) > 0 {
		return fmt.Errorf("%d request folders were not imported:\n  %s", len(errs), strings.Join(errs, "\n  "))
	}
	return nil
}

func importConversation(ctx context.Context, e *importer.Env, req string, byDir map[string]string) error {
	dir := "requests/" + req
	lines, err := e.ReadLines(dir + "/events.jsonl")
	if err != nil {
		return err
	}
	var first, last Event
	if len(lines) > 0 {
		if err := json.Unmarshal(lines[0], &first); err != nil {
			return fmt.Errorf("%s: first event: %v", dir, err)
		}
		if err := json.Unmarshal(lines[len(lines)-1], &last); err != nil {
			return fmt.Errorf("%s: last event: %v", dir, err)
		}
		first, last = legacyEvent(first), legacyEvent(last)
	}
	str := func(k string) string { s, _ := first.Detail[k].(string); return s }
	projectName := str("project")
	if projectName == "" {
		projectName = conversationProject(e, req, lines, byDir)
	}
	var createdAt, lastAt any
	if first.TS > 0 {
		createdAt = unixTime(first.TS)
	}
	if last.TS > 0 {
		lastAt = unixTime(last.TS)
	}
	e.Count("conversations", 1)
	stmts := []db.Stmt{db.Idem(`
INSERT INTO conversations (request_id, project, team, created_by, created_at, title, last_seq, last_event_at)
VALUES ($1, $2, $3, $4, COALESCE($5::timestamptz, now()), $6, $7, $8::timestamptz)
ON CONFLICT (request_id) DO UPDATE SET
  project = CASE WHEN conversations.project = '' THEN EXCLUDED.project ELSE conversations.project END,
  title = CASE WHEN conversations.title = '' THEN EXCLUDED.title ELSE conversations.title END,
  last_seq = GREATEST(conversations.last_seq, EXCLUDED.last_seq),
  last_event_at = COALESCE(EXCLUDED.last_event_at, conversations.last_event_at)`,
		req, projectName, str("team"), str("created_by"), createdAt, str("title"), int64(len(lines)), lastAt)}

	reports, err := e.ReadDir(dir + "/reports")
	if err != nil {
		return err
	}
	for _, f := range reports {
		var r RoleReport
		data, err := e.ReadFile(dir + "/reports/" + f.Name())
		if err != nil || f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		if err := json.Unmarshal(data, &r); err != nil {
			e.Warnf("%s/reports/%s is not a role report, left out of role_reports: %v", dir, f.Name(), err)
			continue
		}
		if r.Request == "" {
			r.Request = req
		}
		stmts = append(stmts, ReportInsert(f.Name(), r, data))
		e.Count("role reports", 1)
	}
	decisions, err := e.ReadDir(dir + "/decisions")
	if err != nil {
		return err
	}
	for _, f := range decisions {
		stmt, ok, err := decisionStmt(e, req, dir+"/decisions/"+f.Name(), f)
		if err != nil {
			return err
		}
		if ok {
			stmts = append(stmts, stmt)
			e.Count("decisions", 1)
		}
	}
	return e.Exec(ctx, stmts...)
}

// importHomeDecisions loads decisions/<id>.json of the home, the ones `t12 config` wrote outside any request.
func importHomeDecisions(ctx context.Context, e *importer.Env) error {
	files, err := e.ReadDir("decisions")
	if err != nil {
		return err
	}
	var stmts []db.Stmt
	for _, f := range files {
		stmt, ok, err := decisionStmt(e, "", "decisions/"+f.Name(), f)
		if err != nil {
			return err
		}
		if ok {
			stmts = append(stmts, stmt)
			e.Count("decisions", 1)
		}
	}
	return e.Exec(ctx, stmts...)
}

func decisionStmt(e *importer.Env, scope, rel string, f fs.DirEntry) (db.Stmt, bool, error) {
	if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
		return db.Stmt{}, false, nil
	}
	data, err := e.ReadFile(rel)
	if errors.Is(err, fs.ErrNotExist) {
		return db.Stmt{}, false, nil
	}
	if err != nil {
		return db.Stmt{}, false, err
	}
	var d Decision
	if err := json.Unmarshal(data, &d); err != nil {
		e.Warnf("%s is not a decision, left out: %v", rel, err)
		return db.Stmt{}, false, nil
	}
	if d.ID == "" {
		d.ID = strings.TrimSuffix(path.Base(rel), ".json")
	}
	if d.Time.IsZero() {
		d.Time = time.Now().UTC()
	}
	return DecisionInsert(scope, d, data), true, nil
}

func unixTime(ts float64) time.Time {
	return time.UnixMicro(int64(ts * 1e6)).UTC()
}

// conversationProject is the project a request belongs to, from the sources the UI reads: the repository its last
// project-bound event names (matched to a connected project by directory), else the project of its context state.
func conversationProject(e *importer.Env, req string, lines [][]byte, byDir map[string]string) string {
	repo := ""
	for _, line := range lines {
		var ev Event
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		if ev = legacyEvent(ev); ev.Type == EvProjectBound {
			repo, _ = ev.Detail["repo"].(string)
		}
	}
	if name := byDir[filepath.Clean(repo)]; repo != "" && name != "" {
		return name
	}
	var state struct {
		Project *struct {
			Name string `json:"name"`
		} `json:"project"`
		Product *struct {
			Name string `json:"name"`
		} `json:"product"`
	}
	if found, err := e.ReadJSON("requests/"+req+"/context/state.json", &state); err == nil && found {
		if state.Project != nil && state.Project.Name != "" {
			return state.Project.Name
		}
		if state.Product != nil {
			return state.Product.Name
		}
	}
	return ""
}
