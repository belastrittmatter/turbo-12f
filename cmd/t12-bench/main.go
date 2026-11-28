package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/bencheval"
	"github.com/huyle-gradion/turbo-12f/internal/envfile"
)

const usage = "usage: t12-bench {grade|tokens|summarize} ...\n"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	var err error
	switch args[0] {
	case "grade":
		err = cmdGrade(args[1:], stdout, stderr)
	case "tokens":
		err = cmdTokens(args[1:], stdout, stderr)
	case "summarize":
		err = cmdSummarize(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown subcommand %q\n%s", args[0], usage)
		return 2
	}
	if err == nil {
		return 0
	}
	if errors.Is(err, flag.ErrHelp) || errors.Is(err, errUsage) {
		return 2
	}
	fmt.Fprintln(stderr, err)
	return 1
}

var errUsage = errors.New("usage")

func parseFlags(set *flag.FlagSet, args []string, required ...string) error {
	if err := set.Parse(args); err != nil {
		return errUsage
	}
	if set.NArg() > 0 {
		fmt.Fprintf(set.Output(), "unexpected arguments: %s\n", strings.Join(set.Args(), " "))
		set.Usage()
		return errUsage
	}
	for _, name := range required {
		if strings.TrimSpace(set.Lookup(name).Value.String()) == "" {
			fmt.Fprintf(set.Output(), "t12-bench: --%s is required\n", name)
			set.Usage()
			return errUsage
		}
	}
	return nil
}

func cmdGrade(args []string, stdout, stderr io.Writer) error {
	set := flag.NewFlagSet("t12-bench grade", flag.ContinueOnError)
	set.SetOutput(stderr)
	home := set.String("home", "", "state home directory")
	req := set.String("request", "", "request id")
	repo := set.String("repo", "", "product repository directory")
	check := set.String("check", "", "executable hidden check script path")
	mainSHA := set.String("main-sha", "", "expected refs/heads/main SHA")
	set.Usage = func() {
		fmt.Fprintln(stderr, "usage: t12-bench grade --home DIR --request ID --repo DIR --check PATH [--main-sha SHA]")
	}
	if err := parseFlags(set, args, "home", "request", "repo", "check"); err != nil {
		return err
	}
	if err := envfile.Load(envfile.Path()); err != nil {
		return err
	}
	res, err := bencheval.Grade(bencheval.GradeSpec{
		HomeDir:    *home,
		Request:    *req,
		RepoDir:    *repo,
		MainSHA:    *mainSHA,
		ScriptPath: *check,
	})
	if err != nil {
		if res.Failure != "" {
			return errors.New(res.Failure)
		}
		return err
	}
	short := res.Commit
	if len(short) > 12 {
		short = short[:12]
	}
	fmt.Fprintf(stdout, "hidden check passed (%s %s)\n", res.Branch, short)
	return nil
}

func cmdTokens(args []string, stdout, stderr io.Writer) error {
	set := flag.NewFlagSet("t12-bench tokens", flag.ContinueOnError)
	set.SetOutput(stderr)
	events := set.String("events", "", "path to request events.jsonl")
	set.Usage = func() {
		fmt.Fprintln(stderr, "usage: t12-bench tokens --events PATH")
	}
	if err := parseFlags(set, args, "events"); err != nil {
		return err
	}
	n, err := bencheval.SumRequestTokens(*events)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%d\n", n)
	return nil
}

func cmdSummarize(args []string, stdout, stderr io.Writer) error {
	set := flag.NewFlagSet("t12-bench summarize", flag.ContinueOnError)
	set.SetOutput(stderr)
	logPath := set.String("log", "", "path to baseline log")
	k := set.Int("k", 0, "k for pass@k and pass^k (default per-task trials)")
	set.Usage = func() {
		fmt.Fprintln(stderr, "usage: t12-bench summarize --log PATH [--k N]")
	}
	if err := parseFlags(set, args, "log"); err != nil {
		return err
	}
	if *k < 0 {
		return fmt.Errorf("--k must be >= 0, got %d (%w)", *k, errUsage)
	}
	f, err := os.Open(*logPath)
	if err != nil {
		return err
	}
	defer f.Close()
	runs, err := bencheval.ParseBaselineLog(f)
	if err != nil {
		return err
	}
	fmt.Fprint(stdout, bencheval.FormatSummary(bencheval.SummarizeK(runs, *k)))
	return nil
}
