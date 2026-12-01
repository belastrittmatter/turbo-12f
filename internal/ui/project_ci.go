package ui

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghcli"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
)

const workflowRunLimit = 20

// WorkflowRunSummary is one GitHub Actions run of a repository.
type WorkflowRunSummary struct {
	ID         int64
	Name       string
	Title      string
	Status     string
	Conclusion string
	URL        string
	Branch     string
	SHA        string
	Event      string
	Actor      string
	RunNumber  int
	CreatedAt  string
	UpdatedAt  string
}

type ciCheck struct {
	Name     string   `json:"name"`
	Verdict  string   `json:"verdict"`
	Findings int      `json:"findings"`
	Failed   []string `json:"failed"`
}

type ciCandidate struct {
	Tree      string    `json:"tree"`
	Commit    string    `json:"commit"`
	At        int64     `json:"at"`
	Pass      bool      `json:"pass"`
	Checks    []ciCheck `json:"checks"`
	SignedOff []string  `json:"signedOff"`
}

type ciWorkflowRun struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	URL        string `json:"url"`
	Branch     string `json:"branch"`
	Commit     string `json:"commit"`
	Event      string `json:"event"`
	Actor      string `json:"actor"`
	Number     int    `json:"number"`
	CreatedAt  string `json:"createdAt"`
	UpdatedAt  string `json:"updatedAt"`
}

type ciWorkflows struct {
	Available bool            `json:"available"`
	Reason    string          `json:"reason"`
	Runs      []ciWorkflowRun `json:"runs"`
}

type projectCIPage struct {
	Project       string        `json:"project"`
	Repository    string        `json:"repository"`
	RepositoryURL string        `json:"repositoryUrl"`
	Candidates    []ciCandidate `json:"candidates"`
	Workflows     ciWorkflows   `json:"workflows"`
}

func (s *Server) projectCIPage(w http.ResponseWriter, r *http.Request, v viewer) {
	pc, ok := s.projectContext(w, r, v)
	if !ok {
		return
	}
	candidates, err := s.projectGateCandidates(pc.name)
	if err != nil {
		s.fail(w, err)
		return
	}
	slug := pc.repo.Slug
	if slug == "" && pc.cp != nil {
		slug = pc.cp.Repository
	}
	page := projectCIPage{Project: pc.name, Repository: slug, RepositoryURL: pc.repo.URL, Candidates: candidates,
		Workflows: ciWorkflows{Runs: []ciWorkflowRun{}}}
	switch {
	case slug == "":
		page.Workflows.Reason = "This project has no GitHub repository yet, so there are no GitHub Actions runs to show. Publish it to GitHub and its workflow runs appear here."
	default:
		runs, err := s.listWorkflowRuns(r.Context(), pc.name, v.User.Email, slug, workflowRunLimit)
		if err != nil {
			page.Workflows.Reason = err.Error()
			break
		}
		page.Workflows.Available = true
		for _, run := range runs {
			page.Workflows.Runs = append(page.Workflows.Runs, ciWorkflowRun{ID: run.ID, Name: run.Name, Title: run.Title, Status: run.Status,
				Conclusion: run.Conclusion, URL: run.URL, Branch: run.Branch, Commit: run.SHA, Event: run.Event, Actor: run.Actor,
				Number: run.RunNumber, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt})
		}
		if len(page.Workflows.Runs) == 0 {
			page.Workflows.Reason = "GitHub has no workflow runs for this repository yet."
		}
	}
	writeJSON(w, http.StatusOK, page)
}

// projectGateCandidates is every release candidate the gate has checked for the project, newest
// first: each tree with its checks and who signed it off.
func (s *Server) projectGateCandidates(name string) ([]ciCandidate, error) {
	ledger := release.LedgerOf(s.Home, name)
	trees, err := ledger.Trees()
	if err != nil {
		return nil, err
	}
	signoffs, err := ledger.SignOffs()
	if err != nil {
		return nil, err
	}
	out := []ciCandidate{}
	for _, tree := range trees {
		c, has, err := ledger.LoadChecks(tree)
		if err != nil || !has {
			continue
		}
		cand := ciCandidate{Tree: c.Tree, Commit: c.Commit, At: int64(c.At), Pass: c.Pass(), Checks: []ciCheck{}, SignedOff: []string{}}
		for _, ck := range c.Checks {
			cand.Checks = append(cand.Checks, ciCheck{Name: ck.Name, Verdict: ck.Verdict, Findings: ck.Findings, Failed: nonNil(ck.Failed)})
		}
		for _, so := range signoffs {
			if so.Tree == c.Tree && !slices.Contains(cand.SignedOff, so.By) {
				cand.SignedOff = append(cand.SignedOff, so.By)
			}
		}
		out = append(out, cand)
	}
	slices.SortFunc(out, func(a, b ciCandidate) int { return cmp.Or(cmp.Compare(b.At, a.At), strings.Compare(a.Tree, b.Tree)) })
	return out, nil
}

// listWorkflowRuns reads a project's GitHub Actions runs through the GitHub API with the project's GitHub connection
// (see projectGitHubToken), else with the host's gh login. A cloud server has no gh, so without a connection it
// could never show runs.
func (s *Server) listWorkflowRuns(ctx context.Context, project, who, repoSlug string, limit int) ([]WorkflowRunSummary, error) {
	if s.ListWorkflowRuns != nil {
		return s.ListWorkflowRuns(repoSlug, limit)
	}
	if tok := s.projectGitHubToken(ctx, project, who); tok != "" {
		c := &ghapi.Client{Token: tok}
		if s.GitHub != nil {
			c.BaseURL, c.HTTP = strings.TrimSpace(s.GitHub.APIURL), s.GitHub.HTTP
		}
		cx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		runs, err := c.ListRepoWorkflowRuns(cx, repoSlug, limit)
		if err != nil {
			return nil, fmt.Errorf("could not read workflow runs of %s: %w", repoSlug, err)
		}
		out := make([]WorkflowRunSummary, 0, len(runs))
		for _, run := range runs {
			out = append(out, workflowRunSummary(run.ID, run.Name, run.DisplayTitle, run.Status, run.Conclusion, run.HTMLURL, run.HeadBranch, run.HeadSHA,
				run.Event, run.Actor.Login, run.RunNumber, run.CreatedAt, run.UpdatedAt))
		}
		return out, nil
	}
	ref, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("repos/%s/%s/actions/runs?per_page=%d", ref.Owner, ref.Name, limit)
	stdout, stderr, err := ghcli.Run(ctx, 20*time.Second, "api", "-H", "Accept: application/vnd.github+json", path)
	if err != nil {
		return nil, ghcli.ClassifyError(ghcli.ClassifySpec{
			Target:          ref.Slug(),
			TimeoutAction:   "reading workflow runs of " + ref.Slug(),
			RateLimitAction: "reading workflow runs of " + ref.Slug(),
			NotFoundMessage: ref.Slug() + " was not found or its workflow runs are not visible to the signed-in GitHub account",
			DefaultAction:   "could not read workflow runs of " + ref.Slug(),
		}, stdout, stderr, err)
	}
	var body struct {
		WorkflowRuns []struct {
			ID           int64  `json:"id"`
			Name         string `json:"name"`
			DisplayTitle string `json:"display_title"`
			Status       string `json:"status"`
			Conclusion   string `json:"conclusion"`
			HTMLURL      string `json:"html_url"`
			HeadBranch   string `json:"head_branch"`
			HeadSHA      string `json:"head_sha"`
			Event        string `json:"event"`
			RunNumber    int    `json:"run_number"`
			CreatedAt    string `json:"created_at"`
			UpdatedAt    string `json:"updated_at"`
			Actor        struct {
				Login string `json:"login"`
			} `json:"actor"`
		} `json:"workflow_runs"`
	}
	if err := json.Unmarshal([]byte(stdout), &body); err != nil {
		return nil, fmt.Errorf("could not decode GitHub workflow runs for %s: %w", ref.Slug(), err)
	}
	out := make([]WorkflowRunSummary, 0, len(body.WorkflowRuns))
	for _, run := range body.WorkflowRuns {
		out = append(out, workflowRunSummary(run.ID, run.Name, run.DisplayTitle, run.Status, run.Conclusion, run.HTMLURL, run.HeadBranch, run.HeadSHA,
			run.Event, run.Actor.Login, run.RunNumber, run.CreatedAt, run.UpdatedAt))
	}
	return out, nil
}

// workflowRunSummary keeps a run's link only when it points at github.com.
func workflowRunSummary(id int64, name, title, status, conclusion, htmlURL, branch, sha, event, actor string, number int, created, updated string) WorkflowRunSummary {
	url := ""
	if strings.HasPrefix(htmlURL, "https://github.com/") {
		url = htmlURL
	}
	return WorkflowRunSummary{ID: id, Name: name, Title: title, Status: status, Conclusion: conclusion, URL: url, Branch: branch, SHA: sha, Event: event,
		Actor: actor, RunNumber: number, CreatedAt: created, UpdatedAt: updated}
}
