package unit

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// goTierFake stands in for every command of a tier run: the go command (list, tool, test -c) and the test
// binaries. It keeps each Spec, in start order, and answers from the maps; nothing is started.
type goTierFake struct {
	mu    sync.Mutex
	specs []runner.Spec
	// list is what `go list` prints; tool what `go tool -n test2json` prints.
	list, tool string
	// compile maps an import path to the observation of its `go test -c` (default: success).
	compile map[string]runner.Observation
	// run maps a test binary's import path (read from its `-o` file name or -p) to its observation.
	run map[string]runner.Observation
	// onRun is called when a binary starts, before it answers.
	onRun func(runner.Spec)
	// files maps the base name of the `-o` file of a compile to its import path (the directory moves after the build).
	files map[string]string
}

func newGoTierFake(list string) *goTierFake {
	return &goTierFake{list: list, tool: "/cache/test2json\n", compile: map[string]runner.Observation{},
		run: map[string]runner.Observation{}, files: map[string]string{}}
}

func goList(rows ...string) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(r + "\t/goroot\n")
	}
	return b.String()
}

// pkg is a row of `go list`: import path, directory, "test" for a package that has test files.
func pkg(importPath, dir string, tests bool) string {
	if tests {
		return importPath + "\t" + dir + "\ttest"
	}
	return importPath + "\t" + dir + "\t"
}

func (f *goTierFake) exec(s runner.Spec) (runner.Observation, error) {
	f.mu.Lock()
	f.specs = append(f.specs, s)
	f.mu.Unlock()
	obs := runner.Observation{Argv: s.Argv, Sandbox: "landlock"}
	if path.Base(s.Argv[0]) == "go" {
		argv := s.Argv
		if argv[1] == "-C" {
			argv = append(argv[:1:1], argv[3:]...)
		}
		switch argv[1] {
		case "list":
			obs.Stdout = f.list
		case "tool":
			obs.Stdout = f.tool
		case "test":
			if !slices.Contains(argv, "-c") {
				break
			}
			imp := argv[len(argv)-1]
			f.mu.Lock()
			f.files[filepath.Base(argv[slices.Index(argv, "-o")+1])] = imp
			f.mu.Unlock()
			if o, ok := f.compile[imp]; ok {
				o.Argv = s.Argv
				return o, nil
			}
		}
		return obs, nil
	}
	if f.onRun != nil {
		f.onRun(s)
	}
	imp := ""
	if len(s.Argv) > 2 && s.Argv[1] == "-p" {
		imp = s.Argv[2]
	} else {
		f.mu.Lock()
		imp = f.files[filepath.Base(s.Argv[0])]
		f.mu.Unlock()
	}
	if o, ok := f.run[imp]; ok {
		o.Argv = s.Argv
		if o.Sandbox == "" {
			o.Sandbox = "landlock"
		}
		return o, nil
	}
	obs.Stdout = "PASS\n"
	return obs, nil
}

func (f *goTierFake) tiers(t *testing.T) runner.Tiers {
	t.Helper()
	return runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(t.TempDir(), "lock")}, Exec: f.exec}
}

func (f *goTierFake) commands() []string {
	var out []string
	for _, s := range f.specs {
		out = append(out, strings.Join(s.Argv, " "))
	}
	return out
}

// binaries are the specs of the timed run: everything that is not the go command.
func (f *goTierFake) binaries() []runner.Spec {
	var out []runner.Spec
	for _, s := range f.specs {
		if path.Base(s.Argv[0]) != "go" {
			out = append(out, s)
		}
	}
	return out
}

func goTier(t *testing.T, f *goTierFake, command ...string) (runner.TierResult, error) {
	t.Helper()
	return f.tiers(t).RunTier(runner.TierSpec{Tier: "unit", Command: command, Dir: "/checkout", BuildTimeoutS: 60,
		Env:     map[string]string{"HOME": "/vh"},
		Sandbox: &runner.Sandbox{Worktree: "/checkout", VerifyHome: t.TempDir(), Adapter: "landlock"}})
}

func TestAGoTestTierIsBuiltAsOneBinaryPerPackageAndRunAsBinaries(t *testing.T) {
	t.Parallel()
	f := newGoTierFake(goList(pkg("ex/a", "/checkout/f/a", true), pkg("ex/c", "/checkout/f/c", false), pkg("ex/b", "/checkout/f/b", true)))
	res, err := goTier(t, f, "go", "-C", "f", "test", "-count=1", "-run", "TestX", "-tags=slow", "./...")
	if err != nil {
		t.Fatal(err)
	}
	cmds := f.commands()
	if len(cmds) != 5 {
		t.Fatalf("%d commands, want list, two compiles and two binaries: %q", len(cmds), cmds)
	}
	wantList := "go -C f list -buildvcs=false -f {{.ImportPath}}\t{{.Dir}}\t{{if or .TestGoFiles .XTestGoFiles}}test{{end}}\t{{context.GOROOT}} -tags=slow ./..."
	if cmds[0] != wantList {
		t.Errorf("list = %q, want %q", cmds[0], wantList)
	}
	compiles := map[string][]string{}
	for _, s := range f.specs[1:3] {
		compiles[s.Argv[len(s.Argv)-1]] = s.Argv
		if s.Dir != "/checkout" {
			t.Errorf("compile ran in %q, want the checkout", s.Dir)
		}
	}
	for imp, argv := range compiles {
		if len(argv) != 9 || !slices.Equal(argv[:5], []string{"go", "-C", "f", "test", "-c"}) || argv[5] != "-o" ||
			!strings.HasSuffix(argv[6], ".test") || argv[7] != "-tags=slow" {
			t.Errorf("compile of %s = %q, want go -C f test -c -o <dir>/N.test -tags=slow %s", imp, argv, imp)
		}
	}
	if len(compiles) != 2 || compiles["ex/a"] == nil || compiles["ex/b"] == nil {
		t.Errorf("compiled %v, want ex/a and ex/b, not the package without tests", compiles)
	}
	bins := f.binaries()
	if len(bins) != 2 {
		t.Fatalf("%d non-go commands, want 2 binaries", len(bins))
	}
	byDir := map[string]runner.Spec{}
	for _, b := range bins {
		byDir[b.Dir] = b
	}
	for _, dir := range []string{"/checkout/f/a", "/checkout/f/b"} {
		b, ok := byDir[dir]
		if !ok {
			t.Fatalf("no binary ran in %s: %v", dir, byDir)
		}
		if want := []string{"-test.paniconexit0", "-test.timeout=10m0s", "-test.count=1", "-test.run=TestX"}; !slices.Equal(b.Argv[1:], want) {
			t.Errorf("binary arguments = %q, want %q", b.Argv[1:], want)
		}
		if !strings.HasPrefix(b.Env["PATH"], "/goroot/bin:") || b.Env["HOME"] != "/vh" {
			t.Errorf("binary env = %v, want HOME kept and /goroot/bin first on PATH", b.Env)
		}
		if !b.Combined || b.GoJSON || b.Timeout <= 0 || b.Timeout > runner.UnitLimit {
			t.Errorf("binary spec = %+v, want combined streams and a timeout up to the unit limit", b)
		}
	}
	if !slices.Equal(res.Test.Argv, []string{"go", "-C", "f", "test", "-count=1", "-run", "TestX", "-tags=slow", "./..."}) {
		t.Errorf("observation argv = %v, want the tier's command", res.Test.Argv)
	}
	if res.Build == nil || res.Build.ExitCode != 0 || !strings.Contains(res.Build.Stdout, "built 2 test binaries for 3 packages") {
		t.Errorf("build observation = %+v", res.Build)
	}
	want := "ok  \tex/a\t0.000s\n?   \tex/c\t[no test files]\nok  \tex/b\t0.000s\n"
	if res.Test.Stdout != want || res.Test.ExitCode != 0 || res.Test.Sandbox != "landlock" {
		t.Errorf("test observation = %+v, want stdout %q", res.Test, want)
	}
}

func TestOnlyAGoTestCommandWhoseFlagsTheBinaryRunReproducesIsRunAsBinaries(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		command []string
		binary  bool
	}{
		{"plain", []string{"go", "test", "./..."}, true},
		{"-C", []string{"go", "-C", "factory", "test", "./tests/unit/..."}, true},
		{"absolute go", []string{"/usr/local/go/bin/go", "test", "./..."}, true},
		{"build and run flags", []string{"go", "test", "-race", "-short", "-failfast", "-count", "1", "-parallel", "4", "-timeout", "30s", "-p", "2", "./..."}, true},
		{"-v after packages", []string{"go", "test", "./...", "-v", "-json"}, true},
		{"test binary arguments", []string{"go", "test", "./...", "-args", "-fixture", "x"}, true},
		{"coverage", []string{"go", "test", "-cover", "./..."}, false},
		{"cover profile", []string{"go", "test", "-coverprofile=c.out", "./..."}, false},
		{"benchmarks", []string{"go", "test", "-bench", ".", "./..."}, false},
		{"fuzzing", []string{"go", "test", "-fuzz", "F", "./..."}, false},
		{"exec", []string{"go", "test", "-exec", "sudo", "./..."}, false},
		{"output", []string{"go", "test", "-o", "x", "./..."}, false},
		{"print commands", []string{"go", "test", "-x", "./..."}, false},
		{"go flag before test", []string{"go", "-x", "test", "./..."}, false},
		{"a value is missing", []string{"go", "test", "./...", "-run"}, false},
		{"bad -p", []string{"go", "test", "-p", "0", "./..."}, false},
		{"another go command", []string{"go", "build", "./..."}, false},
		{"go vet", []string{"go", "vet", "./..."}, false},
		{"not go", []string{"pytest", "tests/unit"}, false},
		{"a script", []string{"./run-tests.sh"}, false},
	} {
		f := newGoTierFake(goList(pkg("ex/a", "/checkout/a", true)))
		if _, err := goTier(t, f, c.command...); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		listed := slices.Contains(f.specs[0].Argv, "list")
		if listed != c.binary {
			t.Errorf("%s: run as binaries = %t, want %t (commands %q)", c.name, listed, c.binary, f.commands())
		}
		if !c.binary && (len(f.specs) != 1 || !slices.Equal(f.specs[0].Argv, c.command) || f.specs[0].Timeout != runner.UnitLimit) {
			t.Errorf("%s: the command was not run as it is under the limit: %q", c.name, f.commands())
		}
	}
}

func TestGoTestIndexFindsTheTestSubcommandOfAGoCommand(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		argv []string
		at   int
		ok   bool
	}{
		{[]string{"go", "test", "./..."}, 1, true},
		{[]string{"go", "-C", "factory", "test", "./..."}, 3, true},
		{[]string{"/opt/go/bin/go", "-x", "test"}, 2, true},
		{[]string{"go", "build", "-C", "test"}, 0, false},
		{[]string{"go", "-C", "test"}, 0, false},
		{[]string{"go"}, 0, false},
		{nil, 0, false},
		{[]string{"gofmt", "test"}, 0, false},
	} {
		if at, ok := runner.GoTestIndex(c.argv); at != c.at || ok != c.ok {
			t.Errorf("GoTestIndex(%q) = %d, %t, want %d, %t", c.argv, at, ok, c.at, c.ok)
		}
	}
}

func TestPackagesOfOneNameGetTheirOwnBinaryFile(t *testing.T) {
	t.Parallel()
	f := newGoTierFake(goList(pkg("ex/a/x", "/checkout/a/x", true), pkg("ex/b/x", "/checkout/b/x", true)))
	if _, err := goTier(t, f, "go", "test", "./..."); err != nil {
		t.Fatal(err)
	}
	if len(f.files) != 2 {
		t.Fatalf("compiled into %d files, want 2: %v", len(f.files), f.files)
	}
	for _, b := range f.binaries() {
		if f.files[filepath.Base(b.Argv[0])] == "" {
			t.Errorf("the timed run started %q, which no compile wrote", b.Argv[0])
		}
	}
}

func TestAGoTestTierThatFailsToCompileIsABuildFailureAndNothingIsRun(t *testing.T) {
	t.Parallel()
	f := newGoTierFake(goList(pkg("ex/a", "/checkout/a", true), pkg("ex/b", "/checkout/b", true)))
	f.compile["ex/b"] = runner.Observation{ExitCode: 1, Stderr: "# ex/b\nb_test.go:3: undefined: Missing\n"}
	res, err := goTier(t, f, "go", "test", "./...")
	if err != nil {
		t.Fatal(err)
	}
	if !res.BuildFailed() || res.Build.ExitCode != 1 || !strings.Contains(res.Build.Stderr, "undefined: Missing") ||
		!strings.Contains(res.Build.Stdout, "$ go test -c -o") {
		t.Errorf("build = %+v, want a failure that shows the compile error and the command", res.Build)
	}
	if res.Test.Argv != nil || res.Test.Stdout != "" || len(f.binaries()) != 0 {
		t.Errorf("test = %+v, binaries run: %d; want nothing run after the build failed", res.Test, len(f.binaries()))
	}
}

func TestAFailedGoListIsABuildFailureThatShowsWhatItPrinted(t *testing.T) {
	t.Parallel()
	exec := func(s runner.Spec) (runner.Observation, error) {
		return runner.Observation{Argv: s.Argv, ExitCode: 1, Stderr: "pattern ./nothing/...: lstat ./nothing/: no such file or directory\n"}, nil
	}
	res, err := runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(t.TempDir(), "lock")}, Exec: exec}.RunTier(runner.TierSpec{
		Tier: "unit", Command: []string{"go", "test", "./nothing/..."}, Dir: "/c", BuildTimeoutS: 5, Sandbox: &runner.Sandbox{VerifyHome: t.TempDir()}})
	if err != nil || !res.BuildFailed() || !strings.Contains(res.Build.Stderr, "no such file or directory") || res.Test.Argv != nil {
		t.Errorf("result = %+v, err %v", res, err)
	}
}

func TestTheBuildCommandRunsFirstAndItsObservationGrowsTheBinaryStep(t *testing.T) {
	t.Parallel()
	f := newGoTierFake(goList(pkg("ex/a", "/checkout/a", true)))
	res, err := f.tiers(t).RunTier(runner.TierSpec{Tier: "unit", Dir: "/checkout", BuildTimeoutS: 77,
		BuildCommand: []string{"go", "test", "-run", "^$", "./..."}, Command: []string{"go", "test", "./..."},
		Sandbox: &runner.Sandbox{VerifyHome: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	cmds := f.commands()
	if len(cmds) != 4 || cmds[0] != "go test -run ^$ ./..." || f.specs[0].Timeout != 77*time.Second {
		t.Fatalf("commands = %q, first timeout %v; want the build command first, under build_timeout_s", cmds, f.specs[0].Timeout)
	}
	if !slices.Equal(res.Build.Argv, []string{"go", "test", "-run", "^$", "./..."}) || res.Build.Sandbox != "landlock" {
		t.Errorf("build argv = %v, sandbox %q", res.Build.Argv, res.Build.Sandbox)
	}
	for _, s := range f.specs[1:3] {
		if s.Timeout <= 0 || s.Timeout > 77*time.Second {
			t.Errorf("a binary build step has timeout %v, want what is left of build_timeout_s", s.Timeout)
		}
	}
}

func TestAFailedBuildCommandStopsBeforeAnyBinaryIsBuilt(t *testing.T) {
	t.Parallel()
	exec := func(s runner.Spec) (runner.Observation, error) {
		return runner.Observation{Argv: s.Argv, ExitCode: 2}, nil
	}
	var seen int
	counted := func(s runner.Spec) (runner.Observation, error) { seen++; return exec(s) }
	res, err := runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(t.TempDir(), "lock")}, Exec: counted}.RunTier(runner.TierSpec{
		Tier: "unit", Dir: "/c", BuildCommand: []string{"make"}, Command: []string{"go", "test", "./..."}, Sandbox: &runner.Sandbox{VerifyHome: t.TempDir()}})
	if err != nil || !res.BuildFailed() || seen != 1 {
		t.Errorf("result %+v, err %v, %d commands; want one failed build command", res, err, seen)
	}
}

func TestTheBinariesOfAPlainTierPrintWhatGoTestPrints(t *testing.T) {
	t.Parallel()
	f := newGoTierFake(goList(pkg("ex/a", "/c/a", true), pkg("ex/b", "/c/b", true), pkg("ex/c", "/c/c", true), pkg("ex/d", "/c/d", false)))
	f.run["ex/a"] = runner.Observation{Stdout: "PASS\n", DurationS: 0.25}
	f.run["ex/b"] = runner.Observation{ExitCode: 1, Stdout: "--- FAIL: TestB (0.00s)\n    b_test.go:9: bad\nFAIL", DurationS: 1.5}
	f.run["ex/c"] = runner.Observation{Stdout: "testing: warning: no tests to run\nPASS\n", DurationS: 0.1}
	res, err := goTier(t, f, "go", "test", "./...")
	if err != nil {
		t.Fatal(err)
	}
	want := "ok  \tex/a\t0.250s\n" +
		"--- FAIL: TestB (0.00s)\n    b_test.go:9: bad\nFAIL\nFAIL\tex/b\t1.500s\n" +
		"ok  \tex/c\t0.100s [no tests to run]\n" +
		"?   \tex/d\t[no test files]\n" +
		"FAIL\n"
	if res.Test.Stdout != want || res.Test.ExitCode != 1 || res.Test.TimedOut {
		t.Errorf("stdout:\n%s\nwant:\n%s\nexit %d", res.Test.Stdout, want, res.Test.ExitCode)
	}
	// -v keeps the output of a passing package.
	f = newGoTierFake(goList(pkg("ex/a", "/c/a", true)))
	f.run["ex/a"] = runner.Observation{Stdout: "=== RUN   TestA\n--- PASS: TestA (0.00s)\nPASS\n", DurationS: 0.25}
	res, err = goTier(t, f, "go", "test", "-v", "./...")
	if err != nil || res.Test.Stdout != "=== RUN   TestA\n--- PASS: TestA (0.00s)\nPASS\nok  \tex/a\t0.250s\n" {
		t.Errorf("-v stdout %q, err %v", res.Test.Stdout, err)
	}
	if last := f.binaries()[len(f.binaries())-1]; last.Argv[len(last.Argv)-1] != "-test.v=true" {
		t.Errorf("-v binary arguments = %q, want -test.v=true last", last.Argv)
	}
}

func TestTheBinariesOfAJSONTierRunUnderTest2JSONAndEndLikeGoTestJSON(t *testing.T) {
	t.Parallel()
	f := newGoTierFake(goList(pkg("ex/a", "/c/a", true), pkg("ex/b", "/c/b", true), pkg("ex/c", "/c/c", false)))
	passed := `{"Time":"T1","Action":"run","Package":"ex/a","Test":"TestA"}` + "\n" +
		`{"Time":"T2","Action":"pass","Package":"ex/a","Test":"TestA","Elapsed":0}` + "\n" +
		`{"Time":"T3","Action":"output","Package":"ex/a","Output":"PASS\n","OutputType":"frame"}` + "\n" +
		`{"Time":"T4","Action":"pass","Package":"ex/a","Elapsed":0.004}` + "\n"
	panicked := `{"Time":"T1","Action":"run","Package":"ex/b","Test":"TestB"}` + "\n" +
		`{"Time":"T5","Action":"output","Package":"ex/b","Test":"TestB","Output":"panic: boom\n"}` + "\n" +
		`{"Time":"T6","Action":"fail","Package":"ex/b","Test":"TestB","Elapsed":0.01}` + "\n"
	f.run["ex/a"] = runner.Observation{Stdout: passed, DurationS: 0.3}
	f.run["ex/b"] = runner.Observation{ExitCode: 1, Stdout: panicked, DurationS: 0.5}
	res, err := f.tiers(t).RunTier(runner.TierSpec{Tier: "unit", Dir: "/c", BuildTimeoutS: 5, GoJSON: true, Sandbox: &runner.Sandbox{VerifyHome: t.TempDir()},
		Command: []string{"go", "test", "-json", "./..."}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(f.commands(), func(c string) bool { return c == "go tool -n test2json" }) {
		t.Errorf("commands %q never asked for the test2json tool", f.commands())
	}
	for _, b := range f.binaries() {
		if b.Argv[0] != "/cache/test2json" || b.Argv[1] != "-p" || b.Argv[3] != "-t" || !strings.HasSuffix(b.Argv[4], ".test") ||
			!slices.Equal(b.Argv[5:], []string{"-test.paniconexit0", "-test.timeout=10m0s", "-test.v=test2json"}) || !b.GoJSON || b.Combined {
			t.Errorf("binary run = %q, GoJSON %t, Combined %t; want test2json -p pkg -t binary ... -test.v=test2json, filtered", b.Argv, b.GoJSON, b.Combined)
		}
	}
	var got []string
	timeRe := regexp.MustCompile(`"Time":"[^"]*",`)
	for l := range strings.SplitSeq(strings.TrimRight(res.Test.Stdout, "\n"), "\n") {
		got = append(got, timeRe.ReplaceAllString(l, ""))
	}
	want := []string{
		`{"Action":"run","Package":"ex/a","Test":"TestA"}`,
		`{"Action":"pass","Package":"ex/a","Test":"TestA","Elapsed":0}`,
		`{"Action":"output","Package":"ex/a","Output":"PASS\n","OutputType":"frame"}`,
		`{"Action":"output","Package":"ex/a","Output":"ok  \tex/a\t0.004s\n"}`,
		`{"Action":"pass","Package":"ex/a","Elapsed":0.004}`,
		`{"Action":"run","Package":"ex/b","Test":"TestB"}`,
		`{"Action":"output","Package":"ex/b","Test":"TestB","Output":"panic: boom\n"}`,
		`{"Action":"fail","Package":"ex/b","Test":"TestB","Elapsed":0.01}`,
		`{"Action":"output","Package":"ex/b","Output":"FAIL\tex/b\t0.500s\n","OutputType":"frame"}`,
		`{"Action":"fail","Package":"ex/b","Elapsed":0.5}`,
	}
	if len(got) != len(want)+3 || !slices.Equal(got[:len(want)], want) {
		t.Fatalf("events:\n%s\nwant:\n%s\nand three events of the package with no test files", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	tail := got[len(want):]
	if !strings.Contains(tail[0], `"Action":"start","Package":"ex/c"`) || !strings.Contains(tail[1], `ex/c\t[no test files]`) ||
		!strings.Contains(tail[2], `"Action":"skip","Package":"ex/c","Elapsed":0`) {
		t.Errorf("a package with no test files should end the stream with start, output and skip events: %q", tail)
	}
	if res.Test.ExitCode != 1 {
		t.Errorf("exit = %d, want 1", res.Test.ExitCode)
	}
}

func TestTheToolOfAPlainTierIsNotAskedFor(t *testing.T) {
	t.Parallel()
	f := newGoTierFake(goList(pkg("ex/a", "/c/a", true)))
	if _, err := goTier(t, f, "go", "test", "./..."); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.commands() {
		if strings.Contains(c, "test2json") {
			t.Errorf("a plain tier ran %q", c)
		}
	}
}

func TestPackagesRunInParallelUpToPAndNotMore(t *testing.T) {
	t.Parallel()
	rows := goList(pkg("ex/a", "/c/a", true), pkg("ex/b", "/c/b", true), pkg("ex/c", "/c/c", true), pkg("ex/d", "/c/d", true))
	for _, c := range []struct {
		name string
		args []string
		want int32
	}{{"p 4", []string{"-p", "4"}, 4}, {"p 2", []string{"-p=2"}, 2}, {"p 1", []string{"-p", "1"}, 1}} {
		f := newGoTierFake(rows)
		var running, peak atomic.Int32
		f.onRun = func(runner.Spec) {
			n := running.Add(1)
			for {
				old := peak.Load()
				if n <= old || peak.CompareAndSwap(old, n) {
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
			running.Add(-1)
		}
		command := append(append([]string{"go", "test"}, c.args...), "./...")
		if _, err := goTier(t, f, command...); err != nil {
			t.Fatal(err)
		}
		if peak.Load() != c.want {
			t.Errorf("%s: at most %d packages ran at once, want %d", c.name, peak.Load(), c.want)
		}
	}
}

func TestTheWholeStepSharesOneDeadlineAtTheTierLimit(t *testing.T) {
	t.Parallel()
	f := newGoTierFake(goList(pkg("ex/a", "/c/a", true), pkg("ex/b", "/c/b", true)))
	f.onRun = func(runner.Spec) { time.Sleep(30 * time.Millisecond) }
	if _, err := goTier(t, f, "go", "test", "-p", "1", "./..."); err != nil {
		t.Fatal(err)
	}
	bins := f.binaries()
	if len(bins) != 2 {
		t.Fatalf("%d binaries and compiles, want 2 compiles and 2 runs", len(bins))
	}
	first, second := bins[0].Timeout, bins[1].Timeout
	if first > runner.UnitLimit || first < runner.UnitLimit-time.Second || second >= first || first-second < 25*time.Millisecond {
		t.Errorf("timeouts %v then %v, want the first near the unit limit and the second smaller by what the first took", first, second)
	}
}

func TestABinaryKilledAtTheLimitMakesTheStepKilledAndOverrun(t *testing.T) {
	t.Parallel()
	f := newGoTierFake(goList(pkg("ex/a", "/c/a", true), pkg("ex/b", "/c/b", true)))
	f.run["ex/a"] = runner.Observation{TimedOut: true, ExitCode: -9, Stdout: "=== RUN   TestSlow\n", DurationS: 10}
	res, err := goTier(t, f, "go", "test", "./...")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Test.TimedOut || res.Test.ExitCode != -9 || !res.Overran("unit") {
		t.Errorf("test = %+v, want timed out, exit -9 and an overrun", res.Test)
	}
	if strings.Contains(res.Test.Stdout, "FAIL\tex/a") || !strings.Contains(res.Test.Stdout, "=== RUN   TestSlow") {
		t.Errorf("a killed package prints what it wrote and no FAIL line, got %q", res.Test.Stdout)
	}
}

func TestTheTimedStepHoldsTheLockAndTheBuildDoesNot(t *testing.T) {
	t.Parallel()
	lock := filepath.Join(t.TempDir(), "lock")
	f := newGoTierFake(goList(pkg("ex/a", "/c/a", true)))
	var heldDuring, heldOnBuild atomic.Bool
	probe := func() bool {
		file, err := os.OpenFile(lock, os.O_RDWR, 0)
		if err != nil {
			return false
		}
		defer file.Close()
		if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			return true
		}
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		return false
	}
	f.onRun = func(runner.Spec) { heldDuring.Store(probe()) }
	exec := func(s runner.Spec) (runner.Observation, error) {
		if path.Base(s.Argv[0]) == "go" && probe() {
			heldOnBuild.Store(true)
		}
		return f.exec(s)
	}
	_, err := runner.Tiers{Lock: runner.TimedLock{Path: lock}, Exec: exec}.RunTier(runner.TierSpec{Tier: "unit", Dir: "/c", BuildTimeoutS: 5,
		Command: []string{"go", "test", "./..."}, Sandbox: &runner.Sandbox{VerifyHome: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	if !heldDuring.Load() || heldOnBuild.Load() {
		t.Errorf("lock held during the binaries: %t (want true), during the go commands: %t (want false)", heldDuring.Load(), heldOnBuild.Load())
	}
}

func TestTheBinariesAreBuiltInTheVerifyHomeThenMovedOutOfItsReadOnlyToTheTimedRunAndRemovedAfter(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	f := newGoTierFake(goList(pkg("ex/a", "/c/a", true)))
	_, err := f.tiers(t).RunTier(runner.TierSpec{Tier: "unit", Dir: "/c", BuildTimeoutS: 5, Command: []string{"go", "test", "./..."},
		Sandbox: &runner.Sandbox{VerifyHome: home}})
	if err != nil {
		t.Fatal(err)
	}
	var built string
	for _, s := range f.specs {
		if i := slices.Index(s.Argv, "-o"); i >= 0 {
			built = s.Argv[i+1]
		}
	}
	if !strings.HasPrefix(built, home+string(filepath.Separator)) {
		t.Errorf("the binary was built at %s, outside the verify home %s", built, home)
	}
	bins := f.binaries()
	if len(bins) != 1 {
		t.Fatalf("%d binaries ran, want 1", len(bins))
	}
	run := bins[0]
	dir := filepath.Dir(run.Argv[0])
	if strings.HasPrefix(dir, home) || filepath.Dir(dir) != filepath.Dir(home) {
		t.Errorf("the timed run was given %s: the verify home %s is writable there, so a test could replace the binary", run.Argv[0], home)
	}
	if !slices.Contains(run.Sandbox.ReadOnly, dir) || slices.Contains(run.Sandbox.ReadOnly, home) {
		t.Errorf("the timed run's read-only paths are %v, want the binary directory %s", run.Sandbox.ReadOnly, dir)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("the binary directory %s is still there after the run (%v)", dir, err)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("the verify home keeps %d entries after the run", len(entries))
	}
}

func TestADockerRunKeepsTheContainersOwnPath(t *testing.T) {
	t.Parallel()
	f := newGoTierFake(goList(pkg("ex/a", "/c/a", true)))
	_, err := f.tiers(t).RunTier(runner.TierSpec{Tier: "unit", Dir: "/c", BuildTimeoutS: 5, Command: []string{"go", "test", "./..."},
		Sandbox: &runner.Sandbox{VerifyHome: t.TempDir(), Adapter: "docker"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range f.binaries() {
		if _, ok := b.Env["PATH"]; ok {
			t.Errorf("a docker run was given the host's PATH: %q", b.Env["PATH"])
		}
	}
}

func TestALaunchErrorOfABinaryIsReturned(t *testing.T) {
	t.Parallel()
	f := newGoTierFake(goList(pkg("ex/a", "/c/a", true)))
	boom := fmt.Errorf("cannot launch")
	exec := func(s runner.Spec) (runner.Observation, error) {
		if path.Base(s.Argv[0]) != "go" {
			return runner.Observation{}, boom
		}
		return f.exec(s)
	}
	_, err := runner.Tiers{Lock: runner.TimedLock{Path: filepath.Join(t.TempDir(), "lock")}, Exec: exec}.RunTier(runner.TierSpec{Tier: "unit", Dir: "/c",
		BuildTimeoutS: 5, Command: []string{"go", "test", "./..."}, Sandbox: &runner.Sandbox{VerifyHome: t.TempDir()}})
	if err != boom {
		t.Errorf("err = %v, want the launch error", err)
	}
}
