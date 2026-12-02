// Package feedbackdb keeps what people report from the factory's Feedback button in a Neon database of its own, the
// way chatdb keeps the conversation chat, so a report about a broken factory survives the factory database being down.
//
// With T12_FEEDBACK_DATABASE_URL unset, Open hands back a Store on the factory database instead (the feedback tables
// are created there by the first call that needs them), so local runs and tests need no second database. Pictures go
// to the R2 bucket as feedback/<sha256> when T12_R2_* is set, else into the feedback database.
//
// Migrations have their own directory and table (feedback_migrations), applied by internal/dbmigrate.
package feedbackdb

import (
	"context"
	"embed"
	"fmt"
	"strings"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/dbmigrate"
)

// EnvURL is the pooled connection string of the feedback database.
const EnvURL = "T12_FEEDBACK_DATABASE_URL"

// EnvSchema scopes the feedback tables to one Postgres schema; empty is the default (public) schema.
const EnvSchema = "T12_FEEDBACK_DB_SCHEMA"

//go:embed migrations/*.sql
var files embed.FS

var migrations = dbmigrate.Set{FS: files, Package: "feedbackdb", Database: "feedback database", Table: "feedback_migrations", Lock: "t12-feedback-migrate", Tag: "t12feedback"}

// Store is the feedback database. A nil *Store means there is nowhere to keep feedback.
type Store struct {
	db       *db.Client
	objects  db.ObjectStore
	separate bool

	mu       sync.Mutex
	migrated bool
}

// New wraps an open client. objects, when set, takes the pictures (key feedback/<sha256>); nil keeps them in the
// client's database.
func New(c *db.Client, objects db.ObjectStore) *Store { return &Store{db: c, objects: objects} }

// Configured reports whether getenv names a feedback database of its own.
func Configured(getenv func(string) string) bool { return strings.TrimSpace(getenv(EnvURL)) != "" }

// Open is the store of the feedback database named by T12_FEEDBACK_DATABASE_URL, or, when that is unset, of factory
// (nil when there is none either). It never touches the network: the schema is created by the first call that needs it
// (and by `t12 db migrate`).
func Open(getenv func(string) string, factory *db.Client) (*Store, error) {
	objects, err := db.ObjectsFromEnv()
	if err != nil {
		return nil, err
	}
	url := strings.TrimSpace(getenv(EnvURL))
	if url == "" {
		if factory == nil {
			return nil, nil
		}
		return New(factory, objects), nil
	}
	endpoint, err := db.EndpointFromEnv()
	if err != nil {
		return nil, err
	}
	c, err := db.New(db.Config{URL: url, Endpoint: endpoint, Schema: strings.TrimSpace(getenv(EnvSchema))})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", EnvURL, err)
	}
	st := New(c, objects)
	st.separate = true
	return st, nil
}

// Separate reports whether the store is a database of its own (T12_FEEDBACK_DATABASE_URL), one that keeps working
// while the factory database does not.
func (s *Store) Separate() bool { return s != nil && s.separate }

// DB is the underlying client.
func (s *Store) DB() *db.Client { return s.db }

// Latest is the newest migration number this binary knows.
func Latest() int { return migrations.Latest() }

// Version is the migration number the database is at (0 when it has none).
func (s *Store) Version(ctx context.Context) (int, error) { return migrations.Version(ctx, s.db) }

// Migrate creates or upgrades the feedback schema and returns the migrations it applied. It is safe to run from
// several processes at once.
func (s *Store) Migrate(ctx context.Context) ([]int, error) { return migrations.Migrate(ctx, s.db) }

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
