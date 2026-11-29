// Package delivery holds the delivery adapters: GitHub, GitLab and Bitbucket create a
// pull or merge request for a run's factory branch and never merge; Asana marks the
// task complete. Each reads the remote first, creates only when nothing exists, and reads
// the result back before it says `confirmed`.
//
// An adapter exits 0 when it wrote a report, whatever the outcome; 1 when a run record is
// missing or has no staged candidate; 2 for a usage error, a missing token or no target.
//
// GitHub, GitLab and Bitbucket share one flow (forge.deliver); a forge is the table of
// what differs: URLs, the shape of the answers, how a head hash is compared.
package delivery

import (
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// Main runs one delivery adapter (github, gitlab, bitbucket, asana). args start with the
// subcommand (create-pr, create-mr, complete).
func Main(adapter string, args []string, env common.Env) int {
	switch adapter {
	case "github":
		return github.main(args, env)
	case "gitlab":
		return gitlab.main(args, env)
	case "bitbucket":
		return bitbucket.main(args, env)
	case "asana":
		return asanaMain(args, env)
	}
	env.Errorf("error: unknown delivery adapter %q", adapter)
	return 2
}

// flags are the command line of every delivery command.
type flags struct {
	home, taskID, out string
	rec               record.Home // the state home --home names, with its database
	target            string
	apiBase           string
	timeout           int
	title, body       *string
}

// flagSet describes the optional flags a command takes besides --home, --task-id, --out
// and --timeout.
type flagSet struct {
	adapter, command string
	targetFlag       string
	targetHelp       string
	apiBase          string // the default of --api-base; "" means the command has no such flag
	changeText       bool   // --title and --body
}

// parse reads the command line. ok is false when the command line is wrong or asks for help;
// code is then the exit status (2 for a usage error, as argparse).
func (s flagSet) parse(env common.Env, args []string) (f flags, code int, ok bool) {
	if len(args) == 0 || args[0] != s.command {
		env.Errorf("usage: t12-adapter %s %s --home DIR --task-id ID --out FILE [...]", s.adapter, s.command)
		return f, 2, false
	}
	fs := flag.NewFlagSet(s.adapter+" "+s.command, flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	fs.StringVar(&f.home, "home", "", "state home")
	fs.StringVar(&f.taskID, "task-id", "", "task id")
	fs.StringVar(&f.out, "out", "", "report file")
	fs.StringVar(&f.target, s.targetFlag, "", s.targetHelp)
	fs.IntVar(&f.timeout, "timeout", 10, "seconds per HTTP call")
	if s.apiBase != "" {
		fs.StringVar(&f.apiBase, "api-base", s.apiBase, "API base URL")
	}
	if s.changeText {
		fs.Func("title", "change request title", func(v string) error { f.title = &v; return nil })
		fs.Func("body", "change request body", func(v string) error { f.body = &v; return nil })
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return f, 0, false
		}
		return f, 2, false
	}
	seen := map[string]bool{}
	fs.Visit(func(fl *flag.Flag) { seen[fl.Name] = true })
	for _, name := range []string{"home", "task-id", "out"} {
		if !seen[name] {
			env.Errorf("error: the following arguments are required: --%s", name)
			return f, 2, false
		}
	}
	if fs.NArg() > 0 {
		env.Errorf("error: unrecognized arguments: %s", strings.Join(fs.Args(), " "))
		return f, 2, false
	}
	rec, err := env.Home(f.home)
	if err != nil {
		env.Errorf("error: %v", err)
		return f, 1, false
	}
	f.rec = rec
	return f, 0, true
}

func (f flags) callTimeout() time.Duration { return time.Duration(f.timeout) * time.Second }

// finish writes the report and says what it holds.
func finish(env common.Env, adapter, out string, data common.Report) int {
	if err := common.WriteReport(out, data); err != nil {
		env.Errorf("error: cannot write the report %s: %v", out, err)
		return 1
	}
	line := adapter + " " + data.Outcome
	if data.Ref != nil && *data.Ref != "" {
		line += " ref=" + *data.Ref
	}
	env.Printf("%s", line)
	env.Printf("report: %s", out)
	return 0
}

// quote is Python's urllib.parse.quote: every byte but letters, digits, `_.-~` and the bytes
// of safe becomes %XX.
func quote(s, safe string) string {
	var b strings.Builder
	for i := range len(s) {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '_', c == '.', c == '-', c == '~', strings.IndexByte(safe, c) >= 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// repr is Python's repr() of a value read from JSON: a string in quotes, anything else as
// str() writes it.
func repr(v any) string {
	if s, ok := v.(string); ok {
		return common.PyRepr(s)
	}
	return common.Text(v)
}

// runString is a text field every run record has.
func runString(run map[string]any, key string) (string, error) {
	s, ok := run[key].(string)
	if !ok {
		return "", common.Die("error: the run record has no %s", key)
	}
	return s, nil
}

// text is a task field that names the target: its text when set, "" when empty or absent.
func text(v any) string {
	if !common.Truthy(v) {
		return ""
	}
	return common.Text(v)
}
