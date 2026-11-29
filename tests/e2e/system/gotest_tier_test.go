package system

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// tinyModule is a Go module with one package for each way a package ends: passing, a failing
// subtest in an external test package of a name another package has, a package with no test files,
// a panic, and a failing test that prints to both of its standard streams.
func tinyModule(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go on PATH")
	}
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":        "module example.com/m\n\ngo 1.21\n",
		"a/x/x.go":      "package x\n\nfunc A() int { return 1 }\n",
		"a/x/x_test.go": "package x\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {\n\tif A() != 1 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n",
		"b/x/x.go":      "package x\n\nfunc B() int { return 2 }\n",
		"b/x/x_test.go": "package x_test\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/b/x\"\n)\n\n" +
			"func TestB(t *testing.T) {\n\tt.Run(\"sub\", func(t *testing.T) {\n\t\tif x.B() != 3 {\n\t\t\tt.Errorf(\"got %d\", x.B())\n\t\t}\n\t})\n}\n",
		"c/c.go":      "package c\n",
		"d/d_test.go": "package d\n\nimport \"testing\"\n\nfunc TestD(t *testing.T) { panic(\"boom\") }\n",
		"e/e_test.go": "package e\n\nimport \"testing\"\n\nfunc TestE(t *testing.T) { t.Log(\"hi\") }\n",
		"f/f_test.go": "package f\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"testing\"\n)\n\n" +
			"func TestF(t *testing.T) {\n\tfmt.Fprintln(os.Stdout, \"out1\")\n\tfmt.Fprintln(os.Stderr, \"err1\")\n\tfmt.Fprintln(os.Stdout, \"out2\")\n\tt.Fatal(\"bad\")\n}\n",
	}
	for name, content := range files {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// recorder is Tiers.Exec over the real Run that remembers every command, in start order.
type recorder struct {
	mu    sync.Mutex
	specs []runner.Spec
}

func (r *recorder) exec(s runner.Spec) (runner.Observation, error) {
	r.mu.Lock()
	r.specs = append(r.specs, s)
	r.mu.Unlock()
	return runner.Run(s)
}

func tierOf(t *testing.T, rec *recorder) runner.Tiers {
	t.Helper()
	return runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(t.TempDir(), "lock")}, Exec: rec.exec}
}

var (
	timesRe = regexp.MustCompile(`\d+\.\d+s`)
	hexRe   = regexp.MustCompile(`0x[0-9a-f]+\??`)
	gorRe   = regexp.MustCompile(`goroutine \d+`)
)

// redact removes what differs between two runs of the same tests: times, addresses, goroutine numbers.
func redact(s string) string {
	return gorRe.ReplaceAllString(hexRe.ReplaceAllString(timesRe.ReplaceAllString(s, "Ts"), "0x?"), "goroutine N")
}

// events groups a `go test -json` stream by package: the events of one package in order, without their
// times (the packages interleave in go test's own stream, which is no part of the contract).
func events(t *testing.T, stream string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for line := range strings.SplitSeq(stream, "\n") {
		if line == "" {
			continue
		}
		var ev struct{ Action, Package, Test, Output, OutputType string }
		if err := json.Unmarshal([]byte(line), &ev); err != nil || ev.Action == "" {
			t.Fatalf("a line of the stream is not an event: %q", line)
		}
		out[ev.Package] = append(out[ev.Package], fmt.Sprintf("%s|%s|%s|%s", ev.Action, ev.Test, redact(ev.Output), ev.OutputType))
	}
	return out
}

func eventsEqual(t *testing.T, got, want map[string][]string) {
	t.Helper()
	var pkgs []string
	for p := range want {
		pkgs = append(pkgs, p)
	}
	slices.Sort(pkgs)
	if len(got) != len(want) {
		t.Errorf("got events of %d packages, want %d", len(got), len(want))
	}
	for _, p := range pkgs {
		if slices.Equal(got[p], want[p]) {
			continue
		}
		i := 0
		for i < min(len(got[p]), len(want[p])) && got[p][i] == want[p][i] {
			i++
		}
		t.Errorf("package %s: %d events, want %d; the first difference is event %d:\n got  %q\n want %q", p, len(got[p]), len(want[p]), i,
			got[p][min(i, len(got[p])-1):min(i+2, len(got[p]))], want[p][min(i, len(want[p])-1):min(i+2, len(want[p]))])
	}
}

func goTestOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("go", append([]string{"-C", dir, "test", "-count=1"}, args...)...).Output()
	if _, isExit := err.(*exec.ExitError); err != nil && !isExit {
		t.Fatal(err)
	}
	return string(out)
}

// Run as prebuilt binaries, a go-json tier prints the events `go test -json` prints, for a pass, a
// failing subtest, a panic, a package with no tests and two packages of one name.
func TestAGoJSONTierRunAsBinariesPrintsTheEventsOfGoTestJSON(t *testing.T) {
	t.Parallel()
	dir := tinyModule(t)
	reference := goTestOutput(t, dir, "-json", "./...")
	rec := &recorder{}
	command := []string{"go", "test", "-count=1", "-json", "./..."}
	res, err := tierOf(t, rec).RunTier(runner.TierSpec{Tier: "unit", Dir: dir, BuildTimeoutS: 300, Command: command})
	if err != nil {
		t.Fatal(err)
	}
	if res.BuildFailed() || res.Test.ExitCode != 1 || res.Test.TimedOut {
		t.Fatalf("build failed %t, exit %d, timed out %t\n%s", res.BuildFailed(), res.Test.ExitCode, res.Test.TimedOut, res.Build.Stdout+res.Build.Stderr)
	}
	if !slices.Equal(res.Test.Argv, command) {
		t.Errorf("the observation says %v, want the tier's command", res.Test.Argv)
	}
	got := events(t, res.Test.Stdout)
	eventsEqual(t, got, events(t, reference))
	for _, p := range []string{"example.com/m/a/x", "example.com/m/b/x", "example.com/m/c", "example.com/m/d", "example.com/m/e", "example.com/m/f"} {
		if len(got[p]) == 0 {
			t.Errorf("no events for %s", p)
		}
	}
	// The go-json capture filter and the readers of the stream see the same failures in both.
	filtered, err := tierOf(t, &recorder{}).RunTier(runner.TierSpec{Tier: "unit", Dir: dir, BuildTimeoutS: 300, GoJSON: true, Command: command})
	if err != nil {
		t.Fatal(err)
	}
	wantFailed := []string{"TestB/sub", "TestD", "TestF"}
	if f := tdd.ParseGoJSON(filtered.Test.Stdout).Failed; !slices.Equal(f, wantFailed) {
		t.Errorf("failed tests read from the filtered stream: %v, want %v", f, wantFailed)
	}
	if f := tdd.ParseGoJSON(reference).Failed; !slices.Equal(f, wantFailed) {
		t.Errorf("failed tests read from go test -json: %v, want %v", f, wantFailed)
	}
}

// The plain output is what `go test` prints: the ok and FAIL lines of the packages in order, the output of a
// failing package with its two streams in the order they were written, and the closing FAIL.
func TestAPlainTierRunAsBinariesPrintsTheOutputOfGoTest(t *testing.T) {
	t.Parallel()
	dir := tinyModule(t)
	want := redact(goTestOutput(t, dir, "./...")) // stderr of the go tool (build lines) is not part of it
	rec := &recorder{}
	res, err := tierOf(t, rec).RunTier(runner.TierSpec{Tier: "unit", Dir: dir, BuildTimeoutS: 300,
		Command: []string{"go", "test", "-count=1", "./..."}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Test.ExitCode != 1 || res.Test.Stderr != "" {
		t.Errorf("exit %d, stderr %q", res.Test.ExitCode, res.Test.Stderr)
	}
	if got := redact(res.Test.Stdout); got != want {
		t.Errorf("output differs from go test\n got:\n%s\n want:\n%s", got, want)
	}
	if !strings.Contains(res.Test.Stdout, "out1\nerr1\nout2\n") {
		t.Errorf("the two streams of the failing test lost their order:\n%s", res.Test.Stdout)
	}
}

// The timed run does not link: the go command runs in the untimed build only, and the timed run starts the test
// binaries one by one (not `go test`), each in its package's directory.
func TestTheTimedRunOfAGoTestTierStartsNoGoCommand(t *testing.T) {
	t.Parallel()
	dir := tinyModule(t)
	rec := &recorder{}
	res, err := tierOf(t, rec).RunTier(runner.TierSpec{Tier: "unit", Dir: dir, BuildTimeoutS: 300, Command: []string{"go", "test", "./a/...", "./e"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Test.ExitCode != 0 || !strings.Contains(res.Test.Stdout, "ok  \texample.com/m/a/x\t") {
		t.Errorf("exit %d, output %q", res.Test.ExitCode, res.Test.Stdout)
	}
	var compiled, ran int
	lastGo, firstBinary := -1, -1
	for i, s := range rec.specs {
		if path.Base(s.Argv[0]) == "go" {
			lastGo = i
			if slices.Contains(s.Argv, "-c") {
				compiled++
			}
			continue
		}
		ran++
		if firstBinary < 0 {
			firstBinary = i
		}
		if !strings.HasSuffix(s.Argv[0], ".test") {
			t.Errorf("the timed run started %v, want a test binary", s.Argv)
		}
		if !strings.HasPrefix(s.Dir, dir) || s.Dir == dir {
			t.Errorf("a binary ran in %s, want its package directory under %s", s.Dir, dir)
		}
	}
	if compiled == 0 || ran == 0 || lastGo > firstBinary {
		t.Errorf("compiled %d, ran %d, last go command at %d, first binary at %d; every go command must come before the first binary",
			compiled, ran, lastGo, firstBinary)
	}
}

// A package that does not compile is a failure of the untimed build: nothing is timed or run.
func TestAGoTestTierThatDoesNotCompileIsABuildFailure(t *testing.T) {
	t.Parallel()
	dir := tinyModule(t)
	bad := filepath.Join(dir, "bad")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "bad_test.go"), []byte("package bad\n\nimport \"testing\"\n\nfunc TestBad(t *testing.T) { Missing() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	res, err := tierOf(t, rec).RunTier(runner.TierSpec{Tier: "unit", Dir: dir, BuildTimeoutS: 300, GoJSON: true,
		Command: []string{"go", "test", "-json", "./..."}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.BuildFailed() || res.Test.Argv != nil || res.Test.Stdout != "" {
		t.Fatalf("build failed %t, test %+v", res.BuildFailed(), res.Test)
	}
	if text := res.Build.Stdout + res.Build.Stderr; !strings.Contains(text, "undefined: Missing") {
		t.Errorf("the build observation does not show the compile error:\n%s", text)
	}
	for _, s := range rec.specs {
		if strings.HasSuffix(s.Argv[0], ".test") {
			t.Errorf("a test binary ran after the build failed: %v", s.Argv)
		}
	}
}

// A project with a main package builds in a checkout whose git metadata go cannot read, as in the
// cage's fresh checkout: listing the tier's packages must not ask go to stamp version control.
func TestAGoTestTierWithAMainPackageBuildsWhereGitMetadataIsUnreadable(t *testing.T) {
	t.Parallel()
	dir := tinyModule(t)
	main := filepath.Join(dir, "cmd", "m", "main.go")
	if err := os.MkdirAll(filepath.Dir(main), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(main, []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	gitDir := filepath.Join(dir, ".git")
	if err := os.Chmod(gitDir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(gitDir, 0o755) })
	res, err := tierOf(t, &recorder{}).RunTier(runner.TierSpec{Tier: "unit", Dir: dir, BuildTimeoutS: 300,
		Command: []string{"go", "test", "./a/...", "./cmd/..."}})
	if err != nil {
		t.Fatal(err)
	}
	if res.BuildFailed() || res.Test.ExitCode != 0 {
		t.Fatalf("build failed %t, test exit %d\n%s%s", res.BuildFailed(), res.Test.ExitCode, res.Build.Stdout, res.Build.Stderr)
	}
}
