package ui

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

type reqAccess struct {
	ID, Project string
	// Role is the viewer's role for the project: what decides which view they read.
	Role             string
	Editor, Acceptor bool
	Run              bool
}

var reqIDRe = regexp.MustCompile(`^r-[0-9]{8}-[0-9]{6}-[0-9a-f]{4}$`)

var errNoRequest = errors.New("no such conversation")

func (s *Server) requestOf(w http.ResponseWriter, r *http.Request, v viewer) (reqAccess, bool) {
	a, err := s.accessTo(r.PathValue("id"), v)
	if errors.Is(err, errNoRequest) {
		notFound(w)
		return reqAccess{}, false
	}
	if err != nil {
		s.fail(w, err)
		return reqAccess{}, false
	}
	return a, true
}

func (s *Server) recheckViewer(session, id string) (reqAccess, bool) {
	u, ok, err := s.Access.User(session)
	if err != nil || !ok {
		return reqAccess{}, false
	}
	a, err := s.accessTo(id, viewer{User: u, Session: session})
	return a, err == nil
}

func (s *Server) accessTo(id string, v viewer) (reqAccess, error) {
	if !reqIDRe.MatchString(id) {
		return reqAccess{}, errNoRequest
	}
	// The three reads do not depend on each other; their answers are used in the order the checks always ran.
	var (
		exists     bool
		st         access.State
		stErr      error
		project    string
		projectErr error
		wg         sync.WaitGroup
	)
	wg.Go(func() { exists = s.Home.RequestExists(id) })
	wg.Go(func() { st, stErr = s.Access.Read() })
	wg.Go(func() { project, projectErr = access.ProjectOf(s.Home, id) })
	wg.Wait()
	if !exists {
		return reqAccess{}, errNoRequest
	}
	if stErr != nil {
		return reqAccess{}, stErr
	}
	if projectErr != nil {
		return reqAccess{}, projectErr
	}
	if project != "" {
		level, granted := st.Level(v.User, project)
		if !v.User.Operator && !granted {
			return reqAccess{}, errNoRequest
		}
		isEditor := v.User.Operator || level == access.Editor
		role := st.RoleIn(v.User, project)
		if level == access.Client {
			// A client asks for work and signs off their own requests; the team's people run the factory.
			opener, err := access.Opener(s.Home, id)
			if err != nil {
				return reqAccess{}, err
			}
			return reqAccess{ID: id, Project: project, Role: role, Acceptor: opener == "person:"+v.User.Email}, nil
		}
		return reqAccess{ID: id, Project: project, Role: role, Editor: isEditor, Acceptor: isEditor, Run: isEditor}, nil
	}
	opener, err := access.Opener(s.Home, id)
	if err != nil {
		return reqAccess{}, err
	}
	personOpened := strings.HasPrefix(opener, "person:")
	acceptor := opener == "person:"+v.User.Email || (v.User.Operator && !personOpened)
	if !v.User.Operator && !acceptor {
		return reqAccess{}, errNoRequest
	}
	editor := v.User.Operator || acceptor
	return reqAccess{ID: id, Project: project, Editor: editor, Acceptor: acceptor, Run: acceptor || v.User.Operator}, nil
}

type projectInventory struct {
	active          map[string]string
	archived        map[string]record.ConnectedProject
	connectedByName map[string]record.ConnectedProject
	projectRepos    map[string]string
	repoDirToName   map[string]string
	repoSlugToName  map[string]string
	entryProject    map[string]string
}

func (s *Server) cloudSnapshotProjects() map[string]record.ConnectedProject {
	out := map[string]record.ConnectedProject{}
	if s.Cloud == nil {
		return out
	}
	matches, err := filepath.Glob(filepath.Join(s.Home.Dir, "projects", "*", "config.json"))
	if err != nil {
		return out
	}
	for _, p := range matches {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var snap struct {
			Name       string `json:"name"`
			Repository string `json:"repository"`
			Branches   struct {
				Main    string `json:"main"`
				Staging string `json:"staging"`
			} `json:"branches"`
		}
		if err := json.Unmarshal(data, &snap); err != nil {
			continue
		}
		name := cmp.Or(strings.TrimSpace(snap.Name), filepath.Base(filepath.Dir(p)))
		repoSlug := strings.TrimSpace(snap.Repository)
		if name == "" || repoSlug == "" || record.ReservedProjectNames[name] {
			continue
		}
		out[name] = record.ConnectedProject{
			Name:          name,
			RepoDir:       filepath.Dir(p),
			Repository:    repoSlug,
			DefaultBranch: strings.TrimSpace(snap.Branches.Main),
			StagingBranch: strings.TrimSpace(snap.Branches.Staging),
		}
	}
	return out
}

func repoSlugTail(slug string) string {
	_, tail, ok := strings.Cut(strings.TrimSpace(slug), "/")
	if !ok {
		return ""
	}
	tail = strings.TrimSpace(tail)
	if tail == "" || strings.Contains(tail, "/") || record.ReservedProjectNames[tail] {
		return ""
	}
	return tail
}

func (s *Server) buildProjectInventory(entries []*homeReqEntry, connected []record.ConnectedProject) projectInventory {
	inv := projectInventory{
		active:          map[string]string{},
		archived:        map[string]record.ConnectedProject{},
		connectedByName: map[string]record.ConnectedProject{},
		projectRepos:    map[string]string{},
		repoDirToName:   map[string]string{},
		repoSlugToName:  map[string]string{},
		entryProject:    map[string]string{},
	}
	archivedRepos := map[string]struct{}{}
	snaps := s.cloudSnapshotProjects()

	for _, cp := range connected {
		if cp.Name == "" {
			continue
		}
		if cp.RepoDir != "" {
			inv.repoDirToName[filepath.Clean(cp.RepoDir)] = cp.Name
		}
		if cp.Archived {
			inv.archived[cp.Name] = cp
			if cp.RepoDir != "" {
				archivedRepos[filepath.Clean(cp.RepoDir)] = struct{}{}
			}
			continue
		}
		if s.Cloud != nil && cp.Repository == "" {
			if snap, ok := snaps[cp.Name]; ok && snap.Repository != "" {
				cp.Repository = snap.Repository
				cp.DefaultBranch = cmp.Or(cp.DefaultBranch, snap.DefaultBranch)
				cp.StagingBranch = cmp.Or(cp.StagingBranch, snap.StagingBranch)
			} else {
				// Cloud mode SSoT ignores stale local-only registrations with no cloud GitHub repo.
				continue
			}
		}
		inv.connectedByName[cp.Name] = cp
		inv.active[cp.Name] = cmp.Or(cp.RepoDir, record.ProjectDir(s.Home.Dir, cp.Name))
		if cp.Repository != "" {
			inv.projectRepos[cp.Name] = cp.Repository
			inv.repoSlugToName[strings.ToLower(cp.Repository)] = cp.Name
		}
	}

	if s.Cloud != nil {
		for name, snap := range snaps {
			if _, isArch := inv.archived[name]; isArch {
				continue
			}
			if _, ok := inv.active[name]; !ok {
				inv.active[name] = cmp.Or(snap.RepoDir, record.ProjectDir(s.Home.Dir, name))
			}
			if _, ok := inv.connectedByName[name]; !ok {
				inv.connectedByName[name] = snap
			}
			if inv.projectRepos[name] == "" && snap.Repository != "" {
				inv.projectRepos[name] = snap.Repository
				inv.repoSlugToName[strings.ToLower(snap.Repository)] = name
			}
		}
	}

	repoNames := map[string]struct {
		name string
		ok   bool
	}{}
	resolveRepo := func(repo string) (string, bool) {
		if repo == "" {
			return "", false
		}
		if res, ok := repoNames[repo]; ok {
			return res.name, res.ok
		}
		name, ok := s.projectNameForRepo(repo)
		repoNames[repo] = struct {
			name string
			ok   bool
		}{name: name, ok: ok}
		return name, ok
	}

	for _, e := range entries {
		name := ""
		if e.boundRepo != "" {
			cleanRepo := filepath.Clean(e.boundRepo)
			if _, isArchivedRepo := archivedRepos[cleanRepo]; isArchivedRepo {
				continue
			}
			if n, ok := resolveRepo(e.boundRepo); ok && n != "" {
				name = n
			} else if n := inv.repoDirToName[cleanRepo]; n != "" {
				name = n
			} else if e.repository != nil && e.repository.Slug != "" {
				name = inv.repoSlugToName[strings.ToLower(e.repository.Slug)]
			}
			if name == "" && e.stateProject != "" {
				name = e.stateProject
			}
			if name == "" {
				if base := filepath.Base(cleanRepo); base != "" && base != "." && base != string(filepath.Separator) && !record.ReservedProjectNames[base] {
					if _, known := inv.active[base]; known {
						name = base
					} else if _, isArch := inv.archived[base]; isArch {
						name = base
					} else if s.Cloud != nil {
						name = base
					}
				}
			}
		} else if s.Cloud != nil {
			if e.repository != nil && e.repository.Slug != "" {
				name = inv.repoSlugToName[strings.ToLower(e.repository.Slug)]
			}
			if name == "" && e.stateProject != "" {
				name = e.stateProject
			}
			if name == "" && e.repository != nil && e.repository.Slug != "" {
				name = repoSlugTail(e.repository.Slug)
			}
		} else if e.stateProject != "" {
			name = e.stateProject
		} else if e.repository != nil && e.repository.Slug != "" {
			name = inv.repoSlugToName[strings.ToLower(e.repository.Slug)]
		}

		if name != "" {
			inv.entryProject[e.id] = name
			if _, isArch := inv.archived[name]; !isArch {
				shouldRegister := e.boundRepo != "" || (s.Cloud != nil && ((e.repository != nil && e.repository.Slug != "") || e.stateProject != ""))
				if shouldRegister {
					inv.active[name] = cmp.Or(inv.active[name], e.boundRepo, record.ProjectDir(s.Home.Dir, name))
				}
				if e.repository != nil && e.repository.Slug != "" {
					if inv.projectRepos[name] == "" {
						inv.projectRepos[name] = e.repository.Slug
						inv.repoSlugToName[strings.ToLower(e.repository.Slug)] = name
					}
					if _, ok := inv.connectedByName[name]; !ok && s.Cloud != nil {
						inv.connectedByName[name] = record.ConnectedProject{
							Name:          name,
							RepoDir:       inv.active[name],
							Repository:    e.repository.Slug,
							DefaultBranch: e.repository.DefaultBranch,
						}
					}
				}
			}
		}
	}
	return inv
}

func (s *Server) allProjects() (active map[string]string, archived map[string]record.ConnectedProject, err error) {
	var convs []uistate.Conversation
	var connected []record.ConnectedProject
	var convErr, connErr error
	var wg sync.WaitGroup
	wg.Go(func() { convs, convErr = s.state().Conversations(s.ctx()) })
	wg.Go(func() { connected, connErr = s.Home.ConnectedProjects() })
	wg.Wait()
	if err := errors.Join(convErr, connErr); err != nil {
		return nil, nil, err
	}
	entries, err := s.entriesOf(convs)
	if err != nil {
		return nil, nil, err
	}
	inv := s.buildProjectInventory(entries, connected)
	return inv.active, inv.archived, nil
}

func (s *Server) projects() (map[string]string, error) {
	active, _, err := s.allProjects()
	return active, err
}

func (s *Server) readIssue(ref string) (ghissue.Issue, error) {
	if s.ReadIssue != nil {
		return s.ReadIssue(ref)
	}
	return ghissue.Read(ref)
}

func (s *Server) logWarnings(scope string, warnings []error) {
	if s.Log == nil {
		return
	}
	for _, w := range warnings {
		fmt.Fprintf(s.Log, "t12 ui: %s: %v\n", scope, w)
	}
}
