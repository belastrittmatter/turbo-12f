// Package recordtest gives a test a record.Home on its own freshly migrated database schema (dbtest) and a
// scratch directory, both removed when the test ends. It skips the test, with a message, when T12_TEST_DATABASE_URL
// is unset.
package recordtest

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// New returns a Home on a fresh test schema, with a temporary directory as its scratch root.
func New(t testing.TB) record.Home {
	t.Helper()
	h, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// Env is the environment a child process (the built t12, t12-queue, ...) needs to use h's database schema: the
// test database URL and the schema dbtest made for the test.
func Env(h record.Home) []string {
	return []string{db.EnvURL + "=" + dbtest.URL(), db.EnvTestSchema + "=" + h.DB.Schema()}
}

// Kept returns a Home on a schema of k that lives until the package's TestMain calls k.Drop, with dir (absolute) as
// its scratch root. It is for fixtures built once and read by many tests.
func Kept(t testing.TB, k *dbtest.Keep, dir string) record.Home {
	t.Helper()
	h, err := record.Open(k.New(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// Restamp rewrites the "ts" of some events of a request's log (index in the log, 0-based, to time) and chains the log
// again, for a test that needs an event to have happened at a given time: the home stamps every event with the
// clock and the table refuses to edit a line. The log keeps its length, its other members and a sound chain.
func Restamp(t testing.TB, h record.Home, req string, at map[int]time.Time) {
	t.Helper()
	ctx, stream := context.Background(), record.RequestStream(req)
	h.ForgetEvents(req)
	defer h.ForgetEvents(req)
	rows, err := h.DB.ReadEvents(ctx, stream, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.DB.PurgeEvents(ctx, stream); err != nil {
		t.Fatal(err)
	}
	prev := record.Genesis(req)
	for i, r := range rows {
		var m map[string]any
		if err := store.Decode(r.Line, &m); err != nil {
			t.Fatal(err)
		}
		if when, ok := at[i]; ok {
			m["ts"] = float64(when.UnixMicro()) / 1e6
		}
		m["prev"] = prev
		m["hash"] = ""
		line, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		sum, err := db.ChainHash(line)
		if err != nil {
			t.Fatal(err)
		}
		m["hash"] = sum
		if line, err = json.Marshal(m); err != nil {
			t.Fatal(err)
		}
		if err := h.DB.AppendEvent(ctx, stream, record.Genesis(req), db.EventRow{Seq: r.Seq, Prev: prev, Hash: sum, Line: line}); err != nil {
			t.Fatal(err)
		}
		prev = sum
	}
}

// Corrupt replaces a request's log with one line that is not an event, for a test of what a reader does with a
// damaged log.
func Corrupt(t testing.TB, h record.Home, req string) {
	t.Helper()
	ctx, stream := context.Background(), record.RequestStream(req)
	h.ForgetEvents(req)
	defer h.ForgetEvents(req)
	if err := h.DB.PurgeEvents(ctx, stream); err != nil {
		t.Fatal(err)
	}
	if err := h.DB.AppendEvent(ctx, stream, record.Genesis(req), db.EventRow{Seq: 1, Prev: record.Genesis(req), Hash: "x", Line: []byte(`["not an event"]`)}); err != nil {
		t.Fatal(err)
	}
}
