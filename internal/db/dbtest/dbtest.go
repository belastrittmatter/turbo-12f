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

const EnvURL = "T12_TEST_DATABASE_URL"

func URL() string { return strings.TrimSpace(os.Getenv(EnvURL)) }

var ambientProdURL = strings.TrimSpace(os.Getenv(db.EnvURL))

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

func New(t testing.TB) *db.Client {
	t.Helper()
	c := Scratch(t)
	setup <- struct{}{}
	defer func() { <-setup }()
	migrate(t, c)
	return c
}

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
