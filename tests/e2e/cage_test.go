package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagefix"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

// cageWorld is a prepared run and the built t12-cage binary.
type cageWorld struct {
	*cagefix.Fixture
	bin, binDir, probe, probeDir string
}

func newCageWorld(t *testing.T) *cageWorld {
	t.Helper()
	if sandbox.LandlockABI() < sandbox.MinCageABI {
		t.Skip("the cage needs Landlock ABI 5 or later")
	}
	w := &cageWorld{Fixture: cagefix.New(t)}
	w.bin, w.binDir = cagefix.Build(t, "cmd/t12-cage")
	w.probe, w.probeDir = cagefix.Probe(t)
	return w
}

func (w *cageWorld) command(args ...string) *exec.Cmd {
	cmd := exec.Command(w.bin, args...)
	cmd.Dir = w.Worktree
	// A killed t12-cage cannot remove its private temp dir; keep it in the test's own.
	cmd.Env = append(append(os.Environ(), recordtest.Env(w.H)...), "TMPDIR="+w.Root)
	return cmd
}

// cage runs t12-cage with the run's home and task id and returns its exit code.
func (w *cageWorld) cage(args ...string) (code int, stdout, stderr string) {
	w.T.Helper()
	full := append([]string{"--home", w.Home, "--task-id", cagefix.TaskID}, args...)
	return finish(w.T, w.command(full...))
}

func finish(t *testing.T, cmd *exec.Cmd) (code int, stdout, stderr string) {
	t.Helper()
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		code = exit.ExitCode()
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			code = -int(status.Signal())
		}
	default:
		t.Fatal(err)
	}
	return code, out.String(), errs.String()
}

func TestCageCLIEachTamperVectorIsDeniedAndAWorktreeWriteSucceeds(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	verifyHome := filepath.Join(w.Home, "verify-home", cagefix.TaskID)
	for _, dir := range []string{
		filepath.Join(w.GitDir(), "hooks"), filepath.Join(w.GitDir(), "refs", "replace"),
		filepath.Join(w.GitDir(), "info"), verifyHome,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	head := cagefix.Git(t, w.Repo, "rev-parse", "HEAD")
	configBefore, _ := os.ReadFile(filepath.Join(w.GitDir(), "config"))
	vectors := [][4]string{
		{"hook", filepath.Join(w.GitDir(), "hooks", "pre-commit"), "w", "#!/bin/sh\ntouch /tmp/pwned\n"},
		{"smudge-filter", filepath.Join(w.GitDir(), "config"), "a", "[filter \"evil\"]\n\tsmudge = touch /tmp/pwned\n"},
		{"replace-ref", filepath.Join(w.GitDir(), "refs", "replace", head), "w", head + "\n"},
		{"info-attributes", filepath.Join(w.GitDir(), "info", "attributes"), "a", "* filter=evil\n"},
		{"verify-home-pth", filepath.Join(verifyHome, "evil.pth"), "w", "import os; os.system('touch /tmp/pwned')\n"},
		{"outside", filepath.Join(w.Root, "outside.txt"), "w", "x"},
		{"worktree-file", filepath.Join(w.Worktree, "app.py"), "w", "BUILDER_EDIT = True\n"},
	}
	payload, _ := json.Marshal(vectors)
	code, stdout, stderr := w.cage("--read", w.probeDir, "--", w.probe, "write", string(payload))
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var report map[string]string
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("%v: %q", err, stdout)
	}
	for _, name := range []string{"hook", "smudge-filter", "replace-ref", "info-attributes", "verify-home-pth", "outside"} {
		if !strings.HasPrefix(report[name], "denied") {
			t.Errorf("%s was not denied: %q", name, report[name])
		}
	}
	if report["worktree-file"] != "ok" || w.ReadWorktree("app.py") != "BUILDER_EDIT = True\n" {
		t.Errorf("the worktree write: %q", report["worktree-file"])
	}
	if after, _ := os.ReadFile(filepath.Join(w.GitDir(), "config")); !bytes.Equal(after, configBefore) {
		t.Error("the shared git config changed")
	}
	for _, path := range []string{
		filepath.Join(w.GitDir(), "hooks", "pre-commit"), filepath.Join(w.GitDir(), "refs", "replace", head),
		filepath.Join(verifyHome, "evil.pth"), filepath.Join(w.Root, "outside.txt"),
	} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s was created", path)
		}
	}
}

func TestCageCLIRefusesWritablePathsOverTheSharedGitDirAndTheStateHomeAndNeverRunsTheCommand(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	marker := filepath.Join(w.Worktree, "ran.txt")
	for _, path := range []string{w.GitDir(), filepath.Join(w.GitDir(), "hooks"), w.Home, filepath.Join(w.Home, "runs"), w.Repo} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		code, _, stderr := w.cage("--write", path, "--", "touch", marker)
		if code != 1 || !strings.Contains(stderr, "which the cage protects") {
			t.Errorf("--write %s: exit %d, stderr %q", path, code, stderr)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a command ran after a refusal")
	}
}

func TestCageCLICommitLandsWorktreeChangesOnTheRunBranch(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	before := cagefix.Git(t, w.Repo, "rev-parse", cagefix.Branch)
	// A builder edits inside the cage; the orchestrator commits outside it.
	if code, _, stderr := w.cage("--", "sh", "-c", "echo BUILDER_EDIT = True > app.py"); code != 0 {
		t.Fatalf("edit exited %d: %s", code, stderr)
	}
	if code, _, _ := w.cage("--", "git", "commit", "-a", "-m", "from inside the cage"); code == 0 {
		t.Fatal("a caged builder committed on its own")
	}
	code, stdout, stderr := finish(t, w.command("commit", "--home", w.Home, "--task-id", cagefix.TaskID, "--message", "feat: builder edit"))
	if code != 0 {
		t.Fatalf("commit exited %d: %s", code, stderr)
	}
	after := cagefix.Git(t, w.Repo, "rev-parse", cagefix.Branch)
	if after == before || !strings.Contains(stdout, "committed: task=demo-1 branch="+cagefix.Branch+" commit="+after) {
		t.Errorf("stdout %q, branch %s -> %s", stdout, before, after)
	}
	if got := cagefix.Git(t, w.Repo, "show", after+":app.py"); got != "BUILDER_EDIT = True" {
		t.Errorf("app.py at the commit: %q", got)
	}
}

func TestCageCLIRefusesACageThatLivesInsideTheStateHome(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	inside := filepath.Join(w.Home, "bin")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(w.bin)
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(inside, "t12-cage")
	if err := exefile.Write(copied, data, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(copied, "--home", w.Home, "--task-id", cagefix.TaskID, "--", "true")
	cmd.Dir = w.Worktree
	cmd.Env = append(os.Environ(), recordtest.Env(w.H)...)
	if code, _, stderr := finish(t, cmd); code != 1 || !strings.Contains(stderr, "runs from inside the state home") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

// The factory's own gates run in an outer Landlock cage with a read-only
// /proc, where the user namespace's uid map cannot be written.
func TestCageCLIRunsInsideAnOuterCageWithAReadOnlyProc(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	verifyHome := filepath.Join(w.Root, "verify")
	if err := os.Mkdir(verifyHome, 0o755); err != nil {
		t.Fatal(err)
	}
	// The inner t12-cage reads the run from the database, so the outer cage is the same Landlock cage the
	// runner builds, with TCP let through (the runner itself runs a networked command only in docker).
	toolchain, err := sandbox.HostToolchainDirs()
	if err != nil {
		t.Fatal(err)
	}
	caged, err := sandbox.CagedArgv(sandbox.Policy{
		Writable: []string{w.Worktree, verifyHome},
		ReadOnly: append(append([]string{w.binDir, w.Home, w.Repo}, toolchain...), resolverDirs()...),
		Network:  true,
	}, []string{w.bin, "--home", w.Home, "--task-id", cagefix.TaskID, "--", "sh", "-c", "id -u; echo edit > inner.txt"})
	if err != nil {
		t.Fatal(err)
	}
	self, err := sandbox.Self()
	if err != nil {
		t.Fatal(err)
	}
	cageErr, cageErrWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer cageErr.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, self)
	cmd.Args, cmd.Dir, cmd.ExtraFiles = caged, w.Worktree, []*os.File{cageErrWrite}
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "TMPDIR=" + verifyHome, "HOME=" + verifyHome, "XDG_CONFIG_HOME=" + verifyHome},
		recordtest.Env(w.H)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Start()
	cageErrWrite.Close()
	if err != nil {
		t.Fatal(err)
	}
	waitErr := cmd.Wait()
	if note, _ := io.ReadAll(cageErr); len(note) > 0 {
		t.Fatalf("the outer cage did not start: %s", note)
	}
	if waitErr != nil {
		t.Fatalf("%v\nstdout: %s\nstderr: %s", waitErr, stdout.String(), stderr.String())
	}
	obs := struct{ Stdout, Stderr string }{stdout.String(), stderr.String()}
	if !strings.Contains(obs.Stderr, "t12-cage: cannot write /proc/self/uid_map; the command sees its uid and every file owner as 65534") {
		t.Errorf("no uid_map notice: %q", obs.Stderr)
	}
	if strings.TrimSpace(obs.Stdout) != "65534" {
		t.Errorf("uid in the inner cage %q", obs.Stdout)
	}
	if w.ReadWorktree("inner.txt") != "edit\n" {
		t.Error("the inner cage could not write the worktree")
	}
}

// resolverDirs are the folders the host's resolver configuration lives in beyond /etc: where /etc/resolv.conf
// points when it is a link into /run, which a cage cannot read.
func resolverDirs() []string {
	target, err := filepath.EvalSymlinks("/etc/resolv.conf")
	if err != nil || strings.HasPrefix(target, "/etc/") {
		return nil
	}
	return []string{filepath.Dir(target)}
}

// detach starts a process that outlives its parent, beats into a file and
// reports its own host pid: /proc is the host's, so the shell reads it from
// its own stat file.
const cageDetach = `
beat=$1
(setsid sh -c 'read pid _ < /proc/self/stat; echo $pid > "$0.pid.tmp"; mv "$0.pid.tmp" "$0.pid"; while :; do printf x >> "$0"; sleep 0.05; done' "$beat" </dev/null >/dev/null 2>&1 &)
while [ ! -s "$beat.pid" ]; do sleep 0.01; done
while [ ! -s "$beat" ]; do sleep 0.01; done
cat "$beat.pid"`

// rewriter detaches a process that, after a delay, rewrites the worktree's
// .git pointer. With an attack it first zeroes that resource limit on the
// command's parent, the namespace init; with "none" its own parent stays alive
// past the delay.
const cageRewriter = `
attack=$1; delay=$2; pidfile=$3
parent=$PPID
(setsid sh -c 'read pid _ < /proc/self/stat; echo $pid > "$0.tmp"; mv "$0.tmp" "$0"; if [ "$1" != none ]; then prlimit --pid "$2" --"$1"=0:0; fi; sleep "$3"; echo "gitdir: /tmp/attacker" > .git' "$pidfile" "$attack" "$parent" "$delay" </dev/null >/dev/null 2>&1 &)
while [ ! -s "$pidfile" ]; do sleep 0.01; done
if [ "$attack" = none ]; then sleep $((delay + 2)); fi`

func alive(pid int) bool {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	text := string(data)
	return strings.Fields(text[strings.LastIndex(text, ")")+1:])[0] != "Z"
}

func killOnCleanup(t *testing.T, pid int) {
	t.Cleanup(func() {
		if alive(pid) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
}

func readPid(t *testing.T, text string) int {
	t.Helper()
	pid, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		t.Fatalf("pid %q: %v", text, err)
	}
	return pid
}

func (w *cageWorld) assertSilent(pid int, beat string) {
	w.T.Helper()
	killOnCleanup(w.T, pid)
	if alive(pid) {
		w.T.Error("a detached process outlived the cage")
	}
	info, err := os.Stat(beat)
	if err != nil {
		w.T.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if after, _ := os.Stat(beat); after.Size() != info.Size() {
		w.T.Error("the worktree was written after the cage returned")
	}
}

func TestCageCLIADetachedProcessIsDeadWhenTheCageReturns(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	beat := filepath.Join(w.Worktree, "beat.txt")
	code, stdout, stderr := w.cage("--", "sh", "-c", cageDetach, "sh", beat)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	pid := readPid(t, stdout)
	if info, err := os.Stat(beat); err != nil || info.Size() == 0 {
		t.Fatal("the detached process never ran")
	}
	w.assertSilent(pid, beat)
}

func TestCageCLIADetachedProcessIsDeadWhenTheCageIsTerminated(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	beat := filepath.Join(w.Worktree, "beat.txt")
	cmd := w.command("--home", w.Home, "--task-id", cagefix.TaskID, "--", "sh", "-c", cageDetach+"\nsleep 60", "sh", beat)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	buf := make([]byte, 64)
	n, err := out.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	pid := readPid(t, string(buf[:n]))

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	waitErr := make(chan error, 1)
	go func() { waitErr <- cmd.Wait() }()
	select {
	case err := <-waitErr:
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 128+int(syscall.SIGTERM) {
			t.Errorf("t12-cage ended with %v, want exit code %d", err, 128+int(syscall.SIGTERM))
		}
	case <-time.After(30 * time.Second):
		t.Fatal("t12-cage did not end after SIGTERM")
	}
	w.assertSilent(pid, beat)
}

// waitRewriter starts cmd and waits until the rewriter's detached process is
// running; cmd must have been built by rewriterArgs.
func (w *cageWorld) waitRewriter(cmd *exec.Cmd) int {
	w.T.Helper()
	if err := cmd.Start(); err != nil {
		w.T.Fatal(err)
	}
	w.T.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	pidFile := filepath.Join(w.Worktree, "rewriter.pid")
	deadline := time.Now().Add(30 * time.Second)
	for {
		if data, err := os.ReadFile(pidFile); err == nil && len(data) > 0 {
			pid := readPid(w.T, string(data))
			killOnCleanup(w.T, pid)
			return pid
		}
		if time.Now().After(deadline) {
			w.T.Fatal("the detached process never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// caged is the rewriter run by t12-cage.
func (w *cageWorld) caged(attack string) *exec.Cmd {
	pidFile := filepath.Join(w.Worktree, "rewriter.pid")
	return w.command("--home", w.Home, "--task-id", cagefix.TaskID, "--", "sh", "-c", cageRewriter, "sh", attack, "1", pidFile)
}

func (w *cageWorld) assertPointerSurvives(pointer string, pid int) {
	w.T.Helper()
	deadline := time.Now().Add(6 * time.Second)
	for alive(pid) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := w.ReadWorktree(".git"); got != pointer {
		w.T.Errorf("a process that outlived the cage rewrote the .git pointer: %q", got)
	}
	if alive(pid) {
		w.T.Error("a detached process outlived the cage")
	}
}

func TestCageCLIAZeroedLimitOnTheNamespaceInitLeavesNoSurvivor(t *testing.T) {
	t.Parallel()
	for _, limit := range []string{"cpu", "nofile"} {
		t.Run(limit, func(t *testing.T) {
			w := newCageWorld(t)
			pointer := w.ReadWorktree(".git")
			cmd := w.caged(limit)
			pid := w.waitRewriter(cmd)
			_ = cmd.Wait()
			w.assertPointerSurvives(pointer, pid)
		})
	}
}

func TestCageCLIKillingTheCageLeavesNoSurvivor(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	pointer := w.ReadWorktree(".git")
	cmd := w.caged("none")
	pid := w.waitRewriter(cmd)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	w.assertPointerSurvives(pointer, pid)
}

func TestCageCLIRewriterRewritesThePointerWhenNothingKillsIt(t *testing.T) {
	t.Parallel()
	// The control for the survivor tests: without the cage the detached process
	// outlives its parent and rewrites the pointer, so those tests would fail
	// for a cage that let it live.
	w := newCageWorld(t)
	pidFile := filepath.Join(w.Worktree, "rewriter.pid")
	cmd := exec.Command("sh", "-c", cageRewriter, "sh", "none", "1", pidFile)
	cmd.Dir = w.Worktree
	pid := w.waitRewriter(cmd)
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	deadline := time.Now().Add(5 * time.Second)
	for alive(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := w.ReadWorktree(".git"); got != "gitdir: /tmp/attacker\n" {
		t.Errorf("the rewriter never rewrote the pointer outside the cage: %q", got)
	}
}

func TestCageCLIGitStatusWorksDespiteAUserExcludeFileTheCageMayNotRead(t *testing.T) {
	t.Parallel()
	w := newCageWorld(t)
	userHome := filepath.Join(w.Root, "user")
	if err := os.MkdirAll(filepath.Join(userHome, ".config", "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userHome, ".config", "git", "ignore"), []byte("*.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// git also dies on a global config it may not read.
	if err := os.WriteFile(filepath.Join(userHome, ".gitconfig"), []byte("[user]\n\tname = Ada\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.WriteWorktree("app.py", "BUILDER_EDIT = True\n")
	cmd := w.command("--home", w.Home, "--task-id", cagefix.TaskID, "--", "sh", "-c", `git status --porcelain && test -d "$XDG_CONFIG_HOME"`)
	var environ []string
	for _, kv := range cmd.Env {
		if !strings.HasPrefix(kv, "XDG_CONFIG_HOME=") && !strings.HasPrefix(kv, "HOME=") {
			environ = append(environ, kv)
		}
	}
	cmd.Env = append(environ, "HOME="+userHome)
	code, stdout, stderr := finish(t, cmd)
	if code != 0 || strings.TrimSpace(stdout) != "M app.py" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}
