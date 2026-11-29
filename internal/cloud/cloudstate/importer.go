package cloudstate

import (
	"context"
	"encoding/json"
	"path"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func jsonValid(data []byte) bool { return json.Valid(data) }

func init() { importer.Register("cloud", importer.OrderCloud, importCloud) }

// importCloud loads cloud/jobs/*.json, cloud/tasks/*.json (with their -images folders) and
// projects/<slug>/{config,preferences,meta}.json of an old home.
func importCloud(ctx context.Context, e *importer.Env) error {
	if err := importJobs(ctx, e); err != nil {
		return err
	}
	if err := importTasks(ctx, e); err != nil {
		return err
	}
	return importSnapshots(ctx, e)
}

func importJobs(ctx context.Context, e *importer.Env) error {
	entries, err := e.ReadDir("cloud/jobs")
	if err != nil {
		return err
	}
	var stmts []db.Stmt
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		var rec JobRecord
		if found, err := e.ReadJSON("cloud/jobs/"+ent.Name(), &rec); err != nil || !found {
			if err != nil {
				return err
			}
			continue
		}
		if strings.TrimSpace(rec.Key) == "" {
			e.Warnf("cloud/jobs/%s has no key, left out", ent.Name())
			continue
		}
		stmts = append(stmts, jobStmt(rec))
		e.Count("cloud jobs", 1)
	}
	return e.Exec(ctx, stmts...)
}

// importTasks stores each queued task under the key it was named after; the images of a task sit in
// cloud/tasks/<name>-images/NN/<file> and keep that NN/<file> path in the task's file scope.
func importTasks(ctx context.Context, e *importer.Env) error {
	entries, err := e.ReadDir("cloud/tasks")
	if err != nil {
		return err
	}
	var stmts []db.Stmt
	for _, ent := range entries {
		name := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		var task AskTask
		if found, err := e.ReadJSON("cloud/tasks/"+name, &task); err != nil || !found {
			if err != nil {
				return err
			}
			continue
		}
		key := strings.TrimSuffix(name, ".json")
		task.Images = nil
		imgRoot := "cloud/tasks/" + key + "-images"
		subs, err := e.ReadDir(imgRoot)
		if err != nil {
			return err
		}
		for _, sub := range subs {
			if !sub.IsDir() {
				continue
			}
			files, err := e.ReadDir(imgRoot + "/" + sub.Name())
			if err != nil {
				return err
			}
			for _, f := range files {
				if f.IsDir() {
					continue
				}
				data, err := e.ReadFile(imgRoot + "/" + sub.Name() + "/" + f.Name())
				if err != nil {
					return err
				}
				p := path.Join("images", sub.Name(), f.Name())
				if err := e.ImportFile(ctx, imageScope(key), p, data); err != nil {
					return err
				}
				task.Images = append(task.Images, p)
				e.Count("task images", 1)
			}
		}
		stmts = append(stmts, db.Idem(`
INSERT INTO cloud_tasks (path, doc) VALUES ($1, $2::jsonb)
ON CONFLICT (path) DO UPDATE SET doc = EXCLUDED.doc, updated_at = now()`, taskPath(key), task))
		e.Count("cloud tasks", 1)
	}
	return e.Exec(ctx, stmts...)
}

func importSnapshots(ctx context.Context, e *importer.Env) error {
	entries, err := e.ReadDir("projects")
	if err != nil {
		return err
	}
	var stmts []db.Stmt
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		dir := "projects/" + ent.Name() + "/"
		var snap Snapshot
		if data, err := e.ReadFile(dir + "config.json"); err == nil {
			snap.Config = data
		}
		if data, err := e.ReadFile(dir + "preferences.json"); err == nil {
			snap.Preferences = data
		}
		var meta struct {
			StagingTree string `json:"staging_tree"`
		}
		if _, err := e.ReadJSON(dir+"meta.json", &meta); err == nil {
			snap.StagingTree = meta.StagingTree
		}
		if len(snap.Config) == 0 && len(snap.Preferences) == 0 && snap.StagingTree == "" {
			continue
		}
		stmts = append(stmts, db.Idem(snapshotSQL, ent.Name(), nullJSON(snap.Config), nullJSON(snap.Preferences), snap.StagingTree))
		e.Count("project snapshots", 1)
	}
	return e.Exec(ctx, stmts...)
}
