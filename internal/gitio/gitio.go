// Package gitio holds the git invariants the factory checks. It never trusts a
// worker's claim about which commit was tested or reviewed. Commands read git
// through the Git interface so a test can pass an in-memory fake.
package gitio

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

const timeout = 60 * time.Second

// Git is the slice of git the commands need.
type Git interface {
	IsRepo(dir string) bool
	RevParse(dir, ref string) (string, error)
	IsClean(dir string) (bool, error)
	// SharesHistory is true when the two commits have a merge base.
	SharesHistory(dir, a, b string) bool
	// FileAt is the file's bytes at commit, nil when the commit lacks it.
	// A folder at the path is an error, not an absence: reading the profile as
	// missing would drop every rule in it.
	FileAt(dir, commit, path string) ([]byte, error)
	// Files are the repo-relative paths of every file at commit under the folder prefix ("." is the
	// whole tree); none when the folder is absent.
	Files(dir, commit, prefix string) ([]string, error)
	BranchExists(dir, branch string) bool
	AddWorktree(dir, path, branch, base string) error
	// CurrentBranch is the branch a worktree has checked out.
	CurrentBranch(dir string) (string, error)
	// RemoveWorktreeForce removes a worktree even if its metadata is stale.
	RemoveWorktreeForce(dir, path string) error
	DeleteBranch(dir, branch string) error
	// DetachedCheckout is a fresh checkout of exactly commit at path: nothing
	// untracked, ignored, or written later in a builder's worktree is visible in it.
	// The returned function removes it.
	DetachedCheckout(dir, path, commit string) (remove func(), err error)
	// WorkDiff is everything the worktree changed since base, new files included,
	// leaving out the paths skip accepts. Empty when nothing is left.
	WorkDiff(worktree, base string, skip func(path string) bool) (string, error)
}

type execGit struct{}

// Exec is git on PATH.
var Exec Git = execGit{}

func git(dir string, args ...string) (runner.Observation, error) {
	return gitEnv(dir, nil, args...)
}

// Hardened are the config overrides every git here runs under, as `git` arguments; HardenedEnv is the
// same as environment for a git whose argv a caller cannot change. A worktree is worker-written: a hooks
// path set in the shared config but resolved inside it (Husky's .husky/_) would run a worker's hook on
// the host at merge, checkout or push, and a nested repo the worker committed as a gitlink would run its
// own core.fsmonitor on the next status. Command-level config outranks every config file, reaches the
// git children spawned for nested repos, and a worker cannot write the config it overrides.
var (
	Hardened    = []string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}
	HardenedEnv = map[string]string{
		"GIT_CONFIG_COUNT":   "2",
		"GIT_CONFIG_KEY_0":   "core.hooksPath",
		"GIT_CONFIG_VALUE_0": "/dev/null",
		"GIT_CONFIG_KEY_1":   "core.fsmonitor",
		"GIT_CONFIG_VALUE_1": "false",
	}
)

func gitEnv(dir string, env map[string]string, args ...string) (runner.Observation, error) {
	argv := append(append([]string{"git"}, Hardened...), args...)
	return runner.Run(runner.Spec{Argv: argv, Dir: dir, Env: env, Timeout: timeout})
}

func ok(dir string, args ...string) (string, error) { return runGit(dir, nil, args...) }

// runGit is git in dir with extra environment; stdout is returned as written.
// A failed or timed-out git is an error that carries git's own message.
func runGit(dir string, env map[string]string, args ...string) (string, error) {
	obs, err := gitEnv(dir, env, args...)
	if err != nil {
		return "", err
	}
	if obs.TimedOut || obs.ExitCode != 0 {
		detail := strings.TrimSpace(obs.Stderr)
		if detail == "" {
			detail = strings.TrimSpace(obs.Stdout)
		}
		return "", fmt.Errorf("git %s failed (exit=%d, timed_out=%t): %.500s", strings.Join(args, " "), obs.ExitCode, obs.TimedOut, detail)
	}
	return obs.Stdout, nil
}

func succeeds(dir string, args ...string) bool {
	obs, err := git(dir, args...)
	return err == nil && !obs.TimedOut && obs.ExitCode == 0
}

func (execGit) IsRepo(dir string) bool {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return false
	}
	return succeeds(dir, "rev-parse", "--git-dir")
}

func (execGit) RevParse(dir, ref string) (string, error) {
	out, err := ok(dir, "rev-parse", "--verify", ref)
	return strings.TrimSpace(out), err
}

func (execGit) IsClean(dir string) (bool, error) {
	out, err := ok(dir, "status", "--porcelain")
	return strings.TrimSpace(out) == "", err
}

func (execGit) SharesHistory(dir, a, b string) bool { return succeeds(dir, "merge-base", a, b) }

func (execGit) FileAt(dir, commit, path string) ([]byte, error) {
	spec := commit + ":" + path
	kind, err := git(dir, "cat-file", "-t", spec)
	if err != nil {
		return nil, err
	}
	if kind.ExitCode != 0 {
		return nil, nil
	}
	if got := strings.TrimSpace(kind.Stdout); got != "blob" {
		return nil, fmt.Errorf("%s at %.12s is a %s, not a file", path, commit, got)
	}
	out, err := ok(dir, "show", spec)
	return []byte(out), err
}

func (execGit) Files(dir, commit, prefix string) ([]string, error) {
	args := []string{"ls-tree", "-r", "--name-only", "-z", commit}
	if prefix != "." {
		args = append(args, "--", prefix)
	}
	out, err := ok(dir, args...)
	if err != nil {
		return nil, err
	}
	var files []string
	for name := range strings.SplitSeq(out, "\x00") {
		if name != "" {
			files = append(files, name)
		}
	}
	return files, nil
}

func (execGit) BranchExists(dir, branch string) bool {
	return succeeds(dir, "show-ref", "--verify", "refs/heads/"+branch)
}

func (execGit) AddWorktree(dir, path, branch, base string) error {
	_, err := ok(dir, "worktree", "add", "-b", branch, path, base)
	return err
}

func (execGit) RemoveWorktreeForce(dir, path string) error {
	if succeeds(dir, "worktree", "remove", "--force", path) {
		return nil
	}
	_ = succeeds(dir, "worktree", "prune")
	return os.RemoveAll(path)
}

func (execGit) DeleteBranch(dir, branch string) error {
	_, err := ok(dir, "branch", "-D", branch)
	return err
}

func (g execGit) DetachedCheckout(dir, path, commit string) (func(), error) {
	if err := g.RemoveWorktreeForce(dir, path); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if _, err := ok(dir, "worktree", "add", "--detach", path, commit); err != nil {
		return nil, err
	}
	return func() { _ = g.RemoveWorktreeForce(dir, path) }, nil
}

func (execGit) WorkDiff(worktree, base string, skip func(string) bool) (string, error) {
	if _, err := ok(worktree, "add", "-A", "-N"); err != nil {
		return "", err
	}
	names, err := ok(worktree, "diff", "--name-only", "--no-renames", "-z", base)
	if err != nil {
		return "", err
	}
	var paths []string
	for p := range strings.SplitSeq(names, "\x00") {
		if p != "" && !skip(p) {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return "", nil
	}
	return ok(worktree, append([]string{"--literal-pathspecs", "diff", base, "--"}, paths...)...)
}

// Run is git in dir with stdout trimmed. A failed or timed-out git is an error
// that carries git's own message.
func Run(dir string, args ...string) (string, error) {
	out, err := ok(dir, args...)
	return strings.TrimSpace(out), err
}

func AdvanceBase(dir, rev, staging, base string) string {
	mb, err := Run(dir, "merge-base", rev, staging)
	if err != nil || mb == "" || mb == base {
		return base
	}
	if _, err := Run(dir, "merge-base", "--is-ancestor", base, mb); err != nil {
		return base
	}
	return mb
}

func SyncOntoStaging(worktree, staging string) (string, bool, error) {
	laneHead, err := Run(worktree, "rev-parse", "HEAD")
	if err != nil {
		return "", false, err
	}
	stagingTip, err := Run(worktree, "rev-parse", staging+"^{commit}")
	if err != nil {
		return "", false, err
	}
	if _, err := Run(worktree, "merge-base", "--is-ancestor", stagingTip, laneHead); err == nil {
		return stagingTip, false, nil
	}
	if _, err := Run(worktree, "reset", "--hard", stagingTip); err != nil {
		return "", false, err
	}
	ok := false
	defer func() {
		if !ok {
			removeSquashMsg(worktree)
			_, _ = Run(worktree, "reset", "--hard", laneHead)
		}
	}()
	obs, err := gitEnv(worktree, commitIdentity(worktree, map[string]string{}), "-c", "merge.ff=true", "merge", "--squash", laneHead)
	if err != nil || obs.TimedOut {
		if err != nil {
			return "", false, err
		}
		return "", false, fmt.Errorf("git merge --squash timed out")
	}
	if obs.ExitCode != 0 {
		unmerged, serr := unmergedEntries(worktree)
		if serr != nil {
			return "", false, serr
		}
		if len(unmerged) == 0 {
			detail := strings.TrimSpace(obs.Stderr)
			if detail == "" {
				detail = strings.TrimSpace(obs.Stdout)
			}
			return "", false, fmt.Errorf("git merge --squash failed (exit=%d): %.500s", obs.ExitCode, detail)
		}
		for _, entry := range unmerged {
			if entry.code == "UD" {
				return "", false, fmt.Errorf("sync onto %s: lane deleted %s while %s modified it", staging, entry.path, staging)
			}
			if entry.code != "DD" && isBinaryDiff(worktree, stagingTip, laneHead, entry.path) {
				return "", false, fmt.Errorf("sync onto %s: binary conflict in %s", staging, entry.path)
			}
		}
	}
	removeSquashMsg(worktree)
	if _, err := Run(worktree, "reset", "--mixed", "HEAD"); err != nil {
		return "", false, err
	}
	ok = true
	return stagingTip, true, nil
}

type statusEntry struct {
	code string
	path string
}

func unmergedEntries(dir string) ([]statusEntry, error) {
	obs, err := git(dir, "status", "--porcelain=v1", "-z")
	if err != nil {
		return nil, err
	}
	if obs.TimedOut || obs.ExitCode != 0 {
		return nil, fmt.Errorf("git status failed (exit=%d): %.500s", obs.ExitCode, strings.TrimSpace(obs.Stderr))
	}
	parts := strings.Split(obs.Stdout, "\x00")
	var out []statusEntry
	for i := 0; i < len(parts); i++ {
		rec := parts[i]
		if len(rec) < 4 {
			continue
		}
		code, p := rec[:2], rec[3:]
		if code[0] == 'R' || code[0] == 'C' {
			i++
		}
		switch code {
		case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
			out = append(out, statusEntry{code: code, path: p})
		}
	}
	return out, nil
}

func isBinaryDiff(dir, a, b, path string) bool {
	obs, err := git(dir, "diff", "--numstat", "-z", a, b, "--", path)
	if err != nil || obs.TimedOut || obs.ExitCode != 0 {
		return false
	}
	return strings.HasPrefix(obs.Stdout, "-\t-\t")
}

func removeSquashMsg(worktree string) {
	if p, err := Run(worktree, "rev-parse", "--git-path", "SQUASH_MSG"); err == nil && p != "" {
		if !filepath.IsAbs(p) {
			p = filepath.Join(worktree, p)
		}
		_ = os.Remove(p)
	}
}

// CurrentBranch is the branch a worktree has checked out ("" when detached).
func (execGit) CurrentBranch(dir string) (string, error) { return Run(dir, "branch", "--show-current") }
