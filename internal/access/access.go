package access

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	Viewer = "viewer"
	Editor = "editor"
)

const (
	LinkTTL     = 15 * time.Minute
	SignInEvery = time.Minute
	SessionTTL  = 30 * 24 * time.Hour
	AskTTL      = 24 * time.Hour
	MaxAsking   = 50
)

const (
	PurposeSignIn    = "sign-in"
	PurposeInvite    = "invite"
	PurposeBootstrap = "bootstrap"
)

var (
	ErrDenied           = errors.New("not allowed")
	ErrLink             = errors.New("this link is unknown, already used or expired; ask for a new one")
	ErrFull             = errors.New("too many people are waiting for access; ask an Operator to approve or deny them first")
	ErrAsked            = errors.New("this request for access is gone or changed; check the code with the person again")
	ErrBadEmail         = errors.New("not an email address")
	ErrBadTailscale     = errors.New("not a Tailscale login")
	ErrTailscaleClaimed = errors.New("already claimed")
	ErrNoAccount        = errors.New("has no account; invite them first")
	ErrBadInput         = errors.New("invalid input")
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
}

func (u User) HasPassword() bool { return u.PasswordHash != "" }

type token struct {
	Email   string  `json:"email,omitempty"`
	Purpose string  `json:"purpose"`
	Expires float64 `json:"expires"`
}

type session struct {
	Email   string  `json:"email"`
	Expires float64 `json:"expires"`
}

type pending struct {
	Session      string  `json:"session"`
	Created      float64 `json:"created"`
	Expires      float64 `json:"expires"`
	PasswordHash string  `json:"password_hash,omitempty"`
	Tailscale    string  `json:"tailscale,omitempty"`
}

type Asking struct {
	Email     string  `json:"email"`
	Code      string  `json:"code"`
	Created   float64 `json:"created"`
	Existing  bool    `json:"existing"`
	Operator  bool    `json:"operator"`
	Tailscale string  `json:"tailscale,omitempty"`
}

type State struct {
	Users      []User                       `json:"users"`
	Teams      map[string]map[string]string `json:"teams"`
	Workspaces map[string]WorkspaceTeam     `json:"workspaces,omitempty"`
	Tokens     map[string]token             `json:"tokens"`
	Sessions   map[string]session           `json:"sessions"`
	Testers    map[string][]string          `json:"testers,omitempty"`
	Asking     map[string]pending           `json:"asking,omitempty"`
}

type Store struct {
	Dir string
	Now func() time.Time
}

func Open(h record.Home) Store { return Store{Dir: filepath.Join(h.Dir, "access")} }

func (s Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s Store) path() string { return filepath.Join(s.Dir, "access.json") }

func (s Store) Read() (State, error) {
	st := State{}
	err := store.LoadJSON(s.path(), &st)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if st.Teams == nil {
		st.Teams = map[string]map[string]string{}
	}
	if st.Workspaces == nil {
		st.Workspaces = map[string]WorkspaceTeam{}
	}
	if st.Tokens == nil {
		st.Tokens = map[string]token{}
	}
	if st.Sessions == nil {
		st.Sessions = map[string]session{}
	}
	if st.Asking == nil {
		st.Asking = map[string]pending{}
	}
	return st, err
}

// update runs fn under the access lock: the server and `t12 ui --bootstrap` may write at once.
func (s Store) update(fn func(*State) ([]map[string]any, error)) error {
	if err := store.MkdirPrivate(s.Dir); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(s.Dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	st, err := s.Read()
	if err != nil {
		return err
	}
	now := unix(s.now())
	for k, p := range st.Asking {
		if p.Expires < now {
			delete(st.Asking, k)
		}
	}
	logged, err := fn(&st)
	if err != nil {
		return err
	}
	for k, t := range st.Tokens {
		if t.Expires < now {
			delete(st.Tokens, k)
		}
	}
	for k, ss := range st.Sessions {
		if ss.Expires < now {
			delete(st.Sessions, k)
		}
	}
	if err := store.SaveJSON(s.path(), st); err != nil {
		return err
	}
	if len(logged) == 0 {
		return nil
	}
	return appendLog(filepath.Join(s.Dir, "log.jsonl"), now, logged)
}

func appendLog(path string, now float64, logged []map[string]any) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	for _, entry := range logged {
		entry["at"] = now
		line, err := json.Marshal(entry)
		if err != nil {
			_ = f.Close()
			return err
		}
		if _, err := f.Write(append(line, '\n')); err != nil {
			_ = f.Close()
			return err
		}
	}
	return f.Close()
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
