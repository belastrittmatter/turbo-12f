package access

import (
	"cmp"
	"crypto/rand"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

type WorkspaceTeam struct {
	Slug        string                `json:"slug"`
	Name        string                `json:"name"`
	Description string                `json:"description,omitempty"`
	Icon        string                `json:"icon,omitempty"`
	Created     float64               `json:"created"`
	CreatedBy   string                `json:"created_by,omitempty"`
	Members     map[string]string     `json:"members"`
	Projects    []string              `json:"projects,omitempty"`
	Invites     map[string]TeamInvite `json:"invites,omitempty"`
}

type TeamInvite struct {
	ID      string  `json:"id"`
	Role    string  `json:"role"`
	By      string  `json:"by"`
	Created float64 `json:"created"`
}

type TeamInheritedMember struct {
	Email string
	Role  string
}

var teamSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}$`)

func slugifyTeamName(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 38 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

func (st State) TeamOfProject(project string) (WorkspaceTeam, bool) {
	project = strings.TrimSpace(project)
	if project == "" || len(st.Workspaces) == 0 {
		return WorkspaceTeam{}, false
	}
	slugs := make([]string, 0, len(st.Workspaces))
	for slug := range st.Workspaces {
		slugs = append(slugs, slug)
	}
	slices.Sort(slugs)
	for _, slug := range slugs {
		wt := st.Workspaces[slug]
		if slices.Contains(wt.Projects, project) {
			return wt, true
		}
	}
	return WorkspaceTeam{}, false
}

func (st State) CanSeeTeam(u User, teamSlug string) bool { return st.TeamRole(u, teamSlug) != "" }

func (st State) CanManageTeam(u User, teamSlug string) bool { return st.TeamCaps(u, teamSlug).Manage }

func (st State) VisibleTeams(u User) []WorkspaceTeam {
	out := make([]WorkspaceTeam, 0, len(st.Workspaces))
	for _, wt := range st.Workspaces {
		if st.CanSeeTeam(u, wt.Slug) {
			out = append(out, wt)
		}
	}
	slices.SortFunc(out, func(a, b WorkspaceTeam) int { return strings.Compare(a.Slug, b.Slug) })
	return out
}

func (st State) ProjectInheritedMembers(project string) (*WorkspaceTeam, []TeamInheritedMember) {
	wt, ok := st.TeamOfProject(project)
	if !ok {
		return nil, nil
	}
	out := make([]TeamInheritedMember, 0, len(wt.Members))
	for email, role := range wt.Members {
		out = append(out, TeamInheritedMember{Email: email, Role: role})
	}
	slices.SortFunc(out, func(a, b TeamInheritedMember) int { return strings.Compare(a.Email, b.Email) })
	return &wt, out
}

func (s Store) CreateTeam(by User, slug, name, description string) (WorkspaceTeam, error) {
	name = strings.TrimSpace(name)
	slug = strings.ToLower(strings.TrimSpace(slug))
	autoSlug := slug == ""
	if autoSlug && name != "" {
		slug = slugifyTeamName(name)
	}
	if name == "" && slug != "" {
		name = slug
	}
	if err := ValidTeamName(name); err != nil {
		return WorkspaceTeam{}, err
	}
	if !teamSlugRe.MatchString(slug) {
		return WorkspaceTeam{}, inputError("team slug must use lowercase letters, digits, or hyphens (e.g. core-platform)")
	}
	var created WorkspaceTeam
	err := s.update(func(st *State) ([]map[string]any, error) {
		if _, ok := st.user(Normalize(by.Email)); !ok {
			return nil, ErrDenied
		}
		if _, exists := st.Workspaces[slug]; exists {
			if !autoSlug {
				return nil, inputError(fmt.Sprintf("team %q already exists", slug))
			}
			base := slug
			for n := 2; exists; n++ {
				suffix := fmt.Sprintf("-%d", n)
				slug = strings.TrimRight(base[:min(len(base), 39-len(suffix))], "-") + suffix
				_, exists = st.Workspaces[slug]
			}
		}
		created = WorkspaceTeam{
			Slug:        slug,
			Name:        name,
			Description: strings.TrimSpace(description),
			Created:     unix(s.now()),
			CreatedBy:   by.Email,
			Members:     map[string]string{Normalize(by.Email): TeamAdmin},
			Projects:    []string{},
		}
		if st.Workspaces == nil {
			st.Workspaces = map[string]WorkspaceTeam{}
		}
		st.Workspaces[slug] = created
		return []map[string]any{{"by": by.Email, "action": "create-team", "team": slug}}, nil
	})
	return created, err
}

func (s Store) UpdateTeam(by User, slug, name, description string) (WorkspaceTeam, error) {
	slug = strings.TrimSpace(slug)
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if err := ValidTeamName(name); err != nil {
		return WorkspaceTeam{}, err
	}
	var updated WorkspaceTeam
	err := s.update(func(st *State) ([]map[string]any, error) {
		if !st.CanManageTeam(by, slug) {
			return nil, ErrDenied
		}
		wt, ok := st.Workspaces[slug]
		if !ok {
			return nil, inputError(fmt.Sprintf("team %q not found", slug))
		}
		wt.Name = name
		wt.Description = description
		st.Workspaces[slug] = wt
		updated = wt
		return []map[string]any{{"by": by.Email, "action": "update-team", "team": slug}}, nil
	})
	return updated, err
}

func (s Store) DeleteTeam(by User, slug string) error {
	slug = strings.TrimSpace(slug)
	return s.update(func(st *State) ([]map[string]any, error) {
		if !st.CanManageTeam(by, slug) {
			return nil, ErrDenied
		}
		if _, ok := st.Workspaces[slug]; !ok {
			return nil, inputError(fmt.Sprintf("team %q not found", slug))
		}
		delete(st.Workspaces, slug)
		delete(st.Requests, slug)
		return []map[string]any{{"by": by.Email, "action": "delete-team", "team": slug}}, nil
	})
}

func (s Store) InviteTeamMember(by User, teamSlug, email, role string, opts InviteOptions) (link string, invite TeamInvite, err error) {
	teamSlug = strings.TrimSpace(teamSlug)
	email = Normalize(email)
	role = cmp.Or(strings.TrimSpace(role), TeamDeveloper)
	tailscale := Normalize(opts.Tailscale)
	if teamSlug == "" {
		return "", TeamInvite{}, inputError("select a team")
	}
	if !validEmail(email) {
		return "", TeamInvite{}, fmt.Errorf("%q is %w", email, ErrBadEmail)
	}
	if !validTeamRole(role) {
		return "", TeamInvite{}, inputError(fmt.Sprintf("team role %q must be %s", role, teamRoleList))
	}
	if tailscale != "" && !validTailscaleLogin(tailscale) {
		return "", TeamInvite{}, fmt.Errorf("%q is %w", tailscale, ErrBadTailscale)
	}
	var pwHash string
	if opts.Password != "" {
		if err = ValidatePassword(opts.Password); err != nil {
			return "", TeamInvite{}, err
		}
		if pwHash, err = HashPassword(opts.Password); err != nil {
			return "", TeamInvite{}, err
		}
	}
	invite = TeamInvite{ID: rand.Text(), Role: role, By: Normalize(by.Email), Created: unix(s.now())}
	err = s.update(func(st *State) ([]map[string]any, error) {
		link = ""
		if !st.CanManageTeam(by, teamSlug) {
			return nil, ErrDenied
		}
		wt, ok := st.Workspaces[teamSlug]
		if !ok {
			return nil, inputError(fmt.Sprintf("team %q not found", teamSlug))
		}
		if wt.Members[email] != "" {
			return nil, inputError("this person is already a team member; change their role in Members")
		}
		if _, pending := wt.Invites[email]; pending {
			return nil, inputError("this person already has a pending invitation")
		}
		isOp := st.IsOperator(by.Email)
		if (pwHash != "" || tailscale != "") && !isOp {
			return nil, ErrDenied
		}
		_, exists := st.user(email)
		if !exists {
			if !isOp && !opts.AllowCreate {
				return nil, fmt.Errorf("only an Operator can create an account for %s: %w", email, ErrDenied)
			}
			if err := st.addUser(User{Email: email, Created: unix(s.now()), PasswordHash: pwHash}); err != nil {
				return nil, err
			}
		} else if pwHash != "" || tailscale != "" {
			return nil, inputError("this person already has an account; invite them without sign-in settings")
		}
		if tailscale != "" {
			if err := setTailscale(st, email, tailscale); err != nil {
				return nil, err
			}
		}
		if wt.Invites == nil {
			wt.Invites = map[string]TeamInvite{}
		}
		wt.Invites[email] = invite
		st.Workspaces[teamSlug] = wt
		delete(st.Requests[teamSlug], email)
		if !exists {
			var lerr error
			link, lerr = s.link(st, email, PurposeInvite)
			if lerr != nil {
				return nil, lerr
			}
			key := hash(link)
			t := st.Tokens[key]
			t.Payload = invite.ID
			st.Tokens[key] = t
		}
		return []map[string]any{{"by": by.Email, "action": "invite-team-member", "team": teamSlug, "email": email, "role": role}}, nil
	})
	return link, invite, err
}

func (s Store) SetTeamMemberRole(by User, teamSlug, email, role string) error {
	teamSlug = strings.TrimSpace(teamSlug)
	email = Normalize(email)
	role = strings.TrimSpace(role)
	if !validTeamRole(role) {
		return inputError(fmt.Sprintf("team role %q must be %s", role, teamRoleList))
	}
	return s.update(func(st *State) ([]map[string]any, error) {
		if !st.CanManageTeam(by, teamSlug) {
			return nil, ErrDenied
		}
		wt, ok := st.Workspaces[teamSlug]
		if !ok {
			return nil, inputError(fmt.Sprintf("team %q not found", teamSlug))
		}
		curRole, on := wt.Members[email]
		if !on {
			return nil, inputError(fmt.Sprintf("%s is not on team %s", email, teamSlug))
		}
		if curRole == TeamAdmin && role != TeamAdmin && wt.adminCount() <= 1 {
			return nil, inputError("the last team admin cannot step down; make another admin first")
		}
		wt.Members[email] = role
		st.Workspaces[teamSlug] = wt
		return []map[string]any{{"by": by.Email, "action": "set-team-role", "team": teamSlug, "email": email, "role": role}}, nil
	})
}

func (s Store) AssignProjectToTeam(by User, project, teamSlug string) error {
	project = strings.TrimSpace(project)
	teamSlug = strings.TrimSpace(teamSlug)
	if project == "" {
		return inputError("project is required")
	}
	return s.update(func(st *State) ([]map[string]any, error) {
		if teamSlug != "" {
			if _, ok := st.Workspaces[teamSlug]; !ok {
				return nil, inputError(fmt.Sprintf("team %q not found", teamSlug))
			}
			if !st.CanManageTeam(by, teamSlug) {
				return nil, ErrDenied
			}
		}
		if prev, hasPrev := st.TeamOfProject(project); hasPrev {
			if prev.Slug != teamSlug && !st.CanManageTeam(by, prev.Slug) {
				return nil, ErrDenied
			}
		} else if !st.CanManageProject(by, project) && !(teamSlug != "" && st.CanManageTeam(by, teamSlug) && len(st.Teams[project]) == 0) {
			return nil, ErrDenied
		}
		for slug, wt := range st.Workspaces {
			if slices.Contains(wt.Projects, project) {
				wt.Projects = slices.DeleteFunc(wt.Projects, func(p string) bool { return p == project })
				st.Workspaces[slug] = wt
			}
		}
		if teamSlug != "" {
			wt := st.Workspaces[teamSlug]
			if !slices.Contains(wt.Projects, project) {
				wt.Projects = append(wt.Projects, project)
				slices.Sort(wt.Projects)
			}
			st.Workspaces[teamSlug] = wt
		}
		return []map[string]any{{"by": by.Email, "action": "assign-project-team", "project": project, "team": teamSlug}}, nil
	})
}
