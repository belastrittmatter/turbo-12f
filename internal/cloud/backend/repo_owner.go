package backend

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

// A person's repositories go to their own GitHub account, or to an organisation they belong to where the GitHub App
// is installed. The factory's own owner (T12_GITHUB_OWNER) applies only to the factory's shared token, that is to an
// Operator running on shared credentials.

// RepoOwners lists where actor may create a repository: their own login and their organisations where the App can
// create one. On the factory's shared token it is the factory's owner alone.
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
	// Installations are an extra: when GitHub will not list them the person still has their own account.
	t, terr := gh.RepoTargets(ctx, st.Login)
	if terr != nil {
		t = ghapi.RepoTargets{OwnReady: true}
	}
	return ui.GitHubOwnersExport{Login: st.Login, Orgs: t.Orgs, LoginReady: t.OwnReady, InstallURL: appInstallURL(t.AppSlug)}, nil
}

// appInstallURL is the GitHub page that installs the factory's App on an account; T12_GITHUB_APP_SLUG names it when
// the person can see no installation yet.
func appInstallURL(slug string) string {
	if slug = cmp.Or(strings.TrimSpace(slug), strings.TrimSpace(os.Getenv("T12_GITHUB_APP_SLUG"))); slug == "" {
		return ""
	}
	return "https://github.com/apps/" + url.PathEscape(slug) + "/installations/new"
}

// repoOwner is the account a new repository goes to, "" meaning the client's own account. A person's choice must be
// their own login or one of their organisations; the factory's shared token ignores the choice and uses the
// factory's owner.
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

// chosenRepoOwner is the account the person picked on the conversation's repository card.
func chosenRepoOwner(home record.Home, reqID string) string {
	events, err := home.Events(reqID)
	if err != nil {
		return ""
	}
	return rollup.RepoOwner(events)
}
