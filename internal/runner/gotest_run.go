package runner

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// exec runs one command: Run, unless a test put a fake in Tiers.Exec.
func (t Tiers) exec() func(Spec) (Observation, error) {
	if t.Exec != nil {
		return t.Exec
	}
	return Run
}

// goPackage is one package of a `go test` tier. Binary is its prebuilt test binary, empty for a
// package with no test files.
type goPackage struct{ ImportPath, Dir, Binary string }

// goBuilt is what the untimed build left for the timed run of a `go test` tier.
type goBuilt struct {
	packages  []goPackage
	dir       string
	test2json string
	goroot    string
}

func (b *goBuilt) cleanup() {
	if b != nil && b.dir != "" {
		_ = os.RemoveAll(b.dir)
	}
}

// stageTool makes the test2json tool reachable by the timed run. `go tool -n test2json` prints a path
// inside the build cache when Go had to build the tool there, and the timed run is denied that cache
// (see TierSpec.GoCache), so the core, which the cage does not bind, copies the tool into dir, which
// the run can read. A path outside the cache (the Go root, a container's) is returned as it is. A path
// that leaves the cache through a link is refused, so nothing but the cache's own files is copied.
func stageTool(tool, cache, dir string) (string, error) {
	if cache == "" || !under(cache, tool) {
		return tool, nil
	}
	realTool, err := filepath.EvalSymlinks(tool)
	if err != nil {
		return "", err
	}
	realCache, err := filepath.EvalSymlinks(cache)
	if err != nil {
		return "", err
	}
	if !under(realCache, realTool) {
		return "", fmt.Errorf("go tool -n test2json printed %s, which leaves the build cache through a link", tool)
	}
	src, err := os.Open(realTool)
	if err != nil {
		return "", err
	}
	defer src.Close()
	if info, err := src.Stat(); err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("go tool -n test2json printed %s, which is not a file", tool)
	}
	staged := filepath.Join(dir, "test2json")
	dst, err := os.OpenFile(staged, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o700)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return "", err
	}
	return staged, dst.Close()
}

// under says path is inside dir, not dir itself.
func under(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// buildGoTests is the untimed build of a `go test` tier: it lists the tier's packages, builds the test
// binary of each into a directory of the run's verify home (moved out of the timed run's reach once built), and, for -json, finds the test2json tool.
// `go test` does not cache the linked test binary, so a timed `go test` would link every package inside
// the time limit; running the binaries built here times only the tests. What the steps printed when
// one failed is added to build; the result is nil then, or on a launch error.
func (t Tiers) buildGoTests(spec TierSpec, plan goTestPlan, build *Observation, started time.Time) (*goBuilt, error) {
	exec := t.exec()
	step := func(argv []string) (Observation, error) {
		var limit time.Duration
		if spec.BuildTimeoutS > 0 {
			if limit = time.Duration(spec.BuildTimeoutS)*time.Second - time.Since(started); limit <= 0 {
				return Observation{Argv: argv, ExitCode: -9, TimedOut: true}, nil
			}
		}
		return exec(Spec{Argv: argv, Dir: spec.Dir, Env: spec.Env, Sandbox: spec.buildSandbox(), Timeout: limit})
	}
	// record adds a failed step to the build observation, under the argv that ran.
	record := func(o Observation) {
		if build.Sandbox == "" || build.Sandbox == "none" {
			build.Sandbox, build.ToolchainDirs = o.Sandbox, o.ToolchainDirs
		}
		if o.ExitCode == 0 && !o.TimedOut {
			return
		}
		if build.ExitCode == 0 {
			build.ExitCode = o.ExitCode
		}
		build.TimedOut = build.TimedOut || o.TimedOut
		build.Stdout += fmt.Sprintf("$ %s\n%s", strings.Join(o.Argv, " "), o.Stdout)
		build.Stderr += o.Stderr
	}
	failed := func(o Observation) bool { return o.ExitCode != 0 || o.TimedOut }

	listed, err := step(plan.listArgv())
	if err != nil {
		return nil, err
	}
	record(listed)
	if failed(listed) {
		return nil, nil
	}
	built := &goBuilt{}
	var withTests []int
	for line := range strings.Lines(listed.Stdout) {
		f := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		if len(f) != 4 || f[0] == "" {
			continue
		}
		built.goroot = f[3]
		built.packages = append(built.packages, goPackage{ImportPath: f[0], Dir: f[1]})
		if f[2] != "" {
			withTests = append(withTests, len(built.packages)-1)
		}
	}
	if plan.json && len(withTests) > 0 {
		tool, err := step(plan.toolArgv())
		if err != nil {
			return nil, err
		}
		record(tool)
		if failed(tool) {
			return nil, nil
		}
		if built.test2json = strings.TrimSpace(tool.Stdout); built.test2json == "" {
			build.ExitCode = 1
			build.Stderr += "go tool -n test2json printed no path\n"
			return nil, nil
		}
	}
	if len(withTests) == 0 {
		return built, nil
	}
	base := os.TempDir()
	sandboxed := spec.Sandbox != nil && spec.Sandbox.VerifyHome != ""
	if sandboxed {
		base = spec.Sandbox.VerifyHome
	}
	if built.dir, err = os.MkdirTemp(base, "gotest-"); err != nil {
		return nil, err
	}
	steps := make([]Observation, len(withTests))
	errs := make([]error, len(withTests))
	ran := make([]bool, len(withTests))
	var stop atomic.Bool
	var wg sync.WaitGroup
	slots := make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2))
	for n, i := range withTests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			if stop.Load() {
				return
			}
			p := &built.packages[i]
			steps[n], errs[n] = step(plan.compileArgv(p.ImportPath, filepath.Join(built.dir, fmt.Sprintf("%d.test", n))))
			ran[n] = true
			if errs[n] != nil || failed(steps[n]) {
				stop.Store(true)
			}
		}()
	}
	wg.Wait()
	for n, i := range withTests {
		if errs[n] != nil {
			return built, errs[n]
		}
		if !ran[n] {
			continue // an earlier package failed
		}
		record(steps[n])
		built.packages[i].Binary = filepath.Join(built.dir, fmt.Sprintf("%d.test", n))
	}
	if failed(*build) {
		return built, nil
	}
	if sandboxed {
		// The timed run can write the verify home, and a test of one package could replace the binary of
		// another there. The directory moves next to the verify home, where only the core writes and the
		// timed run reads it (goTestRun adds it to ReadOnly).
		moved := filepath.Join(filepath.Dir(base), filepath.Base(built.dir))
		if err := os.Rename(built.dir, moved); err != nil {
			return built, err
		}
		built.dir = moved
		for _, i := range withTests {
			p := &built.packages[i]
			p.Binary = filepath.Join(moved, filepath.Base(p.Binary))
		}
	}
	if built.test2json != "" {
		if built.test2json, err = stageTool(built.test2json, spec.GoCache, built.dir); err != nil {
			return built, err
		}
	}
	build.Stdout += fmt.Sprintf("built %d test binaries for %d packages (go test -c)\n", len(withTests), len(built.packages))
	return built, nil
}

// goTestRun is the timed run of the binaries built for a `go test` tier: each in its package's
// directory, in the cage, up to the machine's -p at a time, all killed together at limit. The
// observation is what `go test` itself would have printed: `ok`/`FAIL` lines, or with -json the
// events, in the order of the packages.
func (t Tiers) goTestRun(spec TierSpec, plan goTestPlan, built *goBuilt, limit time.Duration) (Observation, error) {
	exec := t.exec()
	env := map[string]string{}
	for k, v := range spec.Env {
		env[k] = v
	}
	if built.goroot != "" && (spec.Sandbox == nil || spec.Sandbox.Adapter != "docker") {
		// `go test` puts GOROOT/bin first on PATH for the tests it runs.
		env["PATH"] = filepath.Join(built.goroot, "bin") + string(os.PathListSeparator) + os.Getenv("PATH")
	}
	box := spec.Sandbox
	if box != nil && built.dir != "" {
		readOnly := *box
		readOnly.ReadOnly = append(append([]string{}, box.ReadOnly...), built.dir)
		box = &readOnly
	}
	type result struct {
		obs     Observation
		ran     bool
		overran bool
		err     error
	}
	results := make([]result, len(built.packages))
	started := time.Now()
	deadline := started.Add(limit)
	parallel := plan.parallel
	if parallel < 1 {
		parallel = runtime.GOMAXPROCS(0)
	}
	slots := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, p := range built.packages {
		if p.Binary == "" {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			left := time.Until(deadline)
			if left <= 0 {
				results[i].overran = true
				return
			}
			results[i].obs, results[i].err = exec(Spec{Argv: plan.binaryArgv(built.test2json, p.ImportPath, p.Binary), Dir: p.Dir, Env: env,
				Sandbox: box, Timeout: left, GoJSON: spec.GoJSON && plan.json, Combined: !plan.json})
			results[i].ran = true
		}()
	}
	wg.Wait()
	obs := Observation{Argv: append([]string(nil), spec.Command...), Sandbox: "none"}
	var stdout, stderr strings.Builder
	failedAny := false
	for i, p := range built.packages {
		r := results[i]
		if r.err != nil {
			return obs, r.err
		}
		if r.ran && (obs.Sandbox == "none" || obs.Sandbox == "") {
			obs.Sandbox, obs.ToolchainDirs = r.obs.Sandbox, r.obs.ToolchainDirs
		}
		timedOut := r.overran || r.obs.TimedOut
		obs.TimedOut = obs.TimedOut || timedOut
		failed := r.ran && r.obs.ExitCode != 0
		failedAny = failedAny || failed || timedOut
		switch {
		case p.Binary == "":
			stdout.WriteString(noTestFiles(p.ImportPath, plan.json))
		case !r.ran:
		case plan.json:
			stdout.WriteString(withPackageEnd(r.obs.Stdout, p.ImportPath, r.obs.DurationS, failed, timedOut))
		default:
			stdout.WriteString(plainPackage(r.obs.Stdout, p.ImportPath, r.obs.DurationS, failed, timedOut, plan.verbose))
		}
		stderr.WriteString(r.obs.Stderr)
	}
	if failedAny && !plan.json {
		stdout.WriteString("FAIL\n")
	}
	obs.Stdout, obs.Stderr = stdout.String(), stderr.String()
	switch {
	case obs.TimedOut:
		obs.ExitCode = -9
	case failedAny:
		obs.ExitCode = 1
	}
	obs.DurationS = math.Round(time.Since(started).Seconds()*1000) / 1000
	return obs, nil
}

func noTestFiles(importPath string, asJSON bool) string {
	line := fmt.Sprintf("?   \t%s\t[no test files]\n", importPath)
	if !asJSON {
		return line
	}
	now := time.Now().Format(time.RFC3339Nano)
	zero := 0.0
	return goEventLine(now, "start", importPath, "", nil) + goEventLine(now, "output", importPath, line, nil) +
		goEventLine(now, "skip", importPath, "", &zero)
}

func goEventLine(at, action, pkg, output string, elapsed *float64) string {
	ev := struct {
		Time    string
		Action  string
		Package string
		Output  string   `json:",omitempty"`
		Elapsed *float64 `json:",omitempty"`
	}{at, action, pkg, output, elapsed}
	b, _ := json.Marshal(ev)
	return string(b) + "\n"
}

// plainPackage is what `go test` prints for one package: the output of a failing package or of a
// -v run, then the `ok` or `FAIL` line.
func plainPackage(out, importPath string, seconds float64, failed, timedOut, verbose bool) string {
	var b strings.Builder
	if failed || timedOut || verbose {
		b.WriteString(out)
		if out != "" && !strings.HasSuffix(out, "\n") {
			b.WriteString("\n")
		}
	}
	switch {
	case timedOut:
	case failed:
		fmt.Fprintf(&b, "FAIL\t%s\t%.3fs\n", importPath, seconds)
	default:
		note := ""
		if strings.Contains(out, "testing: warning: no tests to run") {
			note = " [no tests to run]"
		}
		fmt.Fprintf(&b, "ok  \t%s\t%.3fs%s\n", importPath, seconds, note)
	}
	return b.String()
}

// withPackageEnd makes a package's stream end as `go test -json` does: the `ok`/`FAIL` output event in front of
// the package's closing pass, fail or skip event. `go tool test2json` alone writes neither when the binary
// dies (a panic, an os.Exit): the stream then ends in the last test's own event, and both are added, with the
// run's own time. A killed run is returned as it is, as is a stream that is not events.
func withPackageEnd(stream, importPath string, seconds float64, failed, timedOut bool) string {
	body := strings.TrimRight(stream, "\n")
	cut := strings.LastIndex(body, "\n") + 1
	var last struct {
		Time    string
		Action  string
		Test    string
		Elapsed float64
	}
	if timedOut || json.Unmarshal([]byte(body[cut:]), &last) != nil || last.Action == "" {
		return stream
	}
	type event struct {
		Time       string
		Action     string
		Package    string
		Output     string   `json:",omitempty"`
		Elapsed    *float64 `json:",omitempty"`
		OutputType string   `json:",omitempty"`
	}
	closing := last.Test == "" && (last.Action == "pass" || last.Action == "fail" || last.Action == "skip")
	elapsed := last.Elapsed
	if !closing {
		if !failed {
			return stream
		}
		elapsed = seconds
	}
	line, frame := fmt.Sprintf("ok  \t%s\t%.3fs\n", importPath, elapsed), ""
	if failed {
		line, frame = fmt.Sprintf("FAIL\t%s\t%.3fs\n", importPath, elapsed), "frame"
	}
	output, _ := json.Marshal(event{Time: last.Time, Action: "output", Package: importPath, Output: line, OutputType: frame})
	if closing {
		return body[:cut] + string(output) + "\n" + body[cut:] + "\n"
	}
	end, _ := json.Marshal(event{Time: last.Time, Action: "fail", Package: importPath, Elapsed: &elapsed})
	return body + "\n" + string(output) + "\n" + string(end) + "\n"
}
