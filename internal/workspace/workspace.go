// Package workspace gives a worker the repo minus the files it must not see.
//
// BlindWorktree makes a detached git worktree of HEAD and takes every tracked file that
// matches the hidden globs off the disk. Each is also marked skip-worktree in the worktree's
// own index, so `git status` and `git diff` there stay quiet: no deleted names for the worker
// to read. The original worktree and HEAD are untouched, and nothing is committed.
//
// ExportPatch stages the worktree in its own index and diffs it against the base commit with
// `git diff --binary`, so new files and binary files are carried. It refuses the patch when a
// hidden path was created or changed, whatever the cause.
//
// ExportFolders is the same diff limited to some folders: the verifier works in a scratch worktree
// and hands back only the fixes it made in the skill folders.
//
// ApplyPatch applies the patch to a worktree's files, all or nothing, without committing.
//
// Globs are the ones of package globs: `**/` matches any directory prefix, including none,
// and `dir/**` matches everything under `dir`. `*` also crosses `/`, so a hidden pattern errs
// on the side of hiding more. Host-side, like the adapters: git through os/exec.
package workspace

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
)

// Error is a workspace step that failed, or a patch that broke the hidden-path rule.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func fail(format string, args ...any) error { return &Error{Msg: fmt.Sprintf(format, args...)} }

// gitEnvDrop are the variables that would point git at another repository than cwd.
var gitEnvDrop = map[string]bool{
	"GIT_DIR": true, "GIT_WORK_TREE": true, "GIT_INDEX_FILE": true, "GIT_COMMON_DIR": true,
	"GIT_PREFIX": true, "GIT_OBJECT_DIRECTORY": true, "GIT_NAMESPACE": true,
}

func git(cwd string, input []byte, args ...string) ([]byte, error) {
	// The worktree is worker-written: see gitio.Hardened.
	cmd := exec.Command("git", append(append([]string{}, gitio.Hardened...), args...)...)
	cmd.Dir = cwd
	for _, kv := range os.Environ() {
		if !gitEnvDrop[kv[:strings.IndexByte(kv+"=", '=')]] {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if _, exited := err.(*exec.ExitError); !exited {
			return nil, fail("git %s: %v", args[0], err)
		}
		return nil, fail("git %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

func paths(raw []byte) []string {
	var out []string
	for p := range bytes.SplitSeq(raw, []byte{0}) {
		if len(p) > 0 {
			out = append(out, string(p))
		}
	}
	return out
}

func nul(paths []string) []byte {
	var out []byte
	for _, p := range paths {
		out = append(out, p...)
		out = append(out, 0)
	}
	return out
}

// Matcher reports whether a repo-relative POSIX path matches any of the globs. It compiles
// each glob once; a glob that does not compile matches nothing, so a caller that must refuse
// such globs compiles them with globs.Regex first (BlindWorktree and ExportPatch do).
func Matcher(globList []string) func(path string) bool {
	var regexes []*regexp.Regexp
	for _, g := range globList {
		if re, err := globs.Regex(g); err == nil {
			regexes = append(regexes, re)
		}
	}
	return func(path string) bool {
		for _, re := range regexes {
			if re.MatchString(path) {
				return true
			}
		}
		return false
	}
}

func hiddenMatcher(hidden []string) (func(string) bool, error) {
	for _, g := range hidden {
		if _, err := globs.Regex(g); err != nil {
			return nil, fail("hidden glob %q does not compile: %v", g, err)
		}
	}
	return Matcher(hidden), nil
}

// forgetDirs removes the empty folders above path, up to but not including root.
func forgetDirs(root, path string) {
	root, _ = filepath.Abs(root)
	parent := filepath.Dir(filepath.Join(root, path))
	for parent != root {
		if os.Remove(parent) != nil {
			return
		}
		parent = filepath.Dir(parent)
	}
}

// BlindWorktree is a detached git worktree of worktree's HEAD at dest with every tracked
// file matching hidden gone from disk and invisible to git there. It returns the base commit
// sha. A dirty worktree is refused.
func BlindWorktree(worktree, dest string, hidden []string) (string, error) {
	isHidden, err := hiddenMatcher(hidden)
	if err != nil {
		return "", err
	}
	dirty, err := git(worktree, nil, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return "", err
	}
	if len(dirty) > 0 {
		return "", fail("%s has uncommitted changes", worktree)
	}
	head, err := git(worktree, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	base := strings.TrimSpace(string(head))
	if _, err := git(worktree, nil, "worktree", "add", "--detach", dest, base); err != nil {
		return "", err
	}
	if err := hide(dest, isHidden); err != nil {
		Remove(dest)
		return "", err
	}
	return base, nil
}

func hide(dest string, isHidden func(string) bool) error {
	listed, err := git(dest, nil, "ls-files", "-z")
	if err != nil {
		return err
	}
	var gone []string
	for _, p := range paths(listed) {
		if isHidden(p) {
			gone = append(gone, p)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	if _, err := git(dest, nul(gone), "update-index", "--skip-worktree", "-z", "--stdin"); err != nil {
		return err
	}
	for _, p := range gone {
		if err := os.Remove(filepath.Join(dest, p)); err != nil {
			return err
		}
		forgetDirs(dest, p)
	}
	return nil
}

// ExportPatch is the binary-safe `git diff` of dest's working tree (new files included)
// against base. It fails when a hidden path was created or changed in dest. A hidden file's
// deletion is not part of the patch.
func ExportPatch(dest, base string, hidden []string) (string, error) {
	isHidden, err := hiddenMatcher(hidden)
	if err != nil {
		return "", err
	}
	tree, err := git(dest, nil, "ls-tree", "-r", "-z", "--name-only", base)
	if err != nil {
		return "", err
	}
	var touched []string
	for _, p := range paths(tree) {
		if !isHidden(p) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dest, p)); err == nil {
			touched = append(touched, p)
		}
	}
	untracked, err := git(dest, nil, "ls-files", "-o", "--exclude-standard", "-z")
	if err != nil {
		return "", err
	}
	for _, p := range paths(untracked) {
		if isHidden(p) {
			touched = append(touched, p)
		}
	}
	if _, err := git(dest, nil, "add", "-A"); err != nil {
		return "", err
	}
	raw, err := git(dest, nil, "diff", "--cached", "--no-renames", "--name-status", "-z", base)
	if err != nil {
		return "", err
	}
	changes := bytes.Split(raw, []byte{0})
	var deleted []string
	for i := 0; i+1 < len(changes); i += 2 {
		path := string(changes[i+1])
		if !isHidden(path) {
			continue
		}
		if string(changes[i]) == "D" {
			deleted = append(deleted, path)
		} else {
			touched = append(touched, path)
		}
	}
	if len(touched) > 0 {
		unique := map[string]bool{}
		var names []string
		for _, p := range touched {
			if !unique[p] {
				unique[p] = true
				names = append(names, p)
			}
		}
		slices.Sort(names)
		return "", fail("hidden paths were created or changed: %s", strings.Join(names, ", "))
	}
	args := []string{"diff", "--cached", "--binary", "--full-index", "--no-renames",
		"--no-ext-diff", "--no-textconv", "--no-color", "--src-prefix=a/", "--dst-prefix=b/",
		base, "--", "."}
	for _, p := range deleted {
		args = append(args, ":(exclude,literal)"+p)
	}
	patch, err := git(dest, nil, args...)
	if err != nil {
		return "", err
	}
	return string(patch), nil
}

// ExportFolders is the binary-safe `git diff` of what dest's working tree changed against base inside
// the given folders (new files included); changes anywhere else are not part of it.
func ExportFolders(dest, base string, folders []string) (string, error) {
	if len(folders) == 0 {
		return "", nil
	}
	pathspec := append([]string{"--"}, folders...)
	if _, err := git(dest, nil, append([]string{"add", "-A"}, pathspec...)...); err != nil {
		return "", err
	}
	args := append([]string{"diff", "--cached", "--binary", "--full-index", "--no-renames",
		"--no-ext-diff", "--no-textconv", "--no-color", "--src-prefix=a/", "--dst-prefix=b/", base}, pathspec...)
	patch, err := git(dest, nil, args...)
	if err != nil {
		return "", err
	}
	return string(patch), nil
}

// ApplyPatch applies patch to worktree's files, without staging or committing. All or
// nothing. It returns the changed paths, and an error when the patch does not apply.
func ApplyPatch(worktree, patch string) ([]string, error) {
	if patch == "" {
		return nil, nil
	}
	data := []byte(patch)
	stat, err := git(worktree, data, "apply", "--numstat", "-z")
	if err != nil {
		return nil, err
	}
	if _, err := git(worktree, data, "apply", "--binary"); err != nil {
		return nil, err
	}
	var changed []string
	for record := range bytes.SplitSeq(stat, []byte{0}) {
		if len(record) == 0 {
			continue
		}
		if fields := bytes.SplitN(record, []byte{'\t'}, 3); len(fields) == 3 {
			changed = append(changed, string(fields[2]))
		}
	}
	return changed, nil
}

// Remove deletes the worktree at dest and leaves no registration behind.
func Remove(dest string) error {
	if info, err := os.Stat(dest); err != nil || !info.IsDir() {
		return nil
	}
	out, err := git(dest, nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	common := strings.TrimSpace(string(out))
	if _, err := git(common, nil, "worktree", "remove", "--force", "--force", dest); err != nil {
		return err
	}
	_, err = git(common, nil, "worktree", "prune")
	return err
}
