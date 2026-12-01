package ui

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

const storageBudget = 15 * time.Second

type storageItem struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Detail    string `json:"detail"`
	Bytes     int64  `json:"bytes"`
	Files     int    `json:"files"`
	Cleanable bool   `json:"cleanable"`
	Blocked   string `json:"blocked"`
}

type storageConversation struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Bytes int64  `json:"bytes"`
}

type projectStoragePage struct {
	Project       string                `json:"project"`
	Total         int64                 `json:"total"`
	Partial       bool                  `json:"partial"`
	DiskFree      int64                 `json:"diskFree"`
	DiskTotal     int64                 `json:"diskTotal"`
	CanClean      bool                  `json:"canClean"`
	Items         []storageItem         `json:"items"`
	Conversations []storageConversation `json:"conversations"`
}

type diskUse struct {
	bytes   int64
	files   int
	partial bool
}

func (a *diskUse) add(b diskUse) {
	a.bytes += b.bytes
	a.files += b.files
	a.partial = a.partial || b.partial
}

// dirUse is what a directory takes on disk: allocated blocks, symlinks counted but not followed.
// A walk that runs past the deadline stops and says it is partial.
func dirUse(root string, deadline time.Time) diskUse {
	var out diskUse
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if time.Now().After(deadline) {
			out.partial = true
			return fs.SkipAll
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			out.bytes += int64(st.Blocks) * 512
		} else {
			out.bytes += info.Size()
		}
		if !d.IsDir() {
			out.files++
		}
		return nil
	})
	return out
}

func allDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func (s *Server) projectBusy(ids []string) string {
	for _, id := range ids {
		if s.buildBusy(id) || s.actionBusy(id) {
			return "The factory is working on conversation " + id + "; wait for it to finish."
		}
	}
	return ""
}

func (s *Server) projectStoragePage(w http.ResponseWriter, r *http.Request, v viewer) {
	pc, ok := s.projectContext(w, r, v)
	if !ok {
		return
	}
	deadline := time.Now().Add(storageBudget)
	home := s.Home.Dir

	var evidence, records, checkouts, worktrees, previews, artifacts, caches diskUse
	prints, err := s.state().Footprints(s.ctx(), pc.ids)
	if err != nil {
		s.fail(w, err)
		return
	}
	convs := make([]storageConversation, 0, len(pc.ids))
	for _, id := range pc.ids {
		fp := prints[id]
		evidence.add(diskUse{bytes: fp.EvidenceBytes, files: fp.EvidenceFiles})
		records.add(diskUse{bytes: fp.RecordBytes, files: fp.RecordFiles})
		co := dirUse(filepath.Join(home, "checkouts", id), deadline)
		checkouts.add(co)
		title := id
		if st, err := s.Home.LogStatus(id); err == nil {
			title = s.title(id, st.Title)
		}
		convs = append(convs, storageConversation{ID: id, Title: title, Bytes: fp.EvidenceBytes + fp.RecordBytes + co.bytes})
	}
	if entries, err := os.ReadDir(filepath.Join(home, "worktrees")); err == nil {
		previewPrefix := "preview-" + pc.name + "-"
		for _, e := range entries {
			name := e.Name()
			switch {
			case strings.HasPrefix(name, previewPrefix) && allDigits(strings.TrimPrefix(name, previewPrefix)):
				previews.add(dirUse(filepath.Join(home, "worktrees", name), deadline))
			default:
				id, _, hasLane := strings.Cut(name, "@")
				if hasLane && pc.idsSet[id] {
					worktrees.add(dirUse(filepath.Join(home, "worktrees", name), deadline))
				}
			}
		}
	}
	artifacts = dirUse(filepath.Join(home, "artifacts", pc.name), deadline)
	cacheDir, cacheErr := sandbox.GoCacheDir(home, pc.name)
	if cacheErr == nil {
		caches = dirUse(cacheDir, deadline)
	}

	canClean := v.User.Operator || pc.st.CanManageProject(v.User, pc.name)
	busy := s.projectBusy(pc.ids)
	items := []storageItem{
		{Key: "worktrees", Label: "Worktrees", Detail: "Working copies the factory builds each conversation in.", Bytes: worktrees.bytes, Files: worktrees.files},
		{Key: "checkouts", Label: "Verification checkouts", Detail: "Clean checkouts used to run checks; removed when a run ends.", Bytes: checkouts.bytes, Files: checkouts.files},
		{Key: "evidence", Label: "Evidence", Detail: "Command output, reports and screenshots kept as proof.", Bytes: evidence.bytes, Files: evidence.files},
		{Key: "records", Label: "Conversation records", Detail: "Event history, plans and lane records.", Bytes: records.bytes, Files: records.files},
		{Key: "previews", Label: "Previews", Detail: "Working copies served as the project's preview.", Bytes: previews.bytes, Files: previews.files},
		{Key: "artifacts", Label: "Deploy artifacts", Detail: "Builds kept from deploy dry-runs and promotion history.", Bytes: artifacts.bytes, Files: artifacts.files},
		{Key: "caches", Label: "Build cache", Detail: "Compiler cache shared by this project's runs; it is rebuilt on the next run.", Bytes: caches.bytes, Files: caches.files,
			Cleanable: canClean && cacheErr == nil && caches.files > 0 && busy == ""},
	}
	switch {
	case !canClean:
		items[len(items)-1].Blocked = "Only an Operator or an Editor of this project can clear the cache."
	case busy != "" && caches.files > 0:
		items[len(items)-1].Blocked = busy
	}
	page := projectStoragePage{Project: pc.name, CanClean: canClean, Items: items, Conversations: convs}
	for _, it := range items {
		page.Total += it.Bytes
	}
	page.Partial = evidence.partial || records.partial || checkouts.partial || worktrees.partial || previews.partial || artifacts.partial || caches.partial
	slices.SortFunc(page.Conversations, func(a, b storageConversation) int {
		if a.Bytes != b.Bytes {
			if a.Bytes > b.Bytes {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	var fsStat syscall.Statfs_t
	if err := syscall.Statfs(home, &fsStat); err == nil {
		page.DiskFree = int64(fsStat.Bavail) * int64(fsStat.Bsize)
		page.DiskTotal = int64(fsStat.Blocks) * int64(fsStat.Bsize)
	}
	writeJSON(w, http.StatusOK, page)
}

// projectStorageCleanup removes the project's build cache. It is the one thing here that is pure
// cache: everything else is the record of what the factory did. It is refused while the factory is working on
// the project, because a run reads and writes the cache.
func (s *Server) projectStorageCleanup(w http.ResponseWriter, r *http.Request, v viewer) {
	pc, ok := s.projectContext(w, r, v)
	if !ok {
		return
	}
	if !v.User.Operator && !pc.st.CanManageProject(v.User, pc.name) {
		deny(w, http.StatusForbidden, "only an Operator or an Editor of this project can clear its cache")
		return
	}
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	if target := r.PostFormValue("target"); target != "caches" {
		deny(w, http.StatusBadRequest, "only the build cache can be cleared here")
		return
	}
	if busy := s.projectBusy(pc.ids); busy != "" {
		deny(w, http.StatusConflict, busy)
		return
	}
	dir, err := sandbox.GoCacheDir(s.Home.Dir, pc.name)
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	info, err := os.Lstat(dir)
	if err != nil {
		okJSON(w, fields{"freed": int64(0)})
		return
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !isStrictSubpath(filepath.Join(s.Home.Dir, "go-cache"), dir) {
		deny(w, http.StatusConflict, "the build cache is not a plain folder inside the factory home; remove it by hand")
		return
	}
	freed := dirUse(dir, time.Now().Add(storageBudget)).bytes
	if err := os.RemoveAll(dir); err != nil {
		s.fail(w, err)
		return
	}
	okJSON(w, fields{"freed": freed, "notice": "Cleared the build cache (" + strconv.FormatInt(freed, 10) + " bytes). The next run rebuilds it."})
}
