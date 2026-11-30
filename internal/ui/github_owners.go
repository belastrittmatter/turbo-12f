package ui

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/connections"
)

// githubOwnersResponse is where the viewer may create a repository: their own GitHub login, or an organisation they
// belong to where the GitHub App is installed. Never a fixed factory-wide organisation.
type githubOwnersResponse struct {
	Login string   `json:"login"`
	Orgs  []string `json:"orgs"`
}

// defaultRepoOwner is the account a new repository of the viewer goes to without asking GitHub: their own login.
// The factory-wide T12_GITHUB_OWNER stands in only for an Operator on shared credentials with no GitHub of their own.
func (s *Server) defaultRepoOwner(v viewer) string {
	if login := strings.TrimSpace(v.User.GitHubLogin); login != "" {
		return login
	}
	if s.Cloud != nil && connections.Open(s.Home).SharedFor(v.User.Email) {
		return strings.TrimSpace(os.Getenv("T12_GITHUB_OWNER"))
	}
	return ""
}

// repoOwnersOf lists, with the viewer's own GitHub connection, the accounts they may create a repository in.
func (s *Server) repoOwnersOf(ctx context.Context, v viewer) (GitHubOwnersExport, error) {
	if s.Cloud == nil {
		return GitHubOwnersExport{Login: s.defaultRepoOwner(v)}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, githubCallTimeout)
	defer cancel()
	return s.Cloud.RepoOwners(ctx, s.Home, v.User.Email)
}

func (s *Server) githubOwners(w http.ResponseWriter, r *http.Request, v viewer) {
	owners, err := s.repoOwnersOf(r.Context(), v)
	if err != nil {
		s.denyGitHub(w, err)
		return
	}
	writeJSON(w, http.StatusOK, githubOwnersResponse{Login: owners.Login, Orgs: nonNil(owners.Orgs)})
}

// mayCreateIn reports whether the viewer may create a repository in owner: their own account or one of their
// organisations. Their own login needs no GitHub round trip.
func (s *Server) mayCreateIn(ctx context.Context, v viewer, owner string) (bool, error) {
	if strings.EqualFold(owner, s.defaultRepoOwner(v)) {
		return true, nil
	}
	owners, err := s.repoOwnersOf(ctx, v)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(owner, owners.Login) || slices.ContainsFunc(owners.Orgs, func(o string) bool { return strings.EqualFold(o, owner) }), nil
}
