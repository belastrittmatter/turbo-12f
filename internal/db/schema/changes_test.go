package schema_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

const (
	convA = "r-20261201-100000-aaaa"
	convB = "r-20261201-100000-bbbb"
)

func revs(t *testing.T, c *db.Client) map[string]int64 {
	t.Helper()
	res, err := c.Query(ctx(t), `SELECT scope, rev FROM changes`)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	if err := res.Each(func(r db.Row) error {
		var s string
		var v int64
		if err := r.Scan(&s, &v); err != nil {
			return err
		}
		out[s] = v
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func appendEvent(t *testing.T, c *db.Client, stream string, seq int64, prev string) string {
	t.Helper()
	line := []byte(fmt.Sprintf(`{"seq":%d}`, seq))
	hash, err := db.ChainHash(line)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AppendEvent(ctx(t), stream, "genesis", db.EventRow{Seq: seq, Prev: prev, Hash: hash, Line: line}); err != nil {
		t.Fatal(err)
	}
	return hash
}

// A row bumps the scope of the conversation it belongs to (and "convs"), never another conversation's.
func TestChangesFollowTheConversationARowBelongsTo(t *testing.T) {
	c := dbtest.New(t)
	appendEvent(t, c, "request:"+convA, 1, "genesis")
	got := revs(t, c)
	if got["c:"+convA] != 1 || got["convs"] != 1 || got["c:"+convB] != 0 {
		t.Fatalf("after an event in A: %v", got)
	}
	if _, err := c.PutDoc(ctx(t), "context-state", convB, map[string]any{"x": 1}, db.Any); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PutDoc(ctx(t), "context-state", convB, map[string]any{"x": 2}, db.Any); err != nil {
		t.Fatal(err)
	}
	got = revs(t, c)
	if got["c:"+convB] != 2 || got["c:"+convA] != 1 {
		t.Fatalf("after two document writes in B: %v", got)
	}
	if _, err := c.PutDoc(ctx(t), "release-checks", "web/abc", map[string]any{}, db.Any); err != nil {
		t.Fatal(err)
	}
	if got = revs(t, c); got["global"] != 1 || got["c:"+convA] != 1 {
		t.Fatalf("a document outside any conversation: %v", got)
	}
	if _, err := c.Exec(ctx(t), `INSERT INTO workspaces (name, doc) VALUES ('t', '{}')`); err != nil {
		t.Fatal(err)
	}
	if got = revs(t, c); got["access"] != 1 {
		t.Fatalf("a team: %v", got)
	}
}

// Appending an event also moves conversations.last_seq; the event is already counted, so that update is not.
func TestChangesIgnoreSequenceBookkeepingAndLeaseRenewals(t *testing.T) {
	c := dbtest.New(t)
	if _, err := c.Exec(ctx(t), `INSERT INTO conversations (request_id, title) VALUES ($1, 'one')`, convA); err != nil {
		t.Fatal(err)
	}
	before := revs(t, c)["c:"+convA]
	if _, err := c.Exec(ctx(t), `UPDATE conversations SET last_seq = 7, last_event_at = now() WHERE request_id = $1`, convA); err != nil {
		t.Fatal(err)
	}
	if got := revs(t, c)["c:"+convA]; got != before {
		t.Fatalf("last_seq moved the revision from %d to %d", before, got)
	}
	if _, err := c.Exec(ctx(t), `UPDATE conversations SET title = 'two' WHERE request_id = $1`, convA); err != nil {
		t.Fatal(err)
	}
	if got := revs(t, c)["c:"+convA]; got != before+1 {
		t.Fatalf("a new title left the revision at %d, want %d", got, before+1)
	}

	lease, err := c.AcquireLease(ctx(t), "req:run:"+convA, "owner", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	held := revs(t, c)["c:"+convA]
	if held != before+2 {
		t.Fatalf("taking the lock left the revision at %d, want %d", held, before+2)
	}
	for range 3 {
		if err := lease.Renew(ctx(t)); err != nil {
			t.Fatal(err)
		}
	}
	if got := revs(t, c)["c:"+convA]; got != held {
		t.Fatalf("renewals moved the revision from %d to %d", held, got)
	}
	if err := lease.Release(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if got := revs(t, c)["c:"+convA]; got != held+1 {
		t.Fatalf("dropping the lock left the revision at %d, want %d", got, held+1)
	}
	other, err := c.AcquireLease(ctx(t), "board-sync", "owner", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	_ = other.Release(ctx(t))
	if got := revs(t, c)["global"]; got != 0 {
		t.Fatalf("a lease outside any conversation moved global to %d", got)
	}
}

// Writers on different conversations, and on the same one, never deadlock or lose a count.
func TestChangesSurviveConcurrentAppends(t *testing.T) {
	c := dbtest.New(t)
	const writers, each = 6, 10
	var wg sync.WaitGroup
	for w := range writers {
		conv := []string{convA, convB}[w%2]
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range each {
				if _, err := c.AppendChained(ctx(t), "request:"+conv, "genesis", func(seq int64, prev string) (db.EventRow, error) {
					line := []byte(fmt.Sprintf(`{"seq":%d,"w":%d}`, seq, w))
					hash, err := db.ChainHash(line)
					return db.EventRow{Seq: seq, Prev: prev, Hash: hash, Line: line}, err
				}); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	got := revs(t, c)
	if got["c:"+convA] != writers/2*each || got["c:"+convB] != writers/2*each || got["convs"] != writers*each {
		t.Fatalf("revisions after %d appends: %v", writers*each, got)
	}
}
