package access

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Project levels: what a person may do in one project. Client is the level of a team's client: they ask for work
// and sign off their own requests, but do not run the factory.
const (
	Viewer = "viewer"
	Editor = "editor"
	Client = "client"
)

const (
	LinkTTL     = 15 * time.Minute
	SignInEvery = time.Minute
	SessionTTL  = 30 * 24 * time.Hour
	// RequestTTL is how long a request for team access waits for an admin.
	RequestTTL = 7 * 24 * time.Hour
	// MaxTeamRequests bounds the waiting requests of one team and of one person, so nobody can flood an inbox.
	MaxTeamRequests   = 50
	MaxPersonRequests = 5
)

const (
	PurposeSignIn    = "sign-in"
	PurposeInvite    = "invite"
	PurposeVerify    = "verify"
	PurposeBootstrap = "bootstrap"
)

var (
	ErrDenied           = errors.New("not allowed")
	ErrLink             = errors.New("this link is unknown, already used or expired; ask for a new one")
	ErrAsked            = errors.New("this request for access is gone or changed; check the code with the person again")
	ErrTeamBusy         = errors.New("too many people are waiting for access to this team; ask a team admin to answer them first")
	ErrTooManyAsks      = errors.New("you already asked several teams for access; wait for an answer or cancel one first")
	ErrNoMail           = errors.New("signing up with an email address needs this factory to send mail; continue with GitHub or ask for an invite")
	ErrBadEmail         = errors.New("not an email address")
	ErrBadTailscale     = errors.New("not a Tailscale login")
	ErrTailscaleClaimed = errors.New("already claimed")
	ErrNoAccount        = errors.New("has no account; invite them first")
	ErrBadInput         = errors.New("invalid input")
	ErrGitHubClaimed    = errors.New("that GitHub account is already linked to another account")
	ErrGitHubOther      = errors.New("this account is linked to a different GitHub account; disconnect that one first")
	ErrLastSignIn       = errors.New("GitHub is the only way this account can sign in; set a password or link Tailscale first")
)

type inputError string

func (e inputError) Error() string { return string(e) }
func (e inputError) Unwrap() error { return ErrBadInput }

type User struct {
	Email           string  `json:"email"`
	Operator        bool    `json:"operator,omitempty"`
	Created         float64 `json:"created"`
	PasswordHash    string  `json:"password_hash,omitempty"`
	Tailscale       string  `json:"tailscale,omitempty"`
	NeedsOnboarding bool    `json:"needs_onboarding,omitempty"`
	Handle          string  `json:"handle,omitempty"`
	// GitHubID is the numeric GitHub user id this account is linked to (0 when none). The login is for display only.
	// Avatar is "" (initials), "preset:<name>" or "blob:<sha256>"; see avatar.go.
	Avatar       string  `json:"avatar,omitempty"`
	GitHubID     int64   `json:"github_id,omitempty"`
	GitHubLogin  string  `json:"github_login,omitempty"`
	GitHubLinked float64 `json:"github_linked,omitempty"`
}

func (u User) HasPassword() bool { return u.PasswordHash != "" }

type token struct {
	Email   string `json:"email,omitempty"`
	Purpose string `json:"purpose"`
	// Payload is what a verify link carries to the account it creates: the password hash the person chose.
	Payload string  `json:"payload,omitempty"`
	Expires float64 `json:"expires"`
}

type session struct {
	Email   string  `json:"email"`
	Expires float64 `json:"expires"`
}

// TeamRequest is a person's request to join a team they are not on. Code is the short check code the person reads
// out to a team admin, who sees the same code next to the request in the app.
type TeamRequest struct {
	Slug    string  `json:"slug"`
	Email   string  `json:"email"`
	Code    string  `json:"code"`
	Created float64 `json:"created"`
	Expires float64 `json:"expires"`
}

type State struct {
	Users      []User                       `json:"users"`
	Teams      map[string]map[string]string `json:"teams"`
	Workspaces map[string]WorkspaceTeam     `json:"workspaces,omitempty"`
	Tokens     map[string]token             `json:"tokens"`
	Sessions   map[string]session           `json:"sessions"`
	Testers    map[string][]string          `json:"testers,omitempty"`
	// Requests are the waiting requests for team access, by team slug then email.
	Requests map[string]map[string]TeamRequest `json:"requests,omitempty"`
}

// Store reads and writes the identity tables. Open it with the process's database client.
type Store struct {
	DB  *db.Client
	Now func() time.Time

	// cache is shared by every copy of the Store that Open returned; a Store built as a literal has none and reads
	// the database each time.
	cache *cache
}

func Open(c *db.Client) Store { return Store{DB: c, cache: newCache()} }

func (s Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func unix(t time.Time) float64 { return float64(t.UnixMilli()) / 1000 }

func secret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hash(secret string) string { return store.SHA256([]byte(secret)) }

func Normalize(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func validEmail(email string) bool {
	at := strings.IndexByte(email, '@')
	return at > 0 && at < len(email)-1 && !strings.ContainsAny(email, " \t\r\n<>\"") && strings.Contains(email[at:], ".")
}

func validTailscaleLogin(login string) bool {
	at := strings.IndexByte(login, '@')
	return at > 0 && at < len(login)-1 && !strings.ContainsAny(login, " \t\r\n<>\"")
}

func (st *State) user(email string) (int, bool) {
	i := slices.IndexFunc(st.Users, func(u User) bool { return u.Email == email })
	return i, i >= 0
}

func (st *State) userByTailscale(login string) (int, bool) {
	if i := slices.IndexFunc(st.Users, func(u User) bool { return u.Tailscale != "" && u.Tailscale == login }); i >= 0 {
		return i, true
	}
	i := slices.IndexFunc(st.Users, func(u User) bool { return u.Email == login })
	return i, i >= 0
}

func (st *State) emailClaimedAsTailscale(email string) bool {
	return slices.ContainsFunc(st.Users, func(u User) bool {
		return u.Email != email && u.Tailscale == email
	})
}

func (st *State) addUser(u User) error {
	if st.emailClaimedAsTailscale(u.Email) {
		return fmt.Errorf("Tailscale login %s is %w", u.Email, ErrTailscaleClaimed)
	}
	u.NeedsOnboarding = true
	st.Users = append(st.Users, u)
	return nil
}

func (st *State) revokeSessions(email, keepSessionHash string) {
	for k, ss := range st.Sessions {
		if ss.Email == email && (keepSessionHash == "" || k != keepSessionHash) {
			delete(st.Sessions, k)
		}
	}
}

func (st *State) operators() int {
	n := 0
	for _, u := range st.Users {
		if u.Operator {
			n++
		}
	}
	return n
}

func (st State) HasOperator() bool { return st.operators() > 0 }

func (st *State) makeOperator(email string, now time.Time) error {
	if i, ok := st.user(email); ok {
		st.Users[i].Operator = true
		return nil
	}
	return st.addUser(User{Email: email, Operator: true, Created: unix(now)})
}

func (s Store) stillOperator(st *State, by User) bool {
	i, ok := st.user(by.Email)
	return ok && st.Users[i].Operator
}

func tailscaleClaimed(st *State, ignoreIdx int, login string) bool {
	for j, u := range st.Users {
		if j != ignoreIdx && (u.Email == login || u.Tailscale == login) {
			return true
		}
	}
	return false
}

func setTailscale(st *State, email, login string) error {
	email = Normalize(email)
	login = Normalize(login)
	i, ok := st.user(email)
	if !ok {
		return fmt.Errorf("%s %w", email, ErrNoAccount)
	}
	if login != "" {
		if !validTailscaleLogin(login) {
			return fmt.Errorf("%q is %w", login, ErrBadTailscale)
		}
		if tailscaleClaimed(st, i, login) {
			return fmt.Errorf("Tailscale login %s is %w", login, ErrTailscaleClaimed)
		}
	}
	st.Users[i].Tailscale = login
	return nil
}
