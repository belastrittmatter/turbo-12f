package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// Keep owns schemas that must outlive the test that asks for them: a fixture built once and read by many tests
// (runnerfix.Shared) cannot sit in a schema that the first test's cleanup drops. The package's TestMain declares
// one Keep, hands its schemas out with New and drops them all with Drop after m.Run:
//
//	var schemas dbtest.Keep
//	func TestMain(m *testing.M) { code := m.Run(); schemas.Drop(); os.Exit(code) }
type Keep struct {
	mu    sync.Mutex
	base  *db.Client
	names []string
}

// New returns a client scoped to a fresh, migrated schema that lives until Drop. It skips the test when the
// test database is not configured; call it from the test, not from inside a sync.Once that other tests wait on.
func (k *Keep) New(t testing.TB) *db.Client {
	t.Helper()
	base := Base(t)
	var b [6]byte
	_, _ = rand.Read(b[:])
	name := "t_" + hex.EncodeToString(b[:])
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	setup <- struct{}{}
	defer func() { <-setup }()
	if _, err := base.ExecIdem(ctx, `CREATE SCHEMA IF NOT EXISTS `+name); err != nil {
		t.Fatalf("create kept test schema: %v", err)
	}
	k.mu.Lock()
	k.base = base
	k.names = append(k.names, name)
	k.mu.Unlock()
	c, err := base.WithSchema(name)
	if err != nil {
		t.Fatal(err)
	}
	migrate(t, c)
	return c
}

// Drop drops every schema New made. Call it once, after m.Run.
func (k *Keep) Drop() {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, name := range k.names {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		_, _ = k.base.ExecIdem(ctx, `DROP SCHEMA IF EXISTS `+name+` CASCADE`)
		cancel()
	}
	k.names = nil
}
