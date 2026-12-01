package db

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBytesAreTheBodiesTheServerSent(t *testing.T) {
	var sent int
	_, c, _ := newFake(t, func(n int, _ []byte, w http.ResponseWriter) {
		body := okOne
		switch n {
		case 1:
			w.WriteHeader(http.StatusBadGateway) // a failed attempt was sent too, and the retry reads again
			body = "bad gateway"
		case 3:
			body = `{"results":[{"command":"SET","rowCount":null,"fields":[],"rows":[]},` + okOne + `]}`
		}
		sent += len(body)
		io.WriteString(w, body)
	})
	ctx := context.Background()
	if _, err := c.Query(ctx, "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	if got := c.Bytes(); got != int64(sent) || got == 0 {
		t.Fatalf("Bytes() = %d after a retried read, the server sent %d", got, sent)
	}
	sc, err := c.WithSchema("t_abc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sc.Query(ctx, "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	if got := c.Bytes(); got != int64(sent) || sc.Bytes() != c.Bytes() {
		t.Fatalf("a scoped client shares the count: parent %d, scoped %d, sent %d", got, sc.Bytes(), sent)
	}
}

// usageFake is a database that records what the meter adds to db_usage and can be made to fail.
type usageFake struct {
	mu   sync.Mutex
	fail bool
	adds []usageAdd
}

type usageAdd struct {
	day, source, bytes, calls string
}

func (u *usageFake) handler(_ int, body []byte, w http.ResponseWriter) {
	u.mu.Lock()
	defer u.mu.Unlock()
	var q struct {
		Query  string
		Params []string
	}
	_ = json.Unmarshal(body, &q)
	if !strings.Contains(q.Query, "db_usage") {
		io.WriteString(w, okOne)
		return
	}
	if u.fail {
		w.WriteHeader(http.StatusBadGateway)
		io.WriteString(w, "bad gateway")
		return
	}
	u.adds = append(u.adds, usageAdd{q.Params[0], q.Params[1], q.Params[2], q.Params[3]})
	io.WriteString(w, `{"command":"INSERT","rowCount":1,"fields":[],"rows":[]}`)
}

func (u *usageFake) added() []usageAdd {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]usageAdd(nil), u.adds...)
}

func (u *usageFake) failing(v bool) {
	u.mu.Lock()
	u.fail = v
	u.mu.Unlock()
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestFlushAddsOnlyWhatAccruedSince(t *testing.T) {
	u := &usageFake{}
	_, c, _ := newFake(t, u.handler)
	m := NewMeter(c, SourceWorker)
	clock := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return clock }
	ctx := context.Background()

	for range 3 {
		if _, err := c.Query(ctx, "SELECT 1"); err != nil {
			t.Fatal(err)
		}
	}
	firstBytes := c.Bytes()
	if err := m.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Query(ctx, "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(24 * time.Hour)
	if err := m.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	// Nothing read since: no write, so an idle process never wakes the database.
	if err := m.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	want := []usageAdd{
		{"2026-12-01", SourceWorker, itoa(firstBytes), "3"},
		{"2026-12-02", SourceWorker, itoa(c.Bytes() - firstBytes), "1"},
	}
	got := u.added()
	if len(got) != len(want) {
		t.Fatalf("writes = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("flush %d added %+v, want %+v", i+1, got[i], want[i])
		}
	}
}

func TestFailedFlushKeepsTheCounts(t *testing.T) {
	u := &usageFake{}
	_, c, _ := newFake(t, u.handler)
	m := NewMeter(c, SourceUI)
	ctx := context.Background()
	for range 2 {
		if _, err := c.Query(ctx, "SELECT 1"); err != nil {
			t.Fatal(err)
		}
	}
	u.failing(true)
	if err := m.Flush(ctx); err == nil {
		t.Fatal("a flush the database refused must report it")
	}
	if len(u.added()) != 0 {
		t.Fatalf("a failed flush wrote: %+v", u.added())
	}
	if _, err := c.Query(ctx, "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	u.failing(false)
	if err := m.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	got := u.added()
	if len(got) != 1 || got[0].bytes != itoa(c.Bytes()) || got[0].calls != "3" {
		t.Fatalf("the next flush must carry everything the failed one held: %+v (bytes read %d)", got, c.Bytes())
	}
}

func TestFlushDueWritesAtMostOncePerInterval(t *testing.T) {
	u := &usageFake{}
	_, c, _ := newFake(t, u.handler)
	m := NewMeter(c, SourceUI)
	clock := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	m.now = func() time.Time { return clock }
	m.last = clock
	ctx := context.Background()
	read := func() {
		t.Helper()
		if _, err := c.Query(ctx, "SELECT 1"); err != nil {
			t.Fatal(err)
		}
	}

	read()
	m.FlushDue(ctx)
	clock = clock.Add(MeterEvery - time.Second)
	m.FlushDue(ctx)
	if len(u.added()) != 0 {
		t.Fatalf("wrote before a minute passed: %+v", u.added())
	}
	clock = clock.Add(time.Second)
	m.FlushDue(ctx)
	read()
	m.FlushDue(ctx) // the same minute again
	if len(u.added()) != 1 {
		t.Fatalf("want one write for the first minute, got %+v", u.added())
	}
	// A failed attempt also starts the minute: a broken database is not asked again at once.
	u.failing(true)
	clock = clock.Add(MeterEvery)
	m.FlushDue(ctx)
	u.failing(false)
	m.FlushDue(ctx)
	if len(u.added()) != 1 {
		t.Fatalf("retried within the minute of a failure: %+v", u.added())
	}
	clock = clock.Add(MeterEvery)
	m.FlushDue(ctx)
	if got := u.added(); len(got) != 2 || got[1].calls != "1" {
		t.Fatalf("after the minute the held counts go out: %+v", got)
	}
}

func TestRunSavesOnExit(t *testing.T) {
	u := &usageFake{}
	_, c, _ := newFake(t, u.handler)
	m := NewMeter(c, SourceWorker)
	if _, err := c.Query(context.Background(), "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
	}
	if got := u.added(); len(got) != 1 || got[0].calls != "1" || got[0].source != SourceWorker {
		t.Fatalf("exit must save what was read: %+v", got)
	}
}
