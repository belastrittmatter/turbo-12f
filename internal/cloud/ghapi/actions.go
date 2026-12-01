package ghapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
)

type WorkflowRun struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HTMLURL    string `json:"html_url"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
	HeadBranch string `json:"head_branch"`
	Event      string `json:"event"`
	// The fields below are read by a project's CI page.
	DisplayTitle string `json:"display_title"`
	HeadSHA      string `json:"head_sha"`
	RunNumber    int    `json:"run_number"`
	Actor        struct {
		Login string `json:"login"`
	} `json:"actor"`
}

// ListRepoWorkflowRuns is the newest runs of every workflow of a repository.
func (c *Client) ListRepoWorkflowRuns(ctx context.Context, repoSlug string, perPage int) ([]WorkflowRun, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return nil, err
	}
	if perPage <= 0 {
		perPage = 20
	}
	path := fmt.Sprintf("/repos/%s/%s/actions/runs?per_page=%d", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), perPage)
	var out struct {
		WorkflowRuns []WorkflowRun `json:"workflow_runs"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.WorkflowRuns, nil
}

type WorkflowStep struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

type WorkflowJob struct {
	ID         int64          `json:"id"`
	Name       string         `json:"name"`
	Status     string         `json:"status"`
	Conclusion string         `json:"conclusion"`
	HTMLURL    string         `json:"html_url"`
	Steps      []WorkflowStep `json:"steps"`
}

func (c *Client) DispatchWorkflow(ctx context.Context, workflowRepo, workflowFile, ref string, inputs map[string]string) error {
	parsed, err := ghrepo.ParseRepoRef(workflowRepo)
	if err != nil {
		return err
	}
	if ref == "" {
		ref = "main"
	}
	path := fmt.Sprintf("/repos/%s/%s/actions/workflows/%s/dispatches",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), url.PathEscape(workflowFile))
	payload := map[string]any{
		"ref":    ref,
		"inputs": inputs,
	}
	return c.do(ctx, http.MethodPost, path, payload, nil)
}

func (c *Client) ListWorkflowRuns(ctx context.Context, workflowRepo, workflowFile string, perPage int) ([]WorkflowRun, error) {
	parsed, err := ghrepo.ParseRepoRef(workflowRepo)
	if err != nil {
		return nil, err
	}
	if perPage <= 0 {
		perPage = 20
	}
	path := fmt.Sprintf("/repos/%s/%s/actions/workflows/%s/runs?per_page=%d",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), url.PathEscape(workflowFile), perPage)
	var out struct {
		WorkflowRuns []WorkflowRun `json:"workflow_runs"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.WorkflowRuns, nil
}

func (c *Client) GetWorkflowRun(ctx context.Context, workflowRepo string, runID int64) (*WorkflowRun, error) {
	parsed, err := ghrepo.ParseRepoRef(workflowRepo)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repos/%s/%s/actions/runs/%s",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), strconv.FormatInt(runID, 10))
	var run WorkflowRun
	if err := c.do(ctx, http.MethodGet, path, nil, &run); err != nil {
		return nil, err
	}
	return &run, nil
}

func (c *Client) ListWorkflowRunJobs(ctx context.Context, workflowRepo string, runID int64) ([]WorkflowJob, error) {
	parsed, err := ghrepo.ParseRepoRef(workflowRepo)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repos/%s/%s/actions/runs/%s/jobs",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), strconv.FormatInt(runID, 10))
	var out struct {
		Jobs []WorkflowJob `json:"jobs"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return out.Jobs, nil
}

func (c *Client) CancelWorkflowRun(ctx context.Context, workflowRepo string, runID int64) error {
	parsed, err := ghrepo.ParseRepoRef(workflowRepo)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/repos/%s/%s/actions/runs/%s/cancel",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), strconv.FormatInt(runID, 10))
	return c.do(ctx, http.MethodPost, path, nil, nil)
}
