// Package lanesim is an in-memory repository with worktrees and a fake host, so the TDD engine
// runs lanes, merges and integrations with no git and no process. It is for the unit tier.
package lanesim

import (
	"crypto/sha1"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

type commit struct {
	files   map[string]string
	parents []string
}

// Store is one repository's commits and branches, shared by its worktrees.
type Store struct {
	mu       sync.Mutex
	commits  map[string]commit
	branches map[string]string
	n        int
}

// World is one worktree of the repository: a branch, HEAD, and the files on disk. It is a tdd.Repo.
type World struct {
	store  *Store
	Branch string
	head   string
	files  map[string]string
	// ApplyErr makes the next ApplyPatch fail with it.
	ApplyErr string
}

var _ tdd.Repo = (*World)(nil)

// Copy is a copy of a file map.
func Copy(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	maps.Copy(out, in)
	return out
}

// NewRepo is a repository with one commit holding files, and its first worktree on branch.
func NewRepo(branch string, files map[string]string) *World {
	s := &Store{commits: map[string]commit{}, branches: map[string]string{}}
	id := s.add(Copy(files))
	s.branches[branch] = id
	return &World{store: s, Branch: branch, head: id, files: Copy(files)}
}

func (s *Store) add(files map[string]string, parents ...string) string {
	s.n++
	id := fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprint("commit", s.n))))
	s.commits[id] = commit{files, parents}
	return id
}

// AddWorktree is a new worktree on a new branch forked at from, as `git worktree add -b` makes.
func (w *World) AddWorktree(branch, from string) *World {
	w.store.mu.Lock()
	defer w.store.mu.Unlock()
	w.store.branches[branch] = from
	return &World{store: w.store, Branch: branch, head: from, files: Copy(w.store.commits[from].files)}
}

// BranchTip is the commit a branch points at ("" when there is none).
func (w *World) BranchTip(branch string) string {
	w.store.mu.Lock()
	defer w.store.mu.Unlock()
	return w.store.branches[branch]
}

// Files is a copy of what is on disk.
func (w *World) Files() map[string]string { return Copy(w.files) }

// FilesAt is a copy of the files of a commit.
func (w *World) FilesAt(commit string) map[string]string { return Copy(w.store.commits[commit].files) }

// Parents are the parents of a commit.
func (w *World) Parents(commit string) []string { return w.store.commits[commit].parents }

// Write puts a file on disk, as a role editing the worktree does.
func (w *World) Write(path, text string) { w.files[path] = text }

// Remove deletes a file on disk.
func (w *World) Remove(path string) { delete(w.files, path) }

// Read is a file on disk.
func (w *World) Read(path string) string { return w.files[path] }

func (w *World) IsRepo() bool                   { return true }
func (w *World) CurrentBranch() (string, error) { return w.Branch, nil }
func (w *World) Head() (string, error)          { return w.head, nil }
func (w *World) FileExists(path string) bool    { _, ok := w.files[path]; return ok }

func (w *World) ExistsAt(commit, path string) bool {
	_, ok := w.store.commits[commit].files[path]
	return ok
}

func (w *World) IsClean() (bool, error) {
	paths, _ := w.DirtyPaths()
	return len(paths) == 0, nil
}

func (w *World) DirtyPaths() ([]string, error) {
	return differing(w.store.commits[w.head].files, w.files), nil
}

func differing(a, b map[string]string) []string {
	seen := map[string]bool{}
	var out []string
	for p, v := range a {
		if bv, ok := b[p]; !ok || bv != v {
			seen[p] = true
			out = append(out, p)
		}
	}
	for p := range b {
		if _, ok := a[p]; !ok && !seen[p] {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// CommitAll commits every change on disk; it does not move HEAD.
func (w *World) CommitAll(string) (string, error) {
	w.store.mu.Lock()
	defer w.store.mu.Unlock()
	return w.store.add(Copy(w.files), w.head), nil
}

func lines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// newLines are the lines of b that a does not have.
func newLines(a, b string) int {
	have := map[string]int{}
	for _, l := range lines(a) {
		have[l]++
	}
	n := 0
	for _, l := range lines(b) {
		if have[l] > 0 {
			have[l]--
		} else {
			n++
		}
	}
	return n
}

func (w *World) at(c string) map[string]string { return w.store.commits[c].files }

func (w *World) DiffNumstat(a, b string) ([]gitio.FileLines, error) {
	var out []gitio.FileLines
	for _, p := range differing(w.at(a), w.at(b)) {
		out = append(out, gitio.FileLines{Path: p, Added: newLines(w.at(a)[p], w.at(b)[p])})
	}
	return out, nil
}

func (w *World) ChangedLines(a, b string, keep func(string) bool) (int, error) {
	total := 0
	for _, p := range differing(w.at(a), w.at(b)) {
		if keep(p) {
			total += newLines(w.at(a)[p], w.at(b)[p]) + newLines(w.at(b)[p], w.at(a)[p])
		}
	}
	return total, nil
}

// Blob is the fake blob id of a file's text.
func Blob(text string) string { return fmt.Sprintf("%x", sha1.Sum([]byte("blob "+text))) }

func (w *World) BlobMap(commit string, keep func(string) bool) (map[string]string, error) {
	out := map[string]string{}
	for p, text := range w.at(commit) {
		if keep(p) {
			out[p] = Blob(text)
		}
	}
	return out, nil
}

func (w *World) setBranch(commit string) {
	w.head = commit
	w.store.mu.Lock()
	w.store.branches[w.Branch] = commit
	w.store.mu.Unlock()
}

func (w *World) MoveBranchTo(commit string) error { w.setBranch(commit); return nil }

func (w *World) ResetHard(commit string) error {
	w.setBranch(commit)
	w.files = Copy(w.at(commit))
	return nil
}

func (w *World) ChangedPaths(a, b string) ([]string, error) {
	return differing(w.at(a), w.at(b)), nil
}

func (w *World) ancestors(c string) []string {
	seen := map[string]bool{c: true}
	order := []string{c}
	for i := 0; i < len(order); i++ {
		for _, p := range w.store.commits[order[i]].parents {
			if !seen[p] {
				seen[p] = true
				order = append(order, p)
			}
		}
	}
	return order
}

// MergeBase is the nearest commit both histories hold.
func (w *World) MergeBase(a, b string) (string, error) {
	inB := map[string]bool{}
	for _, c := range w.ancestors(b) {
		inB[c] = true
	}
	for _, c := range w.ancestors(a) {
		if inB[c] {
			return c, nil
		}
	}
	return "", fmt.Errorf("no merge base")
}

// Merge merges a branch into this worktree's branch with a merge commit, file by file: a file
// both sides changed differently is a conflict, and the merge is left undone.
func (w *World) Merge(branch, message string) (string, []string, error) {
	theirs := w.BranchTip(branch)
	if theirs == "" {
		return "", []string{"merge: " + branch + " - not something we can merge"}, nil
	}
	if slices.Contains(w.ancestors(w.head), theirs) {
		return w.head, nil, nil
	}
	base, err := w.MergeBase(w.head, theirs)
	if err != nil {
		return "", nil, err
	}
	merged := map[string]string{}
	var conflicts []string
	paths := map[string]bool{}
	for _, files := range []map[string]string{w.at(base), w.at(w.head), w.at(theirs)} {
		for p := range files {
			paths[p] = true
		}
	}
	for p := range paths {
		b, inBase := w.at(base)[p]
		o, inOurs := w.at(w.head)[p]
		t, inTheirs := w.at(theirs)[p]
		switch {
		case inOurs == inTheirs && o == t:
			if inOurs {
				merged[p] = o
			}
		case inOurs == inBase && o == b:
			if inTheirs {
				merged[p] = t
			}
		case inTheirs == inBase && t == b:
			if inOurs {
				merged[p] = o
			}
		default:
			conflicts = append(conflicts, p)
		}
	}
	if len(conflicts) > 0 {
		slices.Sort(conflicts)
		return "", conflicts, nil
	}
	w.store.mu.Lock()
	id := w.store.add(merged, w.head, theirs)
	w.store.mu.Unlock()
	w.setBranch(id)
	w.files = Copy(merged)
	return id, nil, nil
}

func (w *World) DiffStat(a, b string, paths []string) (string, error) {
	var out strings.Builder
	for _, p := range differing(w.at(a), w.at(b)) {
		if len(paths) == 0 || has(paths, p) {
			fmt.Fprintf(&out, " %s | %d\n", p, newLines(w.at(a)[p], w.at(b)[p]))
		}
	}
	return out.String(), nil
}

func has(list []string, s string) bool {
	return slices.Contains(list, s)
}

func (w *World) TrackedFiles() ([]string, error) {
	var out []string
	for p := range w.at(w.head) {
		out = append(out, p)
	}
	slices.Sort(out)
	return out, nil
}

// Deleted is the content that removes a file in a patch.
const Deleted = "<deleted>"

// PatchOf is a patch in this world's format: `=== path` and then the whole new content up to the
// next `=== ` line; a file with the content Deleted is removed.
func PatchOf(files map[string]string) string {
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	var out strings.Builder
	for _, p := range paths {
		fmt.Fprintf(&out, "=== %s\n%s", p, files[p])
		if !strings.HasSuffix(files[p], "\n") {
			out.WriteString("\n")
		}
	}
	return out.String()
}

func (w *World) ApplyPatch(patch string) error {
	if w.ApplyErr != "" {
		return fmt.Errorf("patch does not apply: %s", w.ApplyErr)
	}
	if !strings.HasPrefix(patch, "=== ") {
		return fmt.Errorf("patch does not apply: not a patch")
	}
	for _, chunk := range strings.Split(patch, "=== ")[1:] {
		path, content, _ := strings.Cut(chunk, "\n")
		if strings.TrimSuffix(content, "\n") == Deleted {
			delete(w.files, path)
		} else {
			w.files[path] = content
		}
	}
	return nil
}
