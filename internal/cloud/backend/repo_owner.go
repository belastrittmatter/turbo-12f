package backend

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

func (b *Backend) RepoOwners(ctx context.Context, home record.Home, actor string) (ui.GitHubOwnersExport, error) {
	gh, err := b.userClient(ctx, home, person(home, actor, ""))
	if err != nil {
		return ui.GitHubOwnersExport{}, err
	}
	if !b.personal(gh) {
		owner := strings.TrimSpace(b.GitHubOwner)
		if owner == "" {
			if st, err := gh.CheckAuth(ctx); err == nil {
				owner = st.Login
			}
		}
		return ui.GitHubOwnersExport{Login: owner, LoginReady: true}, nil
	}
	st, err := gh.CheckAuth(ctx)
	if err != nil {
		return ui.GitHubOwnersExport{}, err
	}
	t, terr := gh.RepoTargets(ctx, st.Login)
	if terr != nil {
		t = ghapi.RepoTargets{OwnReady: true}
	}
	return ui.GitHubOwnersExport{Login: st.Login, Orgs: t.Orgs, LoginReady: t.OwnReady, InstallURL: connections.GitHubAppInstallURL(t.AppSlug, os.Getenv)}, nil
}

func (b *Backend) repoOwner(ctx context.Context, gh *ghapi.Client, chosen string) (string, error) {
	if !b.personal(gh) {
		return strings.TrimSpace(b.GitHubOwner), nil
	}
	chosen = strings.TrimSpace(chosen)
	if chosen == "" {
		return "", nil
	}
	st, err := gh.CheckAuth(ctx)
	if err != nil {
		return "", err
	}
	if strings.EqualFold(st.Login, chosen) {
		return "", nil
	}
	if t, err := gh.RepoTargets(ctx, st.Login); err == nil && slices.ContainsFunc(t.Orgs, func(o string) bool { return strings.EqualFold(o, chosen) }) {
		return chosen, nil
	}
	return "", fmt.Errorf("%w: you cannot create a repository in %q: choose your own account or an organisation you belong to where the GitHub App is installed on all repositories", devops.ErrBadInput, chosen)
}

func chosenRepoOwner(home record.Home, reqID string) string {
	events, err := home.Events(reqID)
	if err != nil {
		return ""
	}
	return rollup.RepoOwner(events)
}
