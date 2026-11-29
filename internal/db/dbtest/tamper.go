package dbtest

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// Tamper runs stmts in one transaction with the append-only triggers of the events table switched off, so a
// test can edit, drop or reorder event rows the way a hand-edited store would be. The triggers are disabled
// and re-enabled inside that transaction, in the test schema only: it refuses a client that is not scoped to a
// schema (the real one would be the shared database).
func Tamper(t testing.TB, c *db.Client, stmts ...db.Stmt) {
	t.Helper()
	if c.Schema() == "" {
		t.Fatal("dbtest.Tamper: the client is not scoped to a test schema, refusing to switch off a trigger")
	}
	all := append([]db.Stmt{db.S(`ALTER TABLE events DISABLE TRIGGER events_no_update_delete`)}, stmts...)
	all = append(all, db.S(`ALTER TABLE events ENABLE TRIGGER events_no_update_delete`))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := c.Batch(ctx, all...); err != nil {
		t.Fatalf("dbtest.Tamper: %v", err)
	}
}

// RewriteEvents replaces every event of stream with lines, verbatim and in order, as rows seq 1..n. A row's
// prev_hash and hash columns are taken from the line's own "prev" and "hash" members, so what the line says
// is what the row says and a verifier finds exactly the damage the line carries (an edited detail with the old
// hash, a broken prev link, a gap in seq).
func RewriteEvents(t testing.TB, c *db.Client, stream string, lines [][]byte) {
	t.Helper()
	stmts := []db.Stmt{db.S(`DELETE FROM events WHERE stream = $1`, stream)}
	for i, line := range lines {
		var m struct {
			Prev string `json:"prev"`
			Hash string `json:"hash"`
		}
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("dbtest.RewriteEvents: line %d is not a JSON object: %v", i+1, err)
		}
		stmts = append(stmts, db.S(`INSERT INTO events (stream, seq, prev_hash, hash, line, doc) VALUES ($1, $2, $3, $4, $5::bytea, convert_from($5::bytea, 'UTF8')::jsonb)`,
			stream, i+1, m.Prev, m.Hash, line))
	}
	Tamper(t, c, stmts...)
}

// ClearEvents deletes a stream's rows, as if its log had been lost.
func ClearEvents(t testing.TB, c *db.Client, stream string) {
	t.Helper()
	Tamper(t, c, db.S(`DELETE FROM events WHERE stream = $1`, stream))
}
