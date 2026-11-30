package access

import (
	"fmt"
	"slices"
	"strings"
)

// canBuildIn reports whether a team role may add projects to the team and work in them.
func canBuildIn(role string) bool { return role == TeamOwner || role == TeamMember }

// TeamsToBuildIn are the teams u may start projects in (owner or member), earliest first.
func (st State) TeamsToBuildIn(u User) []WorkspaceTeam {
	var out []WorkspaceTeam
	for _, wt := range st.Workspaces {
		if canBuildIn(wt.Members[u.Email]) {
			out = append(out, wt)
		}
	}
	slices.SortFunc(out, func(a, b WorkspaceTeam) int {
		switch {
		case a.Created != b.Created:
			if a.Created < b.Created {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Slug, b.Slug)
	})
	return out
}

// ClaimProject puts a project a person just started into one of their teams, so it belongs to a team from the first
// minute and the whole team can work in it. teamSlug names the team; empty means their earliest team, and a person
// with no team gets a personal one. The project must not belong to another team. An Operator may leave the team
// empty: their projects need none.
func (s Store) ClaimProject(by User, project, teamSlug string) (WorkspaceTeam, error) {
	project = strings.TrimSpace(project)
	teamSlug = strings.TrimSpace(teamSlug)
	if project == "" {
		return WorkspaceTeam{}, inputError("name the project")
	}
	email := Normalize(by.Email)
	var claimed WorkspaceTeam
	err := s.update(func(st *State) ([]map[string]any, error) {
		claimed = WorkspaceTeam{}
		i, ok := st.user(email)
		if !ok {
			return nil, ErrDenied
		}
		u := st.Users[i]
		if u.Operator && teamSlug == "" {
			return nil, nil
		}
		var logged []map[string]any
		var wt WorkspaceTeam
		switch {
		case teamSlug != "":
			var found bool
			if wt, found = st.Workspaces[teamSlug]; !found {
				return nil, inputError(fmt.Sprintf("team %q not found", teamSlug))
			}
			if !canBuildIn(wt.Members[email]) && !u.Operator {
				return nil, ErrDenied
			}
		default:
			if teams := st.TeamsToBuildIn(u); len(teams) > 0 {
				wt = teams[0]
				break
			}
			name := personalTeamName(u)
			slug := slugifyTeamName(name)
			if slug == "" {
				slug = "workspace"
			}
			base := slug
			for n := 2; ; n++ {
				if _, taken := st.Workspaces[slug]; !taken {
					break
				}
				suffix := fmt.Sprintf("-%d", n)
				slug = strings.TrimRight(base[:min(len(base), 39-len(suffix))], "-") + suffix
			}
			wt = WorkspaceTeam{Slug: slug, Name: name, Created: unix(s.now()), CreatedBy: email, Members: map[string]string{email: TeamOwner}, Projects: []string{}}
			if st.Workspaces == nil {
				st.Workspaces = map[string]WorkspaceTeam{}
			}
			logged = append(logged, map[string]any{"by": email, "action": "create-team", "team": slug, "personal": true})
		}
		if owner, has := st.TeamOfProject(project); has && owner.Slug != wt.Slug {
			if _, granted := st.Level(u, project); !granted {
				return nil, fmt.Errorf("a project called %s already belongs to another team: %w", project, ErrDenied)
			}
			claimed = owner
			return logged, nil
		}
		if direct := st.Teams[project]; len(direct) > 0 {
			if _, granted := st.Level(u, project); !granted {
				return nil, fmt.Errorf("a project called %s already has its own people: %w", project, ErrDenied)
			}
		}
		if !slices.Contains(wt.Projects, project) {
			wt.Projects = append(wt.Projects, project)
			slices.Sort(wt.Projects)
		}
		st.Workspaces[wt.Slug] = wt
		claimed = wt
		return append(logged, map[string]any{"by": email, "action": "assign-project-team", "project": project, "team": wt.Slug}), nil
	})
	return claimed, err
}

func personalTeamName(u User) string {
	base := u.Handle
	if base == "" {
		base, _, _ = strings.Cut(u.Email, "@")
	}
	if base == "" {
		return "My workspace"
	}
	if r := []rune(base); len(r) > 40 {
		base = string(r[:40])
	}
	return base + "'s workspace"
}
