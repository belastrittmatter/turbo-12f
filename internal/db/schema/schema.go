// Package schema is the factory's versioned Postgres schema: embedded .sql migrations applied idempotently,
// in order, inside one transaction guarded by an advisory lock, so any number of processes may call Migrate at
// startup and exactly one of them applies what is missing.
package schema

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strconv"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

//go:embed migrations/*.sql
var files embed.FS

// Migration is one numbered .sql file.
type Migration struct {
	Version  int
	Name     string
	SQL      string
	Checksum string
}

var fileName = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

// All returns the embedded migrations in version order. A gap or a repeated version is an error.
func All() ([]Migration, error) {
	return load(files, "migrations")
}

func load(fsys fs.FS, dir string) ([]Migration, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, err
	}
	var out []Migration
	for _, e := range entries {
		m := fileName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("schema: migration file %q is not NNNN_name.sql", e.Name())
		}
		raw, err := fs.ReadFile(fsys, path.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		v, _ := strconv.Atoi(m[1])
		sum := sha256.Sum256(raw)
		out = append(out, Migration{Version: v, Name: m[2], SQL: string(raw), Checksum: hex.EncodeToString(sum[:])})
	}
	slices.SortFunc(out, func(a, b Migration) int { return a.Version - b.Version })
	for i, m := range out {
		if m.Version != i+1 {
			return nil, fmt.Errorf("schema: migrations must be numbered 0001.. without gaps; found %04d at position %d", m.Version, i+1)
		}
	}
	return out, nil
}

// Latest is the version a fully migrated database is at.
func Latest() int {
	all, err := All()
	if err != nil || len(all) == 0 {
		return 0
	}
	return all[len(all)-1].Version
}

// Open opens the database named by DATABASE_URL and brings its schema up to date. A missing DATABASE_URL is
// db.ErrNoDatabaseURL: there is no local fallback, so a process that cannot reach Neon stops here.
func Open(ctx context.Context) (*db.Client, error) {
	c, err := db.FromEnv()
	if err != nil {
		return nil, err
	}
	if _, err := Migrate(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

// Migrate applies every migration c's database is missing and returns the versions it applied (none when the
// database is current). It is safe to call concurrently from many processes.
func Migrate(ctx context.Context, c *db.Client) ([]int, error) {
	all, err := All()
	if err != nil {
		return nil, err
	}
	return apply(ctx, c, all)
}

func apply(ctx context.Context, c *db.Client, all []Migration) ([]int, error) {
	current, err := applied(ctx, c)
	if err != nil {
		return nil, err
	}
	if pending := check(all, current); len(pending) == 0 {
		return nil, nil
	}
	if err := verify(all, current); err != nil {
		return nil, err
	}
	// One transaction: take the lock, make sure the ledger exists, then one guarded DO block per migration.
	// A process that waited on the lock finds the ledger rows the winner committed and every block is a no-op.
	stmts := []db.Stmt{
		db.S(`SELECT pg_advisory_xact_lock(hashtextextended('t12-migrate:' || current_schema(), 0))`),
		db.S(`CREATE TABLE IF NOT EXISTS schema_migrations (
			version int PRIMARY KEY, name text NOT NULL, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`),
	}
	const versions = `SELECT version FROM schema_migrations ORDER BY version`
	stmts = append(stmts, db.S(versions)) // what is applied once we hold the lock, not what we saw before waiting for it
	for _, m := range all {
		stmts = append(stmts, db.S(guard(m)))
	}
	stmts = append(stmts, db.S(versions))
	res, err := c.BatchWith(ctx, db.BatchOptions{Isolation: "ReadCommitted"}, stmts...)
	if err != nil {
		return nil, fmt.Errorf("schema: migrate: %w", err)
	}
	versionsOf := func(r *db.Result) ([]int, error) {
		return db.Collect(r, func(r db.Row) (int, error) {
			var v int
			return v, r.Scan(&v)
		})
	}
	before, err := versionsOf(res[2])
	if err != nil {
		return nil, err
	}
	after, err := versionsOf(res[len(res)-1])
	if err != nil {
		return nil, err
	}
	var did []int
	for _, v := range after {
		if !slices.Contains(before, v) {
			did = append(did, v)
		}
	}
	return did, nil
}

// guard wraps a migration so it runs only if its version is not yet recorded, and records it in the same block.
func guard(m Migration) string {
	return fmt.Sprintf(`DO $t12mig$
BEGIN
  IF EXISTS (SELECT 1 FROM schema_migrations WHERE version = %[1]d AND checksum <> '%[3]s') THEN
    RAISE EXCEPTION 'migration %[1]d (%[2]s) was edited after it was applied; add a new migration instead';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM schema_migrations WHERE version = %[1]d) THEN
%[4]s
    INSERT INTO schema_migrations (version, name, checksum) VALUES (%[1]d, '%[2]s', '%[3]s');
  END IF;
END
$t12mig$`, m.Version, m.Name, m.Checksum, m.SQL)
}

// applied reads the ledger; a database that has none yet is current at nothing.
func applied(ctx context.Context, c *db.Client) (map[int]string, error) {
	res, err := c.Query(ctx, `SELECT version, checksum FROM schema_migrations`)
	if err != nil {
		var de *db.Error
		if errors.As(err, &de) && de.Code == "42P01" {
			return map[int]string{}, nil
		}
		return nil, err
	}
	out := make(map[int]string, res.Len())
	for i := range res.Len() {
		var v int
		var sum string
		if err := res.Row(i).Scan(&v, &sum); err != nil {
			return nil, err
		}
		out[v] = sum
	}
	return out, nil
}

func check(all []Migration, current map[int]string) []int {
	var pending []int
	for _, m := range all {
		if sum, ok := current[m.Version]; !ok || sum != m.Checksum {
			pending = append(pending, m.Version)
		}
	}
	return pending
}

// verify refuses a database whose recorded migrations disagree with this binary: a version this binary does not
// know (a newer factory migrated it) or a file edited after it was applied.
func verify(all []Migration, current map[int]string) error {
	known := make(map[int]string, len(all))
	for _, m := range all {
		known[m.Version] = m.Checksum
	}
	for v, sum := range current {
		want, ok := known[v]
		switch {
		case !ok:
			return fmt.Errorf("schema: the database is at migration %04d, newer than this binary (%04d); upgrade t12", v, Latest())
		case want != sum:
			return fmt.Errorf("schema: migration %04d was edited after it was applied; add a new migration instead", v)
		}
	}
	return nil
}
