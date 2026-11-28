package mutate

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const usage = `usage:
  t12-mutate [run] -pkg ./internal/store[,...] [-report mutation-report.json] [-module .] [-tests tier1 [-tests tier2]] [-jobs N] [-timeout D] [-retest]
  t12-mutate prune [-pkg ./internal/...] [-report mutation-report.json] [-module .] [-tests tier1 [-tests tier2]] [-jobs N]
  t12-mutate new-tests -base REF [-module .] [-report scratch.json] [-jobs N] [-timeout D]
`

// Main runs the t12-mutate command line and returns the exit code.
func Main(args []string, stdout, stderr io.Writer) int {
	cmd := "run"
	if len(args) > 0 && (args[0] == "run" || args[0] == "prune" || args[0] == "new-tests") {
		cmd, args = args[0], args[1:]
	}
	if cmd == "new-tests" {
		return newTests(args, stdout, stderr)
	}
	fs := flag.NewFlagSet("t12-mutate "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	defaultPkg := ""
	if cmd == "prune" {
		defaultPkg = "./internal/..."
	}
	pkg := fs.String("pkg", defaultPkg, "comma-separated package patterns")
	report := fs.String("report", "mutation-report.json", "report file")
	module := fs.String("module", ".", "module root")
	var tiers tierFlag
	fs.Var(&tiers, "tests", "one test tier: comma-separated package patterns; repeat for later tiers (default ./tests/unit/...)")
	jobs := fs.Int("jobs", max(1, min(4, runtime.NumCPU()/2)), "mutants (or tests) run at once")
	retest := fs.Bool("retest", false, "run only the mutants the report does not show as killed")
	timeout := fs.Duration("timeout", 0, "per-mutant time limit (default: five times the baseline run, at least a minute)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if len(tiers) == 0 {
		tiers = tierFlag{{"./tests/unit/..."}}
	}
	if *pkg == "" || fs.NArg() > 0 {
		fs.Usage()
		return 2
	}
	root, err := filepath.Abs(*module)
	if err != nil {
		fmt.Fprintln(stderr, "t12-mutate:", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	switch cmd {
	case "prune":
		err = Prune(ctx, PruneConfig{Module: root, Pkgs: split(*pkg), Tests: tiers, Report: *report, Jobs: *jobs, Out: stdout})
	default:
		err = Run(ctx, Config{Module: root, Pkgs: split(*pkg), Tests: tiers, Report: *report, Jobs: *jobs, Timeout: *timeout, Retest: *retest, Out: stdout, Now: time.Now})
	}
	if err != nil {
		fmt.Fprintln(stderr, "t12-mutate:", err)
		return 1
	}
	return 0
}

func split(s string) []string {
	var out []string
	for p := range strings.SplitSeq(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// tierFlag collects one -tests flag per tier.
type tierFlag [][]string

func (t *tierFlag) String() string { return fmt.Sprint([][]string(*t)) }

func (t *tierFlag) Set(v string) error {
	*t = append(*t, split(v))
	return nil
}

// newTests is `t12-mutate new-tests`: it exits 1 when a new unit test kills no mutant.
func newTests(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("t12-mutate new-tests", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	base := fs.String("base", "", "git ref the change is measured from (required)")
	report := fs.String("report", "", "scratch report file (default: a temp file)")
	module := fs.String("module", ".", "module root")
	jobs := fs.Int("jobs", max(1, min(4, runtime.NumCPU()/2)), "mutants run at once")
	timeout := fs.Duration("timeout", 0, "per-mutant time limit (default: five times the baseline run, at least a minute)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *base == "" || fs.NArg() > 0 {
		fs.Usage()
		return 2
	}
	root, err := filepath.Abs(*module)
	if err != nil {
		fmt.Fprintln(stderr, "t12-mutate:", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	zero, added, err := CheckNewTests(ctx, NewTestsConfig{Module: root, Base: *base, Report: *report, Jobs: *jobs, Timeout: *timeout, Out: stdout})
	if err != nil {
		fmt.Fprintln(stderr, "t12-mutate:", err)
		return 1
	}
	if len(zero) > 0 {
		fmt.Fprintf(stdout, "FAIL: %d of %d new tests kill no mutant:\n", len(zero), added)
		for _, t := range zero {
			fmt.Fprintf(stdout, "  %s\n", t.ID)
		}
		fmt.Fprintln(stdout, "A test that no mutation of the production code can fail pins nothing: make it assert the behaviour, or drop it.")
		return 1
	}
	fmt.Fprintf(stdout, "ok: all %d new tests kill a mutant\n", added)
	return 0
}
