// Package dbmigrate applies the numbered SQL migrations of a small side database (chat, feedback) through internal/db.
//
// Each side database keeps its own migrations directory (NNNN_name.sql, numbered from 0001 without gaps), embedded in
// its package, and its own bookkeeping table, so its schema never shares a version number with the factory's. A
// migration runs once, inside one transaction guarded by an advisory lock, so several processes can migrate at once.
package dbmigrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// Set describes one side database's migrations. FS holds them under "migrations/".
type Set struct {
	FS fs.FS
	// Package prefixes error messages ("chatdb"); Database names the database in them ("chat database").
	Package, Database string
	// Table is the bookkeeping table ("chat_migrations"); Lock names the advisory lock ("t12-chat-migrate") and Tag the
	// dollar-quote tag of each migration block ("t12chat").
	Table, Lock, Tag string
}

type migration struct {
	version  int
	name     string
	sql      string
	checksum string
}

var fileName = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

func (s Set) migrations() ([]migration, error) {
	entries, err := fs.ReadDir(s.FS, "migrations")
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, e := range entries {
		m := fileName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("%s: migration file %q is not NNNN_name.sql", s.Package, e.Name())
		}
		raw, err := fs.ReadFile(s.FS, "migrations/"+e.Name())
		if err != nil {
			return nil, err
		}
		v, _ := strconv.Atoi(m[1])
		sum := sha256.Sum256(raw)
		out = append(out, migration{version: v, name: m[2], sql: string(raw), checksum: hex.EncodeToString(sum[:])})
	}
	slices.SortFunc(out, func(a, b migration) int { return a.version - b.version })
	for i, m := range out {
		if m.version != i+1 {
			return nil, fmt.Errorf("%s: migrations must be numbered 0001.. without gaps; found %04d at position %d", s.Package, m.version, i+1)
		}
	}
	return out, nil
}

// Latest is the newest migration number this binary knows.
func (s Set) Latest() int {
	all, err := s.migrations()
	if err != nil || len(all) == 0 {
		return 0
	}
	return all[len(all)-1].version
}

// Version is the migration number the database is at (0 when it has none).
func (s Set) Version(ctx context.Context, c *db.Client) (int, error) {
	cur, err := s.applied(ctx, c)
	if err != nil {
		return 0, err
	}
	v := 0
	for n := range cur {
		v = max(v, n)
	}
	return v, nil
}

func (s Set) applied(ctx context.Context, c *db.Client) (map[int]string, error) {
	res, err := c.Query(ctx, `SELECT version, checksum FROM `+s.Table)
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

// Migrate creates or upgrades the schema and returns the migrations it applied.
func (s Set) Migrate(ctx context.Context, c *db.Client) ([]int, error) {
	all, err := s.migrations()
	if err != nil {
		return nil, err
	}
	current, err := s.applied(ctx, c)
	if err != nil {
		return nil, err
	}
	known := make(map[int]string, len(all))
	for _, m := range all {
		known[m.version] = m.checksum
	}
	for v, sum := range current {
		switch want, ok := known[v]; {
		case !ok:
			return nil, fmt.Errorf("%s: the %s is at migration %04d, newer than this binary (%04d); upgrade t12", s.Package, s.Database, v, s.Latest())
		case want != sum:
			return nil, fmt.Errorf("%s: migration %04d was edited after it was applied; add a new migration instead", s.Package, v)
		}
	}
	if len(current) == len(all) {
		return nil, nil
	}
	stmts := []db.Stmt{
		db.S(`SELECT pg_advisory_xact_lock(hashtextextended('` + s.Lock + `:' || current_schema(), 0))`),
		db.S(`CREATE TABLE IF NOT EXISTS ` + s.Table + ` (
			version int PRIMARY KEY, name text NOT NULL, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`),
	}
	versions := `SELECT version FROM ` + s.Table + ` ORDER BY version`
	stmts = append(stmts, db.S(versions))
	for _, m := range all {
		stmts = append(stmts, db.S(fmt.Sprintf(`DO $%[5]s$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM %[6]s WHERE version = %[1]d) THEN
%[3]s
    INSERT INTO %[6]s (version, name, checksum) VALUES (%[1]d, '%[2]s', '%[4]s');
  END IF;
END
$%[5]s$`, m.version, m.name, m.sql, m.checksum, s.Tag, s.Table)))
	}
	stmts = append(stmts, db.S(versions))
	res, err := c.BatchWith(ctx, db.BatchOptions{Isolation: "ReadCommitted"}, stmts...)
	if err != nil {
		return nil, fmt.Errorf("%s: migrate: %w", s.Package, err)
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
