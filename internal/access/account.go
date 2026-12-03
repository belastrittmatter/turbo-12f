package access

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var reservedHandles = map[string]bool{
	"admin": true, "administrator": true, "operator": true, "system": true, "factory": true, "observer": true,
	"everyone": true, "me": true, "here": true, "team": true, "support": true, "root": true, "t12": true, "turbo-12f": true,
}

var handleRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,29}$`)

func NormalizeHandle(handle string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(handle)), "@")
}

func (st State) HandleOwner(handle string) (string, bool) {
	handle = NormalizeHandle(handle)
	if handle == "" {
		return "", false
	}
	for _, u := range st.Users {
		if u.Handle == handle {
			return u.Email, true
		}
	}
	return "", false
}

func (s Store) SetHandle(by User, handle string) error {
	handle = NormalizeHandle(handle)
	if handle != "" && !handleRe.MatchString(handle) {
		return inputError("a handle is 2-30 characters: lowercase letters, digits, hyphens or underscores, starting with a letter or digit")
	}
	if reservedHandles[handle] {
		return inputError(fmt.Sprintf("the handle @%s is reserved; choose another", handle))
	}
	email := Normalize(by.Email)
	return s.update(func(st *State) ([]map[string]any, error) {
		i, ok := st.user(email)
		if !ok {
			return nil, ErrDenied
		}
		if handle != "" {
			if owner, taken := st.HandleOwner(handle); taken && owner != email {
				return nil, inputError(fmt.Sprintf("the handle @%s is already taken", handle))
			}
		}
		if st.Users[i].Handle == handle {
			return nil, nil
		}
		st.Users[i].Handle = handle
		return []map[string]any{{"by": email, "action": "set-handle", "handle": handle}}, nil
	})
}

func (s Store) SignOutOthers(by User, keepSessionID string) (int, error) {
	email := Normalize(by.Email)
	keep := ""
	if keepSessionID != "" {
		keep = hash(keepSessionID)
	}
	ended := 0
	err := s.update(func(st *State) ([]map[string]any, error) {
		ended = 0
		if _, ok := st.user(email); !ok {
			return nil, ErrDenied
		}
		for k, ss := range st.Sessions {
			if ss.Email == email && k != keep {
				ended++
			}
		}
		if ended == 0 {
			return nil, nil
		}
		st.revokeSessions(email, keep)
		return []map[string]any{{"by": email, "action": "sign-out-other-sessions", "count": ended}}, nil
	})
	return ended, err
}

func (wt WorkspaceTeam) adminCount() int {
	n := 0
	for _, r := range wt.Members {
		if r == TeamAdmin {
			n++
		}
	}
	return n
}

func (st State) DeleteBlockers(email string) []string {
	email = Normalize(email)
	var out []string
	slugs := make([]string, 0, len(st.Workspaces))
	for slug := range st.Workspaces {
		slugs = append(slugs, slug)
	}
	slices.Sort(slugs)
	for _, slug := range slugs {
		wt := st.Workspaces[slug]
		if wt.Members[email] != TeamAdmin || wt.adminCount() != 1 || len(wt.Members) < 2 {
			continue
		}
		others := len(wt.Members) - 1
		out = append(out, fmt.Sprintf("You are the only admin of team %s, which still has %d other %s. Make someone else an admin, or remove them, first.",
			wt.Name, others, plural(others, "member", "members")))
	}
	if i, ok := st.user(email); ok && st.Users[i].Operator && st.operators() == 1 {
		out = append(out, "You are the only Operator. Hand the Operator role to someone else first.")
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func (st *State) purgeUser(email string) {
	st.Users = slices.DeleteFunc(st.Users, func(u User) bool { return u.Email == email })
	for project, members := range st.Teams {
		delete(members, email)
		if len(members) == 0 {
			delete(st.Teams, project)
		}
	}
	for slug, wt := range st.Workspaces {
		delete(wt.Members, email)
		delete(wt.Invites, email)
		if len(wt.Members) == 0 {
			delete(st.Workspaces, slug)
			delete(st.Requests, slug)
			continue
		}
		st.Workspaces[slug] = wt
	}
	for req, emails := range st.Testers {
		st.Testers[req] = slices.DeleteFunc(emails, func(e string) bool { return e == email })
		if len(st.Testers[req]) == 0 {
			delete(st.Testers, req)
		}
	}
	for k, t := range st.Tokens {
		if t.Email == email {
			delete(st.Tokens, k)
		}
	}
	for slug, byEmail := range st.Requests {
		delete(byEmail, email)
		if len(byEmail) == 0 {
			delete(st.Requests, slug)
		}
	}
	st.revokeSessions(email, "")
}

func (s Store) DeleteAccount(by User) error {
	email := Normalize(by.Email)
	return s.update(func(st *State) ([]map[string]any, error) {
		if _, ok := st.user(email); !ok {
			return nil, ErrDenied
		}
		if blockers := st.DeleteBlockers(email); len(blockers) > 0 {
			return nil, inputError(strings.Join(blockers, " "))
		}
		st.purgeUser(email)
		return []map[string]any{{"by": email, "action": "delete-account"}}, nil
	})

}


func (s Store) RemoveTeamMember(by User, teamSlug, email string) error {
	teamSlug = strings.TrimSpace(teamSlug)
	email = Normalize(email)
	return s.update(func(st *State) ([]map[string]any, error) {
		if !st.CanManageTeam(by, teamSlug) {
			return nil, ErrDenied
		}
		wt, ok := st.Workspaces[teamSlug]
		if !ok {
			return nil, inputError(fmt.Sprintf("team %q not found", teamSlug))
		}
		role, on := wt.Members[email]
		if !on {
			return nil, inputError(fmt.Sprintf("%s is not on team %s", email, teamSlug))
		}
		if role == TeamAdmin && wt.adminCount() <= 1 {
			return nil, inputError("the last team admin cannot be removed; make another admin first")
		}
		delete(wt.Members, email)
		st.Workspaces[teamSlug] = wt
		return []map[string]any{{"by": by.Email, "action": "remove-team-member", "team": teamSlug, "email": email}}, nil
	})
}

func (s Store) RevokeTeamInvite(by User, teamSlug, email, id string) error {
	teamSlug, email = strings.TrimSpace(teamSlug), Normalize(email)
	sender := Normalize(by.Email)
	return s.update(func(st *State) ([]map[string]any, error) {
		wt := st.Workspaces[teamSlug]
		inv, pending := wt.Invites[email]
		if !pending || inv.ID != id {
			return nil, inputError("this invitation is no longer pending")
		}
		if sender != inv.By {
			return nil, ErrDenied
		}
		st.removeInvite(wt, email, inv)
		return []map[string]any{{"by": sender, "action": "revoke-team-invite", "team": teamSlug, "email": email}}, nil
	})
}

func (s Store) RespondToTeamInvite(by User, teamSlug, id string, accept bool) error {
	teamSlug, email := strings.TrimSpace(teamSlug), Normalize(by.Email)
	return s.update(func(st *State) ([]map[string]any, error) {
		wt := st.Workspaces[teamSlug]
		inv, pending := wt.Invites[email]
		if !pending || inv.ID != id {
			return nil, inputError("this invitation is no longer pending")
		}
		st.removeInvite(wt, email, inv)
		action := "decline-team-invite"
		if accept {
			wt.Members[email] = inv.Role
			action = "accept-team-invite"
			if _, exists := st.user(inv.By); exists {
				st.acceptance = &teamAcceptance{To: inv.By, ID: inv.ID, Team: teamSlug, Name: wt.Name, Email: email}
			}
		}
		return []map[string]any{{"by": email, "action": action, "team": teamSlug, "role": inv.Role}}, nil
	})
}

func (st *State) removeInvite(team WorkspaceTeam, email string, inv TeamInvite) {
	delete(team.Invites, email)
	for k, t := range st.Tokens {
		if t.Email == email && t.Purpose == PurposeInvite && t.Payload == inv.ID {
			delete(st.Tokens, k)
		}
	}
}
