// Package cage is the builder's cage. `Run` starts a builder command under
// Landlock: the command can write the run's worktree and a private temp dir,
// never the shared project `.git` or the state home, where a hook, a filter, a
// replace ref or a `.pth` file would run code in the factory's later commands.
//
// A caged builder cannot commit, because a linked worktree's index and refs
// live in the shared `.git`. `Commit` is the way out: the orchestrator runs it
// outside the cage. The worktree's `.git` pointer file is writable from inside
// the cage, so `Commit` never follows it: it finds the git dir `prepare`
// created from the shared `.git` side, refuses a pointer that names anything
// else, and passes that git dir to git explicitly.
//
// The command runs in a new PID namespace (see launch.go). The kernel kills
// every process in that namespace when its first process dies, and that
// process dies with t12-cage. So nothing caged outlives t12-cage to rewrite
// the pointer after `Commit` has checked it, whether t12-cage returns or is
// killed.
package cage

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// Git is the slice of git the cage needs.
type Git interface {
	// CommonDir is the absolute path of the shared .git of repo.
	CommonDir(repo string) (string, error)
	// InWorktree runs git in the worktree against an explicit git dir, with
	// hooks off, and returns its trimmed stdout.
	InWorktree(worktree, gitDir string, args ...string) (string, error)
}

type execGit struct{}

func (execGit) CommonDir(repo string) (string, error) {
	return gitio.Run(repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
}

func (execGit) InWorktree(worktree, gitDir string, args ...string) (string, error) {
	prefix := []string{"--git-dir=" + gitDir, "--work-tree=" + worktree, "-c", "core.hooksPath=/dev/null"}
	return gitio.Run(worktree, append(prefix, args...)...)
}

// Plan is one cage: the command, where it runs and what it may touch.
type Plan struct {
	Argv   []string
	Dir    string
	Env    []string
	Policy sandbox.Policy
}

// Launcher runs a plan and returns the command's exit code. Real is the
// Landlock cage in a PID namespace.
type Launcher interface {
	Launch(Plan) (int, error)
}

// Deps is everything the cage reads from the host.
type Deps struct {
	Git      Git
	Launcher Launcher
	ABI      int        // the kernel's Landlock ABI
	Exe      string     // this t12-cage binary
	Environ  []string   // the environment the command starts from
	DB       *db.Client // the database the run records live in; nil opens DATABASE_URL
}

// Real is the host: git on PATH, the kernel's Landlock, this process's environment.
func Real() Deps {
	exe, _ := sandbox.Self()
	return Deps{Git: execGit{}, Launcher: namespaced{}, ABI: sandbox.LandlockABI(), Exe: exe, Environ: os.Environ()}
}

// Request is one `t12-cage` run.
type Request struct {
	Home        record.Home
	TaskID      string
	Argv        []string
	Read, Write []string
	Network     bool
}

var xdgDirs = [...][2]string{
	{"XDG_CONFIG_HOME", "config"},
	{"XDG_CACHE_HOME", "cache"},
	{"XDG_DATA_HOME", "data"},
	{"XDG_STATE_HOME", "state"},
}

// within is true when child is parent or lies below it.
func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func overlap(a, b string) bool { return within(a, b) || within(b, a) }

// realPath is the absolute path with symlinks resolved; a path that does not
// exist comes back absolute with exists false.
func realPath(path string) (string, bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path, false
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return abs, false
	}
	return real, true
}

func abs(paths []string) ([]string, error) {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		a, err := filepath.Abs(p)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// CheckInstall refuses a t12-cage that lives inside the state home: a builder
// can write there, so a cage it supplied would not be the factory's.
func CheckInstall(exe, home string) error {
	real, _ := realPath(exe)
	if within(home, real) {
		return fmt.Errorf("refusing: this t12-cage (%s) runs from inside the state home; "+
			"a builder never supplies its own cage, run the installed factory instead", real)
	}
	return nil
}

func load(home record.Home, taskID string, g Git) (model.Run, string, error) {
	config, ok, err := home.Config()
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, "", fmt.Errorf("no turbo-12f state home at %s; run `init` first", home.Dir)
	}
	repo, _ := config["repo"].(string)
	if repo == "" {
		return nil, "", fmt.Errorf("the state home %s has no repo in its config", home.Dir)
	}
	commonDir, err := g.CommonDir(repo)
	if err != nil {
		return nil, "", err
	}
	run, err := model.LoadRun(home, taskID)
	return run, commonDir, err
}

func runString(run model.Run, key string) (string, error) {
	v, _ := run[key].(string)
	if v == "" {
		return "", fmt.Errorf("the run record has no %s", key)
	}
	return v, nil
}

// NewPlan checks every refusal and builds the cage for one command. tmp is
// the private temp dir the command may write. It fails before anything starts.
func NewPlan(req Request, tmp string, d Deps) (Plan, error) {
	if d.ABI < sandbox.MinCageABI {
		return Plan{}, fmt.Errorf("refusing to start: no cage can be applied on this host "+
			"(needs Linux Landlock, ABI %d or later)", sandbox.MinCageABI)
	}
	run, commonDir, err := load(req.Home, req.TaskID, d.Git)
	if err != nil {
		return Plan{}, err
	}
	recorded, err := runString(run, "worktree")
	if err != nil {
		return Plan{}, err
	}
	worktree, _ := realPath(recorded)
	commonDir, _ = realPath(commonDir)
	home, _ := realPath(req.Home.Dir)
	if overlap(worktree, commonDir) {
		return Plan{}, fmt.Errorf("refusing: worktree %s overlaps the shared git dir", worktree)
	}
	extra := []string{tmp}
	extra = append(extra, req.Write...)
	for i, path := range extra {
		real, exists := realPath(path)
		if !exists {
			return Plan{}, fmt.Errorf("refusing: writable path does not exist: %s", real)
		}
		extra[i] = real
		for _, protected := range []string{commonDir, home} {
			if overlap(real, protected) {
				return Plan{}, fmt.Errorf("refusing: writable path %s overlaps %s, which the cage protects", real, protected)
			}
		}
	}
	read, err := abs(req.Read)
	if err != nil {
		return Plan{}, err
	}
	// git dies on a config or exclude file it may not read, and the
	// operator's home is not readable from inside the cage.
	env := withEnv(d.Environ, "TMPDIR", tmp, "GIT_CONFIG_GLOBAL", "/dev/null")
	for _, x := range xdgDirs {
		dir := filepath.Join(tmp, x[1])
		if err := os.Mkdir(dir, 0o700); err != nil {
			return Plan{}, err
		}
		env = withEnv(env, x[0], dir)
	}
	return Plan{
		Argv: req.Argv, Dir: worktree, Env: env,
		Policy: sandbox.Policy{
			Writable: append([]string{worktree}, extra...),
			ReadOnly: append([]string{commonDir}, read...),
			Network:  req.Network,
		},
	}, nil
}

// withEnv is environ with each key/value pair set.
func withEnv(environ []string, pairs ...string) []string {
	out := slices.Clone(environ)
	for i := 0; i < len(pairs); i += 2 {
		prefix := pairs[i] + "="
		out = slices.DeleteFunc(out, func(kv string) bool { return strings.HasPrefix(kv, prefix) })
		out = append(out, prefix+pairs[i+1])
	}
	return out
}

// Run runs the command in the cage and returns its exit code. It fails before
// the command starts when no cage can be applied. When it returns, no process
// the command started is alive.
func Run(req Request, d Deps) (int, error) {
	tmp, err := os.MkdirTemp("", "t12-cage-")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmp)
	plan, err := NewPlan(req, tmp, d)
	if err != nil {
		return 0, err
	}
	return d.Launcher.Launch(plan)
}

// PreparedGitDir is the per-worktree git dir `prepare` created for worktree,
// read from the shared `.git`, which a caged builder cannot write.
func PreparedGitDir(commonDir, worktree string) (string, error) {
	admin := filepath.Join(commonDir, "worktrees")
	worktree, _ = realPath(worktree)
	entries, _ := os.ReadDir(admin) // sorted by name; a missing dir has no worktrees
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(admin, entry.Name(), "gitdir"))
		if err != nil {
			continue
		}
		dotGit := strings.TrimSpace(string(data))
		if filepath.Base(dotGit) != ".git" {
			continue
		}
		if dir, _ := realPath(filepath.Dir(dotGit)); dir == worktree {
			return filepath.Join(admin, entry.Name()), nil
		}
	}
	return "", fmt.Errorf("the project repo has no worktree registered at %s", worktree)
}

// CheckPointer refuses a worktree whose `.git` is not the pointer file
// `prepare` wrote. Every later git command in the worktree follows it.
func CheckPointer(worktree, gitDir string) error {
	expected := fmt.Sprintf("gitdir: %s\n", gitDir)
	fd, err := syscall.Open(filepath.Join(worktree, ".git"), syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	var actual []byte
	if err == nil {
		f := os.NewFile(uintptr(fd), ".git")
		defer f.Close()
		actual, err = io.ReadAll(io.LimitReader(f, int64(len(expected))+1))
	}
	if err != nil {
		return fmt.Errorf("refusing: cannot read the worktree's .git pointer: %v", err)
	}
	if string(actual) != expected {
		return fmt.Errorf("refusing: the worktree's .git pointer changed since prepare (expected '%s'); "+
			"restore it or supersede the run", strings.TrimSpace(expected))
	}
	return nil
}

// NestedRepo is the first folder below the worktree root that holds a `.git`,
// or "". Committed as a gitlink, it makes every later `git status` run git
// inside it, under a config the builder wrote.
func NestedRepo(worktree string) string {
	found := ""
	_ = filepath.WalkDir(worktree, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil || !entry.IsDir():
			return nil
		case entry.Name() == ".git":
			return filepath.SkipDir
		case path == worktree:
			return nil
		}
		if _, err := os.Lstat(filepath.Join(path, ".git")); err == nil {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// Commit commits a caged builder's edits on the run's branch, from outside
// the cage, and reports the commit on out.
func Commit(home record.Home, taskID, message string, g Git, out io.Writer) error {
	run, commonDir, err := load(home, taskID, g)
	if err != nil {
		return err
	}
	worktree, err := runString(run, "worktree")
	if err != nil {
		return err
	}
	branch, err := runString(run, "branch")
	if err != nil {
		return err
	}
	gitDir, err := PreparedGitDir(commonDir, worktree)
	if err != nil {
		return err
	}
	if err := CheckPointer(worktree, gitDir); err != nil {
		return err
	}
	git := func(args ...string) (string, error) { return g.InWorktree(worktree, gitDir, args...) }
	head, err := git("symbolic-ref", "HEAD")
	if err != nil {
		return err
	}
	if head != "refs/heads/"+branch {
		return fmt.Errorf("refusing: the worktree is not on '%s'", branch)
	}
	if nested := NestedRepo(worktree); nested != "" {
		return fmt.Errorf("refusing: nested git repository in the worktree: %s", nested)
	}
	if _, err := git("add", "-A"); err != nil {
		return err
	}
	if _, err := git("commit", "-q", "-m", message); err != nil {
		return err
	}
	commit, err := git("rev-parse", "HEAD")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "committed: task=%s branch=%s commit=%s\n", taskID, branch, commit)
	return nil
}
