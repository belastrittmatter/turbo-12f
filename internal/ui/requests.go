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

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type reqAccess struct {
	ID, Product      string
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
	if _, err := os.Stat(s.Home.RequestDir(id)); err != nil {
		return reqAccess{}, errNoRequest
	}
	st, err := s.Access.Read()
	if err != nil {
		return reqAccess{}, err
	}
	product, err := access.ProductOf(s.Home, id)
	if err != nil {
		return reqAccess{}, err
	}
	if product != "" {
		level, granted := st.Level(v.User, product)
		if !v.User.Operator && !granted {
			return reqAccess{}, errNoRequest
		}
		isEditor := v.User.Operator || level == access.Editor
		return reqAccess{ID: id, Product: product, Editor: isEditor, Acceptor: isEditor, Run: isEditor}, nil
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
	return reqAccess{ID: id, Product: product, Editor: editor, Acceptor: acceptor, Run: acceptor || v.User.Operator}, nil
}

type productInventory struct {
	active          map[string]string
	archived        map[string]record.ConnectedProduct
	connectedByName map[string]record.ConnectedProduct
	productRepos    map[string]string
	repoDirToName   map[string]string
	repoSlugToName  map[string]string
	entryProduct    map[string]string
}

func (s *Server) cloudSnapshotProducts() map[string]record.ConnectedProduct {
	out := map[string]record.ConnectedProduct{}
	if s.Cloud == nil {
		return out
	}
	matches, err := filepath.Glob(filepath.Join(s.Home.Dir, "products", "*", "product.json"))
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
		if name == "" || repoSlug == "" || record.ReservedProductNames[name] {
			continue
		}
		out[name] = record.ConnectedProduct{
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
	if tail == "" || strings.Contains(tail, "/") || record.ReservedProductNames[tail] {
		return ""
	}
	return tail
}

func (s *Server) buildProductInventory(entries []*homeReqEntry, connected []record.ConnectedProduct) productInventory {
	inv := productInventory{
		active:          map[string]string{},
		archived:        map[string]record.ConnectedProduct{},
		connectedByName: map[string]record.ConnectedProduct{},
		productRepos:    map[string]string{},
		repoDirToName:   map[string]string{},
		repoSlugToName:  map[string]string{},
		entryProduct:    map[string]string{},
	}
	archivedRepos := map[string]struct{}{}
	snaps := s.cloudSnapshotProducts()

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
		inv.active[cp.Name] = cmp.Or(cp.RepoDir, record.ProductDir(s.Home.Dir, cp.Name))
		if cp.Repository != "" {
			inv.productRepos[cp.Name] = cp.Repository
			inv.repoSlugToName[strings.ToLower(cp.Repository)] = cp.Name
		}
	}

	if s.Cloud != nil {
		for name, snap := range snaps {
			if _, isArch := inv.archived[name]; isArch {
				continue
			}
			if _, ok := inv.active[name]; !ok {
				inv.active[name] = cmp.Or(snap.RepoDir, record.ProductDir(s.Home.Dir, name))
			}
			if _, ok := inv.connectedByName[name]; !ok {
				inv.connectedByName[name] = snap
			}
			if inv.productRepos[name] == "" && snap.Repository != "" {
				inv.productRepos[name] = snap.Repository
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
		name, ok := s.productNameForRepo(repo)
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
			if name == "" && e.stateProduct != "" {
				name = e.stateProduct
			}
			if name == "" {
				if base := filepath.Base(cleanRepo); base != "" && base != "." && base != string(filepath.Separator) && !record.ReservedProductNames[base] {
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
			if name == "" && e.stateProduct != "" {
				name = e.stateProduct
			}
			if name == "" && e.repository != nil && e.repository.Slug != "" {
				name = repoSlugTail(e.repository.Slug)
			}
		} else if e.stateProduct != "" {
			name = e.stateProduct
		} else if e.repository != nil && e.repository.Slug != "" {
			name = inv.repoSlugToName[strings.ToLower(e.repository.Slug)]
		}

		if name != "" {
			inv.entryProduct[e.id] = name
			if _, isArch := inv.archived[name]; !isArch {
				shouldRegister := e.boundRepo != "" || (s.Cloud != nil && ((e.repository != nil && e.repository.Slug != "") || e.stateProduct != ""))
				if shouldRegister {
					inv.active[name] = cmp.Or(inv.active[name], e.boundRepo, record.ProductDir(s.Home.Dir, name))
				}
				if e.repository != nil && e.repository.Slug != "" {
					if inv.productRepos[name] == "" {
						inv.productRepos[name] = e.repository.Slug
						inv.repoSlugToName[strings.ToLower(e.repository.Slug)] = name
					}
					if _, ok := inv.connectedByName[name]; !ok && s.Cloud != nil {
						inv.connectedByName[name] = record.ConnectedProduct{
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

func (s *Server) allProducts() (active map[string]string, archived map[string]record.ConnectedProduct, err error) {
	entries, err := s.homeEntries()
	if err != nil {
		return nil, nil, err
	}
	connected, err := s.Home.ConnectedProducts()
	if err != nil {
		return nil, nil, err
	}
	inv := s.buildProductInventory(entries, connected)
	return inv.active, inv.archived, nil
}

func (s *Server) products() (map[string]string, error) {
	active, _, err := s.allProducts()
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
