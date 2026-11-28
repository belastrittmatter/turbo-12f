package mutate

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MeasuredTests is the test directory whose tests the mutation run measures:
// the unit tier, the default tier of Run.
const MeasuredTests = "tests/unit/"

// NewTest is a Test function a change adds to the unit tier. ID has the form
// of Kill.Test: "<module-relative directory>.<TestName>". Pkgs are the
// module-relative directories of the production packages its body refers to.
type NewTest struct {
	ID   string
	Pkgs []string
}

// ParseTests returns the top-level Test functions of one test file, each with
// the module-relative directories of the production packages (not tests/ and
// not vendor/) the body refers to through an import of this module.
func ParseTests(file string, src []byte, modPath string) (map[string][]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), file, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	dirs := map[string]string{} // local import name -> production directory
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		dir, ok := strings.CutPrefix(p, modPath+"/")
		if !ok || strings.HasPrefix(dir, "tests/") || strings.HasPrefix(dir, "vendor/") {
			continue
		}
		name := path.Base(p)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		dirs[name] = dir
	}
	out := map[string][]string{}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv != nil || !strings.HasPrefix(fd.Name.Name, "Test") || fd.Body == nil {
			continue
		}
		seen := map[string]bool{}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && dirs[id.Name] != "" {
					seen[dirs[id.Name]] = true
				}
			}
			return true
		})
		pkgs := make([]string, 0, len(seen))
		for d := range seen {
			pkgs = append(pkgs, d)
		}
		slices.Sort(pkgs)
		out[fd.Name.Name] = pkgs
	}
	return out, nil
}

// Change is what a change added: the new unit tests and the production
// packages it touched.
type Change struct {
	NewTests []NewTest
	Packages []string // module-relative production directories, sorted
}

// ChangedSince compares the working tree of the module with its state at the
// merge base of base and HEAD (base itself when there is none). A test is new
// when its name is in a changed test file now and in no changed test file
// then, so moving a test between files of one directory adds nothing.
func ChangedSince(ctx context.Context, module, base string) (Change, error) {
	modOut, err := goOutput(ctx, module, "list", "-m")
	if err != nil {
		return Change{}, err
	}
	modPath := strings.TrimSpace(modOut)
	from := base
	if mb, err := git(ctx, module, "merge-base", base, "HEAD"); err == nil {
		from = strings.TrimSpace(mb)
	}
	status, err := git(ctx, module, "diff", "--name-status", "--no-renames", "--relative", from, "--", ".")
	if err != nil {
		return Change{}, err
	}
	var ch Change
	before, after := map[string]bool{}, map[string][]string{} // test IDs; ID -> production directories
	prod := map[string]bool{}
	for line := range strings.SplitSeq(strings.TrimSpace(status), "\n") {
		st, file, ok := strings.Cut(line, "\t")
		if !ok || !strings.HasSuffix(file, ".go") {
			continue
		}
		dir := path.Dir(file)
		switch {
		case strings.HasPrefix(file, MeasuredTests) && strings.HasSuffix(file, "_test.go"):
			if st != "A" {
				old, err := git(ctx, module, "show", from+":./"+file)
				if err != nil {
					return Change{}, err
				}
				names, err := ParseTests(file, []byte(old), modPath)
				if err != nil {
					return Change{}, err
				}
				for n := range names {
					before[dir+"."+n] = true
				}
			}
			if st != "D" {
				src, err := os.ReadFile(filepath.Join(module, filepath.FromSlash(file)))
				if err != nil {
					return Change{}, err
				}
				names, err := ParseTests(file, src, modPath)
				if err != nil {
					return Change{}, err
				}
				for n, pkgs := range names {
					after[dir+"."+n] = pkgs
				}
			}
		case st != "D" && !strings.HasSuffix(file, "_test.go") && !strings.HasPrefix(file, "tests/") && !strings.HasPrefix(file, "vendor/"):
			prod[dir] = true
		}
	}
	pkgs := map[string]bool{}
	for d := range prod {
		pkgs[d] = true
	}
	for id, refs := range after {
		if before[id] {
			continue
		}
		ch.NewTests = append(ch.NewTests, NewTest{ID: id, Pkgs: refs})
		for _, d := range refs {
			pkgs[d] = true
		}
	}
	slices.SortFunc(ch.NewTests, func(a, b NewTest) int { return cmp.Compare(a.ID, b.ID) })
	for d := range pkgs {
		if !inNestedModule(module, d) {
			ch.Packages = append(ch.Packages, d)
		}
	}
	slices.Sort(ch.Packages)
	return ch, nil
}

// inNestedModule reports whether the module-relative directory dir sits under
// a go.mod below the module root: such a directory belongs to another module,
// so it is not a package of this one and `go list` rejects it.
func inNestedModule(module, dir string) bool {
	for d := dir; d != "." && d != "/"; d = path.Dir(d) {
		if _, err := os.Stat(filepath.Join(module, filepath.FromSlash(d), "go.mod")); err == nil {
			return true
		}
	}
	return false
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

// Unkilling returns the tests that appear in no killed mutant of the report.
// A kill by the time limit credits no test.
func Unkilling(tests []NewTest, r *Report) []NewTest {
	killers := map[string]bool{}
	for _, e := range r.Entries {
		if e.Status != StatusKilled || e.Stale {
			continue
		}
		for _, k := range e.KilledBy {
			killers[k.Test] = true
		}
	}
	var out []NewTest
	for _, t := range tests {
		if !killers[t.ID] {
			out = append(out, t)
		}
	}
	return out
}

// NewTestsConfig is one check that every new unit test kills a mutant.
type NewTestsConfig struct {
	Module  string
	Base    string // git ref the change is measured from
	Report  string // scratch report; a temp file when empty
	Jobs    int
	Timeout time.Duration
	Out     io.Writer
}

// CheckNewTests mutates the packages the change touched or its new tests
// refer to, and returns the new tests that killed nothing.
func CheckNewTests(ctx context.Context, cfg NewTestsConfig) (zero []NewTest, added int, err error) {
	ch, err := ChangedSince(ctx, cfg.Module, cfg.Base)
	if err != nil {
		return nil, 0, err
	}
	if len(ch.NewTests) == 0 {
		fmt.Fprintf(cfg.Out, "no new test under %s since %s\n", MeasuredTests, cfg.Base)
		return nil, 0, nil
	}
	fmt.Fprintf(cfg.Out, "%d new tests; mutating %s\n", len(ch.NewTests), strings.Join(ch.Packages, " "))
	report := &Report{Entries: map[string]*Entry{}}
	if len(ch.Packages) > 0 {
		file := cfg.Report
		if file == "" {
			dir, err := os.MkdirTemp("", "t12-newtests-")
			if err != nil {
				return nil, 0, err
			}
			defer os.RemoveAll(dir)
			file = filepath.Join(dir, "report.json")
		}
		patterns := make([]string, len(ch.Packages))
		for i, d := range ch.Packages {
			patterns[i] = "./" + d
		}
		err := Run(ctx, Config{Module: cfg.Module, Pkgs: patterns, Tests: [][]string{{"./" + MeasuredTests + "..."}},
			Report: file, Jobs: cfg.Jobs, Timeout: cfg.Timeout, Out: cfg.Out, Now: time.Now})
		if err != nil && !errors.Is(err, ErrNoMutants) {
			return nil, 0, err
		}
		if report, err = LoadReport(file); err != nil {
			return nil, 0, err
		}
	}
	return Unkilling(ch.NewTests, report), len(ch.NewTests), nil
}
