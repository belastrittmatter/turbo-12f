package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/setup"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

type CloudAskInput struct {
	RequestID     string
	Text          string
	First         bool
	By            string
	Project       string
	ProjectType   string
	Repository    string
	DefaultBranch string
	Issues        []ghissue.Issue
	MaxIssues     int
	Images        []string
	Agent         *project.RoleModel
}

type CloudJobStatus struct {
	Key       string
	Action    string
	Running   bool
	Paused    *haltView
	Stopped   *haltView
	Failed    string
	StartedAt int64
	Lines     []string
}

type GitHubManagedIssueExport struct {
	Number int    `json:"number"`
	Ref    string `json:"ref"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	State  string `json:"state"`
	Kind   string `json:"kind,omitempty"`
}

// GitHubOwnersExport is where a person may create a repository: their own GitHub account (Login) or an organisation
// they belong to where the GitHub App is installed on all repositories (Orgs). LoginReady is false when the App is
// not installed that way on their own account, so GitHub would refuse the repository there; InstallURL installs it.
// On the Operator's shared credentials Login is the factory's owner, ready, and Orgs is empty.
type GitHubOwnersExport struct {
	Login      string
	LoginReady bool
	InstallURL string
	Orgs       []string
}

type CloudBackend interface {
	RunAsk(home record.Home, in CloudAskInput) error
	UpdateIssues(home record.Home, reqID string, issues []ghissue.Issue, note, by, repoSlug string, maxIssues int) error
	Dispatch(home record.Home, slotKey, reqID, action, projectName, repoSlug, actor string, extra map[string]string) error
	JobStatus(home record.Home, slotKey string) (CloudJobStatus, bool)
	CancelJob(home record.Home, slotKey string, paused bool, by string) error
	ConnectProject(home record.Home, meta ghrepo.Repo, slug, projectType, actor string) (devops.ConnectResult, error)
	InitProject(home record.Home, slug, projectType, actor string) (devops.ConnectResult, error)
	ReadProjectConfig(home record.Home, projectName, repoSlug, branch string) (project.Config, bool, error)
	StagingTree(ctx context.Context, home record.Home, projectName, repoSlug, branch string) (string, error)
	AgentAvailability() map[string]harnessAvailability
	SetupStatus(ctx context.Context) setup.StatusResponse
	TestProvider(ctx context.Context, provider string) (setup.TestResult, error)
	RepoOwners(ctx context.Context, home record.Home, actor string) (GitHubOwnersExport, error)
	SyncBoardPlan(ctx context.Context, home record.Home, reqID, projectName, repoSlug, actor string) (string, []GitHubManagedIssueExport, error)
	CreateBoardIssue(ctx context.Context, home record.Home, reqID, repoSlug, title, body, actor string) (GitHubManagedIssueExport, error)
	RunConfirmState(home record.Home, reqID, acceptor, projectName, repoSlug string) error
	RunApprove(home record.Home, reqID, lane, by, rule, sendBack string, byObserver bool) error
	RunReleaseHoldOrSignoff(home record.Home, reqID, verb, by, why, projectName, tree string) error
	RunChange(home record.Home, reqID, decision, by, to, newID string) error
}

type (
	HaltViewExport            = haltView
	HarnessAvailabilityExport = harnessAvailability
)

func (s *Server) cloudJob(key string) job {
	if s.Cloud == nil {
		return s.jobs.get(key)
	}
	st, ok := s.Cloud.JobStatus(s.Home, key)
	if !ok {
		return job{}
	}
	var live *liveBuffer
	if len(st.Lines) > 0 {
		live = newLiveBuffer(80)
		live.lines = slices.Clone(st.Lines)
	}
	return job{
		running:   st.Running,
		failed:    st.Failed,
		kind:      st.Action,
		startedAt: st.StartedAt,
		paused:    st.Paused,
		stopped:   st.Stopped,
		live:      live,
	}
}

func (s *Server) cloudBound(id string) (release.Bound, bool) {
	events, err := s.Home.Events(id)
	if err != nil {
		return release.Bound{}, false
	}
	var b release.Bound
	for _, ev := range events {
		if ev.Type == record.EvProjectBound {
			b.Repo, _ = ev.Detail["repo"].(string)
			b.GitHub, _ = ev.Detail["github"].(string)
			b.Change, _ = ev.Detail["change"].(string)
		}
	}
	if b.Repo == "" && b.GitHub == "" {
		return release.Bound{}, false
	}
	prodName := ""
	if b.Repo != "" {
		prodName = filepath.Base(filepath.Clean(b.Repo))
	}
	if cp, ok, err := s.Home.FindProjectByRepo(b.GitHub); err == nil && ok {
		prodName = cp.Name
		if b.GitHub == "" {
			b.GitHub = cp.Repository
		}
	} else if cp, ok, err := s.Home.FindProjectByName(prodName); err == nil && ok {
		if b.GitHub == "" {
			b.GitHub = cp.Repository
		}
	} else if s.Cloud != nil {
		for name, snap := range s.cloudSnapshotProjects() {
			if (b.GitHub != "" && strings.EqualFold(snap.Repository, b.GitHub)) || (prodName != "" && name == prodName) {
				prodName = name
				if b.GitHub == "" {
					b.GitHub = snap.Repository
				}
				break
			}
		}
	}
	if prodName == "" || prodName == "." {
		prodName = repoSlugTail(b.GitHub)
	}
	if s.Cloud != nil {
		if cfg, ok, err := s.Cloud.ReadProjectConfig(s.Home, prodName, b.GitHub, ""); err == nil && ok {
			b.Project = cfg.Project
		}
	}
	if b.Project.Name == "" {
		b.Project.Name = prodName
		b.Project.Repository = b.GitHub
		b.Project.Branches = project.Branches{Main: project.DefaultMainBranch, Staging: project.DefaultStagingBranch}
	}
	return b, true
}

func (s *Server) loadBoundChange(id string) (spec.Change, release.Bound, error) {
	if s.Cloud == nil {
		b, err := release.BoundOf(s.Home, id)
		if err != nil {
			return spec.Change{}, b, err
		}
		change, err := spec.LoadAt(b.Repo, b.Project.Branches.Staging, b.Change)
		return change, b, err
	}
	b, ok := s.cloudBound(id)
	if !ok {
		return spec.Change{}, release.Bound{}, errNoRequest
	}
	change, err := spec.LoadFrom(func(name string) (string, error) {
		data, err := s.Home.ReadFile(record.RequestScope(id), rolecontext.DraftPrefix+"/"+name)
		if errors.Is(err, record.ErrNoFile) {
			return "", os.ErrNotExist
		}
		return string(data), err
	}, b.Change)
	return change, b, err
}

func (s *Server) releaseGateFor(ctx context.Context, id string) (release.GateResult, []release.Carried, release.Bound, error) {
	if s.Cloud == nil {
		return release.GateFor(s.Home, id)
	}
	b, ok := s.cloudBound(id)
	if !ok {
		return release.GateResult{}, nil, b, errNoRequest
	}
	tree, err := s.Cloud.StagingTree(ctx, s.Home, b.Project.Name, b.GitHub, cmp.Or(b.Project.Branches.Staging, project.DefaultStagingBranch))
	if err != nil || tree == "" {
		return release.GateResult{}, nil, b, errNoRequest
	}
	ids, err := s.Home.Requests()
	if err != nil {
		return release.GateResult{}, nil, b, err
	}
	var carried []release.Carried
	for _, rid := range ids {
		events, err := s.Home.Events(rid)
		if err != nil {
			continue
		}
		boundMatch := false
		merged := false
		delivered := false
		for _, e := range events {
			switch e.Type {
			case record.EvProjectBound:
				r, _ := e.Detail["repo"].(string)
				g, _ := e.Detail["github"].(string)
				boundMatch = (b.Repo != "" && r == b.Repo) || (b.GitHub != "" && strings.EqualFold(g, b.GitHub))
			case record.EvStepDone:
				if e.Step == "merge" && e.Detail["by"] == "orchestrator" {
					merged = true
				}
			case record.EvDelivered:
				delivered = true
			}
		}
		if !boundMatch || !merged || delivered {
			continue
		}
		c := release.Carried{Request: rid}
		for _, t := range rollup.TasksFromEvents(events) {
			plan, perr := rollup.PlanFromEvents(s.Home, rid, events, t.Lane)
			if perr != nil {
				continue
			}
			for _, m := range plan.Criteria {
				c.Scenarios = append(c.Scenarios, m.ID)
			}
			for _, sc := range plan.Screens {
				if !slices.Contains(c.Screens, sc) {
					c.Screens = append(c.Screens, sc)
				}
			}
		}
		carried = append(carried, c)
	}
	g, err := release.Gate(release.GateInput{
		Ledger:  release.LedgerOf(s.Home, b.Project.Name),
		Tree:    tree,
		Carried: carried,
	})
	if err != nil {
		return g, carried, b, err
	}
	for _, c := range carried {
		if problems := s.Home.Verify(c.Request); len(problems) > 0 {
			g.Reasons = append(g.Reasons, "record integrity check failed for "+c.Request)
			g.Green = false
		}
	}
	return g, carried, b, nil
}

func (s *Server) cloudRequestHealth(cp *record.ConnectedProject) (bool, string) {
	if cp == nil || cp.Repository == "" {
		return false, "No GitHub repository is connected for this project."
	}
	return true, ""
}

func (s *Server) cloudPreviewView(projectName string) previewView {
	msg := "Local preview port is unavailable in cloud mode; view the project via its GitHub repository."
	if cp, ok, err := s.Home.FindProjectByName(projectName); err == nil && ok && cp.Repository != "" {
		return previewView{URL: "https://github.com/" + cp.Repository, Failed: ""}
	}
	return previewView{Failed: msg}
}

func (s *Server) isCloud() bool { return s.Cloud != nil }

func (s *Server) inspectCloudProjectRepo(cp *record.ConnectedProject, name string) projectRepoView {
	view := projectRepoView{}
	if (cp == nil || cp.Repository == "") && s.Cloud != nil {
		if snap, ok := s.cloudSnapshotProjects()[name]; ok {
			copySnap := snap
			cp = &copySnap
		}
	}
	if cp != nil {
		view.Slug = cp.Repository
		view.DefaultBranch = cp.DefaultBranch
		view.StagingBranch = cp.StagingBranch
	}
	if rv := repositoryFromSlug(view.Slug, view.DefaultBranch); rv != nil {
		view.URL = rv.URL
	}
	if cp == nil || cp.Repository == "" {
		if cfg, ok, err := s.Cloud.ReadProjectConfig(s.Home, name, "", ""); err == nil && ok && cfg.Project.Repository != "" {
			view.Healthy = true
			view.Slug = cfg.Project.Repository
			view.DefaultBranch = cmp.Or(cfg.Project.Branches.Main, view.DefaultBranch)
			view.StagingBranch = cmp.Or(cfg.Project.Branches.Staging, view.StagingBranch)
			view.ProjectType = cfg.Project.Type
			view.Stack = cfg.Project.Stack
			if rv := repositoryFromSlug(view.Slug, view.DefaultBranch); rv != nil {
				view.URL = rv.URL
			}
			return view
		}
		view.Diagnostic = "No GitHub repository is connected for this project."
		return view
	}
	view.Healthy = true
	if cfg, ok, err := s.Cloud.ReadProjectConfig(s.Home, name, cp.Repository, cmp.Or(cp.StagingBranch, cp.DefaultBranch)); err == nil && ok {
		view.Slug = cmp.Or(cfg.Project.Repository, view.Slug)
		view.DefaultBranch = cmp.Or(cfg.Project.Branches.Main, view.DefaultBranch)
		view.StagingBranch = cmp.Or(cfg.Project.Branches.Staging, view.StagingBranch)
		view.ProjectType = cfg.Project.Type
		view.Stack = cfg.Project.Stack
		if rv := repositoryFromSlug(view.Slug, view.DefaultBranch); rv != nil {
			view.URL = rv.URL
		}
	}
	return view
}

func cloudMethodNotAllowed(w http.ResponseWriter, msg string) {
	deny(w, http.StatusConflict, msg)
}

func (s *Server) cloudBugbashAction(reqID, verb, stepRaw, result, note, by string) error {
	change, b, err := s.loadBoundChange(reqID)
	if err != nil {
		return err
	}
	reportBug := func(text string) error {
		bugID := record.NewRequestID(time.Now())
		if err := s.Cloud.RunAsk(s.Home, CloudAskInput{
			RequestID:  bugID,
			Text:       text,
			First:      true,
			By:         by,
			Project:    b.Project.Name,
			Repository: b.GitHub,
		}); err != nil {
			return err
		}
		_, err := s.Home.Append(reqID, record.Event{Type: record.EvBugReported, Detail: map[string]any{"request": bugID, "by": by}})
		return err
	}
	if verb == "report" {
		return reportBug(fmt.Sprintf("Bug found in the bug bash of %q: %s", change.Title, strings.TrimSpace(note)))
	}
	steps := spec.UATSteps(change)
	n, err := strconv.Atoi(strings.TrimSpace(stepRaw))
	if err != nil || n < 1 || n > len(steps) {
		return fmt.Errorf("the acceptance test script has steps 1 to %d", len(steps))
	}
	st := steps[n-1]
	if _, err := s.Home.Append(reqID, record.Event{Type: record.EvUATResult, Detail: map[string]any{
		"step": st.N, "scenario": st.Scenario, "result": result, "note": strings.TrimSpace(note), "by": by,
	}}); err != nil {
		return err
	}
	if result == "pass" {
		return nil
	}
	text := fmt.Sprintf("Bug found in the bug bash of %q: step %d, %q (scenario %s). I started from %s, did %s, and expected %s. What I saw: %s",
		change.Title, st.N, st.Name, st.Scenario, st.Start, st.Do, st.Expect, strings.TrimSpace(note))
	return reportBug(text)
}
