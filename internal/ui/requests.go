package ui

import (
	"cmp"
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

func (s *Server) allProducts() (active map[string]string, archived map[string]record.ConnectedProduct, err error) {
	entries, err := s.homeEntries()
	if err != nil {
		return nil, nil, err
	}
	connected, err := s.Home.ConnectedProducts()
	if err != nil {
		return nil, nil, err
	}
	active = map[string]string{}
	archived = map[string]record.ConnectedProduct{}
	archivedRepos := map[string]struct{}{}
	repoDirToName := map[string]string{}
	repoSlugToName := map[string]string{}
	for _, cp := range connected {
		if cp.Name == "" {
			continue
		}
		if cp.RepoDir != "" {
			repoDirToName[filepath.Clean(cp.RepoDir)] = cp.Name
		}
		if cp.Repository != "" {
			repoSlugToName[strings.ToLower(cp.Repository)] = cp.Name
		}
		if cp.Archived {
			archived[cp.Name] = cp
			if cp.RepoDir != "" {
				archivedRepos[filepath.Clean(cp.RepoDir)] = struct{}{}
			}
			continue
		}
		active[cp.Name] = cmp.Or(cp.RepoDir, record.ProductDir(s.Home.Dir, cp.Name))
	}
	seenRepos := map[string]struct{}{}
	for _, e := range entries {
		if e.boundRepo == "" {
			continue
		}
		cleanRepo := filepath.Clean(e.boundRepo)
		if _, isArchivedRepo := archivedRepos[cleanRepo]; isArchivedRepo {
			continue
		}
		if _, seen := seenRepos[e.boundRepo]; seen {
			continue
		}
		seenRepos[e.boundRepo] = struct{}{}
		name, ok := s.productNameForRepo(e.boundRepo)
		if !ok || name == "" {
			name = repoDirToName[cleanRepo]
		}
		if name == "" && e.repository != nil && e.repository.Slug != "" {
			name = repoSlugToName[strings.ToLower(e.repository.Slug)]
		}
		if name == "" {
			name = e.stateProduct
		}
		if name == "" {
			if base := filepath.Base(cleanRepo); base != "" && base != "." && base != string(filepath.Separator) && !record.ReservedProductNames[base] {
				if _, known := active[base]; known {
					name = base
				} else if _, isArch := archived[base]; isArch {
					name = base
				} else if s.Cloud != nil {
					name = base
				}
			}
		}
		if name != "" {
			if _, isArch := archived[name]; !isArch {
				active[name] = cmp.Or(active[name], e.boundRepo)
			}
		}
	}
	return active, archived, nil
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
