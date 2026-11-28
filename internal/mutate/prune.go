package mutate

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SecurityPackages are the packages whose tests are never pruning
// candidates: a test that exercises one of them guards a refusal or a
// security property. Paths are relative to the module.
var SecurityPackages = []string{
	"internal/sandbox", "internal/cage", "internal/evidence",
	"internal/store", "internal/model", "internal/profile",
}

var refusalWords = regexp.MustCompile(`(?i)refus|reject|den[yi]`)

// IsRefusalTest reports whether a test name or any of its recorded failure
// messages mentions a refusal (refuse, refused, reject, deny, denied, and their forms).
func IsRefusalTest(name string, messages []string) bool {
	if refusalWords.MatchString(name) {
		return true
	}
	return slices.ContainsFunc(messages, refusalWords.MatchString)
}

// SecurityTargets returns the names of the Test functions in one test file
// whose body refers to a package of SecurityPackages (through its import).
func SecurityTargets(file string, src []byte, modPath string) (map[string]bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), file, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	names := map[string]bool{} // local import names of security packages
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		for _, sp := range SecurityPackages {
			if p == modPath+"/"+sp {
				name := path.Base(p)
				if imp.Name != nil {
					name = imp.Name.Name
				}
				names[name] = true
			}
		}
	}
	out := map[string]bool{}
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Recv != nil || !strings.HasPrefix(fd.Name.Name, "Test") || fd.Body == nil {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && names[id.Name] {
					out[fd.Name.Name] = true
				}
			}
			return true
		})
	}
	return out, nil
}

// TestInfo is what pruning knows about one test: the cover blocks it
// reaches and the mutants (fingerprints) it kills.
type TestInfo struct {
	ID     string
	Blocks []string
	Kills  []string
	Keep   bool // never a candidate: it guards a refusal, or its kills are not fully known
}

// PruneCandidates returns the tests that can go without losing coverage or
// kills: every block and every killed mutant of a candidate is also reached
// or killed by a test that stays. Tests are examined from the least
// covering up, and a test that is listed stops counting for the rest, so
// deleting the whole list leaves every block and kill in place. A test marked
// Keep, and a test that reaches no block at all (it is about something else),
// is never listed.
func PruneCandidates(tests []TestInfo) []string {
	blockCount, killCount := map[string]int{}, map[string]int{}
	for _, t := range tests {
		for _, b := range t.Blocks {
			blockCount[b]++
		}
		for _, k := range t.Kills {
			killCount[k]++
		}
	}
	order := slices.Clone(tests)
	slices.SortStableFunc(order, func(a, b TestInfo) int {
		return cmp.Or(cmp.Compare(len(a.Blocks), len(b.Blocks)), cmp.Compare(len(a.Kills), len(b.Kills)), cmp.Compare(a.ID, b.ID))
	})
	var out []string
	for _, t := range order {
		if t.Keep || len(t.Blocks) == 0 {
			continue
		}
		redundant := true
		for _, b := range t.Blocks {
			redundant = redundant && blockCount[b] >= 2
		}
		for _, k := range t.Kills {
			redundant = redundant && killCount[k] >= 2
		}
		if !redundant {
			continue
		}
		for _, b := range t.Blocks {
			blockCount[b]--
		}
		for _, k := range t.Kills {
			killCount[k]--
		}
		out = append(out, t.ID)
	}
	slices.Sort(out)
	return out
}

// PruneConfig is one pruning run.
type PruneConfig struct {
	Module string
	Pkgs   []string   // packages whose coverage counts
	Tests  [][]string // test tiers, each a list of package patterns
	Report string     // mutation report with the kills; may be missing
	Jobs   int
	Out    io.Writer
}

// Prune measures the cover blocks of every test on its own and lists the
// pruning candidates. It deletes nothing.
func Prune(ctx context.Context, cfg PruneConfig) error {
	modOut, err := goOutput(ctx, cfg.Module, "list", "-m")
	if err != nil {
		return err
	}
	modPath := strings.TrimSpace(modOut)
	cover, err := listPackages(ctx, cfg.Module, cfg.Pkgs...)
	if err != nil {
		return err
	}
	var coverPaths []string
	for _, p := range cover {
		coverPaths = append(coverPaths, p.ImportPath)
	}
	testPkgs, err := testPackages(ctx, cfg.Module, cfg.Tests)
	if err != nil {
		return err
	}
	report, err := LoadReport(cfg.Report)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "t12-prune-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	type job struct {
		bin, dir, id, name string
		tier               int
	}
	var jobs []job
	security := map[string]bool{}
	for i, p := range testPkgs {
		bin := filepath.Join(tmp, fmt.Sprintf("t%d.test", i))
		if _, se, err := runGo(ctx, cfg.Module, "test", "-c", "-coverpkg="+strings.Join(coverPaths, ","), "-o", bin, p.ImportPath); err != nil {
			return fmt.Errorf("compile tests of %s: %w\n%s", p.ImportPath, err, tail(se, 20))
		}
		cmd := exec.CommandContext(ctx, bin, "-test.list", "^Test")
		cmd.Dir = p.Dir
		list, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("list tests of %s: %w", p.ImportPath, err)
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, modPath), "/")
		for _, f := range append(slices.Clone(p.TestGoFiles), p.XTestGoFiles...) {
			src, err := os.ReadFile(filepath.Join(p.Dir, f))
			if err != nil {
				return err
			}
			targets, err := SecurityTargets(f, src, modPath)
			if err != nil {
				return err
			}
			for name := range targets {
				security[rel+"."+name] = true
			}
		}
		for name := range strings.FieldsSeq(string(list)) {
			jobs = append(jobs, job{bin, p.Dir, rel + "." + name, name, p.Tier})
		}
	}

	blocks := make([]map[string]bool, len(jobs)) // nil: the test fails alone
	var wg sync.WaitGroup
	next := make(chan int)
	for w := 0; w < max(1, cfg.Jobs); w++ {
		wg.Go(func() {
			for i := range next {
				blocks[i] = coverOfTest(ctx, tmp, i, jobs[i].bin, jobs[i].dir, jobs[i].name)
			}
		})
	}
	for i := range jobs {
		next <- i
	}
	close(next)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}

	kills := map[string][]string{}
	messages := map[string][]string{}
	for fp, e := range report.Entries {
		if e.Stale || e.Status != StatusKilled {
			continue
		}
		for _, k := range e.KilledBy {
			kills[k.Test] = append(kills[k.Test], fp)
			messages[k.Test] = append(messages[k.Test], k.Msg)
		}
	}
	var infos []TestInfo
	var protected, later, silent, failing int
	for i, j := range jobs {
		if blocks[i] == nil {
			failing++
			continue
		}
		info := TestInfo{ID: j.id, Kills: kills[j.id]}
		for b := range blocks[i] {
			info.Blocks = append(info.Blocks, b)
		}
		slices.Sort(info.Blocks)
		guard := security[j.id] || IsRefusalTest(j.name, messages[j.id])
		// A mutant is run against a later tier only when the earlier ones missed it,
		// so a later-tier test's kills are known only in part.
		info.Keep = guard || j.tier > 0
		switch {
		case len(info.Blocks) == 0:
			silent++
		case guard:
			protected++
		case j.tier > 0:
			later++
		}
		infos = append(infos, info)
	}
	candidates := PruneCandidates(infos)
	byID := map[string]TestInfo{}
	for _, t := range infos {
		byID[t.ID] = t
	}
	fmt.Fprintf(cfg.Out, "# prune candidates: %d of %d tests (cover blocks of %s, kills from %s)\n", len(candidates), len(jobs), strings.Join(cfg.Pkgs, " "), cfg.Report)
	fmt.Fprintf(cfg.Out, "# kept without a look: %d protected (refusal wording or a security package), %d in a later tier (kills only partly known), %d reach no block, %d fail when run alone\n", protected, later, silent, failing)
	fmt.Fprintln(cfg.Out, "# delete nothing automatically; a person decides")
	for _, id := range candidates {
		fmt.Fprintf(cfg.Out, "%s\tblocks=%d\tkills=%d\n", id, len(byID[id].Blocks), len(byID[id].Kills))
	}
	return nil
}

// coverOfTest runs one test alone and returns the keys of the blocks it
// reached, or nil when it did not pass.
func coverOfTest(ctx context.Context, tmp string, i int, bin, dir, name string) map[string]bool {
	profile := filepath.Join(tmp, fmt.Sprintf("c%d.out", i))
	defer os.Remove(profile)
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, "-test.run", "^"+regexp.QuoteMeta(name)+"$", "-test.count=1", "-test.timeout=2m", "-test.coverprofile="+profile)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.WaitDelay = 5 * time.Second
	if cmd.Run() != nil {
		return nil
	}
	f, err := os.Open(profile)
	if err != nil {
		return map[string]bool{} // no profile: the test reached no instrumented code
	}
	defer f.Close()
	bs, err := ParseCover(f)
	if err != nil {
		return nil
	}
	got := map[string]bool{}
	for _, b := range bs {
		if b.Count > 0 {
			got[b.key()] = true
		}
	}
	return got
}
