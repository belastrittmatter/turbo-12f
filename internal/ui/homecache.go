package ui

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

type fileStamp struct {
	exists  bool
	size    int64
	modNano int64
	mode    fs.FileMode
	ino     uint64
}

type homeReqEntry struct {
	id           string
	stamp        uistate.Stamp
	meta         uistate.ConvMeta
	title        string
	fullTitle    string
	now          string
	source       *sourceView
	sources      []sourceView
	repository   *repositoryView
	state        string
	opener       string
	boundRepo    string
	stateProject string
	draft        string
	tasks        []rollup.Task
	tasksDone    int
	tasksTotal   int
	updated      int64
	delivered    bool
}

type projectStamp struct {
	wt       fileStamp
	wtPrefs  fileStamp
	gitDir   string
	staging  fileStamp
	fallback fileStamp
	packed   fileStamp
}

func (p projectStamp) cacheable() bool {
	return p.wt.exists || p.staging.exists || p.fallback.exists || p.packed.exists
}

type cachedProjectName struct {
	stamp projectStamp
	name  string
}

type cachedMaxIssues struct {
	stamp projectStamp
	max   int
}

type homeCache struct {
	mu        sync.RWMutex
	dir       string
	requests  map[string]*homeReqEntry
	projects  map[string]cachedProjectName
	maxIssues map[string]cachedMaxIssues
}

func (c *homeCache) ensureDirLocked(dir string) {
	if c.dir != dir {
		c.dir = dir
		c.requests = map[string]*homeReqEntry{}
		c.projects = map[string]cachedProjectName{}
		c.maxIssues = map[string]cachedMaxIssues{}
		return
	}
	if c.requests == nil {
		c.requests = map[string]*homeReqEntry{}
	}
	if c.projects == nil {
		c.projects = map[string]cachedProjectName{}
	}
	if c.maxIssues == nil {
		c.maxIssues = map[string]cachedMaxIssues{}
	}
}

func (c *homeCache) getRequest(dir, id string) (*homeReqEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.dir != dir || c.requests == nil {
		return nil, false
	}
	e, ok := c.requests[id]
	return e, ok
}

func (c *homeCache) putRequest(dir, id string, entry *homeReqEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureDirLocked(dir)
	c.requests[id] = entry
}

func (c *homeCache) deleteRequest(dir, id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dir != dir || c.requests == nil {
		return
	}
	delete(c.requests, id)
}

func (c *homeCache) pruneRequests(dir string, ids []string) {
	c.mu.RLock()
	tooMany := c.dir == dir && len(c.requests) > len(ids)
	c.mu.RUnlock()
	if !tooMany {
		return
	}
	keep := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		keep[id] = struct{}{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dir != dir {
		return
	}
	for id := range c.requests {
		if _, ok := keep[id]; !ok {
			delete(c.requests, id)
		}
	}
}

func (c *homeCache) getProject(dir, repo string, stamp projectStamp) (string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.dir != dir || c.projects == nil {
		return "", false
	}
	entry, ok := c.projects[repo]
	if !ok || entry.stamp != stamp {
		return "", false
	}
	return entry.name, true
}

func (c *homeCache) putProject(dir, repo string, stamp projectStamp, name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureDirLocked(dir)
	c.projects[repo] = cachedProjectName{stamp: stamp, name: name}
}

func (c *homeCache) getMaxIssues(dir, repo string, stamp projectStamp) (int, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.dir != dir || c.maxIssues == nil {
		return 0, false
	}
	entry, ok := c.maxIssues[repo]
	if !ok || entry.stamp != stamp {
		return 0, false
	}
	return entry.max, true
}

func (c *homeCache) putMaxIssues(dir, repo string, stamp projectStamp, maxN int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureDirLocked(dir)
	c.maxIssues[repo] = cachedMaxIssues{stamp: stamp, max: maxN}
}

func (c *homeCache) deleteProject(dir, repo string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dir != dir {
		return
	}
	if c.projects != nil {
		delete(c.projects, repo)
	}
	if c.maxIssues != nil {
		delete(c.maxIssues, repo)
	}
}

func statFile(path string) (fileStamp, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return fileStamp{}, nil
	}
	if err != nil {
		return fileStamp{}, err
	}
	stamp := fileStamp{
		exists:  true,
		size:    info.Size(),
		modNano: info.ModTime().UnixNano(),
		mode:    info.Mode(),
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		stamp.ino = uint64(st.Ino)
	}
	return stamp, nil
}

func firstInputOf(texts []string) string {
	for _, t := range texts {
		if strings.TrimSpace(t) != "" {
			return t
		}
	}
	return ""
}

func fullTitleFromInputs(inputs []string, fallback string) string {
	for _, text := range inputs {
		if p := plainLine(text, fullTitleRunes); p != "" {
			return p
		}
	}
	return fallback
}

func (s *Server) homeEntries() ([]*homeReqEntry, error) {
	convs, err := s.state().Conversations(s.ctx())
	if err != nil {
		return nil, err
	}
	return s.entriesOf(convs)
}

// homeBuildParallel is how many conversation summaries are built at once.
const homeBuildParallel = 8

// entriesOf is homeEntries for conversations already listed.
func (s *Server) entriesOf(convs []uistate.Conversation) ([]*homeReqEntry, error) {
	return s.entriesWith(convs, nil)
}

// entriesWith builds the summary of each conversation, from the cheapest source that is current: the one this
// process holds, then the one stored in the database (read here, unless the caller already has the stored summaries),
// and only then the conversation's log. Only the logs that are needed are read, and they are read with one request.
func (s *Server) entriesWith(convs []uistate.Conversation, saved map[string]json.RawMessage) ([]*homeReqEntry, error) {
	ids := make([]string, 0, len(convs))
	for _, c := range convs {
		ids = append(ids, c.ID)
	}
	built := make([]*homeReqEntry, len(convs))
	var todo []int
	for i, c := range convs {
		if cached, ok := s.homeCache.getRequest(s.Home.Dir, c.ID); ok && cached.stamp == c.Stamp {
			entry := *cached
			entry.meta = c.Meta
			built[i] = &entry
		} else {
			todo = append(todo, i)
		}
	}
	if len(todo) > 0 && saved == nil {
		saved = s.savedSummaries()
	}
	var need []int
	for _, i := range todo {
		if entry, ok := s.savedEntry(saved, convs[i]); ok {
			s.homeCache.putRequest(s.Home.Dir, convs[i].ID, entry)
			built[i] = entry
		} else {
			need = append(need, i)
		}
	}
	if len(need) > 0 {
		needIDs := make([]string, len(need))
		atLeast := make(map[string]int64, len(need))
		for k, i := range need {
			needIDs[k] = convs[i].ID
			atLeast[convs[i].ID] = convs[i].Stamp.Seq
		}
		if err := s.Home.PrimeEvents(needIDs, atLeast); err != nil {
			return nil, err
		}
		// A summary that is not held costs a few reads; build the missing ones side by side.
		sem := make(chan struct{}, homeBuildParallel)
		var wg sync.WaitGroup
		for _, i := range need {
			wg.Go(func() {
				sem <- struct{}{}
				defer func() { <-sem }()
				if entry, ok := s.loadHomeReqOf(convs[i]); ok {
					built[i] = entry
				}
			})
		}
		wg.Wait()
	}
	entries := make([]*homeReqEntry, 0, len(convs))
	for _, e := range built {
		if e != nil {
			entries = append(entries, e)
		}
	}
	s.homeCache.pruneRequests(s.Home.Dir, ids)
	return entries, nil
}

func (s *Server) loadHomeReq(id string) (*homeReqEntry, bool) {
	c, found, err := s.state().Conversation(s.ctx(), id)
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: request %s: %v\n", id, err)
		return nil, false
	}
	if !found {
		s.homeCache.deleteRequest(s.Home.Dir, id)
		return nil, false
	}
	return s.loadHomeReqOf(c)
}

// loadHomeReqOf is the summary of one conversation. It is rebuilt only when the conversation's log or context
// state moved on since the cached one was made (the stamp), and always carries the person's own title, pin and archive.
func (s *Server) loadHomeReqOf(c uistate.Conversation) (*homeReqEntry, bool) {
	id := c.ID
	if cached, ok := s.homeCache.getRequest(s.Home.Dir, id); ok && cached.stamp == c.Stamp {
		entry := *cached
		entry.meta = c.Meta
		return &entry, true
	}

	sum, err := rollup.Summarize(s.Home, id)
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: request %s: %v\n", id, err)
		s.homeCache.deleteRequest(s.Home.Dir, id)
		return nil, false
	}

	stateSum, stateErr := rolecontext.HomeSummary(s.Home, id)
	if stateErr != nil {
		fmt.Fprintf(s.Log, "t12 ui: request %s: %v\n", id, stateErr)
		s.homeCache.deleteRequest(s.Home.Dir, id)
	}

	tasksDone := 0
	for _, t := range sum.Tasks {
		if t.State == rollup.StateOnTest || t.State == rollup.StateLive {
			tasksDone++
		}
	}

	repoView := repositoryFromDetail(sum.Repository)
	if repoView == nil && stateSum.Repository != "" {
		repoView = repositoryFromSlug(stateSum.Repository, "")
	}

	sources := sourcesFromDetails(sum.Sources)
	srcView := sourceFromDetail(sum.Source)
	if len(sources) > 0 && srcView == nil {
		first := sources[0]
		srcView = &first
	} else if len(sources) == 0 && srcView != nil {
		sources = []sourceView{*srcView}
	}

	entry := &homeReqEntry{
		id:           id,
		stamp:        c.Stamp,
		meta:         c.Meta,
		title:        cmp.Or(plainLine(stateSum.DraftTitle, titleRunes), shortTitle(sum.Title)),
		fullTitle:    cmp.Or(sourceTitleFromDetail(sum.Source), fullTitleFromInputs(sum.Inputs, plainLine(sum.Title, fullTitleRunes))),
		now:          sum.Now,
		source:       srcView,
		sources:      sources,
		repository:   repoView,
		state:        sum.State,
		opener:       sum.Opener,
		boundRepo:    sum.BoundRepo,
		stateProject: stateSum.Project,
		draft:        draftProjectName(sum.RepoName, stateSum.ChangeID, firstInputOf(sum.Inputs), sum.Title),
		tasks:        sum.Tasks,
		tasksDone:    tasksDone,
		tasksTotal:   len(sum.Tasks),
		updated:      sum.Updated,
		delivered:    sum.Delivered,
	}

	if stateErr == nil {
		s.homeCache.putRequest(s.Home.Dir, id, entry)
		s.saveSummary(id, s.entryDocOf(entry))
	}
	return entry, true
}

func resolveGitDir(repo string) string {
	dotGit := filepath.Join(repo, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return ""
	}
	if info.IsDir() {
		return dotGit
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return ""
	}
	raw, err := os.ReadFile(dotGit)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(raw))
	const prefix = "gitdir:"
	if !strings.HasPrefix(line, prefix) {
		return ""
	}
	gd := strings.TrimSpace(line[len(prefix):])
	if gd == "" {
		return ""
	}
	if !filepath.IsAbs(gd) {
		gd = filepath.Join(repo, gd)
	}
	return filepath.Clean(gd)
}

func statProject(repo string) (projectStamp, error) {
	wt, err := statFile(project.ConfigPathIn(repo))
	if err != nil {
		return projectStamp{}, err
	}
	wtPrefs, _ := statFile(filepath.Join(repo, ".t12", "preferences.json"))
	gitDir := resolveGitDir(repo)
	if gitDir == "" {
		return projectStamp{wt: wt, wtPrefs: wtPrefs}, nil
	}
	staging, _ := statFile(filepath.Join(gitDir, "refs", "heads", "staging"))
	fallback, _ := statFile(filepath.Join(gitDir, "refs", "heads", "t12-staging"))
	packed, _ := statFile(filepath.Join(gitDir, "packed-refs"))
	return projectStamp{wt: wt, wtPrefs: wtPrefs, gitDir: gitDir, staging: staging, fallback: fallback, packed: packed}, nil
}

func (s *Server) projectNameForRepo(repo string) (string, bool) {
	if repo == "" {
		return "", false
	}
	stamp, statErr := statProject(repo)
	if statErr == nil && stamp.cacheable() {
		if name, ok := s.homeCache.getProject(s.Home.Dir, repo, stamp); ok {
			return name, true
		}
	}
	name, err := access.ProjectNameAt(repo)
	if err != nil {
		s.homeCache.deleteProject(s.Home.Dir, repo)
		return "", false
	}
	if statErr == nil && stamp.cacheable() {
		s.homeCache.putProject(s.Home.Dir, repo, stamp, name)
	}
	return name, true
}
