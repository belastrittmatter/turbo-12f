package ui

import (
	"net/http"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// projectContext is what every project section page starts from: the project the viewer may see,
// its repository, and the conversations of it the viewer may see.
type projectContext struct {
	name    string
	repoDir string
	st      access.State
	cp      *record.ConnectedProject
	repo    projectRepoView
	ids     []string
	idsSet  map[string]bool
	entries map[string]*homeReqEntry
}

func (s *Server) projectContext(w http.ResponseWriter, r *http.Request, v viewer) (projectContext, bool) {
	name, repoDir, st, ok := s.projectWithState(w, r, v)
	if !ok {
		return projectContext{}, false
	}
	visible, warnings, err := access.VisibleWithWarnings(s.Home, st, v.User)
	if err != nil {
		s.fail(w, err)
		return projectContext{}, false
	}
	s.logWarnings("project "+name, warnings)
	var ids []string
	idsSet := map[string]bool{}
	for id, p := range visible {
		if p == name {
			ids = append(ids, id)
			idsSet[id] = true
		}
	}
	slices.Sort(ids)

	var cpPtr *record.ConnectedProject
	if cp, found, _ := s.Home.FindProjectByName(name); found && (s.Cloud == nil || cp.Repository != "" || cp.Archived) {
		cpPtr = &cp
	}
	if cpPtr == nil && s.Cloud != nil {
		if snap, ok := s.cloudSnapshotProjects()[name]; ok {
			copySnap := snap
			cpPtr = &copySnap
		}
	}
	var repoView projectRepoView
	if s.Cloud != nil {
		repoView = s.inspectCloudProjectRepo(cpPtr, name)
	} else {
		repoView = inspectProjectRepo(cpPtr, repoDir)
	}

	entryMap := map[string]*homeReqEntry{}
	if entries, herr := s.homeEntries(); herr == nil {
		for _, e := range entries {
			if !idsSet[e.id] {
				sameDir := cpPtr != nil && e.boundRepo != "" && cpPtr.RepoDir != "" && filepath.Clean(e.boundRepo) == filepath.Clean(cpPtr.RepoDir)
				targetSlug := repoView.Slug
				if targetSlug == "" && cpPtr != nil {
					targetSlug = cpPtr.Repository
				}
				sameSlug := e.repository != nil && targetSlug != "" && strings.EqualFold(e.repository.Slug, targetSlug)
				sameState := e.stateProject == name && (e.boundRepo != "" || s.Cloud != nil)
				sameBase := s.Cloud != nil && e.boundRepo != "" && filepath.Base(filepath.Clean(e.boundRepo)) == name
				sameTail := s.Cloud != nil && e.repository != nil && repoSlugTail(e.repository.Slug) == name
				if (sameDir || sameSlug || sameState || sameBase || sameTail) && st.CanSee(v.User, name, e.opener) {
					ids = append(ids, e.id)
					idsSet[e.id] = true
				}
			}
			if idsSet[e.id] {
				entryMap[e.id] = e
			}
		}
		slices.Sort(ids)
	}
	return projectContext{name: name, repoDir: repoDir, st: st, cp: cpPtr, repo: repoView, ids: ids, idsSet: idsSet, entries: entryMap}, true
}
