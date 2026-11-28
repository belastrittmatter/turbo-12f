package system

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// A test that leaves a background process behind does not make the run wait for it: the group
// is killed when the command exits, and the duration is the command's own.
func TestRunKillsBackgroundChildrenWhenTheCommandExits(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	obs, err := runner.Run(runner.Spec{
		Argv:    []string{"sh", "-c", `sleep 30 & echo $! > "$1"; echo done`, "sh", pidFile},
		Dir:     dir,
		Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("the child never started: %v", err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if obs.TimedOut || obs.ExitCode != 0 || obs.Stdout != "done\n" {
		t.Errorf("observation = %+v", obs)
	}
	if obs.DurationS > 1 {
		t.Errorf("duration %.3f s: the run waited for a background child to release the pipes", obs.DurationS)
	}
	deadline := time.Now().Add(3 * time.Second)
	for !sbxGone(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !sbxGone(pid) {
		t.Errorf("the background child %d survived the command", pid)
	}
}

// A command that prints without end inside its time limit keeps memory bounded: the first and the
// last MiB of each stream are kept, with a marker for what was dropped between.
func TestRunKeepsTheStartAndTheEndOfAnOversizedStream(t *testing.T) {
	t.Parallel()
	const mib = 1 << 20
	script := `printf START; head -c 5242880 /dev/zero | tr '\0' a; printf 'END'; printf ERRSTART >&2; head -c 3145728 /dev/zero | tr '\0' b >&2; printf ERREND >&2`
	obs, err := runner.Run(runner.Spec{Argv: []string{"sh", "-c", script}, Dir: t.TempDir(), Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	for stream, want := range map[string][2]string{obs.Stdout: {"START", "END"}, obs.Stderr: {"ERRSTART", "ERREND"}} {
		if !strings.HasPrefix(stream, want[0]) || !strings.HasSuffix(stream, want[1]) {
			t.Errorf("a stream lost its start or its end: %.20q ... %.20q", stream, stream[len(stream)-20:])
		}
		if len(stream) > 2*mib+200 || len(stream) < 2*mib {
			t.Errorf("stream is %d bytes, want about 2 MiB", len(stream))
		}
	}
	if !strings.Contains(obs.Stdout, "[... "+strconv.Itoa(5*mib+8-2*mib)+" bytes dropped from the middle of the output ...]") {
		i := strings.Index(obs.Stdout, "[...")
		t.Errorf("stdout marker missing or wrong: %q", obs.Stdout[max(i, 0):min(max(i, 0)+80, len(obs.Stdout))])
	}
	if !strings.Contains(obs.Stderr, "bytes dropped from the middle") {
		t.Error("stderr has no marker")
	}
}

func TestRunKeepsAShortStreamWhole(t *testing.T) {
	t.Parallel()
	obs, err := runner.Run(runner.Spec{Argv: []string{"sh", "-c", "echo out; echo err >&2"}, Dir: t.TempDir(), Timeout: 10 * time.Second})
	if err != nil || obs.Stdout != "out\n" || obs.Stderr != "err\n" {
		t.Errorf("stdout %q, stderr %q, err %v", obs.Stdout, obs.Stderr, err)
	}
}

// goJSONStream is the events `go test -json` prints for 40 chatty passing tests (about 2.4 MiB) and,
// in the middle of them, one test failing at add_test.go:8.
func goJSONStream(t *testing.T) string {
	t.Helper()
	var out strings.Builder
	event := func(action, test, text string) {
		line, err := json.Marshal(map[string]any{"Action": action, "Package": "example.com/add", "Test": test, "Output": text})
		if err != nil {
			t.Fatal(err)
		}
		out.Write(line)
		out.WriteByte('\n')
	}
	chatty := func(from, to int) {
		for i := from; i < to; i++ {
			name := "TestChatty" + strconv.Itoa(i)
			event("run", name, "")
			for range 120 {
				event("output", name, "    progress: "+strings.Repeat(".", 480)+"\n")
			}
			event("pass", name, "")
		}
	}
	chatty(0, 20)
	event("run", "TestAdd", "")
	event("output", "TestAdd", "    add_test.go:8: Add(1, 2) = 0, want 3\n")
	event("fail", "TestAdd", "")
	chatty(20, 40)
	return out.String()
}

// The runner drops the output events of passing tests of a go-json run as they stream, so the
// failing test sitting in the middle of megabytes of events is still kept. Standard error and a run
// that is not go-json keep the head-and-tail cap alone.
func TestRunKeepsTheFailingTestOfAGoJSONStreamLargerThanTheCap(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stream := goJSONStream(t)
	if len(stream) < 2<<20 {
		t.Fatalf("the stream is %d bytes, want over 2 MiB", len(stream))
	}
	file := filepath.Join(dir, "events.json")
	if err := os.WriteFile(file, []byte(stream), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(goJSON bool) runner.Observation {
		obs, err := runner.Run(runner.Spec{Argv: []string{"sh", "-c", `cat "$1"; cat "$1" >&2; exit 1`, "sh", file},
			Dir: dir, Timeout: 20 * time.Second, GoJSON: goJSON})
		if err != nil {
			t.Fatal(err)
		}
		return obs
	}
	const failure = "add_test.go:8: Add(1, 2) = 0, want 3"
	kept := run(true)
	if !strings.Contains(kept.Stdout, failure) || strings.Contains(kept.Stdout, "bytes dropped") || len(kept.Stdout) > 100<<10 {
		t.Errorf("go-json stdout is %d bytes; failure kept %v, marker %v", len(kept.Stdout),
			strings.Contains(kept.Stdout, failure), strings.Contains(kept.Stdout, "bytes dropped"))
	}
	if !strings.Contains(kept.Stderr, "bytes dropped from the middle") || strings.Contains(kept.Stderr, failure) {
		t.Errorf("stderr was filtered or not capped: %d bytes", len(kept.Stderr))
	}
	plain := run(false)
	if strings.Contains(plain.Stdout, failure) || !strings.Contains(plain.Stdout, "bytes dropped from the middle") {
		t.Errorf("a run that is not go-json lost its cap or kept the middle: %d bytes", len(plain.Stdout))
	}
}

// A tier run marked go-json filters its test process the same way (and not its build).
func TestRunTierFiltersTheTestProcessOfAGoJSONTierAndNotItsBuild(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "events.json")
	if err := os.WriteFile(file, []byte(goJSONStream(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(dir, "lock")}}.RunTier(runner.TierSpec{
		Tier: "unit", Dir: dir, BuildTimeoutS: 20, GoJSON: true,
		BuildCommand: []string{"sh", "-c", `echo '{"Action":"output","Package":"p","Test":"TestBuild","Output":"build chatter\n"}'`},
		Command:      []string{"cat", file},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Test.Stdout, "add_test.go:8") || strings.Contains(res.Test.Stdout, "progress:") {
		t.Errorf("the test process was not filtered: %d bytes", len(res.Test.Stdout))
	}
	if !strings.Contains(res.Build.Stdout, "build chatter") {
		t.Errorf("the build output was filtered: %q", res.Build.Stdout)
	}
}

// A timed docker command is timed inside its container: the limit judges the command, not the container
// starting and stopping; a command past the limit still runs to its end within the allowance, so QC sees how
// slow it was; and the clock's own line never reaches the output.
func TestATimedDockerCommandIsTimedInsideItsCage(t *testing.T) {
	if testing.Short() {
		t.Skip("runs docker")
	}
	if err := exec.Command("docker", "image", "inspect", "node:26-bookworm").Run(); err != nil {
		t.Skip("no node:26-bookworm image")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	sb := &runner.Sandbox{Worktree: dir, VerifyHome: home, Adapter: "docker", Image: "node:26-bookworm"}
	obs, err := runner.Run(runner.Spec{Argv: []string{"sh", "-c", "sleep 3; echo slow >&2"}, Dir: dir, Sandbox: sb, Timeout: 2 * time.Second, TimeInCage: true})
	if err != nil {
		t.Fatal(err)
	}
	if obs.TimedOut || obs.ExitCode != 0 || obs.DurationS < 3 || obs.DurationS > 4 || obs.CageS <= 0 {
		t.Fatalf("a 3 s command with a 2 s limit: %+v; it must finish and read about 3 s, the container's time apart", obs)
	}
	if obs.Stderr != "slow\n" {
		t.Fatalf("stderr %q: the clock's line must be dropped and the command's kept", obs.Stderr)
	}
}

// The unit limit is 10 s unless the host's Operator sets T12_UNIT_LIMIT_S (1 to 300 s); anything else keeps the
// default, and the source of the limit is named for the reports.
func TestTheUnitLimitIsTheDefaultUnlessTheHostSetsAValidOne(t *testing.T) {
	for value, want := range map[string]time.Duration{"": 10 * time.Second, "30": 30 * time.Second, "0": 10 * time.Second,
		"301": 10 * time.Second, "ten": 10 * time.Second, "300": 300 * time.Second} {
		t.Setenv(runner.UnitLimitEnv, value)
		if got, ok := runner.Limit("unit"); !ok || got != want {
			t.Errorf("%s=%q: limit %s, want %s", runner.UnitLimitEnv, value, got, want)
		}
		host := strings.Contains(runner.LimitSource("unit"), runner.UnitLimitEnv)
		if host != (want != runner.UnitLimit) {
			t.Errorf("%s=%q: source %q", runner.UnitLimitEnv, value, runner.LimitSource("unit"))
		}
	}
}
