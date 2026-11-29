package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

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
	Images        []string           `json:"images,omitempty"`
	Agent         *project.RoleModel `json:"agent,omitempty"`
}

type HaltRecord struct {
	Job string `json:"job"`
	By  string `json:"by"`
	At  int64  `json:"at"`
}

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

func JobPath(homeDir, key string) string {
	safe := strings.NewReplacer("/", "_", "\\", "_", "..", "_", ":", "_").Replace(key)
	return filepath.Join(homeDir, "cloud", "jobs", safe+".json")
}

func LoadJob(homeDir, key string) (JobRecord, bool, error) {
	var rec JobRecord
	err := store.LoadJSON(JobPath(homeDir, key), &rec)
	if errors.Is(err, os.ErrNotExist) {
		return JobRecord{}, false, nil
	}
	return rec, err == nil, err
}

func SaveJob(homeDir string, rec JobRecord) error {
	rec.UpdatedAt = time.Now().Unix()
	if err := store.MkdirPrivate(filepath.Dir(JobPath(homeDir, rec.Key))); err != nil {
		return err
	}
	return store.SaveJSON(JobPath(homeDir, rec.Key), rec)
}

func (j JobRecord) IsRunning() bool {
	return j.Paused == nil && j.Stopped == nil && (j.Status == "queued" || j.Status == "in_progress")
}

func (b *Backend) refreshJobRun(ctx context.Context, home record.Home, rec *JobRecord) {
	if !rec.IsRunning() || b.Client == nil || b.WorkflowRepo == "" {
		return
	}
	var run *ghapi.WorkflowRun
	if rec.RunID > 0 {
		if r, err := b.Client.GetWorkflowRun(ctx, b.WorkflowRepo, rec.RunID); err == nil {
			run = r
		}
	} else {
		runs, err := b.Client.ListWorkflowRuns(ctx, b.WorkflowRepo, b.workflowFile(), 15)
		if err == nil {
			startCut := time.Unix(rec.StartedAt-10, 0).UTC()
			for i := range runs {
				t, terr := time.Parse(time.RFC3339, runs[i].CreatedAt)
				if terr == nil && !t.Before(startCut) {
					r := runs[i]
					run = &r
					rec.RunID = r.ID
					rec.HTMLURL = r.HTMLURL
					break
				}
			}
		}
	}
	if run == nil {
		return
	}
	rec.HTMLURL = run.HTMLURL
	if run.Status != "" {
		rec.Status = run.Status
	}
	if run.Conclusion != "" {
		rec.Conclusion = run.Conclusion
	}
	if run.Status == "completed" {
		rec.EndedAt = time.Now().Unix()
		if run.Conclusion != "success" && rec.Error == "" {
			if run.Conclusion == "cancelled" {
				rec.Stopped = &HaltRecord{Job: rec.Action, By: "actions", At: rec.EndedAt}
			} else {
				failedStep := ""
				if jobs, jerr := b.Client.ListWorkflowRunJobs(ctx, b.WorkflowRepo, run.ID); jerr == nil {
					var failedJob string
					for _, job := range jobs {
						for _, step := range job.Steps {
							if step.Conclusion == "failure" && step.Name != "" {
								failedStep = step.Name
								break
							}
						}
						if failedStep != "" {
							break
						}
						if job.Conclusion == "failure" && failedJob == "" && job.Name != "" {
							failedJob = job.Name
						}
					}
					if failedStep == "" {
						failedStep = failedJob
					}
				}
				if failedStep != "" {
					rec.Error = fmt.Sprintf("GitHub Actions worker job failed at step %q", failedStep)
				} else {
					rec.Error = "GitHub Actions job ended with " + run.Conclusion
				}
				if run.HTMLURL != "" {
					rec.Error += " (" + run.HTMLURL + ")"
				}
			}
		}
	}
	_ = SaveJob(home.Dir, *rec)
}

func TaskPath(homeDir, key string) string {
	safe := strings.NewReplacer("/", "_", "\\", "_", "..", "_", ":", "_").Replace(key)
	return filepath.Join(homeDir, "cloud", "tasks", safe+".json")
}

func TaskImagesDir(homeDir, key string) string {
	safe := strings.NewReplacer("/", "_", "\\", "_", "..", "_", ":", "_").Replace(key)
	return filepath.Join(homeDir, "cloud", "tasks", safe+"-images")
}

func StageTaskImages(homeDir, key string, srcPaths []string) ([]string, error) {
	imgDir := TaskImagesDir(homeDir, key)
	if err := os.RemoveAll(imgDir); err != nil {
		return nil, err
	}
	if len(srcPaths) == 0 {
		return nil, nil
	}
	rels := make([]string, 0, len(srcPaths))
	for i, src := range srcPaths {
		sub := filepath.Join(imgDir, fmt.Sprintf("%02d", i+1))
		if err := os.MkdirAll(sub, 0o700); err != nil {
			return nil, err
		}
		dst := filepath.Join(sub, filepath.Base(src))
		in, err := os.Open(src)
		if err != nil {
			return nil, err
		}
		data, rerr := io.ReadAll(in)
		_ = in.Close()
		if rerr != nil {
			return nil, rerr
		}
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(homeDir, dst)
		if err != nil {
			return nil, err
		}
		rels = append(rels, filepath.ToSlash(rel))
	}
	return rels, nil
}

func SaveAskTask(homeDir, key string, task AskTask) error {
	p := TaskPath(homeDir, key)
	if err := store.MkdirPrivate(filepath.Dir(p)); err != nil {
		return err
	}
	return store.SaveJSON(p, task)
}

func LoadAskTask(homeDir, key string) (AskTask, bool, error) {
	var task AskTask
	err := store.LoadJSON(TaskPath(homeDir, key), &task)
	if errors.Is(err, os.ErrNotExist) {
		return AskTask{}, false, nil
	}
	return task, err == nil, err
}

func ClearAskTask(homeDir, key string) error {
	if err := os.Remove(TaskPath(homeDir, key)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.RemoveAll(TaskImagesDir(homeDir, key))
}

func encodeExtraJSON(extra map[string]string) string {
	if len(extra) == 0 {
		return "{}"
	}
	raw, err := json.Marshal(extra)
	if err != nil {
		return "{}"
	}
	return string(raw)
}
