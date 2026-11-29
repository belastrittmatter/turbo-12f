package project

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func init() {
	// After the context-state step (OrderConversations+10), whose documents are one of the sources.
	importer.Register("conversation-projects", importer.OrderConversations+20, importConversationProjects)
}

// importConversationProjects fills conversations.project where the conversations step could not: it resolves a
// request's project exactly as the UI does (access.ProjectOf): the repository of its last project-bound event
// through NameAt, then the connected project at that directory, then the project of its context state.
func importConversationProjects(ctx context.Context, e *importer.Env) error {
	res, err := e.DB.Query(ctx, `SELECT request_id FROM conversations WHERE project = '' ORDER BY request_id`)
	if err != nil {
		return err
	}
	ids, err := db.Collect(res, func(r db.Row) (string, error) {
		var id string
		return id, r.Scan(&id)
	})
	if err != nil {
		return err
	}
	h := record.Home{DB: e.DB, Dir: e.Home}
	connected, _ := h.ConnectedProjects()
	var stmts []db.Stmt
	for _, id := range ids {
		events, err := h.Events(id)
		if err != nil {
			e.Warnf("request %s: %v", id, err)
			continue
		}
		name, err := requestProject(ctx, h, id, events, connected)
		if err != nil {
			e.Warnf("request %s: no project: %v", id, err)
			continue
		}
		if name != "" {
			stmts = append(stmts, db.Idem(`UPDATE conversations SET project = $2 WHERE request_id = $1 AND project = ''`, id, name))
		}
	}
	e.Count("conversation projects", len(stmts))
	return e.Exec(ctx, stmts...)
}

func requestProject(ctx context.Context, h record.Home, req string, events []record.Event, connected []record.ConnectedProject) (string, error) {
	repo := ""
	for _, ev := range events {
		if ev.Type == record.EvProjectBound {
			repo, _ = ev.Detail["repo"].(string)
		}
	}
	state := func() string {
		doc, err := h.DB.GetDoc(ctx, "context-state", req)
		if err != nil {
			return ""
		}
		var st struct {
			Project *struct {
				Name string `json:"name"`
			} `json:"project"`
		}
		if doc.Decode(&st) != nil || st.Project == nil {
			return ""
		}
		return st.Project.Name
	}
	if repo == "" {
		return state(), nil
	}
	name, err := NameAt(repo)
	if err == nil {
		return name, nil
	}
	clean := filepath.Clean(repo)
	for _, cp := range connected {
		if cp.Name != "" && cp.RepoDir != "" && filepath.Clean(cp.RepoDir) == clean {
			return cp.Name, nil
		}
	}
	if n := state(); n != "" {
		return n, nil
	}
	return "", errors.Join(err)
}
