package jobs

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	adapter "github.com/huyle-gradion/turbo-12f/internal/adapters/jobs"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// cubicWorld is a repo of three commits, a state home and a fake cubic: a script that logs
// where and against what it ran and answers with one issue (exit 1, as cubic does with issues).
type cubicWorld struct {
	t       *testing.T
	repo    string
	home    string
	out     string
	log     string
	cubic   string
	commits []string
}

func newCubicWorld(t *testing.T, cubicBody string) *cubicWorld {
	t.Helper()
	root := t.TempDir()
	w := &cubicWorld{t: t, repo: filepath.Join(root, "repo"), home: filepath.Join(root, "home"),
		out: filepath.Join(root, "findings.json"), log: filepath.Join(root, "cubic.log"), cubic: filepath.Join(root, "cubic")}
	git(t, root, "init", "-q", "-b", "main", w.repo)
	for _, name := range []string{"one", "two", "three"} {
		if err := os.WriteFile(filepath.Join(w.repo, name+".txt"), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, w.repo, "add", ".")
		git(t, w.repo, "commit", "-q", "-m", name)
		w.commits = append(w.commits, git(t, w.repo, "rev-parse", "HEAD"))
	}
	if cubicBody == "" {
		cubicBody = `echo '{"issues": [{"priority": "P1", "file": "src/a.py", "line": 3, "title": "Null deref", "description": "x is None"}]}'
exit 1`
	}
	script := "#!/bin/sh\n" +
		`{ echo "args: $*"; echo "cwd: $(pwd -P)"; echo "head: $(git rev-parse HEAD)"; echo "base: $(git rev-parse "$3")"; ` +
		`echo "env: $CUBIC_DISABLE_AUTOUPDATE $CUBIC_DISABLE_LSP_DOWNLOAD"; } >> '` + w.log + "'\n" + cubicBody + "\n"
	if err := exefile.Write(w.cubic, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *cubicWorld) run(commit string, config map[string]any) (code int, stderr string) {
	w.t.Helper()
	if config == nil {
		config = map[string]any{"since": w.commits[0]}
	}
	if _, set := config["cubic"]; !set {
		config["cubic"] = w.cubic
	}
	job, _ := json.Marshal(map[string]any{"name": "cubic", "adapter": "cubic", "config": config})
	var stderrBuf bytes.Buffer
	env := common.Env{Stdout: &bytes.Buffer{}, Stderr: &stderrBuf, Getenv: os.Getenv}
	code = adapter.Cubic([]string{"job", "--job", string(job), "--repo", w.repo, "--commit", commit,
		"--home", w.home, "--out", w.out}, env, adapter.ExecRunner)
	return code, stderrBuf.String()
}

func (w *cubicWorld) record() string {
	return filepath.Join(w.home, "jobs", "cubic", "cubic-last.json")
}

func (w *cubicWorld) logLines() []string {
	data, err := os.ReadFile(w.log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		w.t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// leftovers is what a run must not leave in the repo: extra worktrees and the base branch.
func (w *cubicWorld) leftovers() []string {
	var left []string
	if list := git(w.t, w.repo, "worktree", "list", "--porcelain"); strings.Count(list, "worktree ") != 1 {
		left = append(left, "worktrees:\n"+list)
	}
	if branches := git(w.t, w.repo, "branch", "--list", "t12-job/*"); branches != "" {
		left = append(left, "branch: "+branches)
	}
	return left
}

func TestFirstRunReviewsInADetachedCheckoutAgainstSinceAndCleansUp(t *testing.T) {
	w := newCubicWorld(t, "")
	code, stderr := w.run(w.commits[1], nil)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	lines := w.logLines()
	if len(lines) != 5 {
		t.Fatalf("cubic log %v", lines)
	}
	cwd := strings.TrimPrefix(lines[1], "cwd: ")
	repoReal, _ := filepath.EvalSymlinks(w.repo)
	if !strings.HasPrefix(lines[0], "args: review --base t12-job/") || !strings.HasSuffix(lines[0], " --json") || cwd == repoReal ||
		lines[2] != "head: "+w.commits[1] || lines[3] != "base: "+w.commits[0] || lines[4] != "env: 1 1" {
		t.Fatalf("cubic ran as %v (repo %s)", lines, repoReal)
	}
	if left := w.leftovers(); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	if _, err := os.Stat(cwd); !os.IsNotExist(err) {
		t.Fatalf("checkout %s still exists (%v)", cwd, err)
	}
	var recorded map[string]string
	data, _ := os.ReadFile(w.record())
	if json.Unmarshal(data, &recorded) != nil || recorded["commit"] != w.commits[1] {
		t.Fatalf("record %s", data)
	}
	findings := w.findings()
	if len(findings) != 1 || findings[0]["title"] != "[P1] Null deref" || findings[0]["detail"] != "src/a.py:3\n\nx is None" {
		t.Fatalf("findings %v", findings)
	}
}

func (w *cubicWorld) findings() []map[string]any {
	data, err := os.ReadFile(w.out)
	if err != nil {
		w.t.Fatal(err)
	}
	var file struct {
		Findings []map[string]any `json:"findings"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		w.t.Fatalf("%v: %s", err, data)
	}
	return file.Findings
}

func TestNextRunBranchesFromTheRecordedCommitAndTheSameCommitIsSkipped(t *testing.T) {
	w := newCubicWorld(t, "")
	for _, commit := range []string{w.commits[1], w.commits[2]} {
		if code, stderr := w.run(commit, nil); code != 0 {
			t.Fatalf("exit %d: %s", code, stderr)
		}
	}
	lines := w.logLines()
	if len(lines) != 10 || lines[8] != "base: "+w.commits[1] || lines[7] != "head: "+w.commits[2] {
		t.Fatalf("cubic log %v", lines)
	}
	if code, stderr := w.run(w.commits[2], nil); code != 0 || len(w.logLines()) != 10 || len(w.findings()) != 0 {
		t.Fatalf("a run on the recorded commit: exit %d %s, log %v, findings %v", code, stderr, w.logLines(), w.findings())
	}
	if left := w.leftovers(); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestFailedReviewLeavesNoCheckoutNoBranchNoFindingsAndNoRecord(t *testing.T) {
	w := newCubicWorld(t, "echo broken >&2\nexit 2")
	code, stderr := w.run(w.commits[1], nil)
	if code != 1 || !strings.Contains(stderr, "broken") {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if left := w.leftovers(); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	if exists(w.record()) || exists(w.out) {
		t.Fatalf("record %v, findings file %v", exists(w.record()), exists(w.out))
	}
}

func TestMissingCubicProgramFailsCleanly(t *testing.T) {
	w := newCubicWorld(t, "")
	code, _ := w.run(w.commits[1], map[string]any{"since": w.commits[0], "cubic": filepath.Join(w.home, "no-such-cubic")})
	if code != 1 || exists(w.record()) || exists(w.out) {
		t.Fatalf("exit %d, record %v, findings %v", code, exists(w.record()), exists(w.out))
	}
	if left := w.leftovers(); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestUnknownCommitFailsAndLeavesNothing(t *testing.T) {
	w := newCubicWorld(t, "")
	code, stderr := w.run("0123456789012345678901234567890123456789", nil)
	if code != 1 || !strings.Contains(stderr, "worktree add") || exists(w.record()) || exists(w.out) || len(w.logLines()) != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if left := w.leftovers(); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

func TestUnknownSinceFailsAndRemovesTheCheckout(t *testing.T) {
	w := newCubicWorld(t, "")
	code, stderr := w.run(w.commits[1], map[string]any{"since": "no-such-ref"})
	if code != 1 || !strings.Contains(stderr, "git branch") || exists(w.record()) || len(w.logLines()) != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if left := w.leftovers(); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// A link planted where the adapter writes must not redirect the write: the findings file
// and the commit record are replaced, never followed (a dangling link included, which
// opening for writing would have created the target of).
func TestPlantedSymlinksAtTheOutputAndTheRecordAreReplacedNotFollowed(t *testing.T) {
	w := newCubicWorld(t, "")
	victim := filepath.Join(t.TempDir(), "victim.txt")
	if err := os.WriteFile(victim, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(t.TempDir(), "created-by-the-attack.json")
	if err := os.MkdirAll(filepath.Dir(w.record()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, w.out); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dangling, w.record()); err != nil {
		t.Fatal(err)
	}
	if code, stderr := w.run(w.commits[1], nil); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if got, _ := os.ReadFile(victim); string(got) != "precious" {
		t.Fatalf("the victim file was overwritten: %q", got)
	}
	if exists(dangling) {
		t.Fatal("the write followed the dangling link and created its target")
	}
	for _, path := range []string{w.out, w.record()} {
		if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("%s is not a regular file: %v %v", path, info, err)
		}
	}
	if len(w.findings()) != 1 {
		t.Fatalf("findings %v", w.findings())
	}
}
