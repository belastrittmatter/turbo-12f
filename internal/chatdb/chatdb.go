// Package chatdb keeps the conversation chat in a Neon database of its own.
//
// The factory's events stay in the factory database; the transcript a person reads and writes (their messages, the
// factory's replies and questions) is copied here, and a message typed while the factory database is down or over its
// quota is stored here first and handed to the factory when it answers again. With T12_CHAT_DATABASE_URL unset there
// is no Store (Open returns nil) and every caller keeps using the factory database as before.
//
// It talks to Neon through internal/db, the same zero-dependency HTTP client the factory uses, and has its own
// migrations (migrations/, tracked in chat_migrations) so the two schemas never share a version number.
package chatdb

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// EnvURL is the pooled connection string of the chat database. The Neon HTTP API needs no unpooled one.
const EnvURL = "T12_CHAT_DATABASE_URL"

// EnvSchema scopes the chat tables to one Postgres schema; empty is the default (public) schema. It is meant for
// the case where one database holds both, and for tests.
const EnvSchema = "T12_CHAT_DB_SCHEMA"

//go:embed migrations/*.sql
var files embed.FS

// Store is the chat database. A nil *Store means the chat database is not configured.
type Store struct {
	db *db.Client

	mu       sync.Mutex
	migrated bool
}

// New wraps an already open client, for tests and for callers that scope it to a schema themselves.
func New(c *db.Client) *Store { return &Store{db: c} }

// Open reads T12_CHAT_DATABASE_URL. It returns nil, nil when it is unset and never touches the network: the schema is
// created by the first call that needs it (and by `t12 db migrate`).
func Open(getenv func(string) string) (*Store, error) {
	url := strings.TrimSpace(getenv(EnvURL))
	if url == "" {
		return nil, nil
	}
	endpoint, err := db.EndpointFromEnv()
	if err != nil {
		return nil, err
	}
	c, err := db.New(db.Config{URL: url, Endpoint: endpoint, Schema: strings.TrimSpace(getenv(EnvSchema))})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", EnvURL, err)
	}
	return New(c), nil
}

// DB is the underlying client.
func (s *Store) DB() *db.Client { return s.db }

// Down reports whether err says the database behind the call cannot be used right now: unreachable, failing, or over
// its quota. It is how callers tell "keep the message and retry" from "this message is wrong".
func Down(err error) bool {
	return err != nil && (errors.Is(err, db.ErrQuota) || errors.Is(err, db.ErrTransient))
}

func (s *Store) ready(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.migrated {
		return nil
	}
	if _, err := s.Migrate(ctx); err != nil {
		return err
	}
	s.migrated = true
	return nil
}

type migration struct {
	version  int
	name     string
	sql      string
	checksum string
}

var fileName = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

func migrations() ([]migration, error) {
	entries, err := fs.ReadDir(files, "migrations")
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, e := range entries {
		m := fileName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("chatdb: migration file %q is not NNNN_name.sql", e.Name())
		}
		raw, err := fs.ReadFile(files, "migrations/"+e.Name())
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
			return nil, fmt.Errorf("chatdb: migrations must be numbered 0001.. without gaps; found %04d at position %d", m.version, i+1)
		}
	}
	return out, nil
}

// Latest is the newest migration number this binary knows.
func Latest() int {
	all, err := migrations()
	if err != nil || len(all) == 0 {
		return 0
	}
	return all[len(all)-1].version
}

// Version is the migration number the database is at (0 when it has none).
func (s *Store) Version(ctx context.Context) (int, error) {
	cur, err := s.applied(ctx)
	if err != nil {
		return 0, err
	}
	v := 0
	for n := range cur {
		v = max(v, n)
	}
	return v, nil
}

func (s *Store) applied(ctx context.Context) (map[int]string, error) {
	res, err := s.db.Query(ctx, `SELECT version, checksum FROM chat_migrations`)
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

// Migrate creates or upgrades the chat schema and returns the migrations it applied. It is safe to run from several
// processes at once.
func (s *Store) Migrate(ctx context.Context) ([]int, error) {
	all, err := migrations()
	if err != nil {
		return nil, err
	}
	current, err := s.applied(ctx)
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
			return nil, fmt.Errorf("chatdb: the chat database is at migration %04d, newer than this binary (%04d); upgrade t12", v, Latest())
		case want != sum:
			return nil, fmt.Errorf("chatdb: migration %04d was edited after it was applied; add a new migration instead", v)
		}
	}
	if len(current) == len(all) {
		return nil, nil
	}
	stmts := []db.Stmt{
		db.S(`SELECT pg_advisory_xact_lock(hashtextextended('t12-chat-migrate:' || current_schema(), 0))`),
		db.S(`CREATE TABLE IF NOT EXISTS chat_migrations (
			version int PRIMARY KEY, name text NOT NULL, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`),
	}
	const versions = `SELECT version FROM chat_migrations ORDER BY version`
	stmts = append(stmts, db.S(versions))
	for _, m := range all {
		stmts = append(stmts, db.S(fmt.Sprintf(`DO $t12chat$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM chat_migrations WHERE version = %[1]d) THEN
%[3]s
    INSERT INTO chat_migrations (version, name, checksum) VALUES (%[1]d, '%[2]s', '%[4]s');
  END IF;
END
$t12chat$`, m.version, m.name, m.sql, m.checksum)))
	}
	stmts = append(stmts, db.S(versions))
	res, err := s.db.BatchWith(ctx, db.BatchOptions{Isolation: "ReadCommitted"}, stmts...)
	if err != nil {
		return nil, fmt.Errorf("chatdb: migrate: %w", err)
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
