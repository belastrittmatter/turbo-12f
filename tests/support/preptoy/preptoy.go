// Package preptoy builds the project repo the prepare tests run against: a real git repo whose
// main carries a profile and a state home bound to it, driven through cli.Main in this process
// with the real git, sandbox and timed runner.
package preptoy

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/verifyskill"
)

// Toy is a real project repo whose main carries a profile and a state home bound to it.
type Toy struct {
	T        *testing.T
	Repo     string
	Home     string
	H        record.Home
	TaskPath string
	deps     cli.Deps
}

// Git runs git in dir with a committer identity and returns its trimmed output.
func Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// WriteFile writes dir/name, making its folders.
func WriteFile(t *testing.T, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// New commits app.txt and the given profile tiers (and any extra profile keys) on main, writes the
// task demo-1 and runs `init`.
func New(t *testing.T, tiers map[string]any, extra map[string]any) *Toy {
	t.Helper()
	root := t.TempDir()
	h := recordtest.New(t)
	p := &Toy{T: t, Repo: filepath.Join(root, "repo"), Home: h.Dir, H: h, TaskPath: filepath.Join(root, "task.json")}
	Git(t, root, "init", "-q", "-b", "main", p.Repo)
	profile := map[string]any{"version": 3, "tiers": tiers}
	maps.Copy(profile, extra)
	data, _ := json.Marshal(profile)
	WriteFile(t, p.Repo, "app.txt", "v1\n")
	WriteFile(t, p.Repo, verifyskill.Path, verifyskill.Text)
	WriteFile(t, p.Repo, ".t12/project.json", string(data))
	Git(t, p.Repo, "add", ".")
	Git(t, p.Repo, "commit", "-qm", "base")
	task, _ := json.Marshal(map[string]any{"id": "demo-1", "title": "toy", "base": "main",
		"acceptance_criteria": []any{"it works"},
		"static":              []any{map[string]any{"name": "unit", "command": []any{"true"}}}})
	WriteFile(t, root, "task.json", string(task))
	p.deps = cli.Deps{DB: h.DB, Git: gitio.Exec, Host: sandbox.OSHost, Tiers: runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(root, "timed.lock")}},
		Trees: cli.TreeOf}
	if code, _, stderr := p.T12("init", "--repo", p.Repo, "--home", p.Home); code != 0 {
		t.Fatalf("init exited %d: %s", code, stderr)
	}
	return p
}

// T12 runs a command in this process.
func (p *Toy) T12(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := cli.Main(args, &out, &errOut, p.deps)
	return code, out.String(), errOut.String()
}

// Prepare runs `prepare` on the task file.
func (p *Toy) Prepare(extra ...string) (int, string, string) {
	return p.T12(append([]string{"prepare", "--home", p.Home, "--task", p.TaskPath}, extra...)...)
}

// Run reads the run demo-1.
func (p *Toy) Run() model.Run {
	run, err := model.ReadRun(p.H, "demo-1")
	if err != nil {
		p.T.Fatal(err)
	}
	return run
}

// UnitTier is a profile with one unit tier running argv.
func UnitTier(argv ...string) map[string]any {
	command := make([]any, len(argv))
	for i, a := range argv {
		command[i] = a
	}
	return map[string]any{"unit": map[string]any{"command": command, "globs": []any{"tests/unit/**"}}}
}

// Exists reports whether path exists.
func Exists(path string) bool { _, err := os.Stat(path); return err == nil }

// Sandbox is the sandbox kind the tiers run in on this kernel.
func Sandbox(t *testing.T) string {
	if sandbox.LandlockAvailable() {
		return "landlock"
	}
	t.Log("this kernel has no Landlock: the tiers run uncaged")
	return "none"
}
