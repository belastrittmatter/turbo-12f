package access

import (
	"fmt"
	"time"
)

func (s Store) link(st *State, email, purpose string) (string, error) {
	t, err := secret()
	if err != nil {
		return "", err
	}
	st.Tokens[hash(t)] = token{Email: email, Purpose: purpose, Expires: unix(s.now().Add(LinkTTL))}
	return t, nil
}

func (s Store) linkedWithin(st *State, email string, d time.Duration) bool {
	oldest := unix(s.now().Add(-d + LinkTTL))
	for _, t := range st.Tokens {
		if t.Email == email && t.Purpose == PurposeSignIn && t.Expires > oldest {
			return true
		}
	}
	return false
}

func (s Store) Bootstrap() (string, error) {
	var t string
	err := s.update(func(st *State) ([]map[string]any, error) {
		var err error
		t, err = s.link(st, "", PurposeBootstrap)
		return []map[string]any{{"by": "shell", "action": "bootstrap-link"}}, err
	})
	return t, err
}

// SignInLink's ok is false for an unknown address and for one that was sent a link within SignInEvery; callers must
// answer the same either way so the page does not reveal who has an account.
func (s Store) SignInLink(email string) (link string, ok bool, err error) {
	email = Normalize(email)
	if st, err := s.Read(); err != nil {
		return "", false, err
	} else if _, found := st.user(email); !found {
		return "", false, nil
	}
	err = s.update(func(st *State) ([]map[string]any, error) {
		if _, found := st.user(email); !found || s.linkedWithin(st, email, SignInEvery) {
			return nil, nil
		}
		ok = true
		var err error
		link, err = s.link(st, email, PurposeSignIn)
		return nil, err
	})
	return link, ok, err
}

func (s Store) Redeem(link, email, password string) (sessionID string, u User, err error) {
	st, err := s.Read()
	if err != nil {
		return "", User{}, err
	}
	key := hash(link)
	t, found := st.Tokens[key]
	if !found || t.Expires < unix(s.now()) {
		return "", User{}, ErrLink
	}
	if t.Purpose == PurposeBootstrap {
		norm := Normalize(email)
		if !validEmail(norm) {
			return "", User{}, fmt.Errorf("%q is %w", email, ErrBadEmail)
		}
	}
	var pwHash string
	if password != "" {
		if pwHash, err = HashPassword(password); err != nil {
			return "", User{}, err
		}
	}
	err = s.update(func(st *State) ([]map[string]any, error) {
		t, found := st.Tokens[key]
		if !found || t.Expires < unix(s.now()) {
			return nil, ErrLink
		}
		delete(st.Tokens, key)
		var logged []map[string]any
		if t.Purpose == PurposeBootstrap {
			t.Email = Normalize(email)
			if !validEmail(t.Email) {
				return nil, fmt.Errorf("%q is %w", email, ErrBadEmail)
			}
			if err := st.makeOperator(t.Email, s.now()); err != nil {
				return nil, err
			}
			logged = append(logged, map[string]any{"by": "shell", "action": "operator-by-bootstrap", "email": t.Email})
		}
		i, ok := st.user(t.Email)
		if !ok {
			return nil, ErrLink
		}
		if pwHash != "" {
			st.Users[i].PasswordHash = pwHash
			st.revokeSessions(st.Users[i].Email, "")
			logged = append(logged, map[string]any{"by": t.Email, "action": "set-password", "via": t.Purpose})
		}
		u = st.Users[i]
		id, err := secret()
		if err != nil {
			return nil, err
		}
		sessionID = id
		st.clearInvites(u.Email)
		st.Sessions[hash(id)] = session{Email: u.Email, Expires: unix(s.now().Add(SessionTTL))}
		return append(logged, map[string]any{"by": u.Email, "action": "signed-in", "via": t.Purpose}), nil
	})
	return sessionID, u, err
}

func (s Store) SignInPassword(email, password string) (sessionID string, u User, err error) {
	email = Normalize(email)
	if len(password) > MaxPasswordBytes {
		return "", User{}, ErrCredentials
	}
	st, err := s.Read()
	if err != nil {
		return "", User{}, err
	}
	storedHash := ""
	if i, found := st.user(email); found {
		storedHash = st.Users[i].PasswordHash
	}
	if !VerifyPassword(storedHash, password) {
		return "", User{}, ErrCredentials
	}
	err = s.update(func(st *State) ([]map[string]any, error) {
		i, ok := st.user(email)
		if !ok || st.Users[i].PasswordHash == "" || st.Users[i].PasswordHash != storedHash {
			return nil, ErrCredentials
		}
		id, err := secret()
		if err != nil {
			return nil, err
		}
		sessionID = id
		u = st.Users[i]
		st.clearInvites(u.Email)
		st.Sessions[hash(id)] = session{Email: u.Email, Expires: unix(s.now().Add(SessionTTL))}
		return []map[string]any{{"by": u.Email, "action": "signed-in", "via": "password"}}, nil
	})
	return sessionID, u, err
}

func (s Store) CanSignInTailscale(login string) (bool, error) {
	login = Normalize(login)
	if !validTailscaleLogin(login) {
		return false, nil
	}
	st, err := s.Read()
	if err != nil {
		return false, err
	}
	_, found := st.userByTailscale(login)
	return found, nil
}

func (s Store) SignInTailscale(login string) (sessionID string, u User, ok bool, err error) {
	login = Normalize(login)
	if !validTailscaleLogin(login) {
		return "", User{}, false, nil
	}
	st, err := s.Read()
	if err != nil {
		return "", User{}, false, err
	}
	if _, found := st.userByTailscale(login); !found {
		return "", User{}, false, nil
	}
	err = s.update(func(st *State) ([]map[string]any, error) {
		i, found := st.userByTailscale(login)
		if !found {
			return nil, nil
		}
		id, err := secret()
		if err != nil {
			return nil, err
		}
		sessionID = id
		u = st.Users[i]
		ok = true
		st.clearInvites(u.Email)
		st.Sessions[hash(id)] = session{Email: u.Email, Expires: unix(s.now().Add(SessionTTL))}
		return []map[string]any{{"by": u.Email, "action": "signed-in", "via": "tailscale", "login": login}}, nil
	})
	return sessionID, u, ok, err
}

func (s Store) ChangeOwnPassword(by User, keepSessionID, current, next string) error {
	if err := ValidatePassword(next); err != nil {
		return err
	}
	email := Normalize(by.Email)
	st, err := s.Read()
	if err != nil {
		return err
	}
	i, ok := st.user(email)
	if !ok {
		return ErrDenied
	}
	storedHash := st.Users[i].PasswordHash
	if storedHash != "" && !VerifyPassword(storedHash, current) {
		return ErrCredentials
	}
	newHash, err := HashPassword(next)
	if err != nil {
		return err
	}
	keepHash := ""
	if keepSessionID != "" {
		keepHash = hash(keepSessionID)
	}
	return s.update(func(st *State) ([]map[string]any, error) {
		i, ok := st.user(email)
		if !ok {
			return nil, ErrDenied
		}
		if st.Users[i].PasswordHash != storedHash {
			return nil, ErrCredentials
		}
		st.Users[i].PasswordHash = newHash
		st.revokeSessions(st.Users[i].Email, keepHash)
		return []map[string]any{{"by": st.Users[i].Email, "action": "change-password"}}, nil
	})
}

func (s Store) SetUserPassword(by User, email, newPassword string) error {
	email = Normalize(email)
	newHash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	return s.update(func(st *State) ([]map[string]any, error) {
		if !s.stillOperator(st, by) {
			return nil, ErrDenied
		}
		i, ok := st.user(email)
		if !ok {
			return nil, fmt.Errorf("%s %w", email, ErrNoAccount)
		}
		st.Users[i].PasswordHash = newHash
		st.revokeSessions(email, "")
		return []map[string]any{{"by": by.Email, "action": "set-password", "email": email}}, nil
	})
}

func (s Store) SetPasswordFromShell(email, newPassword string, makeOperator bool) error {
	email = Normalize(email)
	if !validEmail(email) {
		return fmt.Errorf("%q is %w", email, ErrBadEmail)
	}
	newHash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	return s.update(func(st *State) ([]map[string]any, error) {
		if i, ok := st.user(email); ok {
			st.Users[i].PasswordHash = newHash
			if makeOperator {
				st.Users[i].Operator = true
			}
			st.revokeSessions(email, "")
		} else {
			if err := st.addUser(User{Email: email, Operator: makeOperator, PasswordHash: newHash, Created: unix(s.now())}); err != nil {
				return nil, err
			}
		}
		delete(st.Asking, email)
		return []map[string]any{{"by": "shell", "action": "set-password", "email": email, "operator": makeOperator}}, nil
	})
}

func (s Store) LinkOwnTailscale(by User, login string) error {
	email := Normalize(by.Email)
	login = Normalize(login)
	if login == "" {
		return fmt.Errorf("%q is %w", login, ErrBadTailscale)
	}
	return s.update(func(st *State) ([]map[string]any, error) {
		i, ok := st.user(email)
		if !ok {
			return nil, ErrDenied
		}
		if err := setTailscale(st, st.Users[i].Email, login); err != nil {
			return nil, err
		}
		return []map[string]any{{"by": st.Users[i].Email, "action": "link-own-tailscale", "tailscale": login}}, nil
	})
}

func (s Store) UnlinkOwnTailscale(by User) error {
	email := Normalize(by.Email)
	return s.update(func(st *State) ([]map[string]any, error) {
		i, ok := st.user(email)
		if !ok {
			return nil, ErrDenied
		}
		if st.Users[i].Tailscale == "" {
			return nil, nil
		}
		if err := setTailscale(st, st.Users[i].Email, ""); err != nil {
			return nil, err
		}
		return []map[string]any{{"by": st.Users[i].Email, "action": "unlink-own-tailscale"}}, nil
	})
}

func (s Store) SetTailscale(by User, email, login string) error {
	email = Normalize(email)
	login = Normalize(login)
	return s.update(func(st *State) ([]map[string]any, error) {
		if !s.stillOperator(st, by) {
			return nil, ErrDenied
		}
		if err := setTailscale(st, email, login); err != nil {
			return nil, err
		}
		return []map[string]any{{"by": by.Email, "action": "set-tailscale", "email": email, "login": login}}, nil
	})
}

func (s Store) SetTailscaleFromShell(email, login string) error {
	email = Normalize(email)
	login = Normalize(login)
	return s.update(func(st *State) ([]map[string]any, error) {
		if err := setTailscale(st, email, login); err != nil {
			return nil, err
		}
		return []map[string]any{{"by": "shell", "action": "set-tailscale", "email": email, "login": login}}, nil
	})
}

func (s Store) User(sessionID string) (User, bool, error) {
	st, err := s.Read()
	if err != nil || sessionID == "" {
		return User{}, false, err
	}
	ss, found := st.Sessions[hash(sessionID)]
	if !found || ss.Expires < unix(s.now()) {
		return User{}, false, nil
	}
	i, ok := st.user(ss.Email)
	if !ok {
		return User{}, false, nil
	}
	return st.Users[i], true, nil
}

func (s Store) SignOut(sessionID string) error {
	return s.update(func(st *State) ([]map[string]any, error) {
		delete(st.Sessions, hash(sessionID))
		return nil, nil
	})
}

func (s Store) MarkOnboardingDone(email string) error {
	email = Normalize(email)
	return s.update(func(st *State) ([]map[string]any, error) {
		i, ok := st.user(email)
		if !ok {
			return nil, fmt.Errorf("%s %w", email, ErrNoAccount)
		}
		if !st.Users[i].NeedsOnboarding {
			return nil, nil
		}
		st.Users[i].NeedsOnboarding = false
		return []map[string]any{{"by": email, "action": "onboarding-complete"}}, nil
	})
}
