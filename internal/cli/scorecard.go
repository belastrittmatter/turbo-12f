package cli

import (
	"flag"
	"fmt"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func init() {
	commands["outcomes"] = command{"[--home DIR]", cmdOutcomes}
	commands["scorecard"] = command{"[--home DIR] [--days N] [--json]", cmdScorecard}
}

func cmdOutcomes(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	if err := parse(set, args); err != nil {
		return err
	}
	h, err := e.openHome(*home)
	if err != nil {
		return err
	}
	n, err := rollup.RecordOutcomes(h)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "recorded %d new decision outcome(s)\n", n)
	return nil
}

func cmdScorecard(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	days := set.Int("days", 30, "the window, in days")
	asJSON := set.Bool("json", false, "print JSON")
	if err := parse(set, args); err != nil {
		return err
	}
	h, err := e.openHome(*home)
	if err != nil {
		return err
	}
	sc, err := rollup.Score(h, time.Duration(*days)*24*time.Hour, time.Now())
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(e, sc)
	}
	fmt.Fprint(e.stdout, sc.Render())
	return nil
}
