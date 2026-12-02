package access

import (
	"fmt"
	"slices"
)

type SignUpOptions struct {
	Password      string
	Tailscale     string
	FirstOperator bool
	Mail          bool
	Local         bool
}

type SignUpResult struct {
	SessionID string
	Link      string
	Existing  bool
}

func (s Store) SignUp(email string, opts SignUpOptions) (SignUpResult, error) {
	email = Normalize(email)
	tailscale := Normalize(opts.Tailscale)
	if !validEmail(email) {
		return SignUpResult{}, fmt.Errorf("%q is %w", email, ErrBadEmail)
	}
	if tailscale != "" && !validTailscaleLogin(tailscale) {
		return SignUpResult{}, fmt.Errorf("%q is %w", tailscale, ErrBadTailscale)
	}
	var pwHash string
	if opts.Password != "" {
		if err := ValidatePassword(opts.Password); err != nil {
			return SignUpResult{}, err
		}
		var err error
		if pwHash, err = HashPassword(opts.Password); err != nil {
			return SignUpResult{}, err
		}
	}
	id, err := secret()
	if err != nil {
		return SignUpResult{}, err
	}
	var res SignUpResult
	err = s.update(func(st *State) ([]map[string]any, error) {
		res = SignUpResult{}
		now := s.now()
		_, exists := st.user(email)
		first := opts.FirstOperator && st.operators() == 0
		switch {
		case exists && first:
			return nil, inputError(fmt.Sprintf("%s already has an account; sign in instead", email))
		case exists && !opts.Mail:
			return nil, inputError(fmt.Sprintf("%s already has an account; sign in instead", email))
		case exists:
			res.Existing = true
			return nil, nil
		case !first && opts.Mail:
			if s.linkedWithin(st, email, PurposeVerify, SignInEvery) {
				return nil, nil
			}
			t, err := secret()
			if err != nil {
				return nil, err
			}
			st.Tokens[hash(t)] = token{Email: email, Purpose: PurposeVerify, Payload: pwHash, Expires: unix(now.Add(LinkTTL))}
			res.Link = t
			return nil, nil
		case !first && !opts.Local:
			return nil, ErrNoMail
		}
		u := User{Email: email, Operator: first, Created: unix(now), PasswordHash: pwHash}
		if tailscale != "" && !tailscaleClaimed(st, -1, tailscale) {
			u.Tailscale = tailscale
		}
		if err := st.addUser(u); err != nil {
			return nil, err
		}
		st.Sessions[hash(id)] = session{Email: email, Expires: unix(now.Add(SessionTTL))}
		res.SessionID = id
		action := "sign-up"
		if first {
			action = "operator-by-first-sign-up"
		}
		return []map[string]any{{"by": email, "action": action, "via": "email"}}, nil
	})
	return res, err
}

func (st *State) createdByGitHub(id GitHubIdentity, email string, operator bool, created float64) error {
	return st.addUser(User{Email: email, Operator: operator, Created: created, GitHubID: id.ID, GitHubLogin: id.Login, GitHubLinked: created})
}

func (s Store) SignInGitHub(id GitHubIdentity, opts SignUpOptions) (sessionID string, err error) {
	if id.ID <= 0 {
		return "", fmt.Errorf("github user id: %w", ErrBadInput)
	}
	emails := usableEmails(id.Emails)
	err = s.update(func(st *State) ([]map[string]any, error) {
		sessionID = ""
		now := s.now()
		i := slices.IndexFunc(st.Users, func(u User) bool { return u.GitHubID == id.ID })
		var logged []map[string]any
		if i < 0 {
			for _, e := range emails {
				if j, ok := st.user(e); ok {
					i = j
					break
				}
			}
			switch {
			case i >= 0:
				if st.Users[i].GitHubID != 0 {
					return nil, ErrGitHubOther
				}
				st.Users[i].GitHubID = id.ID
				st.Users[i].GitHubLinked = unix(now)
				logged = append(logged, map[string]any{"by": st.Users[i].Email, "action": "link-github", "github_id": id.ID, "github_login": id.Login, "via": "verified-email"})
			case len(emails) == 0:
				return nil, ErrGitHubNoEmail
			default:
				first := opts.FirstOperator && st.operators() == 0
				if err := st.createdByGitHub(id, emails[0], first, unix(now)); err != nil {
					return nil, err
				}
				i, _ = st.user(emails[0])
				action := "sign-up"
				if first {
					action = "operator-by-first-sign-up"
				}
				logged = append(logged, map[string]any{"by": emails[0], "action": action, "via": "github", "github_id": id.ID, "github_login": id.Login})
			}
		}
		st.Users[i].GitHubLogin = id.Login
		sid, err := secret()
		if err != nil {
			return nil, err
		}
		sessionID = sid
		st.clearInvites(st.Users[i].Email)
		st.Sessions[hash(sid)] = session{Email: st.Users[i].Email, Expires: unix(now.Add(SessionTTL))}
		return append(logged, map[string]any{"by": st.Users[i].Email, "action": "signed-in", "via": "github"}), nil
	})
	return sessionID, err
}
