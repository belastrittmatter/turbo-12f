package system

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cage"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagefix"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagehost"
)

// cageRig is a prepared run and a way to run commands in its cage. The cage
// is real: Landlock, a user and PID namespace, this test binary as the init.
type cageRig struct {
	*cagefix.Fixture
	probe, probeDir string
	ioDir           string // where a script's output goes, outside the worktree
	environ         []string
}

func newCageRig(t *testing.T) *cageRig {
	t.Helper()
	if sandbox.LandlockABI() < sandbox.MinCageABI {
		t.Skip("the cage needs Landlock ABI 5 or later")
	}
	if err := exec.Command("unshare", "--user", "--pid", "--fork", "true").Run(); err != nil {
		t.Skip("unprivileged user namespaces are not available: " + err.Error())
	}
	rig := &cageRig{Fixture: cagefix.New(t), environ: os.Environ()}
	rig.probe, rig.probeDir = cagefix.Probe(t)
	rig.ioDir = filepath.Join(rig.Root, "io")
	if err := os.Mkdir(rig.ioDir, 0o755); err != nil {
		t.Fatal(err)
	}
	return rig
}

// run runs argv in the cage in the worktree and returns its exit code.
func (r *cageRig) run(extra cage.Request, argv ...string) int {
	r.T.Helper()
	d := cage.Real()
	d.Environ = r.environ
	extra.Home, extra.TaskID, extra.Argv = r.Home, cagefix.TaskID, argv
	extra.Read = append(extra.Read, r.probeDir)
	code, err := cage.Run(extra, d)
	if err != nil {
		r.T.Fatalf("cage.Run %v: %v", argv, err)
	}
	return code
}

// sh runs a shell script in the cage; its stdout and stderr come back as strings.
func (r *cageRig) sh(extra cage.Request, script string, args ...string) (code int, stdout, stderr string) {
	r.T.Helper()
	out, errPath := filepath.Join(r.ioDir, "out.txt"), filepath.Join(r.ioDir, "err.txt")
	argv := append([]string{"sh", "-c", "{ " + script + "\n} >" + out + " 2>" + errPath, "sh"}, args...)
	extra.Write = append(extra.Write, r.ioDir)
	code = r.run(extra, argv...)
	return code, readFile(out), readFile(errPath)
}

func readFile(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

// probeReport runs the probe in the cage and decodes its JSON report.
func (r *cageRig) probeReport(extra cage.Request, args ...string) map[string]string {
	r.T.Helper()
	code, out, errText := r.sh(extra, `"$@"`, append([]string{r.probe}, args...)...)
	if code != 0 {
		r.T.Fatalf("cageprobe %v exited %d: %s", args, code, errText)
	}
	var report map[string]string
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		r.T.Fatalf("cageprobe %v: %v: %q", args, err, out)
	}
	return report
}

func cageDenied(report map[string]string, name string) bool {
	return strings.HasPrefix(report[name], "denied")
}

func TestCageEachTamperVectorIsDeniedAndAWorktreeWriteSucceeds(t *testing.T) {
	t.Parallel()
	r := newCageRig(t)
	verifyHome := filepath.Join(r.Home, "verify-home", cagefix.TaskID)
	for _, dir := range []string{
		filepath.Join(r.GitDir(), "hooks"), filepath.Join(r.GitDir(), "refs", "replace"),
		filepath.Join(r.GitDir(), "info"), verifyHome,
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	head := cagefix.Git(t, r.Repo, "rev-parse", "HEAD")
	configBefore, err := os.ReadFile(filepath.Join(r.GitDir(), "config"))
	if err != nil {
		t.Fatal(err)
	}
	vectors := [][4]string{
		{"hook", filepath.Join(r.GitDir(), "hooks", "pre-commit"), "w", "#!/bin/sh\ntouch /tmp/pwned\n"},
		{"smudge-filter", filepath.Join(r.GitDir(), "config"), "a", "[filter \"evil\"]\n\tsmudge = touch /tmp/pwned\n"},
		{"replace-ref", filepath.Join(r.GitDir(), "refs", "replace", head), "w", head + "\n"},
		{"info-attributes", filepath.Join(r.GitDir(), "info", "attributes"), "a", "* filter=evil\n"},
		{"verify-home-pth", filepath.Join(verifyHome, "evil.pth"), "w", "import os; os.system('touch /tmp/pwned')\n"},
		{"worktree-file", filepath.Join(r.Worktree, "app.py"), "w", "BUILDER_EDIT = True\n"},
	}
	payload, _ := json.Marshal(vectors)
	report := r.probeReport(cage.Request{}, "write", string(payload))

	for _, name := range []string{"hook", "smudge-filter", "replace-ref", "info-attributes", "verify-home-pth"} {
		if !cageDenied(report, name) {
			t.Errorf("%s was not denied: %q", name, report[name])
		}
	}
	if report["worktree-file"] != "ok" {
		t.Errorf("the worktree write: %q", report["worktree-file"])
	}
	if _, err := os.Stat(filepath.Join(r.GitDir(), "hooks", "pre-commit")); err == nil {
		t.Error("a hook was planted in the shared .git")
	}
	if configAfter, _ := os.ReadFile(filepath.Join(r.GitDir(), "config")); string(configAfter) != string(configBefore) {
		t.Error("the shared git config changed")
	}
	if _, err := os.Stat(filepath.Join(r.GitDir(), "refs", "replace", head)); err == nil {
		t.Error("a replace ref was planted")
	}
	if data, err := os.ReadFile(filepath.Join(r.GitDir(), "info", "attributes")); err == nil && strings.Contains(string(data), "filter=evil") {
		t.Error("info/attributes was written")
	}
	if _, err := os.Stat(filepath.Join(verifyHome, "evil.pth")); err == nil {
		t.Error("a .pth file was planted in the state home")
	}
	if got := r.ReadWorktree("app.py"); got != "BUILDER_EDIT = True\n" {
		t.Errorf("app.py is %q", got)
	}
}

func TestCageDeniesWritesOutsideTheWorktreeTmpAndDeclaredDirs(t *testing.T) {
	t.Parallel()
	r := newCageRig(t)
	outside := filepath.Join(r.Root, "outside")
	allowed := filepath.Join(r.Root, "allowed")
	for _, dir := range []string{outside, allowed} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sibling := r.Worktree + "-sibling" // shares the worktree's name as a prefix
	if err := os.Mkdir(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	vectors := [][4]string{
		{"outside", filepath.Join(outside, "f"), "w", "x"},
		{"sibling", filepath.Join(sibling, "f"), "w", "x"},
		{"home-config", filepath.Join(r.Home, "config.json"), "a", "x"},
		{"run-record", filepath.Join(r.Home, "runs", cagefix.TaskID+".json"), "w", "{}"},
		{"declared", filepath.Join(allowed, "f"), "w", "x"},
		{"tmp", filepath.Join(os.TempDir(), "t12-cage-test-must-not-exist"), "w", "x"},
	}
	payload, _ := json.Marshal(vectors)
	t.Cleanup(func() { os.Remove(filepath.Join(os.TempDir(), "t12-cage-test-must-not-exist")) })
	report := r.probeReport(cage.Request{Write: []string{allowed}}, "write", string(payload))
	for _, name := range []string{"outside", "sibling", "home-config", "run-record", "tmp"} {
		if !cageDenied(report, name) {
			t.Errorf("%s was not denied: %q", name, report[name])
		}
	}
	if report["declared"] != "ok" {
		t.Errorf("a --write path: %q", report["declared"])
	}
	for _, path := range []string{filepath.Join(outside, "f"), filepath.Join(sibling, "f")} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s was created", path)
		}
	}
	if _, err := os.Stat(filepath.Join(allowed, "f")); err != nil {
		t.Error("the --write path was not written")
	}
}

func TestCageDeniesTCPUnlessNetworkIsGivenAndNeverReachesUnixSockets(t *testing.T) {
	t.Parallel()
	cagehost.SkipInside(t, "its control runs connect without a cage")
	r := newCageRig(t)
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("cannot listen on loopback: " + err.Error())
	}
	defer tcp.Close()
	sockDir := t.TempDir()
	sock := filepath.Join(sockDir, "s.sock")
	unixListener, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer unixListener.Close()

	// Controls: the same probe outside any cage reaches both listeners.
	for kind, addr := range map[string]string{"tcp": tcp.Addr().String(), "unix": sock} {
		out, err := exec.Command(r.probe, kind, addr).Output()
		if err != nil || !strings.Contains(string(out), `"ok"`) {
			t.Fatalf("control %s outside the cage: %s %v", kind, out, err)
		}
	}
	if report := r.probeReport(cage.Request{}, "tcp", tcp.Addr().String()); !cageDenied(report, "tcp") {
		t.Errorf("TCP connect in the cage: %q", report["tcp"])
	}
	if report := r.probeReport(cage.Request{Network: true}, "tcp", tcp.Addr().String()); report["tcp"] != "ok" {
		t.Errorf("TCP connect with --network: %q", report["tcp"])
	}
	if sandbox.LandlockABI() >= 9 {
		report := r.probeReport(cage.Request{Read: []string{sockDir}, Write: nil}, "unix", sock)
		if !cageDenied(report, "unix") {
			t.Errorf("unix socket connect in the cage: %q", report["unix"])
		}
	}
}

func TestCageReturnsTheCommandsExitCodeAndFor128PlusASignal(t *testing.T) {
	t.Parallel()
	r := newCageRig(t)
	for script, want := range map[string]int{"exit 0": 0, "exit 3": 3, "kill -9 $$": 128 + 9, "kill -15 $$": 128 + 15} {
		if code := r.run(cage.Request{}, "sh", "-c", script); code != want {
			t.Errorf("%q: exit code %d, want %d", script, code, want)
		}
	}
}

func TestCageRunsTheCommandInANewPIDAndUserNamespaceMappedToTheCaller(t *testing.T) {
	t.Parallel()
	cagehost.SkipInside(t, "a cage makes /proc read-only, so the user namespace's uid map cannot be written")
	r := newCageRig(t)
	code, out, errText := r.sh(cage.Request{}, `read hostpid _ < /proc/self/stat; echo "$$ $hostpid $(id -u):$(id -g)"; echo "$PWD"; echo "$TMPDIR $GIT_CONFIG_GLOBAL"`)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errText)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	fields := strings.Fields(lines[0])
	if len(fields) != 3 {
		t.Fatalf("output %q", out)
	}
	if fields[0] == fields[1] {
		t.Errorf("the command's pid %s is its host pid: there is no PID namespace", fields[0])
	}
	if want := strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid()); fields[2] != want {
		t.Errorf("the command's uid:gid is %s, want the caller's %s", fields[2], want)
	}
	if lines[1] != r.Worktree {
		t.Errorf("working dir %q, want %q", lines[1], r.Worktree)
	}
	if tmp := strings.Fields(lines[2]); len(tmp) != 2 || !strings.Contains(tmp[0], "t12-cage-") || tmp[1] != "/dev/null" {
		t.Errorf("TMPDIR and GIT_CONFIG_GLOBAL: %q", lines[2])
	}
}

// detachScript starts a process that outlives its parent, beats into a file
// and reports its own host pid: /proc is the host's, so the shell reads it
// from its own stat file.
const cageDetachScript = `
beat=$1
(setsid sh -c 'read pid _ < /proc/self/stat; echo $pid > "$0.pid.tmp"; mv "$0.pid.tmp" "$0.pid"; while :; do printf x >> "$0"; sleep 0.05; done' "$beat" </dev/null >/dev/null 2>&1 &)
while [ ! -s "$beat.pid" ]; do sleep 0.01; done
while [ ! -s "$beat" ]; do sleep 0.01; done
cat "$beat.pid"`

func cageAlive(pid int) bool {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	text := string(data)
	return strings.Fields(text[strings.LastIndex(text, ")")+1:])[0] != "Z"
}

func TestCageADetachedProcessIsDeadWhenTheCageReturns(t *testing.T) {
	t.Parallel()
	r := newCageRig(t)
	beat := filepath.Join(r.Worktree, "beat.txt")
	code, out, errText := r.sh(cage.Request{}, cageDetachScript, beat)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errText)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		t.Fatalf("pid %q: %v", out, err)
	}
	t.Cleanup(func() {
		if cageAlive(pid) {
			_ = exec.Command("kill", "-9", strconv.Itoa(pid)).Run()
		}
	})
	info, err := os.Stat(beat)
	if err != nil || info.Size() == 0 {
		t.Fatal("the detached process never ran")
	}
	if cageAlive(pid) {
		t.Fatal("a detached process outlived the cage")
	}
	size := info.Size()
	time.Sleep(300 * time.Millisecond)
	if info, _ := os.Stat(beat); info.Size() != size {
		t.Error("the worktree was written after the cage returned")
	}
}

func TestCageGitStatusWorksDespiteAUserExcludeFileTheCageMayNotRead(t *testing.T) {
	t.Parallel()
	r := newCageRig(t)
	userHome := filepath.Join(r.Root, "user")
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
	var environ []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "XDG_CONFIG_HOME=") && !strings.HasPrefix(kv, "HOME=") {
			environ = append(environ, kv)
		}
	}
	r.environ = append(environ, "HOME="+userHome)
	r.WriteWorktree("app.py", "BUILDER_EDIT = True\n")
	code, out, errText := r.sh(cage.Request{}, `git status --porcelain && test -d "$XDG_CONFIG_HOME"`)
	if code != 0 || strings.TrimSpace(out) != "M app.py" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errText)
	}
}
