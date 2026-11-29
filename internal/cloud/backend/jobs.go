package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/cloudstate"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func (b *Backend) refreshJobRun(ctx context.Context, home record.Home, rec *cloudstate.JobRecord) {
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
				rec.Stopped = &cloudstate.HaltRecord{Job: rec.Action, By: "actions", At: rec.EndedAt}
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
	_ = cloudstate.Open(home).SaveJob(*rec)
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
