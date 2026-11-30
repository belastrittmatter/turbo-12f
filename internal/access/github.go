package access

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// GitHubStateTTL is how long a started GitHub authorization stays valid.
const GitHubStateTTL = 10 * time.Minute

const (
	GitHubIntentSignIn = "signin"
	GitHubIntentLink   = "link"
)

// ErrGitHubNoEmail means GitHub shared no verified address and the account is not yet linked by id.
var ErrGitHubNoEmail = errors.New("GitHub shared no verified email address")

// GitHubIdentity is what the factory keeps from a GitHub authorization: the numeric user id (the only thing a link
// rests on; logins can be renamed), the login for display, and the verified addresses, primary first. The GitHub
// access token is never part of it.
type GitHubIdentity struct {
	ID     int64
	Login  string
	Emails []string
}

// GitHubState is an authorization in flight, found again by the state the browser sends back.
type GitHubState struct {
	Intent   string
	Email    string
	Verifier string
}

func githubStateKey(state string) string { return hash("github-oauth-state:" + state) }

// BeginGitHub records a started authorization and returns the random state and PKCE verifier. email is the signed-in
// account a link starts from; sign-in leaves it empty.
func (s Store) BeginGitHub(intent, email string) (state, verifier string, err error) {
	if intent != GitHubIntentSignIn && intent != GitHubIntentLink {
		return "", "", fmt.Errorf("github intent %q: %w", intent, ErrBadInput)
	}
	if state, err = secret(); err != nil {
		return "", "", err
	}
	if verifier, err = secret(); err != nil {
		return "", "", err
	}
	now := unix(s.now())
	_, err = s.DB.Batch(bg(),
		db.Idem(`DELETE FROM github_oauth_states WHERE expires_at < to_timestamp($1::float8)`, now),
		db.Idem(`INSERT INTO github_oauth_states (state_hash, intent, email, verifier, expires_at)
VALUES ($1::text, $2::text, $3::text, $4::text, to_timestamp($5::float8))`,
			githubStateKey(state), intent, Normalize(email), verifier, unix(s.now().Add(GitHubStateTTL))))
	return state, verifier, err
}

// TakeGitHub spends the authorization the state names: it works once, within GitHubStateTTL.
func (s Store) TakeGitHub(state string) (GitHubState, bool, error) {
	if state == "" {
		return GitHubState{}, false, nil
	}
	res, err := s.DB.Exec(bg(), `DELETE FROM github_oauth_states WHERE state_hash = $1 AND expires_at >= to_timestamp($2::float8)
RETURNING intent, email, verifier`, githubStateKey(state), unix(s.now()))
	if err != nil || res.Len() == 0 {
		return GitHubState{}, false, err
	}
	var g GitHubState
	if err := res.Row(0).Scan(&g.Intent, &g.Email, &g.Verifier); err != nil {
		return GitHubState{}, false, err
	}
	return g, true, nil
}

// usableEmails keeps the valid, distinct addresses in the order given, without the placeholder addresses GitHub
// hands out to hide a real one: nobody signs in with those.
func usableEmails(in []string) []string {
	var out []string
	for _, e := range in {
		if e = Normalize(e); validEmail(e) && !strings.HasSuffix(e, "@users.noreply.github.com") && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// LinkGitHub ties the signed-in account to a GitHub account. It refuses a GitHub account that another account holds,
// and an account already tied to a different GitHub account.
func (s Store) LinkGitHub(by User, id GitHubIdentity) error {
	if id.ID <= 0 {
		return fmt.Errorf("github user id: %w", ErrBadInput)
	}
	email := Normalize(by.Email)
	return s.update(func(st *State) ([]map[string]any, error) {
		i, ok := st.user(email)
		if !ok {
			return nil, ErrDenied
		}
		if slices.ContainsFunc(st.Users, func(u User) bool { return u.GitHubID == id.ID && u.Email != email }) {
			return nil, ErrGitHubClaimed
		}
		if st.Users[i].GitHubID != 0 && st.Users[i].GitHubID != id.ID {
			return nil, ErrGitHubOther
		}
		if st.Users[i].GitHubID == 0 {
			st.Users[i].GitHubID = id.ID
			st.Users[i].GitHubLinked = unix(s.now())
		}
		st.Users[i].GitHubLogin = id.Login
		return []map[string]any{{"by": email, "action": "link-github", "github_id": id.ID, "github_login": id.Login, "via": "settings"}}, nil
	})
}

// UnlinkGitHub removes the link. It refuses when the account would be left with no way to sign in: no password, no
// Tailscale login, and no way to be sent a sign-in link (emailLinks is whether this factory can send mail).
func (s Store) UnlinkGitHub(by User, emailLinks bool) error {
	email := Normalize(by.Email)
	return s.update(func(st *State) ([]map[string]any, error) {
		i, ok := st.user(email)
		if !ok {
			return nil, ErrDenied
		}
		u := st.Users[i]
		if u.GitHubID == 0 {
			return nil, nil
		}
		if !u.HasPassword() && u.Tailscale == "" && !emailLinks {
			return nil, ErrLastSignIn
		}
		st.Users[i].GitHubID, st.Users[i].GitHubLogin, st.Users[i].GitHubLinked = 0, "", 0
		return []map[string]any{{"by": email, "action": "unlink-github", "github_id": u.GitHubID}}, nil
	})
}
