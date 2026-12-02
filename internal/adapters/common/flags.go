package common

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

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
	return 0, false
}
