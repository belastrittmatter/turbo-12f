package ui

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
)

// githubCalls are the GitHub reads a page makes for one person: their repositories, one repository, issues. They go
// out with that person's own GitHub connection, so everyone sees (and can connect) only what their account sees.
type githubCalls struct {
	repos  func(query string, limit int) ([]ghrepo.Repo, error)
	repo   func(ref string) (ghrepo.Repo, error)
	issue  func(ref string) (ghissue.Issue, error)
	issues func(repoSlug, state, query string, limit int) ([]ghissue.IssueSummary, error)
}

const githubCallTimeout = 30 * time.Second

// githubAs is the GitHub the viewer reads with: their own connection when they have one. Without one, an Operator
// (and any person while the Operator shares the factory's credentials) reads with the factory's own login, and
// everyone else is told to connect GitHub first. The factory's login never shows one person another's repositories.
func (s *Server) githubAs(v viewer) (githubCalls, error) {
	token, err := connections.Open(s.Home).GitHubToken(context.Background(), v.User.Email, s.githubApp())
	switch {
	case err == nil && s.PersonalGitHubViaHooks:
		return githubCalls{repos: s.listGitHubRepos, repo: s.getGitHubRepo, issue: s.readIssue, issues: s.listGitHubIssues}, nil
	case err == nil:
		c := &ghapi.Client{Token: token}
		if s.GitHub != nil {
			c.BaseURL, c.HTTP = strings.TrimSpace(s.GitHub.APIURL), s.GitHub.HTTP
		}
		ctx := func() (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), githubCallTimeout)
		}
		return githubCalls{
			repos: func(q string, n int) ([]ghrepo.Repo, error) {
				cx, cancel := ctx()
				defer cancel()
				return c.ListRepos(cx, q, n)
			},
			repo: func(ref string) (ghrepo.Repo, error) {
				cx, cancel := ctx()
				defer cancel()
				return c.GetRepo(cx, ref)
			},
			issue: func(ref string) (ghissue.Issue, error) {
				cx, cancel := ctx()
				defer cancel()
				return c.ReadIssue(cx, ref)
			},
			issues: func(repo, state, q string, n int) ([]ghissue.IssueSummary, error) {
				cx, cancel := ctx()
				defer cancel()
				return c.ListIssues(cx, repo, state, q, n)
			},
		}, nil
	case errors.Is(err, connections.ErrNotConnected), errors.Is(err, connections.ErrReconnect):
		// The host's own GitHub login stands in only for an Operator on the factory's shared credentials: for anyone
		// else it would show them the Operator's private repositories and issues.
		if connections.Open(s.Home).SharedFor(v.User.Email) {
			return githubCalls{repos: s.listGitHubRepos, repo: s.getGitHubRepo, issue: s.readIssue, issues: s.listGitHubIssues}, nil
		}
		if errors.Is(err, connections.ErrReconnect) {
			return githubCalls{}, errors.New("your GitHub sign-in expired: sign in with GitHub again under Your connections")
		}
		return githubCalls{}, &connections.NotConnectedError{Kind: connections.GitHub}
	default:
		return githubCalls{}, err
	}
}
