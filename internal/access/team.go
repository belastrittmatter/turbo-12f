package access

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type InviteOptions struct {
	Password  string
	Tailscale string
	// AllowCreate lets a non-Operator team owner create an account for a new address; the caller must only set it when
	// the invite link reaches the invitee by mail and never the inviter.
	AllowCreate bool
}

type ProjectMember struct {
	Email string
	Level string
}

func (st State) IsOperator(email string) bool {
	i, ok := st.user(email)
	return ok && st.Users[i].Operator
}

func (st State) CanManageProject(u User, project string) bool {
	if st.IsOperator(u.Email) {
		return true
	}
	if project == "" {
		return false
	}
	lvl, ok := st.Level(u, project)
	return ok && lvl == Editor
}

func (st State) Operators() []string {
	ops := make([]string, 0)
	for _, u := range st.Users {
		if u.Operator {
			ops = append(ops, u.Email)
		}
	}
	slices.Sort(ops)
	return ops
}

func (st State) ProjectMembers(project string) []ProjectMember {
	team := st.Teams[project]
	members := make([]ProjectMember, 0, len(team))
	for email, lvl := range team {
		if st.IsOperator(email) {
			continue
		}
		members = append(members, ProjectMember{Email: email, Level: lvl})
	}
	slices.SortFunc(members, func(a, b ProjectMember) int { return strings.Compare(a.Email, b.Email) })
	return members
}

func (s Store) canManageProject(st *State, by User, project string) bool {
	return st.CanManageProject(by, project)
}

func (s Store) validateInviteInputs(project, email, level, password, tailscale string) (string, string, string, string, error) {
	project = strings.TrimSpace(project)
	email = Normalize(email)
	level = strings.TrimSpace(level)
	tailscale = Normalize(tailscale)
	switch {
	case !validEmail(email):
		return "", "", "", "", fmt.Errorf("%q is %w", email, ErrBadEmail)
	case level != Viewer && level != Editor:
		return "", "", "", "", inputError(fmt.Sprintf("level %q is not viewer or editor", level))
	case project == "":
		return "", "", "", "", inputError("name the project")
	case tailscale != "" && !validTailscaleLogin(tailscale):
		return "", "", "", "", fmt.Errorf("%q is %w", tailscale, ErrBadTailscale)
	}
	if password != "" {
		if err := ValidatePassword(password); err != nil {
			return "", "", "", "", err
		}
	}
	return project, email, level, tailscale, nil
}

func (s Store) applyProjectMemberLocked(st *State, by User, project, email, level, pwHash, tailscale string, mintLink bool) (link, prevLevel string, entry map[string]any, err error) {
	if i, ok := st.user(email); !ok {
		if err = st.addUser(User{Email: email, Created: unix(s.now()), PasswordHash: pwHash}); err != nil {
			return "", "", nil, err
		}
	} else {
		if pwHash != "" && st.Users[i].PasswordHash != "" {
			return "", "", nil, inputError(fmt.Sprintf("%s already has a password; use Reset password to change it", email))
		}
		if tailscale != "" && st.Users[i].Tailscale != "" && st.Users[i].Tailscale != tailscale {
			return "", "", nil, inputError(fmt.Sprintf("%s already has a Tailscale login; use Edit Tailscale to change it", email))
		}
		if pwHash != "" {
			st.Users[i].PasswordHash = pwHash
		}
	}
	if tailscale != "" {
		if err = setTailscale(st, email, tailscale); err != nil {
			return "", "", nil, err
		}
	}
	if st.Teams[project] == nil {
		st.Teams[project] = map[string]string{}
	}
	prevLevel = st.Teams[project][email]
	st.Teams[project][email] = level
	if mintLink {
		link, err = s.link(st, email, PurposeInvite)
	}
	entry = map[string]any{"by": by.Email, "action": "invite", "email": email, "project": project, "level": level}
	if tailscale != "" {
		entry["tailscale"] = tailscale
	}
	return link, prevLevel, entry, err
}

func (s Store) Invite(by User, project, email, level string, opts InviteOptions) (string, error) {
	if !by.Operator {
		return "", ErrDenied
	}
	var err error
	var tailscale string
	project, email, level, tailscale, err = s.validateInviteInputs(project, email, level, opts.Password, opts.Tailscale)
	if err != nil {
		return "", err
	}
	st, err := s.Read()
	if err != nil {
		return "", err
	}
	if !s.stillOperator(&st, by) {
		return "", ErrDenied
	}
	var pwHash string
	if opts.Password != "" {
		if pwHash, err = HashPassword(opts.Password); err != nil {
			return "", err
		}
	}
	var link string
	err = s.update(func(st *State) ([]map[string]any, error) {
		if !by.Operator || !s.stillOperator(st, by) {
			return nil, ErrDenied
		}
		var entry map[string]any
		link, _, entry, err = s.applyProjectMemberLocked(st, by, project, email, level, pwHash, tailscale, true)
		return []map[string]any{entry}, err
	})
	return link, err
}

func (s Store) ShareProject(by User, project, email, level string) (link string, prevLevel string, err error) {
	return s.ShareProjectWithOptions(by, project, email, level, InviteOptions{})
}

func (s Store) ShareProjectWithOptions(by User, project, email, level string, opts InviteOptions) (link string, prevLevel string, err error) {
	var tailscale string
	project, email, level, tailscale, err = s.validateInviteInputs(project, email, level, opts.Password, opts.Tailscale)
	if err != nil {
		return "", "", err
	}
	var pwHash string
	if opts.Password != "" {
		if pwHash, err = HashPassword(opts.Password); err != nil {
			return "", "", err
		}
	}
	err = s.update(func(st *State) ([]map[string]any, error) {
		if !s.canManageProject(st, by, project) {
			return nil, ErrDenied
		}
		isOp := st.IsOperator(by.Email)
		if (pwHash != "" || tailscale != "") && !isOp {
			return nil, ErrDenied
		}
		idx, exists := st.user(email)
		if exists && st.Users[idx].Operator {
			return nil, inputError(fmt.Sprintf("%s is already an Operator with access to every project", email))
		}
		if !exists && !isOp {
			return nil, fmt.Errorf("only an Operator can create an account for %s: %w", email, ErrDenied)
		}
		var entry map[string]any
		link, prevLevel, entry, err = s.applyProjectMemberLocked(st, by, project, email, level, pwHash, tailscale, !exists)
		if err != nil {
			return nil, err
		}
		if prevLevel != "" {
			entry["previous_level"] = prevLevel
		}
		return []map[string]any{entry}, nil
	})
	return link, prevLevel, err
}

func (s Store) RemoveProjectTeam(by User, project string) error {
	project = strings.TrimSpace(project)
	if project == "" {
		return nil
	}
	return s.update(func(st *State) ([]map[string]any, error) {
		if !s.stillOperator(st, by) {
			return nil, ErrDenied
		}
		removed := false
		if _, ok := st.Teams[project]; ok {
			delete(st.Teams, project)
			removed = true
		}
		for slug, wt := range st.Workspaces {
			if slices.Contains(wt.Projects, project) {
				wt.Projects = slices.DeleteFunc(wt.Projects, func(p string) bool { return p == project })
				st.Workspaces[slug] = wt
				removed = true
			}
		}
		if !removed {
			return nil, nil
		}
		return []map[string]any{{"by": by.Email, "action": "remove-project-team", "project": project}}, nil
	})
}

func (s Store) setMemberLevel(by User, project, email, level string, allowProjectEditor bool) error {
	project = strings.TrimSpace(project)
	email = Normalize(email)
	level = strings.TrimSpace(level)
	return s.update(func(st *State) ([]map[string]any, error) {
		if allowProjectEditor {
			if !s.canManageProject(st, by, project) {
				return nil, ErrDenied
			}
			if st.IsOperator(email) && !st.IsOperator(by.Email) {
				return nil, ErrDenied
			}
		} else if !s.stillOperator(st, by) {
			return nil, ErrDenied
		}
		team := st.Teams[project]
		if _, on := team[email]; !on {
			return nil, inputError(fmt.Sprintf("%s is not on the %s team", email, project))
		}
		switch level {
		case "":
			delete(team, email)
			if len(team) == 0 {
				delete(st.Teams, project)
			}
		case Viewer, Editor:
			team[email] = level
		default:
			return nil, inputError(fmt.Sprintf("level %q is not viewer or editor", level))
		}
		return []map[string]any{{"by": by.Email, "action": "set-level", "email": email, "project": project, "level": level}}, nil
	})
}

func (s Store) SetLevel(by User, project, email, level string) error {
	return s.setMemberLevel(by, project, email, level, false)
}

func (s Store) SetProjectMemberLevel(by User, project, email, level string) error {
	return s.setMemberLevel(by, project, email, level, true)
}

func (s Store) SetOperator(by User, email string, operator bool) error {
	email = Normalize(email)
	return s.update(func(st *State) ([]map[string]any, error) {
		if !s.stillOperator(st, by) {
			return nil, ErrDenied
		}
		i, ok := st.user(email)
		if !ok {
			return nil, fmt.Errorf("%s %w", email, ErrNoAccount)
		}
		if !operator && st.Users[i].Operator && st.operators() == 1 {
			return nil, inputError("the last Operator cannot step down: make someone else an Operator first")
		}
		st.Users[i].Operator = operator
		return []map[string]any{{"by": by.Email, "action": "set-operator", "email": email, "operator": operator}}, nil
	})
}

func (s Store) Transfer(by User, email string) error {
	email = Normalize(email)
	return s.update(func(st *State) ([]map[string]any, error) {
		if !s.stillOperator(st, by) || email == by.Email {
			return nil, ErrDenied
		}
		to, ok := st.user(email)
		if !ok {
			return nil, fmt.Errorf("%s %w", email, ErrNoAccount)
		}
		from, _ := st.user(by.Email)
		st.Users[to].Operator, st.Users[from].Operator = true, false
		return []map[string]any{{"by": by.Email, "action": "transfer-operator", "email": email}}, nil
	})
}

// Level is what u may do in a project: Editor runs the factory there, Client asks for work and signs off their
// own requests, Viewer reads. The most that the project's direct team and its owning team give wins.
func (st State) Level(u User, project string) (string, bool) {
	if u.Operator {
		return Editor, true
	}
	best, found := "", false
	take := func(lvl string) {
		if levelRank(lvl) > levelRank(best) {
			best, found = lvl, true
		}
	}
	if lvl, ok := st.Teams[project][u.Email]; ok {
		take(lvl)
	}
	if wt, ok := st.TeamOfProject(project); ok {
		if lvl, ok := teamRoleToProjectLevel(wt.Members[u.Email]); ok {
			take(lvl)
		}
	}
	return best, found
}

func levelRank(level string) int {
	switch level {
	case Editor:
		return 3
	case Client:
		return 2
	case Viewer:
		return 1
	}
	return 0
}

// CanStart reports whether a level may open a conversation in a project: the factory's editors and the team's
// clients do; a viewer only reads.
func CanStart(level string) bool { return level == Editor || level == Client }

// How a project reads to a person is decided by their role in the team that owns it.
const (
	RoleOperator = "operator"
	ViewClient   = "client"
	ViewFactory  = "factory"
)

// RoleIn is u's role for a project: operator, the team role in the team that owns it (owner, member, viewer or
// client), or, for a project no team owns, the role its direct level stands for. "" means no role there.
func (st State) RoleIn(u User, project string) string {
	if u.Operator {
		return RoleOperator
	}
	if wt, ok := st.TeamOfProject(project); ok {
		if role := wt.Members[u.Email]; role != "" {
			return role
		}
	}
	switch st.Teams[project][u.Email] {
	case Editor:
		return TeamMember
	case Viewer:
		return TeamViewer
	}
	return ""
}

// ViewOf names the view a role gets: a client reads the client view; everyone in the factory reads the factory view.
func ViewOf(role string) string {
	if role == TeamClient {
		return ViewClient
	}
	return ViewFactory
}

func IsAcceptor(u User, opener string) bool {
	return (u.Email != "" && opener == "person:"+u.Email) || (u.Operator && !strings.HasPrefix(opener, "person:"))
}

func (st State) CannotAct(u User, project string) bool {
	level, granted := st.Level(u, project)
	return !u.Operator && project != "" && (!granted || (level != Editor && level != Client))
}

func (st State) CanAccept(u User, project, opener string) bool {
	return IsAcceptor(u, opener) && !st.CannotAct(u, project)
}

func (s Store) InviteTester(h record.Home, by User, req, email string) (string, error) {
	email = Normalize(email)
	opener, err := Opener(h, req)
	if err != nil {
		return "", err
	}
	project, err := ProjectOf(h, req)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	var link string
	err = s.update(func(st *State) ([]map[string]any, error) {
		i, exists := st.user(Normalize(by.Email))
		if !exists {
			return nil, ErrDenied
		}
		effective := st.Users[i]
		allowed := (project != "" && s.canManageProject(st, effective, project)) ||
			(project == "" && (opener == "person:"+effective.Email || (!strings.HasPrefix(opener, "person:") && s.stillOperator(st, effective))))
		switch {
		case !allowed:
			return nil, ErrDenied
		case !validEmail(email):
			return nil, fmt.Errorf("%q is %w", email, ErrBadEmail)
		}
		if _, ok := st.user(email); !ok {
			if err := st.addUser(User{Email: email, Created: unix(s.now())}); err != nil {
				return nil, err
			}
		}
		if st.Testers == nil {
			st.Testers = map[string][]string{}
		}
		if !slices.Contains(st.Testers[req], email) {
			st.Testers[req] = append(st.Testers[req], email)
		}
		var err error
		link, err = s.link(st, email, PurposeInvite)
		return []map[string]any{{"by": by.Email, "action": "invite-tester", "email": email, "request": req}}, err
	})
	return link, err
}

func Tester(h record.Home, st State, u User, req string) (bool, error) {
	if !slices.Contains(st.Testers[req], u.Email) {
		return false, nil
	}
	events, err := h.Events(req)
	if err != nil {
		return false, err
	}
	return !slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == record.EvDelivered }), nil
}

func (st State) TesterOf(u User) []string {
	var out []string
	for req, emails := range st.Testers {
		if slices.Contains(emails, u.Email) {
			out = append(out, req)
		}
	}
	slices.Sort(out)
	return out
}

func (st State) CanSee(u User, project, opener string) bool {
	if u.Operator {
		return true
	}
	if project != "" {
		_, ok := st.Level(u, project)
		return ok
	}
	return opener == "person:"+u.Email
}

func ProjectNameAt(repo string) (string, error) {
	return project.NameAt(repo)
}

func ProjectOf(h record.Home, req string) (string, error) {
	events, err := h.Events(req)
	if err != nil {
		return "", err
	}
	return projectFromEvents(h, req, events)
}

func projectNameFromState(h record.Home, req string) (string, error) {
	var conv struct {
		Project *struct {
			Name string `json:"name"`
		} `json:"project"`
	}
	doc, err := h.DB.GetDoc(bg(), "context-state", req)
	if errors.Is(err, db.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("request %s: context state: %w", req, err)
	}
	if err := doc.Decode(&conv); err != nil {
		return "", fmt.Errorf("request %s: context state: %w", req, err)
	}
	if conv.Project != nil {
		return conv.Project.Name, nil
	}
	return "", nil
}

func projectFromEvents(h record.Home, req string, events []record.Event) (string, error) {
	repo := ""
	for _, e := range events {
		if e.Type == record.EvProjectBound {
			repo, _ = e.Detail["repo"].(string)
		}
	}
	if repo == "" {
		return projectNameFromState(h, req)
	}
	name, err := ProjectNameAt(repo)
	if err != nil {
		if connected, cerr := h.ConnectedProjects(); cerr == nil {
			cleanRepo := filepath.Clean(repo)
			for _, cp := range connected {
				if cp.Name != "" && cp.RepoDir != "" && filepath.Clean(cp.RepoDir) == cleanRepo {
					return cp.Name, nil
				}
			}
		}
		if stateName, serr := projectNameFromState(h, req); serr == nil && stateName != "" {
			return stateName, nil
		}
		// The repo was checked out on another machine (the cloud worker's runner); the name recorded at confirm
		// still identifies the project.
		if name := h.ConversationProject(req); name != "" {
			return name, nil
		}
		return "", fmt.Errorf("request %s: project at %s: %w", req, repo, err)
	}
	return name, nil
}

func openerFromEvents(events []record.Event) string {
	if len(events) == 0 {
		return ""
	}
	by, _ := events[0].Detail["opened_by"].(string)
	return by
}

func Opener(h record.Home, req string) (string, error) {
	events, err := h.Events(req)
	if err != nil {
		return "", err
	}
	return openerFromEvents(events), nil
}

func VisibleWithWarnings(h record.Home, st State, u User) (map[string]string, []error, error) {
	ids, err := h.Requests()
	if err != nil {
		return nil, nil, err
	}
	return VisibleAmong(h, ids, st, u)
}

// VisibleAmong is VisibleWithWarnings over conversations the caller has already listed.
func VisibleAmong(h record.Home, ids []string, st State, u User) (map[string]string, []error, error) {
	// Many conversations: warm their logs with one request, then look at them side by side.
	_ = h.PrimeEvents(ids, nil)
	type verdict struct {
		project string
		see     bool
		warn    error
	}
	verdicts := make([]verdict, len(ids))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			events, err := h.Events(id)
			if err != nil {
				verdicts[i] = verdict{see: u.Operator, warn: fmt.Errorf("request %s: %w", id, err)}
				return
			}
			p, err := projectFromEvents(h, id, events)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				verdicts[i] = verdict{see: u.Operator, warn: err}
				return
			}
			verdicts[i] = verdict{project: p, see: st.CanSee(u, p, openerFromEvents(events))}
		})
	}
	wg.Wait()
	out := map[string]string{}
	var warnings []error
	for i, id := range ids {
		if v := verdicts[i]; v.warn != nil {
			warnings = append(warnings, v.warn)
			if v.see {
				out[id] = ""
			}
		} else if v.see {
			out[id] = v.project
		}
	}
	return out, warnings, nil
}

func Visible(h record.Home, st State, u User) (map[string]string, error) {
	visible, _, err := VisibleWithWarnings(h, st, u)
	return visible, err
}
