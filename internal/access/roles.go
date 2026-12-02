package access

import "fmt"

const (
	TeamAdmin     = "admin"
	TeamPM        = "pm"
	TeamBA        = "ba"
	TeamDeveloper = "developer"
	TeamClient    = "client"
)

const teamRoleList = "admin, pm, ba, developer or client"

const (
	ViewClient  = "client"
	ViewFactory = "factory"
)

var teamRoles = []string{TeamAdmin, TeamPM, TeamBA, TeamDeveloper, TeamClient}

var projectRoles = []string{TeamPM, TeamBA, TeamDeveloper, TeamClient}

func TeamRoles() []string { return append([]string(nil), teamRoles...) }

func validTeamRole(role string) bool {
	for _, r := range teamRoles {
		if r == role {
			return true
		}
	}
	return false
}

func validProjectRole(role string) bool {
	for _, r := range projectRoles {
		if r == role {
			return true
		}
	}
	return false
}

// LegacyRole maps a role or project level of the three systems this one replaced. Migration 0020 does the same in the
// database; this reads the access files an old home still holds.
func LegacyRole(role string) string {
	switch role {
	case "owner":
		return TeamAdmin
	case "member", "editor":
		return TeamDeveloper
	case "viewer":
		return TeamPM
	}
	return role
}

func RoleLabel(role string) string {
	switch role {
	case TeamAdmin:
		return "Admin"
	case TeamPM:
		return "PM"
	case TeamBA:
		return "BA"
	case TeamDeveloper:
		return "Developer"
	case TeamClient:
		return "Client"
	}
	return role
}

// Caps is what a role may do inside a team. Seeing the team's projects, conversations and test sites needs only
// membership; a client sees them through the walk-through view and may do nothing else.
type Caps struct {
	// Run: start a conversation, chat into the factory, build, try again, pause, stop and delete.
	Run bool `json:"run"`
	// Answer: answer what the factory asks, confirm a plan, give a lane its OK, take part in a bug bash.
	Answer bool `json:"answer"`
	// Notes: add notes and comments, name, pin and archive a conversation.
	Notes bool `json:"notes"`
	// SignOff: sign off, hold back and release.
	SignOff bool `json:"signOff"`
	// Manage: members, roles, team settings, project settings and deleting the team.
	Manage bool `json:"manage"`
}

func CapsOf(role string) Caps {
	switch role {
	case TeamAdmin:
		return Caps{Run: true, Answer: true, Notes: true, SignOff: true, Manage: true}
	case TeamPM, TeamBA:
		return Caps{Answer: true, Notes: true, SignOff: true}
	case TeamDeveloper:
		return Caps{Run: true, Answer: true, Notes: true}
	}
	return Caps{}
}

func (c Caps) Any() bool { return c.Run || c.Answer || c.Notes || c.SignOff || c.Manage }

func roleRank(role string) int {
	switch role {
	case TeamAdmin:
		return 5
	case TeamDeveloper:
		return 4
	case TeamPM, TeamBA:
		return 3
	case TeamClient:
		return 1
	}
	return 0
}

func ViewOf(role string) string {
	if role == TeamClient {
		return ViewClient
	}
	return ViewFactory
}

func CantRunReason(role string) string {
	if role == "" {
		return "You are not on this team."
	}
	return fmt.Sprintf("Your role (%s) can't send to the factory. Ask an admin for Developer.", RoleLabel(role))
}

// RoleIn is the person's role for one project: the best of their team role and any role granted on the project
// alone. A project in no team and with nobody granted is nobody's team content, so an Operator administers it.
func (st State) RoleIn(u User, project string) string {
	if project == "" {
		return ""
	}
	best := ""
	take := func(role string) {
		if roleRank(role) > roleRank(best) {
			best = role
		}
	}
	take(st.Teams[project][u.Email])
	if wt, ok := st.TeamOfProject(project); ok {
		take(wt.Members[u.Email])
	}
	if best == "" && u.Operator && !st.hasPeople(project) {
		return TeamAdmin
	}
	return best
}

func (st State) hasPeople(project string) bool {
	if len(st.Teams[project]) > 0 {
		return true
	}
	_, inTeam := st.TeamOfProject(project)
	return inTeam
}

// RunsSomewhere reports whether a person may start a conversation of their own: nobody on a team yet, or a role with
// Run on at least one team or project. A person who is only a PM, BA or client everywhere may not.
func (st State) RunsSomewhere(u User) bool {
	member := false
	for _, wt := range st.Workspaces {
		if role := wt.Members[u.Email]; role != "" {
			member = true
			if CapsOf(role).Run {
				return true
			}
		}
	}
	for _, grants := range st.Teams {
		if role := grants[u.Email]; role != "" {
			member = true
			if CapsOf(role).Run {
				return true
			}
		}
	}
	return !member
}

func (st State) BestRole(u User) string {
	best := ""
	for _, wt := range st.Workspaces {
		if role := wt.Members[u.Email]; roleRank(role) > roleRank(best) {
			best = role
		}
	}
	for _, grants := range st.Teams {
		if role := grants[u.Email]; roleRank(role) > roleRank(best) {
			best = role
		}
	}
	return best
}

func (st State) CapsIn(u User, project string) Caps { return CapsOf(st.RoleIn(u, project)) }

func (st State) TeamRole(u User, teamSlug string) string {
	return st.Workspaces[teamSlug].Members[u.Email]
}

func (st State) TeamCaps(u User, teamSlug string) Caps { return CapsOf(st.TeamRole(u, teamSlug)) }
