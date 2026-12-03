package access

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
)

const codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func newCheckCode() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
	}
	return string(b), nil
}

func (st State) TeamRequestOf(slug, email string) (TeamRequest, bool) {
	r, ok := st.Requests[slug][email]
	return r, ok
}

func (st State) TeamRequests(slug string) []TeamRequest {
	out := make([]TeamRequest, 0, len(st.Requests[slug]))
	for _, r := range st.Requests[slug] {
		out = append(out, r)
	}
	sortRequests(out)
	return out
}

func (st State) RequestsToAnswer(u User) []TeamRequest {
	var out []TeamRequest
	for slug, byEmail := range st.Requests {
		if !st.CanManageTeam(u, slug) {
			continue
		}
		for _, r := range byEmail {
			out = append(out, r)
		}
	}
	sortRequests(out)
	return out
}

func (st State) RequestsBy(email string) []TeamRequest {
	var out []TeamRequest
	for _, byEmail := range st.Requests {
		if r, ok := byEmail[email]; ok {
			out = append(out, r)
		}
	}
	sortRequests(out)
	return out
}

func sortRequests(rs []TeamRequest) {
	slices.SortFunc(rs, func(a, b TeamRequest) int {
		switch {
		case a.Created != b.Created:
			if a.Created < b.Created {
				return -1
			}
			return 1
		case a.Slug != b.Slug:
			return strings.Compare(a.Slug, b.Slug)
		}
		return strings.Compare(a.Email, b.Email)
	})
}

func (s Store) RequestTeamAccess(by User, slug string) (TeamRequest, error) {
	slug = strings.TrimSpace(slug)
	email := Normalize(by.Email)
	code, err := newCheckCode()
	if err != nil {
		return TeamRequest{}, err
	}
	var req TeamRequest
	err = s.update(func(st *State) ([]map[string]any, error) {
		if _, ok := st.user(email); !ok {
			return nil, ErrDenied
		}
		wt, ok := st.Workspaces[slug]
		if !ok {
			return nil, inputError(fmt.Sprintf("team %q not found", slug))
		}
		if wt.Members[email] != "" {
			return nil, inputError(fmt.Sprintf("you are already on %s", wt.Name))
		}
		if _, pending := wt.Invites[email]; pending {
			return nil, inputError("you already have an invitation to this team; respond in Notifications")
		}
		_, again := st.Requests[slug][email]
		if !again {
			if len(st.Requests[slug]) >= MaxTeamRequests {
				return nil, ErrTeamBusy
			}
			if len(st.RequestsBy(email)) >= MaxPersonRequests {
				return nil, ErrTooManyAsks
			}
		}
		now := s.now()
		req = TeamRequest{Slug: slug, Email: email, Code: code, Created: unix(now), Expires: unix(now.Add(RequestTTL))}
		if st.Requests == nil {
			st.Requests = map[string]map[string]TeamRequest{}
		}
		if st.Requests[slug] == nil {
			st.Requests[slug] = map[string]TeamRequest{}
		}
		st.Requests[slug][email] = req
		return []map[string]any{{"by": email, "action": "request-team-access", "team": slug}}, nil
	})
	return req, err
}

func (s Store) CancelTeamRequest(by User, slug string) error {
	slug, email := strings.TrimSpace(slug), Normalize(by.Email)
	return s.update(func(st *State) ([]map[string]any, error) {
		if _, ok := st.Requests[slug][email]; !ok {
			return nil, nil
		}
		delete(st.Requests[slug], email)
		return []map[string]any{{"by": email, "action": "cancel-team-request", "team": slug}}, nil
	})
}

func (s Store) ApproveTeamRequest(by User, slug, email, code, role string) error {
	slug, email = strings.TrimSpace(slug), Normalize(email)
	role = strings.TrimSpace(role)
	if !validTeamRole(role) {
		return inputError(fmt.Sprintf("team role %q must be one of %s", role, teamRoleList))
	}
	return s.update(func(st *State) ([]map[string]any, error) {
		if !st.CanManageTeam(by, slug) {
			return nil, ErrDenied
		}
		wt, ok := st.Workspaces[slug]
		if !ok {
			return nil, inputError(fmt.Sprintf("team %q not found", slug))
		}
		r, ok := st.Requests[slug][email]
		if !ok || r.Code != strings.ToUpper(strings.TrimSpace(code)) {
			return nil, ErrAsked
		}
		if _, exists := st.user(email); !exists {
			return nil, ErrAsked
		}
		delete(st.Requests[slug], email)
		if wt.Members == nil {
			wt.Members = map[string]string{}
		}
		wt.Members[email] = role
		st.Workspaces[slug] = wt
		return []map[string]any{{"by": by.Email, "action": "approve-team-request", "team": slug, "email": email, "role": role}}, nil
	})
}

func (s Store) DenyTeamRequest(by User, slug, email string) error {
	slug, email = strings.TrimSpace(slug), Normalize(email)
	return s.update(func(st *State) ([]map[string]any, error) {
		if !st.CanManageTeam(by, slug) {
			return nil, ErrDenied
		}
		if _, ok := st.Requests[slug][email]; !ok {
			return nil, nil
		}
		delete(st.Requests[slug], email)
		return []map[string]any{{"by": by.Email, "action": "deny-team-request", "team": slug, "email": email}}, nil
	})
}
