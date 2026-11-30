package access

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// reservedHandles are names that would pass for the factory or for everyone.
var reservedHandles = map[string]bool{
	"admin": true, "administrator": true, "operator": true, "system": true, "factory": true, "observer": true,
	"everyone": true, "me": true, "here": true, "team": true, "support": true, "root": true, "t12": true, "turbo-12f": true,
}

var handleRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,29}$`)

// NormalizeHandle trims, lowercases and drops one leading "@".
func NormalizeHandle(handle string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(handle)), "@")
}

// HandleOwner returns the email of the account that claimed handle.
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

// SetHandle claims a unique public handle for the signed-in account; an empty handle clears it.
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

// SignOutOthers ends every session of the account except the current one and returns how many it ended.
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

func (wt WorkspaceTeam) ownerCount() int {
	n := 0
	for _, r := range wt.Members {
		if r == TeamOwner {
			n++
		}
	}
	return n
}

// DeleteBlockers lists why the account cannot be deleted yet, one clear sentence each.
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
		if wt.Members[email] != TeamOwner || wt.ownerCount() != 1 || len(wt.Members) < 2 {
			continue
		}
		others := len(wt.Members) - 1
		out = append(out, fmt.Sprintf("You are the only owner of team %s, which still has %d other %s. Make someone else an owner, or remove them, first.",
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

// purgeUser removes every trace of an account from state: the user, project and team memberships, invites, tokens,
// sessions and any waiting request for team access. Teams left with no member are deleted.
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

// DeleteAccount removes the signed-in account, its memberships and sessions. It refuses while the account is the
// only owner of a team that still has other members, or the only Operator.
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

// clearInvites marks every pending team invite of email as accepted: the person has signed in.
func (st *State) clearInvites(email string) {
	for slug, wt := range st.Workspaces {
		if _, pending := wt.Invites[email]; pending {
			delete(wt.Invites, email)
			st.Workspaces[slug] = wt
		}
	}
}

func (st State) memberOfAnotherTeam(email, exceptSlug string) bool {
	for slug, wt := range st.Workspaces {
		if slug != exceptSlug && wt.Members[email] != "" {
			return true
		}
	}
	for _, members := range st.Teams {
		if _, on := members[email]; on {
			return true
		}
	}
	for _, emails := range st.Testers {
		if slices.Contains(emails, email) {
			return true
		}
	}
	return false
}

// RemoveTeamMember takes email off a team. The last owner cannot be removed by a team owner; an Operator can.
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
		if role == TeamOwner && wt.ownerCount() <= 1 && !st.IsOperator(by.Email) {
			return nil, inputError("the last team owner cannot be removed; assign another owner first")
		}
		delete(wt.Members, email)
		delete(wt.Invites, email)
		st.Workspaces[teamSlug] = wt
		return []map[string]any{{"by": by.Email, "action": "remove-team-member", "team": teamSlug, "email": email}}, nil
	})
}

// RevokeTeamInvite withdraws an invite that has not been accepted yet. The invited account is deleted when this
// invite was the only thing it had.
func (s Store) RevokeTeamInvite(by User, teamSlug, email string) error {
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
		if _, pending := wt.Invites[email]; !pending {
			return nil, inputError(fmt.Sprintf("%s has no pending invite to team %s", email, teamSlug))
		}
		delete(wt.Members, email)
		delete(wt.Invites, email)
		st.Workspaces[teamSlug] = wt
		for k, t := range st.Tokens {
			if t.Email == email && t.Purpose == PurposeInvite {
				delete(st.Tokens, k)
			}
		}
		if i, found := st.user(email); found && st.Users[i].NeedsOnboarding && !st.Users[i].Operator && !st.memberOfAnotherTeam(email, teamSlug) {
			st.purgeUser(email)
		}
		return []map[string]any{{"by": by.Email, "action": "revoke-team-invite", "team": teamSlug, "email": email}}, nil
	})
}
