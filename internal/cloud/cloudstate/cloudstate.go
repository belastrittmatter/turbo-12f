// Package cloudstate is the cloud build's durable state in Postgres: workflow jobs (cloud_jobs), the queued
// conversation tasks a worker picks up (cloud_tasks and the images that travel with them), and the cache of each
// project's GitHub snapshot (project_snapshots). The Vercel function writes a task and dispatches a workflow; the
// GitHub Actions worker reads the same rows, so the two never disagree about what exists and no state is
// mirrored through a repository.
package cloudstate

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// AskTask is the work a worker does for a conversation turn: the Vercel function writes it, the worker reads it
// and clears it when the turn is done.
type AskTask struct {
	Kind          string             `json:"kind"`
	RequestID     string             `json:"request_id"`
	Text          string             `json:"text,omitempty"`
	Note          string             `json:"note,omitempty"`
	By            string             `json:"by,omitempty"`
	Project       string             `json:"project,omitempty"`
	ProjectType   string             `json:"project_type,omitempty"`
	Repository    string             `json:"repository,omitempty"`
	DefaultBranch string             `json:"default_branch,omitempty"`
	Issues        []ghissue.Issue    `json:"issues,omitempty"`
	MaxIssues     int                `json:"max_issues,omitempty"`
	Images        []string           `json:"images,omitempty"` // file paths in the task's scope, see StageImages
	Agent         *project.RoleModel `json:"agent,omitempty"`
}

// HaltRecord says who paused or stopped a job, and when.
type HaltRecord struct {
	Job string `json:"job"`
	By  string `json:"by"`
	At  int64  `json:"at"`
}

// JobRecord is one workflow-backed job, by slot key (the conversation id for its turns, `run-<id>` for a run).
type JobRecord struct {
	Key        string      `json:"key"`
	RequestID  string      `json:"request_id,omitempty"`
	Action     string      `json:"action"`
	Project    string      `json:"project,omitempty"`
	Repository string      `json:"repository,omitempty"`
	Actor      string      `json:"actor,omitempty"`
	RunID      int64       `json:"run_id,omitempty"`
	Status     string      `json:"status"`
	Conclusion string      `json:"conclusion,omitempty"`
	HTMLURL    string      `json:"html_url,omitempty"`
	StartedAt  int64       `json:"started_at"`
	UpdatedAt  int64       `json:"updated_at"`
	EndedAt    int64       `json:"ended_at,omitempty"`
	Paused     *HaltRecord `json:"paused,omitempty"`
	Stopped    *HaltRecord `json:"stopped,omitempty"`
	Error      string      `json:"error,omitempty"`
	Lines      []string    `json:"lines,omitempty"`
}

// IsRunning says the job is queued or in progress and nobody halted it.
func (j JobRecord) IsRunning() bool {
	return j.Paused == nil && j.Stopped == nil && (j.Status == "queued" || j.Status == "in_progress")
}

// Store reads and writes the cloud state through h's database.
type Store struct {
	Home record.Home
}

// Open is the cloud state of h.
func Open(h record.Home) Store { return Store{Home: h} }

func (s Store) ctx() context.Context { return context.Background() }

// jobSQL upserts a job; the columns are what lists and filters read, doc is the whole record.
const jobSQL = `
INSERT INTO cloud_jobs (key, request_id, project, action, status, run_id, started_at, updated_at, ended_at, doc)
VALUES ($1, $2, $3, $4, $5, $6,
        CASE WHEN $7::bigint > 0 THEN to_timestamp($7::bigint) END,
        to_timestamp($8::bigint),
        CASE WHEN $9::bigint > 0 THEN to_timestamp($9::bigint) END,
        $10::jsonb)
ON CONFLICT (key) DO UPDATE SET request_id = EXCLUDED.request_id, project = EXCLUDED.project,
    action = EXCLUDED.action, status = EXCLUDED.status, run_id = EXCLUDED.run_id, started_at = EXCLUDED.started_at,
    updated_at = EXCLUDED.updated_at, ended_at = EXCLUDED.ended_at, doc = EXCLUDED.doc`

func jobStmt(rec JobRecord) db.Stmt {
	return db.Idem(jobSQL, rec.Key, rec.RequestID, rec.Project, rec.Action, rec.Status, rec.RunID,
		rec.StartedAt, rec.UpdatedAt, rec.EndedAt, rec)
}

// LoadJob is the job under key; false when there is none.
func (s Store) LoadJob(key string) (JobRecord, bool, error) {
	row, err := s.Home.DB.QueryRow(s.ctx(), `SELECT doc FROM cloud_jobs WHERE key = $1`, key)
	if errors.Is(err, db.ErrNotFound) {
		return JobRecord{}, false, nil
	}
	if err != nil {
		return JobRecord{}, false, err
	}
	var rec JobRecord
	if err := row.Scan(&rec); err != nil {
		return JobRecord{}, false, err
	}
	return rec, true, nil
}

// SaveJob stores rec, stamping its update time.
func (s Store) SaveJob(rec JobRecord) error {
	if strings.TrimSpace(rec.Key) == "" {
		return errors.New("a cloud job needs a key")
	}
	rec.UpdatedAt = time.Now().Unix()
	_, err := s.Home.DB.Do(s.ctx(), jobStmt(rec))
	return err
}

// ClaimJob stores rec as the new job under its key unless the key's job is still running; it reports whether it
// did. The check and the write are one statement, so two dispatches for one conversation cannot both succeed.
func (s Store) ClaimJob(rec JobRecord) (bool, error) {
	if strings.TrimSpace(rec.Key) == "" {
		return false, errors.New("a cloud job needs a key")
	}
	rec.UpdatedAt = time.Now().Unix()
	st := jobStmt(rec)
	st.SQL += ` WHERE NOT (cloud_jobs.status IN ('queued', 'in_progress') AND cloud_jobs.doc->'paused' IS NULL AND cloud_jobs.doc->'stopped' IS NULL)`
	st.Idempotent = false // a repeat would find its own queued row and refuse
	res, err := s.Home.DB.Do(s.ctx(), st)
	if err != nil {
		return false, err
	}
	return res.Affected > 0, nil
}

func taskPath(key string) string { return "ask/" + key }

// SaveTask stores the task a worker will pick up for key.
func (s Store) SaveTask(key string, task AskTask) error {
	_, err := s.Home.DB.ExecIdem(s.ctx(), `
INSERT INTO cloud_tasks (path, doc) VALUES ($1, $2::jsonb)
ON CONFLICT (path) DO UPDATE SET doc = EXCLUDED.doc, updated_at = now()`, taskPath(key), task)
	return err
}

// LoadTask is the task stored for key; false when there is none.
func (s Store) LoadTask(key string) (AskTask, bool, error) {
	row, err := s.Home.DB.QueryRow(s.ctx(), `SELECT doc FROM cloud_tasks WHERE path = $1`, taskPath(key))
	if errors.Is(err, db.ErrNotFound) {
		return AskTask{}, false, nil
	}
	if err != nil {
		return AskTask{}, false, err
	}
	var task AskTask
	if err := row.Scan(&task); err != nil {
		return AskTask{}, false, err
	}
	return task, true, nil
}

// ClearTask removes the task of key and its staged images.
func (s Store) ClearTask(key string) error {
	_, err := s.Home.DB.Batch(s.ctx(),
		db.Idem(`DELETE FROM cloud_tasks WHERE path = $1`, taskPath(key)),
		db.Idem(`DELETE FROM files WHERE scope = $1 AND starts_with(path, 'images/')`, imageScope(key)))
	return err
}

func imageScope(key string) string { return "job:" + key }

// imageLimit bounds one staged image; a turn carries a few screenshots, not a video.
const imageLimit = 16 << 20

// StageImages replaces the images staged for key with the files at srcPaths and returns the paths to put in the
// task: "images/NN/<name>" in the task's file scope. The worker reads them back with ReadImages.
func (s Store) StageImages(key string, srcPaths []string, read func(string) ([]byte, error)) ([]string, error) {
	scope := imageScope(key)
	if _, err := s.Home.DB.ExecIdem(s.ctx(), `DELETE FROM files WHERE scope = $1 AND starts_with(path, 'images/')`, scope); err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(srcPaths))
	for i, src := range srcPaths {
		data, err := read(src)
		if err != nil {
			return nil, err
		}
		if len(data) > imageLimit {
			return nil, fmt.Errorf("image %s is larger than %d MiB", path.Base(src), imageLimit>>20)
		}
		p := fmt.Sprintf("images/%02d/%s", i+1, path.Base(strings.ReplaceAll(src, `\`, "/")))
		if _, err := s.Home.WriteFile(scope, p, data); err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	return paths, nil
}

// ReadImages is the bytes of each staged image of key, by the paths StageImages returned.
func (s Store) ReadImages(key string, paths []string) (map[string][]byte, error) {
	got, err := s.Home.ReadFiles(imageScope(key), paths)
	if err != nil {
		return nil, err
	}
	for _, p := range paths {
		if _, ok := got[p]; !ok {
			return nil, fmt.Errorf("staged image %s of %s is missing", p, key)
		}
	}
	return got, nil
}

// Snapshot is the cached view of a project's configuration on GitHub. Config and Preferences are the JSON
// documents of the staging branch; StagingTree is the tree id they were read at.
type Snapshot struct {
	Config      []byte
	Preferences []byte
	StagingTree string
}

// WriteSnapshot stores the parts of a snapshot that are not empty, leaving the others as they were.
func (s Store) WriteSnapshot(name string, snap Snapshot) error {
	_, err := s.Home.DB.ExecIdem(s.ctx(), snapshotSQL, name, nullJSON(snap.Config), nullJSON(snap.Preferences), snap.StagingTree)
	return err
}

const snapshotSQL = `
INSERT INTO project_snapshots (project, config, preferences, staging_tree)
VALUES ($1, $2::jsonb, $3::jsonb, $4)
ON CONFLICT (project) DO UPDATE SET
    config = COALESCE(EXCLUDED.config, project_snapshots.config),
    preferences = COALESCE(EXCLUDED.preferences, project_snapshots.preferences),
    staging_tree = CASE WHEN EXCLUDED.staging_tree <> '' THEN EXCLUDED.staging_tree ELSE project_snapshots.staging_tree END,
    updated_at = now()`

// nullJSON is data as a jsonb parameter, or NULL when it is empty or not JSON (a snapshot never fails on a file
// that GitHub served half-written).
func nullJSON(data []byte) any {
	if len(data) == 0 || !jsonValid(data) {
		return nil
	}
	return string(data)
}

// ReadSnapshot is the cached snapshot of a project; false when none was written.
func (s Store) ReadSnapshot(name string) (Snapshot, bool, error) {
	row, err := s.Home.DB.QueryRow(s.ctx(), `SELECT config::text, preferences::text, staging_tree FROM project_snapshots WHERE project = $1`, name)
	if errors.Is(err, db.ErrNotFound) {
		return Snapshot{}, false, nil
	}
	if err != nil {
		return Snapshot{}, false, err
	}
	var cfg, prefs []byte
	var snap Snapshot
	if err := row.Scan(&cfg, &prefs, &snap.StagingTree); err != nil {
		return Snapshot{}, false, err
	}
	snap.Config, snap.Preferences = cfg, prefs
	return snap, true, nil
}
