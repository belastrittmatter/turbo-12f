package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func init() {
	commands["db"] = command{"migrate | status | import --home DIR [--dry-run] [--only STEP,STEP]", cmdDB}
}

// cmdDB manages the Neon database every other command depends on. DATABASE_URL is required.
func cmdDB(e env, set *flag.FlagSet, args []string) error {
	if len(args) == 0 {
		set.Usage()
		return errUsage
	}
	verb := args[0]
	home := set.String("home", "", "import: state home to read (default $T12_HOME or ~/t12/home)")
	dry := set.Bool("dry-run", false, "import: read and verify the home, write nothing")
	only := set.String("only", "", "import: run just these steps, comma separated")
	if err := parse(set, args[1:]); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	switch verb {
	case "migrate":
		c, err := db.FromEnv()
		if err != nil {
			return err
		}
		did, err := schema.Migrate(ctx, c)
		if err != nil {
			return err
		}
		if len(did) == 0 {
			fmt.Fprintf(e.stdout, "db: schema is current (version %d)\n", schema.Latest())
			return nil
		}
		fmt.Fprintf(e.stdout, "db: applied migrations %v; schema is at version %d\n", did, schema.Latest())
		return nil
	case "status":
		c, err := db.FromEnv()
		if err != nil {
			return err
		}
		res, err := c.Query(ctx, `SELECT max(version) FROM schema_migrations`)
		var at *int
		switch {
		case err == nil:
			_ = res.Row(0).Scan(&at)
		case !errors.Is(err, db.ErrNotFound) && !isMissingTable(err):
			return err
		}
		have := 0
		if at != nil {
			have = *at
		}
		fmt.Fprintf(e.stdout, "db: schema version %d of %d\n", have, schema.Latest())
		return nil
	case "import":
		dir, err := record.ResolveHome(*home)
		if err != nil {
			return err
		}
		if dir, err = absHome(dir); err != nil {
			return err
		}
		c, err := schema.Open(ctx)
		if err != nil {
			return err
		}
		opts := importer.Options{DryRun: *dry, Log: func(f string, a ...any) { fmt.Fprintf(e.stdout, f+"\n", a...) }}
		if *only != "" {
			opts.Only = strings.Split(*only, ",")
		}
		rep, err := importer.Run(ctx, c, dir, opts)
		if err != nil {
			return err
		}
		if rep.Failed() {
			fmt.Fprintln(e.stderr, "t12: some steps failed; fix the cause and run the import again, it is idempotent")
			return errFailed
		}
		if *dry {
			fmt.Fprintln(e.stdout, "db: dry run, nothing was written")
		}
		return nil
	}
	return usageError(set, "unknown db command %q", verb)
}

func isMissingTable(err error) bool {
	var de *db.Error
	return errors.As(err, &de) && de.Code == "42P01"
}
