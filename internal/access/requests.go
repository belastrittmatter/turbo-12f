package access

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
)

// codeAlphabet leaves out the characters people mix up when reading a code aloud (0/O, 1/I).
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

// TeamRequestOf is the live request of email for team slug.
func (st State) TeamRequestOf(slug, email string) (TeamRequest, bool) {
	r, ok := st.Requests[slug][email]
	return r, ok
}

// TeamRequests are the live requests for one team, oldest first.
func (st State) TeamRequests(slug string) []TeamRequest {
	out := make([]TeamRequest, 0, len(st.Requests[slug]))
	for _, r := range st.Requests[slug] {
		out = append(out, r)
	}
	sortRequests(out)
	return out
}

// RequestsToAnswer are the live requests for every team u can manage, oldest first: what u's inbox shows.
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

// RequestsBy are the live requests u made, oldest first.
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

// RequestTeamAccess is how someone who opened a team they are not on asks to join it. The request carries a fresh
// check code; asking again replaces the code. The team's admins see the request and the code in the app.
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
		if wt.Members[email] != "" || st.IsOperator(email) {
			return nil, inputError(fmt.Sprintf("you are already on %s", wt.Name))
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

// CancelTeamRequest withdraws the caller's own request.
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

// ApproveTeamRequest lets the person in with the chosen role. code is the one the admin checked with the person:
// a request asked for again carries a new code, and an admin must not let in a request they did not check.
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

// DenyTeamRequest turns the request down.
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
