package e2e

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/verifyskill"
)

// prepProject is a toy git repo whose main carries .t12/project.json, a state home
// bound to it with `t12 init`, and a task file. The timed-run lock is the project's own.
type prepProject struct {
	t        *testing.T
	h        record.Home
	repo     string
	home     string
	taskPath string
	lock     string
}

func prepGitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func prepWriteIn(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newPrepProject(t *testing.T, tiers map[string]any) *prepProject {
	t.Helper()
	root := t.TempDir()
	h := recordtest.New(t)
	p := &prepProject{t: t, h: h, repo: filepath.Join(root, "repo"), home: h.Dir,
		taskPath: filepath.Join(root, "task.json"), lock: filepath.Join(root, "timed.lock")}
	prepGitIn(t, root, "init", "-q", "-b", "main", p.repo)
	prepWriteIn(t, filepath.Join(p.repo, "app.txt"), "v1\n")
	p.commitProfile(tiers)
	task, _ := json.Marshal(map[string]any{"id": "demo-1", "title": "toy", "base": "main",
		"acceptance_criteria": []any{"it works"},
		"static":              []any{map[string]any{"name": "unit", "command": []any{"true"}}}})
	prepWriteIn(t, p.taskPath, string(task))
	p.t12(0, "init", "--repo", p.repo, "--home", p.home)
	return p
}

func (p *prepProject) commitProfile(tiers map[string]any) {
	data, _ := json.Marshal(map[string]any{"version": 3, "tiers": tiers})
	prepWriteIn(p.t, filepath.Join(p.repo, ".t12", "project.json"), string(data))
	p.commitVerifySkills(data)
	prepGitIn(p.t, p.repo, "add", ".")
	prepGitIn(p.t, p.repo, "commit", "-qm", "profile")
}

// commitVerifySkills writes the verify skill prepare demands where the profile needs one: at the
// repo's root, and at the root of every project that has tiers (a project not started needs none).
func (p *prepProject) commitVerifySkills(data []byte) {
	p.t.Helper()
	prepWriteIn(p.t, filepath.Join(p.repo, filepath.FromSlash(verifyskill.Path)), verifyskill.Text)
	prof, err := profile.Parse(data)
	if err != nil {
		return
	}
	for _, name := range prof.ProjectNames() {
		if pr := prof.Projects[name]; len(pr.Tiers) > 0 {
			prepWriteIn(p.t, filepath.Join(p.repo, filepath.FromSlash(prof.VerifySkillDir(pr.Paths)), "SKILL.md"), verifyskill.Text)
		}
	}
}

// t12 runs the built binary with this project's lock and returns its output and how long it took.
func (p *prepProject) t12(want int, args ...string) string {
	out, _ := p.timedT12(want, args...)
	return out
}

func (p *prepProject) timedT12(want int, args ...string) (string, time.Duration) {
	p.t.Helper()
	return p.timedT12In(p.h, want, args...)
}

// timedT12In is timedT12 against the database of h, which is another home than the project's.
func (p *prepProject) timedT12In(h record.Home, want int, args ...string) (string, time.Duration) {
	p.t.Helper()
	cmd := exec.Command(t12Bin, args...)
	cmd.Env = append(append(os.Environ(), recordtest.Env(h)...), "T12_TIMED_LOCK="+p.lock)
	start := time.Now()
	out, err := cmd.CombinedOutput()
	took := time.Since(start)
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		p.t.Fatal(err)
	}
	if code != want {
		p.t.Fatalf("t12 %v exited %d, want %d:\n%s", args, code, want, out)
	}
	return string(out), took
}

func (p *prepProject) prepare(want int, extra ...string) (string, time.Duration) {
	return p.timedT12(want, append([]string{"prepare", "--home", p.home, "--task", p.taskPath}, extra...)...)
}

func (p *prepProject) leftNothing() {
	p.t.Helper()
	for _, path := range []string{filepath.Join(p.home, "worktrees", "demo-1"), filepath.Join(p.home, "verify", "demo-1")} {
		if _, err := os.Stat(path); err == nil {
			p.t.Errorf("%s exists after a refused prepare", path)
		}
	}
	if _, err := model.ReadRun(p.h, "demo-1"); err == nil {
		p.t.Error("a run record exists after a refused prepare")
	}
	if rows, err := p.h.DB.ReadEvents(context.Background(), model.RunStream("demo-1"), 0, 0); err != nil || len(rows) != 0 {
		p.t.Errorf("the run's event log after a refused prepare: %d rows, %v", len(rows), err)
	}
	if out := prepGitIn(p.t, p.repo, "branch", "--list", "task/*"); out != "" {
		p.t.Errorf("branches after a refused prepare: %s", out)
	}
	if out := prepGitIn(p.t, p.repo, "worktree", "list"); strings.Count(out, "\n") != 0 {
		p.t.Errorf("worktrees after a refused prepare:\n%s", out)
	}
}

func prepTier(argv ...string) map[string]any {
	command := make([]any, len(argv))
	for i, a := range argv {
		command[i] = a
	}
	return map[string]any{"command": command, "globs": []any{"tests/**"}}
}

// THE PLAN PROOF: a profile whose unit tier takes longer than 10 s is refused at prepare,
// and the same repo with a fast tier is accepted and verifies.
func TestAUnitTierOverTenSecondsIsRefusedAtPrepareAndAFastOneAccepted(t *testing.T) {
	t.Parallel()
	p := newPrepProject(t, map[string]any{"unit": prepTier("sleep", "12")})
	out, took := p.prepare(1)
	for _, want := range []string{"profile refused", "unit tier", "its limit is 10s", "sleep 12"} {
		if !strings.Contains(out, want) {
			t.Errorf("refusal lacks %q:\n%s", want, out)
		}
	}
	if took < 9*time.Second || took > 15*time.Second {
		t.Errorf("the refusal took %v, want about the 10 s limit", took)
	}
	p.leftNothing()

	p.commitProfile(map[string]any{"unit": prepTier("true")})
	out, took = p.prepare(0)
	if !strings.Contains(out, "ready: task=demo-1") {
		t.Errorf("no ready line:\n%s", out)
	}
	if took > 5*time.Second {
		t.Errorf("a fast tier took %v to prepare", took)
	}
	if got := p.t12(0, "verify", "--home", p.home, "--task-id", "demo-1"); !strings.Contains(got, "PASS event-chain") || !strings.Contains(got, "PASS evidence-refs") || strings.Contains(got, "FAIL") {
		t.Errorf("verify:\n%s", got)
	}
	if got := p.t12(0, "status", "--home", p.home, "--task-id", "demo-1"); !strings.Contains(got, `"phase": "ready"`) {
		t.Errorf("status:\n%s", got)
	}
}

func TestPrepareUsageErrorsExitTwoAndRefusalsExitOneFromTheBinary(t *testing.T) {
	t.Parallel()
	p := newPrepProject(t, map[string]any{"unit": prepTier("true")})
	for _, args := range [][]string{
		{"prepare"},
		{"prepare", "--home", p.home},
		{"prepare", "--task", p.taskPath},
		{"prepare", "--home", p.home, "--task", p.taskPath, "--nonsense"},
	} {
		if out := p.t12(2, args...); !strings.Contains(out, "usage: t12 prepare") {
			t.Errorf("t12 %v printed no usage:\n%s", args, out)
		}
	}
	if out := p.t12(1, "prepare", "--home", p.home, "--task", p.taskPath, "--carry"); !strings.Contains(out, "--carry only applies with --supersede") {
		t.Errorf("carry alone:\n%s", out)
	}
	// a home whose database never saw `init`
	bare := recordtest.New(t)
	if out, _ := p.timedT12In(bare, 1, "prepare", "--home", bare.Dir, "--task", p.taskPath); !strings.Contains(out, "run `init` first") {
		t.Errorf("uninitialised home:\n%s", out)
	}
}
