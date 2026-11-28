package backend

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type HaltRecord struct {
	Job string `json:"job"`
	By  string `json:"by"`
	At  int64  `json:"at"`
}

type JobRecord struct {
	Key        string      `json:"key"`
	RequestID  string      `json:"request_id,omitempty"`
	Action     string      `json:"action"`
	Product    string      `json:"product,omitempty"`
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
				rec.Error = "GitHub Actions job ended with " + run.Conclusion
			}
		}
	}
	_ = SaveJob(home.Dir, *rec)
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
