package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

func init() {
	commands["db-usage"] = command{"", cmdDBUsage}
}

func cmdDBUsage(e env, set *flag.FlagSet, args []string) error {
	if err := parse(set, args); err != nil {
		return err
	}
	if e.DB == nil {
		return errors.New("db-usage needs DATABASE_URL")
	}
	var api *db.NeonAPI
	if a, ok := db.NeonAPIFromEnv(); ok {
		api = &a
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	t, ok, err := db.MonthlyTransfer(ctx, e.DB, time.Now(), api)
	if err != nil {
		return err
	}
	fmt.Fprint(e.stdout, transferReport(t, ok, api != nil, os.Getenv("GITHUB_ACTIONS") == "true"))
	return nil
}

func transferReport(t db.Transfer, known, haveKey, annotate bool) string {
	gb := func(n int64) string { return fmt.Sprintf("%.2f GB", float64(n)/1e9) }
	if !known {
		return "Database transfer this month: not known yet (nothing measured, and no Neon figure).\n" + transferHints(t, haveKey)
	}
	by := "as the factory measured it"
	if t.Source == db.TransferFromNeon {
		by = "as Neon reports it"
	}
	line := fmt.Sprintf("Database transfer this month: %s of %s (%.0f%%), %s.", gb(t.MonthBytes), gb(t.LimitBytes), 100*t.Fraction(), by)
	out := line + "\n"
	if annotate {
		switch t.Level() {
		case db.TransferWarn:
			out += fmt.Sprintf("::warning title=Neon transfer at %.0f%% of the free plan::%s Past 100%% the database stops answering until the month resets. See scripts/db-cutover.sh.\n", 100*t.Fraction(), line)
		case db.TransferCritical:
			out += fmt.Sprintf("::error title=Neon transfer at %.0f%% of the free plan::%s Move to a fresh database now: scripts/db-cutover.sh.\n", 100*t.Fraction(), line)
		}
	}
	return out + transferHints(t, haveKey)
}

func transferHints(t db.Transfer, haveKey bool) string {
	switch {
	case t.APIError != "":
		return "Neon's own figure was not available (" + t.APIError + "); this is the factory's count.\n"
	case !haveKey && t.Source != db.TransferFromNeon:
		return "Set NEON_API_KEY and NEON_PROJECT_ID to read Neon's own figure; this count misses traffic from outside the factory.\n"
	}
	return ""
}
