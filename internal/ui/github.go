package ui

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghcli"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type repositoryView struct {
	Slug          string `json:"slug"`
	URL           string `json:"url,omitempty"`
	DefaultBranch string `json:"defaultBranch,omitempty"`
}

type githubRepoView struct {
	ghrepo.Repo
	ConnectedProject string `json:"connectedProject,omitempty"`
}

type githubReposResponse struct {
	Authenticated bool             `json:"authenticated"`
	Error         string           `json:"error,omitempty"`
	Repos         []githubRepoView `json:"repos"`
}

type githubIssuesResponse struct {
	Authenticated bool                   `json:"authenticated"`
	Repository    string                 `json:"repository"`
	MaxIssues     int                    `json:"maxIssues"`
	Error         string                 `json:"error,omitempty"`
	Issues        []ghissue.IssueSummary `json:"issues"`
}

func repositoryFromDetail(m map[string]any) *repositoryView {
	if m == nil {
		return nil
	}
	slug, _ := m["slug"].(string)
	repoURL, _ := m["url"].(string)
	branch, _ := m["default_branch"].(string)
	slug = strings.TrimSpace(slug)
	repoURL = strings.TrimSpace(repoURL)
	branch = strings.TrimSpace(branch)
	if slug == "" && repoURL == "" {
		return nil
	}
	if repoURL == "" {
		if parsed, err := ghrepo.ParseRepoRef(slug); err == nil {
			repoURL = parsed.HTMLURL()
		}
	} else if !strings.HasPrefix(strings.ToLower(repoURL), "https://") {
		repoURL = ""
	} else if parsed, err := ghrepo.ParseRepoRef(repoURL); err != nil {
		repoURL = ""
	} else {
		repoURL = parsed.HTMLURL()
	}
	return &repositoryView{Slug: slug, URL: repoURL, DefaultBranch: branch}
}

func repositoryFromSlug(slug, defaultBranch string) *repositoryView {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil
	}
	repoURL := ""
	if parsed, err := ghrepo.ParseRepoRef(slug); err == nil {
		repoURL = parsed.HTMLURL()
	}
	return &repositoryView{
		Slug:          slug,
		URL:           repoURL,
		DefaultBranch: strings.TrimSpace(defaultBranch),
	}
}

func (s *Server) listGitHubRepos(query string, limit int) ([]ghrepo.Repo, error) {
	if s.ListGitHubRepos != nil {
		return s.ListGitHubRepos(query, limit)
	}
	repos, err := ghrepo.ListRepos(query, limit)
	if err != nil {
		return nil, err
	}
	return ghrepo.WithLanguages(context.Background(), ghrepo.OSRun, repos), nil
}

func (s *Server) getGitHubRepo(ref string) (ghrepo.Repo, error) {
	if s.GetGitHubRepo != nil {
		return s.GetGitHubRepo(ref)
	}
	return ghrepo.GetRepo(ref)
}

func githubErrorStatus(err error) int {
	var gerr *ghcli.Error
	if !errors.As(err, &gerr) {
		return http.StatusBadGateway
	}
	switch gerr.Kind {
	case ghcli.KindInvalid, ghcli.KindPullRequest:
		return http.StatusBadRequest
	case ghcli.KindNotFound:
		return http.StatusNotFound
	case ghcli.KindRateLimit:
		return http.StatusTooManyRequests
	case ghcli.KindForbidden:
		return http.StatusForbidden
	default:
		return http.StatusBadGateway
	}
}

// denyGitHub answers a failed GitHub read: a missing connection is the person's to fix, so it says how.
func (s *Server) denyGitHub(w http.ResponseWriter, err error) {
	var nc *connections.NotConnectedError
	if errors.As(err, &nc) || strings.Contains(err.Error(), "sign in with GitHub again") {
		deny(w, http.StatusConflict, err.Error())
		return
	}
	s.fail(w, err)
}

func (s *Server) githubRepos(w http.ResponseWriter, r *http.Request, v viewer) {
	calls, err := s.githubAs(v)
	if err != nil {
		s.denyGitHub(w, err)
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := ghrepo.DefaultLimit
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 {
			limit = min(n, ghrepo.MaxLimit)
		}
	}
	repos, err := calls.repos(query, limit)
	if err != nil {
		var gerr *ghrepo.Error
		if errors.As(err, &gerr) && gerr.Kind == ghrepo.KindAuth {
			writeJSON(w, http.StatusOK, githubReposResponse{
				Authenticated: false,
				Error:         gerr.Msg,
				Repos:         []githubRepoView{},
			})
			return
		}
		deny(w, githubErrorStatus(err), err.Error())
		return
	}

	connected, err := s.Home.ConnectedProjects()
	if err != nil {
		s.fail(w, err)
		return
	}
	byRepo := make(map[string]record.ConnectedProject, len(connected))
	for _, p := range connected {
		if p.Repository != "" {
			byRepo[strings.ToLower(p.Repository)] = p
		}
	}
	views := make([]githubRepoView, 0, len(repos))
	for _, repo := range repos {
		view := githubRepoView{Repo: repo}
		if cur, ok := byRepo[strings.ToLower(repo.FullName)]; ok {
			view.ConnectedProject = cur.Name
		}
		views = append(views, view)
	}
	writeJSON(w, http.StatusOK, githubReposResponse{
		Authenticated: true,
		Repos:         views,
	})
}

func (s *Server) listGitHubIssues(repoSlug, state, query string, limit int) ([]ghissue.IssueSummary, error) {
	if s.ListGitHubIssues != nil {
		return s.ListGitHubIssues(repoSlug, state, query, limit)
	}
	return ghissue.ListIssues(repoSlug, state, query, limit)
}

func (s *Server) maxIssues(projectDir string) int {
	if projectDir == "" {
		return ghissue.MaxIssues(0)
	}
	if s.Cloud != nil && projectDir != "" {
		name := filepath.Base(projectDir)
		repoSlug := ""
		if cp, ok, _ := s.Home.FindProjectByName(name); ok {
			repoSlug = cp.Repository
		}
		if cfg, ok, err := s.Cloud.ReadProjectConfig(s.Home, name, repoSlug, ""); err == nil && ok && cfg.Preferences.MaxIssueInputs() > 0 {
			return ghissue.MaxIssues(cfg.Preferences.MaxIssueInputs())
		}
		return ghissue.MaxIssues(0)
	}
	stamp, statErr := statProject(projectDir)
	if statErr == nil && stamp.cacheable() {
		if n, ok := s.homeCache.getMaxIssues(s.Home.Dir, projectDir, stamp); ok {
			return n
		}
	}
	n := ghissue.MaxIssues(0)
	if _, prefs, err := project.LoadRepo(projectDir); err == nil && prefs.MaxIssueInputs() > 0 {
		n = ghissue.MaxIssues(prefs.MaxIssueInputs())
	}
	if statErr == nil && stamp.cacheable() {
		s.homeCache.putMaxIssues(s.Home.Dir, projectDir, stamp, n)
	}
	return n
}

func (s *Server) githubIssues(w http.ResponseWriter, r *http.Request, v viewer) {
	rawRepo := strings.TrimSpace(r.URL.Query().Get("repo"))
	ref, err := ghrepo.ParseRepoRef(rawRepo)
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	cp, known, perr := s.Home.FindProjectByRepo(ref.Slug())
	if perr != nil {
		s.fail(w, perr)
		return
	}
	calls := githubCalls{issues: s.listGitHubIssues}
	if !known {
		// A repository nobody connected yet is read with the viewer's own GitHub: they see what their account sees.
		var cerr error
		if calls, cerr = s.githubAs(v); cerr != nil {
			s.denyGitHub(w, cerr)
			return
		}
	}
	if !v.User.Operator && known {
		st, aerr := s.Access.Read()
		if aerr != nil {
			s.fail(w, aerr)
			return
		}
		if _, ok := st.Level(v.User, cp.Name); !ok {
			deny(w, http.StatusForbidden, "you do not have access to "+cp.Name)
			return
		}
	}
	state := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("state")))
	if state == "" {
		state = "open"
	}
	if state != "open" && state != "closed" && state != "all" {
		deny(w, http.StatusBadRequest, "state must be open, closed, or all")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := ghrepo.DefaultLimit
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if n, perr := strconv.Atoi(rawLimit); perr == nil && n > 0 {
			limit = min(n, ghrepo.MaxLimit)
		}
	}

	var projectDir string
	if known {
		projectDir = cp.RepoDir
	}
	maxN := s.maxIssues(projectDir)

	issues, err := calls.issues(ref.Slug(), state, query, limit)
	if err != nil {
		var ierr *ghissue.Error
		if errors.As(err, &ierr) && ierr.Kind == ghissue.KindAuth {
			writeJSON(w, http.StatusOK, githubIssuesResponse{
				Authenticated: false,
				Repository:    ref.Slug(),
				MaxIssues:     maxN,
				Error:         ierr.Msg,
				Issues:        []ghissue.IssueSummary{},
			})
			return
		}
		deny(w, githubErrorStatus(err), err.Error())
		return
	}
	if issues == nil {
		issues = []ghissue.IssueSummary{}
	}
	writeJSON(w, http.StatusOK, githubIssuesResponse{
		Authenticated: true,
		Repository:    ref.Slug(),
		MaxIssues:     maxN,
		Issues:        issues,
	})
}
