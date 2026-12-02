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
	"embed"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/dbmigrate"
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

var migrations = dbmigrate.Set{FS: files, Package: "chatdb", Database: "chat database", Table: "chat_migrations", Lock: "t12-chat-migrate", Tag: "t12chat"}

// Latest is the newest migration number this binary knows.
func Latest() int { return migrations.Latest() }

// Version is the migration number the database is at (0 when it has none).
func (s *Store) Version(ctx context.Context) (int, error) { return migrations.Version(ctx, s.db) }

// Migrate creates or upgrades the chat schema and returns the migrations it applied. It is safe to run from several
// processes at once.
func (s *Store) Migrate(ctx context.Context) ([]int, error) { return migrations.Migrate(ctx, s.db) }
