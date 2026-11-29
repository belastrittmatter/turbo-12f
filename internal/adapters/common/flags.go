package common

import (
	"errors"
	"flag"
	"fmt"
	"github.com/huyle-gradion/turbo-12f/internal/migrate"
	"io"
	"strings"
)

// ParseFlags parses args the way argparse does for the host programs: an unknown flag, a
// stray word or a missing required flag prints a usage line and `prog: error: ...` on stderr
// and stops with exit status 2. When done is true the caller returns code at once.
func ParseFlags(prog string, set *flag.FlagSet, args []string, stderr io.Writer, required ...string) (code int, done bool) {
	set.SetOutput(io.Discard)
	err := set.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintf(stderr, "usage: %s [flags]\n", prog)
		return 0, true
	}
	if err == nil && set.NArg() > 0 {
		err = fmt.Errorf("unrecognized arguments: %s", strings.Join(set.Args(), " "))
	}
	if err == nil {
		seen := map[string]bool{}
		set.Visit(func(f *flag.Flag) { seen[f.Name] = true })
		var missing []string
		for _, name := range required {
			if !seen[name] {
				missing = append(missing, "--"+name)
			}
		}
		if len(missing) > 0 {
			err = fmt.Errorf("the following arguments are required: %s", strings.Join(missing, ", "))
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "usage: %s [flags]\n%s: error: %v\n", prog, prog, err)
		return 2, true
	}
	if err := migrate.FromFlags(set); err != nil {
		fmt.Fprintf(stderr, "%s: error: %v\n", prog, err)
		return 1, true
	}
	return 0, false
}
