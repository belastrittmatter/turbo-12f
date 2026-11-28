package mutate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Config is one mutation run.
type Config struct {
	Module    string        // module root
	Pkgs      []string      // package patterns to mutate, relative to Module
	Tests     [][]string    // test tiers in order, each a list of package patterns; a mutant is run against a tier only when the tiers before it did not kill it
	Report    string        // report file, created or updated
	SaveEvery int           // checkpoint report every N finished mutants (0 defaults to 25)
	Retest    bool          // run only the mutants the report does not show as killed (after adding tests)
	Jobs      int           // mutants tested at once, each in its own copy of the module
	Timeout   time.Duration // per mutant; 0 means five times the baseline run, at least a minute
	Out       io.Writer
	Now       func() time.Time
}

type goPackage struct {
	ImportPath string
	Dir        string
	GoFiles    []string

	TestGoFiles, XTestGoFiles []string
}

// listPackages decodes the stream of objects `go list -json` prints.
func listPackages(ctx context.Context, module string, patterns ...string) ([]goPackage, error) {
	out, err := goOutput(ctx, module, append([]string{"list", "-json"}, patterns...)...)
	if err != nil {
		return nil, err
	}
	var all []goPackage
	dec := json.NewDecoder(strings.NewReader(out))
	for dec.More() {
		var p goPackage
		if err := dec.Decode(&p); err != nil {
			return nil, err
		}
		all = append(all, p)
	}
	return all, nil
}

func goOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

type goModIgnores struct {
	root map[string]bool
	any  []string
}

func readGoModIgnores(src string) goModIgnores {
	b, err := os.ReadFile(filepath.Join(src, "go.mod"))
	if err != nil {
		return goModIgnores{}
	}
	var ignores goModIgnores
	inBlock := false
	for _, line := range strings.Split(string(b), "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if inBlock {
			if before, closed := strings.CutSuffix(line, ")"); closed {
				line = strings.TrimSpace(before)
				inBlock = false
			}
			addGoModIgnore(&ignores, line)
			continue
		}
		rest, ok := strings.CutPrefix(line, "ignore")
		if !ok || (rest != "" && rest[0] != ' ' && rest[0] != '\t' && rest[0] != '(') {
			continue
		}
		rest = strings.TrimSpace(rest)
		if afterOpen, opened := strings.CutPrefix(rest, "("); opened {
			rest = strings.TrimSpace(afterOpen)
			if beforeClose, closed := strings.CutSuffix(rest, ")"); closed {
				rest = strings.TrimSpace(beforeClose)
			} else {
				inBlock = true
			}
		}
		addGoModIgnore(&ignores, rest)
	}
	return ignores
}

func addGoModIgnore(ignores *goModIgnores, token string) {
	if token == "" {
		return
	}
	if unquoted, err := strconv.Unquote(token); err == nil {
		token = unquoted
	}
	normalized := strings.ReplaceAll(strings.TrimSpace(token), "\\", "/")
	rootAnchored := strings.HasPrefix(normalized, "./")
	cleaned := path.Clean(normalized)
	if cleaned == "." || cleaned == "/" || strings.HasPrefix(cleaned, "..") {
		return
	}
	if rootAnchored {
		if ignores.root == nil {
			ignores.root = make(map[string]bool)
		}
		ignores.root[cleaned] = true
		return
	}
	ignores.any = append(ignores.any, cleaned)
}

func skipCopyDir(rel, name string, ignores goModIgnores) bool {
	if name == ".git" || name == "node_modules" {
		return true
	}
	if ignores.root[rel] {
		return true
	}
	for _, pattern := range ignores.any {
		if rel == pattern || strings.HasSuffix(rel, "/"+pattern) {
			return true
		}
	}
	return false
}

func CopyModule(src, dst string) error {
	ignores := readGoModIgnores(src)
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case p == src:
			return os.MkdirAll(target, 0o755)
		case d.IsDir() && skipCopyDir(filepath.ToSlash(rel), d.Name(), ignores):
			return filepath.SkipDir
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case !d.Type().IsRegular():
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, info.Mode().Perm())
	})
}

// runGo runs `go args...` in dir and kills the whole process group when ctx ends.
func runGo(ctx context.Context, dir string, args ...string) (stdout, stderr []byte, err error) {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err = cmd.Run()
	return so.Bytes(), se.Bytes(), err
}

// workspace is one worker's private copy of the module and its private
// temp directory. The temp directory is short because tests bind unix sockets
// below it, and it is emptied after every mutant: a killed run leaves files.
type workspace struct{ dir, tmp string }

// runMutantTests runs `go test` for a mutant. A mutant can turn a test binary
// that re-executes itself (the cage helper) into a fork bomb, so where systemd
// is available the run gets its own scope with a task and memory limit.
func runMutantTests(ctx context.Context, ws workspace, args ...string) (stdout, stderr []byte, err error) {
	name, argv := "go", append([]string{"test"}, args...)
	if _, lookErr := exec.LookPath("systemd-run"); lookErr == nil {
		name, argv = "systemd-run", append([]string{"--user", "--scope", "--quiet", "--collect",
			"-p", "TasksMax=1000", "-p", "MemoryMax=3G", "--", "go", "test"}, args...)
	}
	cmd := exec.CommandContext(ctx, name, argv...)
	cmd.Dir = ws.dir
	cmd.Env = append(os.Environ(), "TMPDIR="+ws.tmp)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err = cmd.Run()
	return so.Bytes(), se.Bytes(), err
}

func tail(b []byte, lines int) string {
	all := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.Join(all, "\n")
}

// ErrNoMutants is returned by Run when the packages hold no code to mutate.
var ErrNoMutants = errors.New("no mutants found")

// Run finds the mutants of cfg.Pkgs, tests each against the test tiers in a
// copy of the module and merges the outcomes into the report. The unmutated
// tree must pass first; its coverage profile marks mutants that no test
// reaches, which survive without a run.
func Run(ctx context.Context, cfg Config) error {
	date := func() string { return cfg.Now().Format("2006-01-02") }
	modOut, err := goOutput(ctx, cfg.Module, "list", "-m")
	if err != nil {
		return err
	}
	modPath := strings.TrimSpace(modOut)
	pkgs, err := listPackages(ctx, cfg.Module, cfg.Pkgs...)
	if err != nil {
		return err
	}
	srcs := map[string][]byte{}
	var mutants []Mutant
	var importPaths []string
	for _, p := range pkgs {
		importPaths = append(importPaths, p.ImportPath)
		for _, f := range p.GoFiles {
			abs := filepath.Join(p.Dir, f)
			rel, err := filepath.Rel(cfg.Module, abs)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			b, err := os.ReadFile(abs)
			if err != nil {
				return err
			}
			ms, err := Find(rel, b)
			if err != nil {
				return err
			}
			srcs[rel] = b
			mutants = append(mutants, ms...)
		}
	}
	if len(mutants) == 0 {
		return fmt.Errorf("%w in %s", ErrNoMutants, strings.Join(cfg.Pkgs, " "))
	}

	tmp, err := os.MkdirTemp("", "t12-mutate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	jobs := max(1, min(cfg.Jobs, len(mutants)))
	copies, temps := make([]string, jobs), make([]string, jobs)
	for i := range copies {
		if temps[i], err = os.MkdirTemp("", "m"); err != nil {
			return err
		}
		defer os.RemoveAll(temps[i])
		copies[i] = filepath.Join(tmp, fmt.Sprintf("w%d", i))
		if err := CopyModule(cfg.Module, copies[i]); err != nil {
			return err
		}
	}

	testPkgs, err := testPackages(ctx, cfg.Module, cfg.Tests)
	if err != nil {
		return err
	}
	var testPaths []string
	var tierOf []int
	for _, p := range testPkgs {
		testPaths = append(testPaths, p.ImportPath)
		tierOf = append(tierOf, p.Tier)
	}
	fmt.Fprintf(cfg.Out, "baseline: %d mutants in %s, %d test packages\n", len(mutants), strings.Join(cfg.Pkgs, " "), len(testPaths))
	start := time.Now()
	profiles, err := baseline(ctx, copies[0], tmp, importPaths, testPaths, jobs)
	if err != nil {
		return err
	}
	baselineTime := time.Since(start)
	timeout := cfg.Timeout
	if timeout == 0 {
		timeout = max(time.Minute, 5*baselineTime)
	}
	fmt.Fprintf(cfg.Out, "baseline passed in %s; per-mutant timeout %s, %d at once\n", baselineTime.Round(time.Millisecond), timeout, jobs)

	report, err := LoadReport(cfg.Report)
	if err != nil {
		return err
	}
	type job struct {
		m         Mutant
		uncovered bool       // no test reaches it in-process
		tiers     [][]string // the test packages that reach the mutant, per tier, in tier order
	}
	var queue []job
	for _, m := range mutants {
		if e := report.Entries[m.Fingerprint()]; cfg.Retest && e != nil && e.Status == StatusKilled {
			continue
		}
		reach := Reaching(profiles, path.Join(modPath, m.File), m.Line, m.Col)
		uncovered := len(reach) == 0
		if uncovered {
			// Coverage sees only this process. Code a test runs in a child (a
			// re-executed helper, a spawned binary) looks unreached, so it is
			// still tested, against every package.
			reach = make([]int, len(testPaths))
			for i := range reach {
				reach[i] = i
			}
		}
		j := job{m: m, uncovered: uncovered, tiers: make([][]string, len(cfg.Tests))}
		for _, i := range reach {
			j.tiers[tierOf[i]] = append(j.tiers[tierOf[i]], testPaths[i])
		}
		j.tiers = slices.DeleteFunc(j.tiers, func(t []string) bool { return len(t) == 0 })
		queue = append(queue, j)
	}
	uncoveredCount := 0
	for _, j := range queue {
		if j.uncovered {
			uncoveredCount++
		}
	}
	fmt.Fprintf(cfg.Out, "%d mutants to run, %d of them in code no test reaches in-process (run against every package)\n", len(queue), uncoveredCount)

	type outcome struct {
		res  Result
		err  error
		took time.Duration
	}
	ctx, cancel := context.WithCancel(ctx)
	work := make(chan job)
	done := make(chan outcome)
	var wg sync.WaitGroup
	var feederWG sync.WaitGroup
	closerDone := make(chan struct{})
	defer func() {
		cancel()
		feederWG.Wait()
		<-closerDone
	}()
	for i := range jobs {
		wg.Add(1)
		go func(ws workspace) {
			defer wg.Done()
			for j := range work {
				began := time.Now()
				res, err := testMutant(ctx, ws, modPath, j.m, srcs[j.m.File], j.tiers, importPathOf(pkgs, cfg.Module, j.m.File), timeout)
				res.Uncovered = j.uncovered
				select {
				case done <- outcome{res, err, time.Since(began)}:
				case <-ctx.Done():
					return
				}
				os.RemoveAll(ws.tmp)
				os.MkdirAll(ws.tmp, 0o700)
			}
		}(workspace{copies[i], temps[i]})
	}
	feederWG.Add(1)
	go func() {
		defer feederWG.Done()
		defer close(work)
		for _, j := range queue {
			select {
			case work <- j:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		defer close(closerDone)
		wg.Wait()
		close(done)
	}()
	saveEvery := cfg.SaveEvery
	if saveEvery <= 0 {
		saveEvery = 25
	}
	finished := 0
	var batch []Result
	var fatal error
	for o := range done {
		if o.err != nil {
			if fatal == nil && ctx.Err() == nil {
				fatal = o.err
				cancel()
			}
			continue
		}
		finished++
		batch = append(batch, o.res)
		m := o.res.Mutant
		fmt.Fprintf(cfg.Out, "[%d/%d] %-12s %5.1fs %s:%d %s: %s -> %s\n", finished, len(queue), o.res.Status, o.took.Seconds(), m.File, m.Line, m.Kind, m.Original, m.Mutated)
		if len(batch) >= saveEvery {
			report.Merge(batch, date())
			batch = nil
			if err := report.Save(cfg.Report); err != nil {
				return err
			}
		}
	}
	report.Merge(batch, date())
	if ctx.Err() == nil {
		files, current := map[string]bool{}, map[string]bool{}
		for _, m := range mutants {
			files[m.File] = true
			current[m.Fingerprint()] = true
		}
		report.MarkStale(files, current)
	}
	if err := report.Save(cfg.Report); err != nil {
		return err
	}
	if fatal != nil {
		return fmt.Errorf("stopped after %d of %d mutants, the report has what finished: %w", finished, len(queue), fatal)
	}
	if ctx.Err() != nil {
		return fmt.Errorf("interrupted after %d of %d mutants; the report has what finished", finished, len(queue))
	}
	dirs := map[string]bool{}
	for _, p := range pkgs {
		rel, _ := filepath.Rel(cfg.Module, p.Dir)
		dirs[filepath.ToSlash(rel)] = true
	}
	PrintSummary(cfg.Out, report, dirs)
	return nil
}

func importPathOf(pkgs []goPackage, module, file string) string {
	for _, p := range pkgs {
		if rel, err := filepath.Rel(module, p.Dir); err == nil && filepath.ToSlash(rel) == path.Dir(file) {
			return p.ImportPath
		}
	}
	return ""
}

// compileError matches the file:line:column that the Go compiler prints for a
// source error. A failed `go build` without one is not a verdict on the mutant.
var compileError = regexp.MustCompile(`\.go:\d+:\d+:`)

// compileLine is a compiler diagnostic at the start of a line of `go test` output. A failing test's
// own output is indented, so a position inside its message does not match.
var compileLine = regexp.MustCompile(`(?m)^\S+\.go:\d+:\d+:`)

// BuildFailedOutput says the output of a failed `go test` run is a build failure, not a failing test:
// the package did not build or set up, so no test ran against the mutant.
func BuildFailedOutput(output string) bool {
	return strings.Contains(output, "[build failed]") || strings.Contains(output, "[setup failed]") || compileLine.MatchString(output)
}

// testMutant applies one mutant in the copy in dir, runs the tests, and puts
// the file back. An error means the tool, not the mutant, failed (or ctx ended).
func testMutant(ctx context.Context, ws workspace, modPath string, m Mutant, original []byte, tiers [][]string, importPath string, timeout time.Duration) (res Result, err error) {
	res = Result{Mutant: m}
	file := filepath.Join(ws.dir, filepath.FromSlash(m.File))
	if err := os.WriteFile(file, m.Apply(original), 0o644); err != nil {
		return res, err
	}
	defer func() { err = errors.Join(err, os.WriteFile(file, original, 0o644)) }()
	if so, se, buildErr := runGo(ctx, ws.dir, "build", importPath); buildErr != nil {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		if !compileError.Match(append(so, se...)) {
			return res, fmt.Errorf("go build %s failed without a compile error (disk full? out of memory?):\n%s", importPath, tail(append(so, se...), 10))
		}
		res.Status = StatusBuildFailed
		return res, nil
	}
	for _, pkgs := range tiers {
		status, kills, err := runTier(ctx, ws, modPath, pkgs, timeout)
		if err != nil {
			return res, err
		}
		res.Status, res.KilledBy = status, kills
		if status != StatusSurvived {
			break
		}
	}
	return res, nil
}

// runTier runs the test packages of one tier.
func runTier(ctx context.Context, ws workspace, modPath string, pkgs []string, timeout time.Duration) (status string, kills []Kill, err error) {
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	so, se, runErr := runMutantTests(tctx, ws, append([]string{"-vet=off", "-ldflags=-s -w", "-json", "-p", "2"}, pkgs...)...)
	switch {
	case ctx.Err() != nil:
		return "", nil, ctx.Err()
	case tctx.Err() != nil:
		return StatusKilled, []Kill{{Test: TimeoutTest, Msg: "no result within " + timeout.String()}}, nil
	case runErr == nil:
		return StatusSurvived, nil, nil
	}
	failed, buildFailed, err := ParseTestJSON(bytes.NewReader(so), modPath)
	switch {
	case err != nil:
		return "", nil, err
	case buildFailed:
		return StatusBuildFailed, nil, nil
	case len(failed) == 0:
		return "", nil, fmt.Errorf("go test failed without a failing test (disk full? out of memory?):\n%s", tail(se, 10))
	}
	// Timing-sensitive tests fail on a loaded machine. A kill counts only if
	// the failing packages fail again on a second run, and only for the tests
	// that failed both times.
	failed = confirmed(ctx, ws, modPath, failed, timeout)
	switch {
	case ctx.Err() != nil:
		return "", nil, ctx.Err()
	case len(failed) == 0:
		return StatusSurvived, nil, nil
	}
	return StatusKilled, failed, nil
}

// confirmed reruns the packages of the failed tests and returns the tests
// that fail again.
func confirmed(ctx context.Context, ws workspace, modPath string, failed []Kill, timeout time.Duration) []Kill {
	var pkgs []string
	for _, k := range failed {
		pkg := modPath
		if dir := k.Test[:strings.LastIndex(k.Test, ".")]; dir != "" {
			pkg += "/" + dir
		}
		if !slices.Contains(pkgs, pkg) {
			pkgs = append(pkgs, pkg)
		}
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	so, _, err := runMutantTests(tctx, ws, append([]string{"-vet=off", "-ldflags=-s -w", "-json", "-count=1", "-p", "2"}, pkgs...)...)
	if err == nil {
		return nil
	}
	again, _, perr := ParseTestJSON(bytes.NewReader(so), modPath)
	if perr != nil || tctx.Err() != nil {
		return failed // cannot tell; keep the first run's verdict
	}
	var both []Kill
	for _, k := range failed {
		if slices.ContainsFunc(again, func(a Kill) bool { return a.Test == k.Test }) {
			both = append(both, k)
		}
	}
	return both
}

// tierPackage is a package with tests and the index of the tier it is in.
type tierPackage struct {
	goPackage
	Tier int
}

// testPackages resolves the tiers' patterns to the packages that have tests.
func testPackages(ctx context.Context, module string, tiers [][]string) ([]tierPackage, error) {
	var out []tierPackage
	for t, patterns := range tiers {
		pkgs, err := listPackages(ctx, module, patterns...)
		if err != nil {
			return nil, err
		}
		for _, p := range pkgs {
			if len(p.TestGoFiles)+len(p.XTestGoFiles) > 0 {
				out = append(out, tierPackage{p, t})
			}
		}
	}
	return out, nil
}

// baseline runs each test package on the unmutated tree with coverage of the
// mutated packages. All must pass. It returns one profile per package.
func baseline(ctx context.Context, dir, tmp string, coverPaths, testPaths []string, jobs int) ([][]Block, error) {
	profiles := make([][]Block, len(testPaths))
	errs := make([]error, len(testPaths))
	var wg sync.WaitGroup
	next := make(chan int)
	for range jobs {
		wg.Go(func() {
			for i := range next {
				file := filepath.Join(tmp, fmt.Sprintf("cover%d.out", i))
				var so, se []byte
				var err error
				for range 3 {
					so, se, err = runGo(ctx, dir, "test", "-vet=off", "-ldflags=-s -w", "-count=1", "-p", "1", "-coverpkg="+strings.Join(coverPaths, ","), "-coverprofile="+file, testPaths[i])
					if err == nil {
						break
					}
				}
				if err != nil {
					errs[i] = fmt.Errorf("the unmutated tests of %s fail three times, nothing to measure:\n%s", testPaths[i], tail(append(so, se...), 40))
					continue
				}
				f, err := os.Open(file)
				if err != nil {
					errs[i] = err
					continue
				}
				profiles[i], errs[i] = ParseCover(f)
				f.Close()
			}
		})
	}
	for i := range testPaths {
		next <- i
	}
	close(next)
	wg.Wait()
	return profiles, errors.Join(errs...)
}

// PrintSummary prints the score of each package directory in dirs and its
// surviving mutants.
func PrintSummary(w io.Writer, r *Report, dirs map[string]bool) {
	scores := r.Scores()
	var names []string
	for d := range dirs {
		names = append(names, d)
	}
	slices.Sort(names)
	for _, d := range names {
		s := scores[d]
		fmt.Fprintf(w, "%s: %d killed, %d survived, %d build-failed, score %.1f%%\n", d, s.Killed, s.Survived, s.BuildFailed, s.Percent())
		for _, e := range r.Survivors(d) {
			note := ""
			if e.Uncovered {
				note = " (not reached in-process)"
			}
			fmt.Fprintf(w, "  survived %s:%d %s [%s]: %s -> %s%s\n", e.File, e.Line, e.Function, e.Kind, e.Original, e.Mutated, note)
		}
	}
}
