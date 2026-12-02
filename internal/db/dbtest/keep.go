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

type Keep struct {
	mu    sync.Mutex
	base  *db.Client
	names []string
}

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
