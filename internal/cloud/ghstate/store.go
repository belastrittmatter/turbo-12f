package ghstate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	hydrateTTL       = 2 * time.Second
	maxCompareFiles  = 50
	maxConflictRetry = 3
)

const DefaultGitignore = `.DS_Store
*.lock
admin.sock
worktrees/
merge-scratch/
checkouts/
deps-cache/
qc-cache/
cache/
verify-home/
access/commands/
artifacts/*/*/dist/
`

type Store struct {
	Client *ghapi.Client
	Repo   string
	Branch string
	Dir    string

	mu       sync.Mutex
	headSHA  string
	treeSHA  string
	lastSync time.Time
	empty    bool
}

func (s *Store) branch() string {
	if strings.TrimSpace(s.Branch) == "" {
		return "main"
	}
	return strings.TrimSpace(s.Branch)
}

func IsIgnored(rel string) bool {
	rel = path.Clean(strings.TrimLeft(filepath.ToSlash(rel), "/"))
	if rel == "." || rel == "" {
		return false
	}
	if rel == ".git" || strings.HasPrefix(rel, ".git/") {
		return true
	}
	if strings.HasSuffix(rel, ".lock") || filepath.Base(rel) == "admin.sock" {
		return true
	}
	for _, prefix := range []string{
		"worktrees/", "merge-scratch/", "checkouts/", "deps-cache/",
		"qc-cache/", "cache/", "verify-home/", "access/commands/",
	} {
		if strings.HasPrefix(rel, prefix) || rel == strings.TrimSuffix(prefix, "/") {
			return true
		}
	}
	if strings.HasPrefix(rel, "artifacts/") {
		parts := strings.Split(rel, "/")
		if len(parts) >= 4 && parts[3] == "dist" {
			return true
		}
	}
	return false
}

func (s *Store) ensureDirs() error {
	for _, sub := range []string{"requests", "access"} {
		if err := store.MkdirPrivate(filepath.Join(s.Dir, sub)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Hydrate(ctx context.Context, force bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hydrateLocked(ctx, force)
}

func (s *Store) hydrateLocked(ctx context.Context, force bool) error {
	if !force && s.headSHA != "" && time.Since(s.lastSync) < hydrateTTL {
		return nil
	}
	refSHA, exists, err := s.Client.GetRef(ctx, s.Repo, s.branch())
	if err != nil {
		return err
	}
	if !exists {
		s.headSHA = ""
		s.treeSHA = ""
		s.empty = true
		s.lastSync = time.Now()
		return s.ensureDirs()
	}
	s.empty = false
	if s.headSHA == refSHA {
		s.lastSync = time.Now()
		return s.ensureDirs()
	}
	if s.headSHA != "" {
		cmp, err := s.Client.CompareCommits(ctx, s.Repo, s.headSHA, refSHA)
		if err == nil && cmp.Status == "ahead" && len(cmp.Files) <= maxCompareFiles {
			if err := s.applyCompareLocked(ctx, cmp.Files); err != nil {
				return err
			}
			treeSHA, err := s.Client.GetCommitTree(ctx, s.Repo, refSHA)
			if err != nil {
				return err
			}
			s.headSHA = refSHA
			s.treeSHA = treeSHA
			s.lastSync = time.Now()
			return s.ensureDirs()
		}
	}
	if err := s.hydrateTarballLocked(ctx, refSHA); err != nil {
		return err
	}
	treeSHA, err := s.Client.GetCommitTree(ctx, s.Repo, refSHA)
	if err != nil {
		return err
	}
	s.headSHA = refSHA
	s.treeSHA = treeSHA
	s.lastSync = time.Now()
	return s.ensureDirs()
}

func (s *Store) applyCompareLocked(ctx context.Context, files []ghapi.CompareFile) error {
	for _, f := range files {
		if f.Status == "removed" {
			if err := s.removeRel(f.Filename); err != nil {
				return err
			}
			continue
		}
		if f.Status == "renamed" && f.PreviousFilename != "" {
			if err := s.removeRel(f.PreviousFilename); err != nil {
				return err
			}
		}
		if IsIgnored(f.Filename) {
			continue
		}
		data, err := s.Client.GetBlob(ctx, s.Repo, f.SHA)
		if err != nil {
			return err
		}
		if err := s.writeRel(f.Filename, data); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) hydrateTarballLocked(ctx context.Context, refSHA string) error {
	raw, err := s.Client.DownloadTarball(ctx, s.Repo, refSHA)
	if err != nil {
		return err
	}
	extracted, err := unpackTarball(raw)
	if err != nil {
		return err
	}
	existing, err := s.Snapshot()
	if err != nil {
		return err
	}
	for rel := range existing {
		if _, keep := extracted[rel]; !keep {
			if err := s.removeRel(rel); err != nil {
				return err
			}
		}
	}
	for rel, data := range extracted {
		if IsIgnored(rel) {
			continue
		}
		if err := s.writeRel(rel, data); err != nil {
			return err
		}
	}
	return nil
}

func unpackTarball(raw []byte) (map[string][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	files := map[string][]byte{}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			return nil, fmt.Errorf("tarball contains symlink %q", hdr.Name)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		slash := strings.IndexByte(hdr.Name, '/')
		if slash < 0 {
			continue
		}
		rel := path.Clean(hdr.Name[slash+1:])
		if rel == "." || rel == "" || strings.HasPrefix(rel, "..") || path.IsAbs(rel) {
			return nil, fmt.Errorf("unsafe tarball path %q", hdr.Name)
		}
		data, err := io.ReadAll(io.LimitReader(tr, 32<<20))
		if err != nil {
			return nil, err
		}
		files[rel] = data
	}
	return files, nil
}

func (s *Store) safePath(rel string) (string, error) {
	clean := path.Clean(strings.TrimLeft(filepath.ToSlash(rel), "/"))
	if clean == "." || clean == "" || strings.HasPrefix(clean, "..") || path.IsAbs(clean) {
		return "", fmt.Errorf("unsafe relative path %q", rel)
	}
	target := filepath.Join(s.Dir, filepath.FromSlash(clean))
	r, err := filepath.Rel(s.Dir, target)
	if err != nil || r == "." || strings.HasPrefix(r, "..") {
		return "", fmt.Errorf("path %q escapes state dir", rel)
	}
	return target, nil
}

func (s *Store) writeRel(rel string, data []byte) error {
	target, err := s.safePath(rel)
	if err != nil {
		return err
	}
	if err := store.MkdirPrivate(filepath.Dir(target)); err != nil {
		return err
	}
	return store.AtomicWrite(target, data, 0o600)
}

func (s *Store) removeRel(rel string) error {
	if IsIgnored(rel) {
		return nil
	}
	target, err := s.safePath(rel)
	if err != nil {
		return err
	}
	err = os.Remove(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Store) Snapshot() (map[string]string, error) {
	out := map[string]string{}
	if _, err := os.Stat(s.Dir); errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	err := filepath.WalkDir(s.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == s.Dir {
			return nil
		}
		rel, err := filepath.Rel(s.Dir, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if IsIgnored(relSlash) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 || d.IsDir() {
			return nil
		}
		sum, err := store.SHA256File(p)
		if err != nil {
			return err
		}
		out[relSlash] = sum
		return nil
	})
	return out, err
}

type localDiff struct {
	changed map[string][]byte
	deleted []string
}

func (s *Store) computeDiff(before map[string]string) (localDiff, error) {
	after, err := s.Snapshot()
	if err != nil {
		return localDiff{}, err
	}
	var diff localDiff
	diff.changed = map[string][]byte{}
	for rel, sum := range after {
		if before[rel] != sum {
			data, err := os.ReadFile(filepath.Join(s.Dir, filepath.FromSlash(rel)))
			if err != nil {
				return localDiff{}, err
			}
			diff.changed[rel] = data
		}
	}
	for rel := range before {
		if _, ok := after[rel]; !ok {
			diff.deleted = append(diff.deleted, rel)
		}
	}
	slices.Sort(diff.deleted)
	return diff, nil
}

func (s *Store) CommitDiff(ctx context.Context, before map[string]string, message string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	diff, err := s.computeDiff(before)
	if err != nil {
		return false, err
	}
	if len(diff.changed) == 0 && len(diff.deleted) == 0 {
		return false, nil
	}
	if s.empty || s.headSHA == "" {
		if err := s.bootstrapEmptyLocked(ctx); err != nil {
			return false, err
		}
	}

	for attempt := 0; attempt < maxConflictRetry; attempt++ {
		entries := make([]ghapi.TreeEntry, 0, len(diff.changed)+len(diff.deleted))
		paths := make([]string, 0, len(diff.changed))
		for p := range diff.changed {
			paths = append(paths, p)
		}
		slices.Sort(paths)
		for _, p := range paths {
			sha, err := s.Client.CreateBlob(ctx, s.Repo, diff.changed[p])
			if err != nil {
				return false, err
			}
			entries = append(entries, ghapi.TreeEntry{
				Path: p,
				Mode: "100644",
				Type: "blob",
				SHA:  &sha,
			})
		}
		for _, p := range diff.deleted {
			entries = append(entries, ghapi.TreeEntry{
				Path: p,
				Mode: "100644",
				Type: "blob",
				SHA:  nil,
			})
		}
		treeSHA, err := s.Client.CreateTree(ctx, s.Repo, s.treeSHA, entries)
		if err != nil {
			return false, err
		}
		commitSHA, err := s.Client.CreateCommit(ctx, s.Repo, message, treeSHA, []string{s.headSHA})
		if err != nil {
			return false, err
		}
		err = s.Client.UpdateRef(ctx, s.Repo, s.branch(), commitSHA, false)
		if err == nil {
			s.headSHA = commitSHA
			s.treeSHA = treeSHA
			s.lastSync = time.Now()
			return true, nil
		}
		if !errors.Is(err, ghapi.ErrConflict) || attempt == maxConflictRetry-1 {
			return false, err
		}
		if herr := s.hydrateLocked(ctx, true); herr != nil {
			return false, herr
		}
		if rerr := s.reapplyDiffLocked(diff); rerr != nil {
			return false, rerr
		}
	}
	return false, nil
}

func (s *Store) bootstrapEmptyLocked(ctx context.Context) error {
	if err := s.Client.PutFileContent(ctx, s.Repo, ".gitignore", s.branch(), "chore: initialize t12 state repo", []byte(DefaultGitignore)); err != nil {
		if !errors.Is(err, ghapi.ErrConflict) {
			return err
		}
	}
	refSHA, exists, err := s.Client.GetRef(ctx, s.Repo, s.branch())
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("state repository %s branch %s did not appear after init", s.Repo, s.branch())
	}
	treeSHA, err := s.Client.GetCommitTree(ctx, s.Repo, refSHA)
	if err != nil {
		return err
	}
	s.headSHA = refSHA
	s.treeSHA = treeSHA
	s.empty = false
	return nil
}

func (s *Store) reapplyDiffLocked(diff localDiff) error {
	for rel, data := range diff.changed {
		if strings.HasSuffix(rel, "/events.jsonl") {
			target, err := s.safePath(rel)
			if err == nil {
				if remote, rerr := os.ReadFile(target); rerr == nil && len(remote) > len(data) && bytes.HasPrefix(remote, data) {
					diff.changed[rel] = remote
					continue
				}
			}
		}
		if err := s.writeRel(rel, data); err != nil {
			return err
		}
	}
	for _, rel := range diff.deleted {
		if err := s.removeRel(rel); err != nil {
			return err
		}
	}
	return nil
}
