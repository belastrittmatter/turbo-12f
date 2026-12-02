package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	// Every store registers its import step from its own package; these are the ones the CLI does not link otherwise.
	_ "github.com/huyle-gradion/turbo-12f/internal/cloud/cloudstate"
	_ "github.com/huyle-gradion/turbo-12f/internal/contextcreator/ccstate"
	_ "github.com/huyle-gradion/turbo-12f/internal/observer"
	_ "github.com/huyle-gradion/turbo-12f/internal/uistate"
)

func init() {
	commands["db"] = command{"migrate | status | compact [--batch N] [--vacuum-every N] [--full] | move-blobs | import --home DIR [--dry-run] [--only STEP,STEP]", cmdDB}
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
	batch := set.Int("batch", 8, "compact: chunks rewritten per transaction")
	vacuumEvery := set.Int("vacuum-every", 10, "compact: VACUUM blob_chunks after this many batches, so freed space is reused (0 = only at the end)")
	full := set.Bool("full", false, "compact: finish with VACUUM (FULL), which returns space to Neon but locks blob_chunks while it runs")
	if verb == "import" {
		// the import reads a state home, so a home in an older layout is upgraded first; the other verbs never touch one
		if err := parse(set, args[1:]); err != nil {
			return err
		}
	} else if err := set.Parse(args[1:]); err != nil {
		return errUsage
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
	case "compact":
		c, err := schema.Open(ctx)
		if err != nil {
			return err
		}
		mib := func(n int64) string { return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20)) }
		st, err := c.CompactBlobs(ctx, db.CompactOptions{Chunks: *batch, VacuumEvery: *vacuumEvery, Full: *full, Progress: func(s db.CompactStats) {
			fmt.Fprintf(e.stdout, "  %d chunks looked at, %d compressed, raw %s\n", s.Chunks, s.Compressed, mib(s.RawBytes))
		}})
		fmt.Fprintf(e.stdout, "db: compact: %d chunks looked at, %d rewritten as gzip, %d left raw (gzip saved too little)\n", st.Chunks, st.Compressed, st.Incompress)
		if err != nil {
			fmt.Fprintf(e.stderr, "t12: compaction stopped: %v\nRun it again; it continues where it stopped.\n", err)
			return errFailed
		}
		fmt.Fprintf(e.stdout, "db: blob_chunks data %s -> %s; table on disk %s -> %s\n", mib(st.StoredBefore), mib(st.StoredAfter), mib(st.DiskBefore), mib(st.DiskAfter))
		if st.VacuumErr != nil {
			fmt.Fprintf(e.stderr, "t12: VACUUM failed (%v): run `VACUUM blob_chunks` yourself, Neon only reclaims space after it\n", st.VacuumErr)
		} else {
			fmt.Fprintf(e.stdout, "db: VACUUM ran %d time(s)\n", st.Vacuumed)
		}
		return nil
	case "move-blobs":
		c, err := schema.Open(ctx)
		if err != nil {
			return err
		}
		moved, size, err := c.MoveBlobs(ctx, func(moved int, size int64) {
			fmt.Fprintf(e.stdout, "  %d blobs moved, %.1f MiB\n", moved, float64(size)/(1<<20))
		})
		fmt.Fprintf(e.stdout, "db: move-blobs: %d blobs (%.1f MiB) moved to the bucket\n", moved, float64(size)/(1<<20))
		if err != nil {
			fmt.Fprintf(e.stderr, "t12: moving blobs stopped: %v\nRun it again; it continues where it stopped.\n", err)
			return errFailed
		}
		return nil
	case "import":
		dir, err := record.ResolveHome(*home)
		if err != nil {
			return err
		}
		if dir, err = filepath.Abs(dir); err != nil {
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
