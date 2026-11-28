package access

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type AskOptions struct {
	Password      string
	Tailscale     string
	FirstOperator bool
}

func (s Store) Withdraw(sessionID string) error {
	return s.update(func(st *State) ([]map[string]any, error) {
		h := hash(sessionID)
		for email, p := range st.Asking {
			if p.Session == h {
				delete(st.Asking, email)
				return nil, nil
			}
		}
		return nil, nil
	})
}

func checkCode(sessionHash string) string {
	return strings.ToUpper(store.SHA256([]byte("code:" + sessionHash))[:6])
}

// AskAccess's signedIn is true when opts.FirstOperator is set and the factory has no Operator yet: the asker becomes
// it. Otherwise the session waits until an Operator approves it.
func (s Store) AskAccess(email string, opts AskOptions) (sessionID string, signedIn bool, err error) {
	email = Normalize(email)
	tailscale := Normalize(opts.Tailscale)
	if !validEmail(email) {
		return "", false, fmt.Errorf("%q is %w", email, ErrBadEmail)
	}
	if tailscale != "" && !validTailscaleLogin(tailscale) {
		return "", false, fmt.Errorf("%q is %w", tailscale, ErrBadTailscale)
	}
	if opts.Password != "" {
		if err := ValidatePassword(opts.Password); err != nil {
			return "", false, err
		}
	}
	st, err := s.Read()
	if err != nil {
		return "", false, err
	}
	if !(opts.FirstOperator && st.operators() == 0) {
		if _, again := st.Asking[email]; !again && len(st.Asking) >= MaxAsking {
			return "", false, ErrFull
		}
	}
	var pwHash string
	if opts.Password != "" {
		if pwHash, err = HashPassword(opts.Password); err != nil {
			return "", false, err
		}
	}
	id, err := secret()
	if err != nil {
		return "", false, err
	}
	err = s.update(func(st *State) ([]map[string]any, error) {
		now := s.now()
		if opts.FirstOperator && st.operators() == 0 {
			if err := st.makeOperator(email, now); err != nil {
				return nil, err
			}
			if i, ok := st.user(email); ok {
				if pwHash != "" {
					st.Users[i].PasswordHash = pwHash
				}
				if tailscale != "" && st.Users[i].Tailscale == "" && !tailscaleClaimed(st, i, tailscale) {
					st.Users[i].Tailscale = tailscale
				}
			}
			delete(st.Asking, email)
			st.Sessions[hash(id)] = session{Email: email, Expires: unix(now.Add(SessionTTL))}
			signedIn = true
			return []map[string]any{{"by": email, "action": "operator-by-first-sign-up"}}, nil
		}
		if _, again := st.Asking[email]; !again && len(st.Asking) >= MaxAsking {
			return nil, ErrFull
		}
		st.Asking[email] = pending{
			Session:      hash(id),
			Created:      unix(now),
			Expires:      unix(now.Add(AskTTL)),
			PasswordHash: pwHash,
			Tailscale:    tailscale,
		}
		return nil, nil
	})
	if err != nil {
		return "", false, err
	}
	return id, signedIn, nil
}

func (s Store) Asked(sessionID string) (Asking, bool, error) {
	st, err := s.Read()
	if err != nil || sessionID == "" {
		return Asking{}, false, err
	}
	h, now := hash(sessionID), unix(s.now())
	for email, p := range st.Asking {
		if p.Session == h && p.Expires >= now {
			return Asking{Email: email, Code: checkCode(h), Created: p.Created}, true, nil
		}
	}
	return Asking{}, false, nil
}

func (s Store) Waiting(st State) []Asking {
	now := unix(s.now())
	out := []Asking{}
	for email, p := range st.Asking {
		if p.Expires >= now {
			a := Asking{Email: email, Code: checkCode(p.Session), Created: p.Created, Tailscale: p.Tailscale}
			if i, ok := st.user(email); ok {
				a.Existing, a.Operator = true, st.Users[i].Operator
			}
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b Asking) int { return cmp.Compare(a.Created, b.Created) })
	return out
}

// Approve takes the code the Operator checked with the person: a new request for the same address replaces the
// code, and the Operator must not let in a session they did not check.
func (s Store) Approve(by User, email, code string) error {
	email = Normalize(email)
	return s.update(func(st *State) ([]map[string]any, error) {
		if !s.stillOperator(st, by) {
			return nil, ErrDenied
		}
		p, ok := st.Asking[email]
		if !ok || checkCode(p.Session) != strings.ToUpper(strings.TrimSpace(code)) {
			return nil, ErrAsked
		}
		delete(st.Asking, email)
		entry := map[string]any{"by": by.Email, "action": "approve-access", "email": email}
		if i, ok := st.user(email); ok {
			entry["existing"] = true
			if p.Tailscale != "" && st.Users[i].Tailscale == "" && !tailscaleClaimed(st, i, p.Tailscale) {
				st.Users[i].Tailscale = p.Tailscale
				entry["tailscale"] = p.Tailscale
			}
		} else {
			ts := p.Tailscale
			if ts != "" && tailscaleClaimed(st, -1, ts) {
				ts = ""
			}
			if err := st.addUser(User{Email: email, Created: unix(s.now()), PasswordHash: p.PasswordHash, Tailscale: ts}); err != nil {
				return nil, err
			}
			if ts != "" {
				entry["tailscale"] = ts
			}
		}
		st.Sessions[p.Session] = session{Email: email, Expires: unix(s.now().Add(SessionTTL))}
		return []map[string]any{entry}, nil
	})
}

func (s Store) Deny(by User, email string) error {
	email = Normalize(email)
	return s.update(func(st *State) ([]map[string]any, error) {
		if !s.stillOperator(st, by) {
			return nil, ErrDenied
		}
		if _, ok := st.Asking[email]; !ok {
			return nil, nil
		}
		delete(st.Asking, email)
		return []map[string]any{{"by": by.Email, "action": "deny-access", "email": email}}, nil
	})
}

func (s Store) DenyAll(by User) error {
	return s.update(func(st *State) ([]map[string]any, error) {
		if !s.stillOperator(st, by) {
			return nil, ErrDenied
		}
		n := len(st.Asking)
		if n == 0 {
			return nil, nil
		}
		clear(st.Asking)
		return []map[string]any{{"by": by.Email, "action": "deny-all-access", "count": n}}, nil
	})
}
