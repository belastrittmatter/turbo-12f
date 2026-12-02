package ui

import (
	"context"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/connections"
)

type githubOwnersResponse struct {
	Login      string   `json:"login"`
	LoginReady bool     `json:"login_ready"`
	InstallURL string   `json:"install_url"`
	Orgs       []string `json:"orgs"`
}

func (s *Server) defaultRepoOwner(v viewer) string {
	if login := strings.TrimSpace(v.User.GitHubLogin); login != "" {
		return login
	}
	if s.Cloud != nil && connections.Open(s.Home).SharedFor(v.User.Email) {
		return strings.TrimSpace(os.Getenv("T12_GITHUB_OWNER"))
	}
	return ""
}

func (s *Server) repoOwnersOf(ctx context.Context, v viewer) (GitHubOwnersExport, error) {
	if s.Cloud == nil {
		return GitHubOwnersExport{Login: s.defaultRepoOwner(v), LoginReady: true}, nil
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
	writeJSON(w, http.StatusOK, githubOwnersResponse{Login: owners.Login, LoginReady: owners.LoginReady, InstallURL: owners.InstallURL, Orgs: nonNil(owners.Orgs)})
}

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
