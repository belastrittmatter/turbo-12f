// Package dbtest gives a test its own Postgres schema on the test database, migrated and dropped with the
// test, so tests never touch each other's rows nor the real database.
//
// It needs T12_TEST_DATABASE_URL (database t12_test: on Neon, or on the local Postgres behind cmd/t12-neon-local,
// started by scripts/test-db.sh, which also prints T12_DB_ENDPOINT) and skips the test with a clear message when it
// is unset. It refuses a URL whose database is not named like a test database and a URL that is DATABASE_URL: tests
// never use the production variable.
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
)

// EnvURL names the variable holding the test database's connection string.
const EnvURL = "T12_TEST_DATABASE_URL"

// URL returns the test connection string, or "" when it is not configured.
func URL() string { return strings.TrimSpace(os.Getenv(EnvURL)) }

// ambientProdURL is DATABASE_URL as the test process found it. Tests point DATABASE_URL at the test database for
// child processes (t.Setenv), so the guard below compares against the value from before any test ran.
var ambientProdURL = strings.TrimSpace(os.Getenv(db.EnvURL))

// Base returns an unscoped client on the test database, skipping the test when it is not configured.
func Base(t testing.TB) *db.Client {
	t.Helper()
	raw := URL()
	if raw == "" {
		t.Skipf("%s is not set: skipping the Neon database test (point it at database t12_test)", EnvURL)
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.Contains(strings.TrimPrefix(u.Path, "/"), "test") {
		t.Fatalf("%s must name a test database (…/t12_test), refusing to run", EnvURL)
	}
	if ambientProdURL != "" && ambientProdURL == raw {
		t.Fatalf("%s equals %s: tests must never run on the production database", EnvURL, db.EnvURL)
	}
	endpoint, err := db.EndpointFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	c, err := db.New(db.Config{URL: raw, Endpoint: endpoint})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// setup bounds how many schemas one test process creates and migrates at once. A migration is dozens of DDL
// statements; a few hundred parallel tests creating schemas together exhaust the small test compute's memory and
// its connection pool ("out of memory", "too many connection attempts"), so they take turns.
var setup = make(chan struct{}, 4)

// New returns a client scoped to a fresh schema with every migration applied. The schema is dropped when the
// test ends.
func New(t testing.TB) *db.Client {
	t.Helper()
	c := Scratch(t)
	setup <- struct{}{}
	defer func() { <-setup }()
	migrate(t, c)
	return c
}

// migrate applies every migration to the schema c is scoped to, trying again when the shared test database is too
// busy to answer (migrations are idempotent).
func migrate(t testing.TB, c *db.Client) {
	t.Helper()
	var err error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 500 * time.Millisecond)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		_, err = schema.Migrate(ctx, c)
		cancel()
		if err == nil {
			return
		}
	}
	t.Fatalf("migrate test schema: %v", err)
}

// Scratch returns a client scoped to a fresh, empty schema (no migrations), dropped when the test ends.
func Scratch(t testing.TB) *db.Client {
	t.Helper()
	base := Base(t)
	var b [6]byte
	_, _ = rand.Read(b[:])
	name := "t_" + hex.EncodeToString(b[:])
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	setup <- struct{}{}
	_, err := base.ExecIdem(ctx, `CREATE SCHEMA IF NOT EXISTS `+name)
	<-setup
	if err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if _, err := base.ExecIdem(ctx, `DROP SCHEMA IF EXISTS `+name+` CASCADE`); err != nil {
			t.Logf("drop test schema %s: %v", name, err)
		}
	})
	c, err := base.WithSchema(name)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
