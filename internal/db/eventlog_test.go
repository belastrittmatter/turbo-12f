package db_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const genesis = "0000000000000000000000000000000000000000000000000000000000000001"

// line builds a record-style event line the way internal/record does: the hash is taken over the line without it.
func line(t testing.TB, stream string, seq int64, prev, note string) db.EventRow {
	t.Helper()
	ev := map[string]any{"seq": seq, "ts": 1.5, "request": stream, "type": "input", "detail": map[string]any{"note": note}, "prev": prev}
	data, err := store.Canonical(ev)
	if err != nil {
		t.Fatal(err)
	}
	ev["hash"] = store.SHA256(data)
	raw, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	return db.EventRow{Seq: seq, Prev: prev, Hash: ev["hash"].(string), Line: raw}
}

func TestEventAppendRules(t *testing.T) {
	c := dbtest.New(t)
	e1 := line(t, "request:a", 1, genesis, "one")
	if err := c.AppendEvent(ctx(t), "request:a", genesis, line(t, "request:a", 1, "wrong-genesis", "x")); !errors.Is(err, db.ErrChainConflict) {
		t.Fatalf("seq 1 with a prev that is not genesis = %v", err)
	}
	if err := c.AppendEvent(ctx(t), "request:a", genesis, line(t, "request:a", 2, e1.Hash, "gap")); !errors.Is(err, db.ErrChainConflict) {
		t.Fatalf("a gap (seq 2 before seq 1) = %v", err)
	}
	if err := c.AppendEvent(ctx(t), "request:a", genesis, e1); err != nil {
		t.Fatal(err)
	}
	if err := c.AppendEvent(ctx(t), "request:a", genesis, e1); !errors.Is(err, db.ErrChainConflict) {
		t.Fatalf("appending seq 1 twice = %v", err)
	}
	if err := c.AppendEvent(ctx(t), "request:a", genesis, line(t, "request:a", 2, "not-the-head", "fork")); !errors.Is(err, db.ErrChainConflict) {
		t.Fatalf("a prev that is not the head = %v", err)
	}
	e2 := line(t, "request:a", 2, e1.Hash, "two")
	if err := c.AppendEvent(ctx(t), "request:a", genesis, e2); err != nil {
		t.Fatal(err)
	}
	head, err := c.EventHead(ctx(t), "request:a")
	if err != nil || head.Seq != 2 || head.Hash != e2.Hash {
		t.Fatalf("head = %+v %v", head, err)
	}
	if h, err := c.EventHead(ctx(t), "request:empty"); err != nil || h.Seq != 0 {
		t.Fatalf("empty head = %+v %v", h, err)
	}
	if err := c.AppendEvent(ctx(t), "request:a", genesis, db.EventRow{Seq: 3, Prev: e2.Hash, Hash: "h", Line: []byte("not json")}); err == nil {
		t.Fatal("a line that is not JSON must be refused")
	}

	rows, err := c.ReadEvents(ctx(t), "request:a", 0, 0)
	if err != nil || len(rows) != 2 || !bytes.Equal(rows[0].Line, e1.Line) || !bytes.Equal(rows[1].Line, e2.Line) {
		t.Fatalf("read back: %v %v", rows, err)
	}
	if p := db.VerifyChain(rows, genesis); len(p) != 0 {
		t.Fatalf("chain problems: %v", p)
	}
	if rows, _ := c.ReadEvents(ctx(t), "request:a", 1, 0); len(rows) != 1 || rows[0].Seq != 2 {
		t.Fatalf("after=1: %v", rows)
	}

	// append-only is enforced by the database itself
	if _, err := c.Exec(ctx(t), `UPDATE events SET hash = 'x' WHERE stream = 'request:a'`); err == nil {
		t.Fatal("UPDATE on events must be refused")
	}
	if _, err := c.Exec(ctx(t), `DELETE FROM events WHERE stream = 'request:a'`); err == nil {
		t.Fatal("DELETE on events must be refused")
	}
	if _, err := c.Exec(ctx(t), `TRUNCATE events`); err == nil {
		t.Fatal("TRUNCATE on events must be refused")
	}
	if streams, err := c.EventStreams(ctx(t), "request:"); err != nil || len(streams) != 1 {
		t.Fatalf("streams = %v %v", streams, err)
	}
	if err := c.PurgeEvents(ctx(t), "request:a"); err != nil {
		t.Fatal(err)
	}
	if rows, _ := c.ReadEvents(ctx(t), "request:a", 0, 0); len(rows) != 0 {
		t.Fatal("purge left events behind")
	}
}

func TestEventLineKeptByteExact(t *testing.T) {
	c := dbtest.New(t)
	// spacing, key order and escapes a jsonb round trip would normalise away
	raw := []byte(`{"type":"input",  "seq":1,"prev":"` + genesis + `","hash":"h","detail":{"z":1.0,"a":"é\u00e9\n"}}`)
	if err := c.AppendEvent(ctx(t), "s", genesis, db.EventRow{Seq: 1, Prev: genesis, Hash: "h", Line: raw}); err != nil {
		t.Fatal(err)
	}
	rows, err := c.ReadEvents(ctx(t), "s", 0, 0)
	if err != nil || len(rows) != 1 || !bytes.Equal(rows[0].Line, raw) {
		t.Fatalf("line changed:\n got %q\nwant %q (%v)", rows[0].Line, raw, err)
	}
}

// Two writers build on the same head: exactly one wins, the other sees ErrChainConflict, the chain stays valid.
func TestEventRaceTwoWritersOneWins(t *testing.T) {
	c := dbtest.New(t)
	e1 := line(t, "request:r", 1, genesis, "base")
	if err := c.AppendEvent(ctx(t), "request:r", genesis, e1); err != nil {
		t.Fatal(err)
	}
	for round := range 3 {
		head, _ := c.EventHead(ctx(t), "request:r")
		results := make(chan error, 2)
		start := make(chan struct{})
		for w := range 2 {
			go func() {
				<-start
				results <- c.AppendEvent(ctx(t), "request:r", genesis, line(t, "request:r", head.Seq+1, head.Hash, fmt.Sprintf("round %d writer %d", round, w)))
			}()
		}
		close(start)
		var ok, conflict int
		for range 2 {
			switch err := <-results; {
			case err == nil:
				ok++
			case errors.Is(err, db.ErrChainConflict):
				conflict++
			default:
				t.Fatalf("unexpected error: %v", err)
			}
		}
		if ok != 1 || conflict != 1 {
			t.Fatalf("round %d: %d writers won, %d lost; want 1 and 1", round, ok, conflict)
		}
	}
	rows, err := c.ReadEvents(ctx(t), "request:r", 0, 0)
	if err != nil || len(rows) != 4 {
		t.Fatalf("rows = %d %v, want 4", len(rows), err)
	}
	if p := db.VerifyChain(rows, genesis); len(p) != 0 {
		t.Fatalf("chain problems after the race: %v", p)
	}
}

// Many writers using AppendChained: every event lands once, in a valid chain.
func TestAppendChainedManyWriters(t *testing.T) {
	c := dbtest.New(t)
	const writers, each = 5, 3
	var wg sync.WaitGroup
	for w := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range each {
				_, err := c.AppendChained(ctx(t), "request:m", genesis, func(seq int64, prev string) (db.EventRow, error) {
					return line(t, "request:m", seq, prev, fmt.Sprintf("w%d-%d", w, i)), nil
				})
				if err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	rows, err := c.ReadEvents(ctx(t), "request:m", 0, 0)
	if err != nil || len(rows) != writers*each {
		t.Fatalf("rows = %d %v, want %d", len(rows), err, writers*each)
	}
	if p := db.VerifyChain(rows, genesis); len(p) != 0 {
		t.Fatalf("chain problems: %v", p)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		var ev struct{ Detail struct{ Note string } }
		_ = json.Unmarshal(r.Line, &ev)
		if seen[ev.Detail.Note] {
			t.Fatalf("event %s landed twice", ev.Detail.Note)
		}
		seen[ev.Detail.Note] = true
	}
}

func TestVerifyChainCatchesEditsAndGaps(t *testing.T) {
	e1 := line(t, "s", 1, genesis, "one")
	e2 := line(t, "s", 2, e1.Hash, "two")
	if p := db.VerifyChain([]db.EventRow{e1, e2}, genesis); len(p) != 0 {
		t.Fatalf("sound chain reported %v", p)
	}
	edited := e2
	edited.Line = bytes.Replace(e2.Line, []byte("two"), []byte("TWO"), 1)
	if p := db.VerifyChain([]db.EventRow{e1, edited}, genesis); len(p) == 0 {
		t.Fatal("an edited line must be caught")
	}
	if p := db.VerifyChain([]db.EventRow{e2}, genesis); len(p) == 0 {
		t.Fatal("a log that starts at seq 2 must be caught")
	}
	if p := db.VerifyChain([]db.EventRow{e1, e2}, "other-genesis"); len(p) == 0 {
		t.Fatal("wrong genesis must be caught")
	}
}
