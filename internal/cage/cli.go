package cage

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const runUsage = "t12-cage --home H --task-id ID [--read PATH] [--write PATH] [--network] -- COMMAND [ARG...]"

// paths is a repeatable flag.
type paths []string

func (p *paths) String() string     { return strings.Join(*p, ",") }
func (p *paths) Set(v string) error { *p = append(*p, v); return nil }

// parseError is a mistake in the command line: exit 2, as argparse does.
type parseError string

func (e parseError) Error() string { return string(e) }

func parse(set *flag.FlagSet, args []string, required ...string) error {
	set.SetOutput(io.Discard)
	if err := set.Parse(args); err != nil {
		return parseError(err.Error())
	}
	if set.NArg() > 0 {
		return parseError("unrecognized arguments: " + strings.Join(set.Args(), " "))
	}
	seen := map[string]bool{}
	set.Visit(func(f *flag.Flag) { seen[f.Name] = true })
	var missing []string
	for _, name := range required {
		if !seen[name] {
			missing = append(missing, "--"+name)
		}
	}
	if len(missing) > 0 {
		return parseError("the following arguments are required: " + strings.Join(missing, ", "))
	}
	return nil
}

// Main is t12-cage: `t12-cage [flags] -- COMMAND...` runs a command in the
// run's cage, `t12-cage commit` commits its edits from outside. It returns the
// exit code.
func Main(args []string, stdout, stderr io.Writer, d Deps) int {
	code, err := dispatch(args, stdout, d)
	var usage parseError
	switch {
	case errors.As(err, &usage):
		prog := "t12-cage"
		if len(args) > 0 && args[0] == "commit" {
			prog = "t12-cage commit"
		}
		fmt.Fprintf(stderr, "usage: %s\n%s: error: %s\n", runUsage, prog, usage)
		return 2
	case err != nil:
		fmt.Fprintf(stderr, "t12-cage: %v\n", err)
		return 1
	}
	return code
}

func dispatch(args []string, stdout io.Writer, d Deps) (int, error) {
	if len(args) > 0 && args[0] == "commit" {
		set := flag.NewFlagSet("t12-cage commit", flag.ContinueOnError)
		homeDir := set.String("home", "", "")
		taskID := set.String("task-id", "", "")
		message := set.String("message", "", "")
		if err := parse(set, args[1:], "home", "task-id", "message"); err != nil {
			return 0, err
		}
		home, err := openHome(*homeDir, d)
		if err != nil {
			return 0, err
		}
		return 0, model.WithRunLock(home, *taskID, func() error {
			return Commit(home, *taskID, *message, d.Git, stdout)
		})
	}
	flags := args
	var command []string
	if i := slices.Index(args, "--"); i >= 0 {
		flags, command = args[:i], args[i+1:]
	}
	set := flag.NewFlagSet("t12-cage", flag.ContinueOnError)
	homeDir := set.String("home", "", "")
	taskID := set.String("task-id", "", "")
	var read, write paths
	set.Var(&read, "read", "")
	set.Var(&write, "write", "")
	network := set.Bool("network", false, "")
	if err := parse(set, flags, "home", "task-id"); err != nil {
		return 0, err
	}
	if len(command) == 0 {
		return 0, parseError("no command given after --")
	}
	home, err := openHome(*homeDir, d)
	if err != nil {
		return 0, err
	}
	return Run(Request{Home: home, TaskID: *taskID, Argv: command, Read: read, Write: write, Network: *network}, d)
}

// openHome binds the database and the state home's scratch directory, with symlinks resolved, after refusing a
// t12-cage that runs from inside it.
func openHome(dir string, d Deps) (record.Home, error) {
	real, _ := realPath(filepath.Clean(dir))
	if err := CheckInstall(d.Exe, real); err != nil {
		return record.Home{}, err
	}
	client := d.DB
	if client == nil {
		var err error
		if client, err = schema.Open(context.Background()); err != nil {
			return record.Home{}, err
		}
	}
	return record.Open(client, real)
}
