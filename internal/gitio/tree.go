package gitio

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Tree is one worktree's git: what the TDD engine asks of it. It never trusts a
// worker's word about what changed; it reads git.
type Tree struct{ Dir string }

// FileLines is a file and the lines a change added to it.
type FileLines struct {
	Path  string
	Added int
}

// LineRange is the lines From to To of a file, 1-based and inclusive.
type LineRange struct{ From, To int }

// unboundedLines is what a binary file counts as, so no size limit can wave it through.
const unboundedLines = 1_000_000_000

func (t Tree) IsRepo() bool {
	return Exec.IsRepo(t.Dir)
}

func (t Tree) CurrentBranch() (string, error) { return Exec.CurrentBranch(t.Dir) }

func (t Tree) Head() (string, error) { return Run(t.Dir, "rev-parse", "HEAD") }

func (t Tree) IsClean() (bool, error) { return Exec.IsClean(t.Dir) }

// FileExists is true when the worktree has the file on disk.
func (t Tree) FileExists(path string) bool {
	_, err := os.Lstat(filepath.Join(t.Dir, path))
	return err == nil
}

// ExistsAt is true when the commit has the path.
func (t Tree) ExistsAt(commit, path string) bool {
	return succeeds(t.Dir, "cat-file", "-e", commit+":"+path)
}

// FileAt is the file's content at the commit, nil when the commit has no such file.
func (t Tree) FileAt(commit, path string) ([]byte, error) { return Exec.FileAt(t.Dir, commit, path) }

// Files lists the files of the commit under prefix ("." for all).
func (t Tree) Files(commit, prefix string) ([]string, error) { return Exec.Files(t.Dir, commit, prefix) }

// DirtyPaths is every changed, staged or untracked path, exactly as git names it.
// A rename lists both its new and its old path.
func (t Tree) DirtyPaths() ([]string, error) {
	out, err := ok(t.Dir, "status", "--porcelain", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	entries := strings.Split(out, "\x00")
	var paths []string
	for len(entries) > 0 {
		entry := entries[0]
		entries = entries[1:]
		if len(entry) > 3 {
			paths = append(paths, entry[3:])
			if (entry[0] == 'R' || entry[0] == 'C') && len(entries) > 0 {
				paths = append(paths, entries[0])
				entries = entries[1:]
			}
		}
	}
	return paths, nil
}

// CommitAll is a commit of HEAD plus every change in the worktree, built in a
// private index: no branch and no real index move.
func (t Tree) CommitAll(message string) (string, error) {
	gitDir, err := Run(t.Dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	index := filepath.Join(gitDir, "t12-index")
	env := commitIdentity(t.Dir, map[string]string{"GIT_INDEX_FILE": index})
	defer os.Remove(index)
	run := func(args ...string) (string, error) {
		obs, err := runGit(t.Dir, env, args...)
		return strings.TrimSpace(obs), err
	}
	if _, err := run("read-tree", "HEAD"); err != nil {
		return "", err
	}
	if _, err := run("add", "-A", "--", "."); err != nil {
		return "", err
	}
	tree, err := run("write-tree")
	if err != nil {
		return "", err
	}
	return run("commit-tree", tree, "-p", "HEAD", "-m", message)
}

func (t Tree) Squash(base, head, message string) (string, error) {
	out, err := runGit(t.Dir, commitIdentity(t.Dir, map[string]string{}), "commit-tree", head+"^{tree}", "-p", base, "-m", message)
	return strings.TrimSpace(out), err
}

// commitIdentity adds the factory's own author and committer to env when git has no identity for
// dir (no user.name/user.email, and none to derive from the account), so a host with no git setup
// still gets the factory's step and merge commits. An identity the host has is left alone.
func commitIdentity(dir string, env map[string]string) map[string]string {
	if succeeds(dir, "var", "GIT_AUTHOR_IDENT") && succeeds(dir, "var", "GIT_COMMITTER_IDENT") {
		return env
	}
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		env["GIT_"+who+"_NAME"] = "t12 factory"
		env["GIT_"+who+"_EMAIL"] = "t12@localhost"
	}
	return env
}

// DiffNumstat is the lines added per path between two commits.
func (t Tree) DiffNumstat(a, b string) ([]FileLines, error) {
	out, err := ok(t.Dir, "diff", "--numstat", "-z", "--no-renames", a, b)
	if err != nil {
		return nil, err
	}
	return parseNumstat(out), nil
}

// ChangedLines is the lines added and deleted between two commits in the files keep accepts.
func (t Tree) ChangedLines(a, b string, keep func(path string) bool) (int, error) {
	out, err := ok(t.Dir, "diff", "--numstat", "-z", "--no-renames", a, b)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, entry := range parseNumstatZ(out) {
		if !keep(entry.path) {
			continue
		}
		if entry.binary {
			total += unboundedLines
		} else {
			total += entry.added + entry.deleted
		}
	}
	return total, nil
}

// AddedLineCount counts added lines between two commits in kept non-binary files using rename detection.
func (t Tree) AddedLineCount(a, b string, keep func(path string) bool) (int, error) {
	out, err := ok(t.Dir, "diff", "--numstat", "-M", "-z", a, b)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, entry := range parseNumstatZ(out) {
		if entry.binary {
			continue
		}
		if keep != nil && !keep(entry.path) {
			continue
		}
		total += entry.added
	}
	return total, nil
}

// AddedLines is, per path, the lines of b that a change from a added or rewrote, for the paths
// the pathspecs name (all paths when there are none). A file b deletes has none.
func (t Tree) AddedLines(a, b string, pathspecs ...string) (map[string][]LineRange, error) {
	args := []string{"-c", "core.quotepath=false", "diff", "-U0", "--no-color", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", a, b}
	if len(pathspecs) > 0 {
		args = append(append(args, "--"), pathspecs...)
	}
	out, err := ok(t.Dir, args...)
	if err != nil {
		return nil, err
	}
	return parseAddedLines(out), nil
}

func parseAddedLines(diff string) map[string][]LineRange {
	added := map[string][]LineRange{}
	path := ""
	for line := range strings.Lines(diff) {
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "+++ "):
			path = DiffPath(strings.TrimPrefix(line, "+++ "))
		case strings.HasPrefix(line, "@@ ") && path != "":
			// @@ -from[,count] +from[,count] @@
			fields := strings.Fields(line)
			if len(fields) < 3 || !strings.HasPrefix(fields[2], "+") {
				continue
			}
			start, count, _ := strings.Cut(strings.TrimPrefix(fields[2], "+"), ",")
			first, errFirst := strconv.Atoi(start)
			n := 1
			if count != "" {
				var errCount error
				n, errCount = strconv.Atoi(count)
				if errCount != nil {
					continue
				}
			}
			if errFirst == nil && n > 0 {
				added[path] = append(added[path], LineRange{From: first, To: first + n - 1})
			}
		}
	}
	return added
}

func DiffPath(header string) string {
	header = strings.TrimSuffix(header, "\t") // git ends a path that holds a space with a tab
	if header == "/dev/null" {
		return ""
	}
	if strings.HasPrefix(header, `"`) {
		if unquoted, err := strconv.Unquote(header); err == nil {
			header = unquoted
		}
	}
	return strings.TrimPrefix(header, "b/")
}

type numstatEntry struct {
	path    string
	added   int
	deleted int
	binary  bool
}

func parseNumstatZ(out string) []numstatEntry {
	var entries []numstatEntry
	parts := strings.Split(out, "\x00")
	for i := 0; i < len(parts); i++ {
		if parts[i] == "" {
			continue
		}
		fields := strings.SplitN(parts[i], "\t", 3)
		if len(fields) != 3 {
			continue
		}
		path := fields[2]
		if path == "" {
			if i+2 >= len(parts) {
				break
			}
			path = parts[i+2]
			i += 2
		}
		if fields[0] == "-" || fields[1] == "-" {
			entries = append(entries, numstatEntry{path: path, binary: true})
			continue
		}
		added, errA := strconv.Atoi(fields[0])
		deleted, errD := strconv.Atoi(fields[1])
		if errA != nil || errD != nil || added < 0 || deleted < 0 {
			entries = append(entries, numstatEntry{path: path, binary: true})
			continue
		}
		entries = append(entries, numstatEntry{path: path, added: added, deleted: deleted})
	}
	return entries
}

func parseNumstat(out string) []FileLines {
	entries := parseNumstatZ(out)
	files := make([]FileLines, 0, len(entries))
	for _, entry := range entries {
		added := entry.added
		if entry.binary {
			added = unboundedLines
		}
		files = append(files, FileLines{entry.path, added})
	}
	return files
}

// BlobMap is {path: blob} for every file at commit whose path keep accepts.
func (t Tree) BlobMap(commit string, keep func(path string) bool) (map[string]string, error) {
	out, err := ok(t.Dir, "ls-tree", "-r", "-z", commit)
	if err != nil {
		return nil, err
	}
	blobs := map[string]string{}
	for record := range strings.SplitSeq(out, "\x00") {
		meta, path, found := strings.Cut(record, "\t")
		if !found || !keep(path) {
			continue
		}
		if fields := strings.Fields(meta); len(fields) >= 3 {
			blobs[path] = fields[2]
		}
	}
	return blobs, nil
}

// MoveBranchTo points the checked-out branch and the index at commit, leaving worktree files as they are.
func (t Tree) MoveBranchTo(commit string) error {
	_, err := ok(t.Dir, "reset", "-q", commit)
	return err
}

// ResetHard puts branch, index and worktree back to commit; untracked files a rejected step created go too.
func (t Tree) ResetHard(commit string) error {
	if _, err := ok(t.Dir, "reset", "--hard", "-q", commit); err != nil {
		return err
	}
	_, err := ok(t.Dir, "clean", "-fdq")
	return err
}

// ApplyPatch applies a unified diff to the worktree files (the index is untouched).
// It fails when the patch does not apply cleanly.
func (t Tree) ApplyPatch(patch string) error {
	scratch, err := os.MkdirTemp("", "t12-patch-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	path := filepath.Join(scratch, "change.patch")
	if err := os.WriteFile(path, []byte(patch), 0o600); err != nil {
		return err
	}
	for _, extra := range [][]string{{"--check"}, {}} {
		obs, err := git(t.Dir, append(append([]string{"apply", "--whitespace=nowarn"}, extra...), path)...)
		if err != nil {
			return err
		}
		if obs.TimedOut || obs.ExitCode != 0 {
			return fmt.Errorf("patch does not apply: %.500s", strings.TrimSpace(obs.Stderr))
		}
	}
	return nil
}

// ChangedPaths is every path that differs between two commits; a rename counts as both its old and new path.
func (t Tree) ChangedPaths(a, b string) ([]string, error) {
	out, err := ok(t.Dir, "diff", "--name-only", "--no-renames", "-z", a, b)
	if err != nil {
		return nil, err
	}
	var paths []string
	for p := range strings.SplitSeq(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, nil
}

func (t Tree) MergeBase(a, b string) (string, error) { return Run(t.Dir, "merge-base", a, b) }

// DiffStat is `git diff --stat` between two commits, for the paths only when given.
func (t Tree) DiffStat(a, b string, paths []string) (string, error) {
	args := []string{"--literal-pathspecs", "diff", "--stat", "--no-renames", a, b}
	if len(paths) > 0 {
		args = append(append(args, "--"), paths...)
	}
	return ok(t.Dir, args...)
}

// TrackedFiles is the worktree's tracked file list.
func (t Tree) TrackedFiles() ([]string, error) {
	out, err := ok(t.Dir, "ls-files", "-z")
	if err != nil {
		return nil, err
	}
	var paths []string
	for p := range strings.SplitSeq(out, "\x00") {
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, nil
}

// Merge merges branch into the checked-out branch with a merge commit (never a fast-forward) and
// returns the new HEAD. A merge that cannot complete is aborted and returns the files that
// conflicted, or git's own message when it names none; the caller puts HEAD back with ResetHard.
func (t Tree) Merge(branch, message string) (commit string, conflicts []string, err error) {
	obs, err := gitEnv(t.Dir, commitIdentity(t.Dir, map[string]string{}), "merge", "--no-ff", "-m", message, branch)
	if err != nil {
		return "", nil, err
	}
	if obs.ExitCode == 0 && !obs.TimedOut {
		commit, err = t.Head()
		return commit, nil, err
	}
	if out, err := ok(t.Dir, "diff", "--name-only", "--diff-filter=U"); err == nil {
		for f := range strings.SplitSeq(out, "\n") {
			if f != "" {
				conflicts = append(conflicts, f)
			}
		}
	}
	_, _ = git(t.Dir, "merge", "--abort")
	if len(conflicts) == 0 {
		text := strings.TrimSpace(obs.Stderr)
		if text == "" {
			text = strings.TrimSpace(obs.Stdout)
		}
		conflicts = []string{truncateRunes(text, 200)}
	}
	return "", conflicts, nil
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
