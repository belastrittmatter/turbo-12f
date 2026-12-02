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
