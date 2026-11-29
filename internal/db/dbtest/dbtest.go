// Package dbtest gives a test its own Postgres schema on the test database, migrated and dropped with the
// test, so tests never touch each other's rows nor the real database.
//
// It needs T12_TEST_DATABASE_URL (database t12_test on the Neon instance) and skips the test with a clear
// message when it is unset. It refuses a URL whose database is not named like a test database.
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
	c, err := db.New(db.Config{URL: raw})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// New returns a client scoped to a fresh schema with every migration applied. The schema is dropped when the
// test ends.
func New(t testing.TB) *db.Client {
	t.Helper()
	c := Scratch(t)
	if _, err := schema.Migrate(context.Background(), c); err != nil {
		t.Fatalf("migrate test schema: %v", err)
	}
	return c
}

// Scratch returns a client scoped to a fresh, empty schema (no migrations), dropped when the test ends.
func Scratch(t testing.TB) *db.Client {
	t.Helper()
	base := Base(t)
	var b [6]byte
	_, _ = rand.Read(b[:])
	name := "t_" + hex.EncodeToString(b[:])
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := base.Exec(ctx, `CREATE SCHEMA `+name); err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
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
