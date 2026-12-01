package record_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// workerHome is another process on the same database: its own client (so its own caches), opened the way the cloud
// worker and every t12 command open a home.
func workerHome(t *testing.T, h record.Home) record.Home {
	t.Helper()
	c, err := h.DB.WithSchema(h.DB.Schema())
	if err != nil {
		t.Fatal(err)
	}
	w, err := record.Open(c, h.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return w.WithLogCache().WithSnapshotEvery(snapshotEvery)
}

// read says how many bytes the database sent while fn ran.
func read(h record.Home, fn func()) int64 {
	before := h.DB.Bytes()
	fn()
	return h.DB.Bytes() - before
}

func TestALogCacheHomeAlwaysSeesTheLogAsItIsNowAndReadsOnlyWhatIsNew(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	appendInputs(t, home, 0, 40)
	var whole int64
	worker := workerHome(t, home)
	whole = read(worker, func() {
		if _, err := worker.Events(req); err != nil {
			t.Fatal(err)
		}
	})

	// A read of a log that did not move is one small request (the events after the ones held: none), not the log.
	const emptyTail = 600
	if unchanged := read(worker, func() {
		for range 30 {
			if _, err := worker.Events(req); err != nil {
				t.Fatal(err)
			}
		}
	}); unchanged > 30*emptyTail || unchanged > whole/10 {
		t.Fatalf("30 reads of a log that did not move read %d bytes; the log is %d", unchanged, whole)
	}

	// An event another process appends is in the very next read: there is no TTL to wait out.
	appendInputs(t, home, 40, 41)
	got, err := worker.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	want, err := home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	sameEvents(t, got, want)
	if len(got) != 42 {
		t.Fatalf("the worker read %d events right after another process appended the 42nd", len(got))
	}
	// The same through the process's own append.
	if _, err := worker.Append(req, record.Event{Type: record.EvInput, Detail: map[string]any{"own": true}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := worker.Events(req); len(got) != 43 || got[42].Detail["own"] != true {
		t.Fatalf("the worker did not read its own append at once: %d events", len(got))
	}
}

func TestAColdLogCacheHomeStartsFromTheSnapshotAndEqualsAFullRead(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	appendInputs(t, home, 0, 39)
	first := workerHome(t, home)
	whole := read(first, func() {
		if _, err := first.Events(req); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := home.DB.GetDoc(t.Context(), record.KindLogSnapshot, req); err != nil {
		t.Fatalf("a process that read 40 events stored no snapshot: %v", err)
	}
	appendInputs(t, home, 39, 43)
	want, err := home.Events(req)
	if err != nil {
		t.Fatal(err)
	}

	cold := workerHome(t, home)
	var got []record.Event
	cost := read(cold, func() {
		if got, err = cold.Events(req); err != nil {
			t.Fatal(err)
		}
	})
	sameEvents(t, got, want)
	if cost > whole/3 {
		t.Fatalf("a cold process with a snapshot read %d bytes; the log is %d", cost, whole)
	}
}

func TestALogCacheHomeReadsEachReportOnceAndTheyEqualTheFiles(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	write := func(i int) {
		t.Helper()
		if _, err := home.WriteReport(record.RoleReport{Role: "qc", Step: "s" + string(rune('a'+i)), Request: req, Lane: "a", Verdict: record.Pass, Did: []string{padding}, Next: "y"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 8 {
		write(i)
	}
	worker := workerHome(t, home)
	var first int64
	var reports []record.RoleReport
	first = read(worker, func() {
		var err error
		if reports, err = worker.Reports(req); err != nil {
			t.Fatal(err)
		}
	})
	want, err := home.Reports(req)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(reports, want) {
		t.Fatal("the cached reports differ from the files'")
	}
	if again := read(worker, func() {
		for range 10 {
			if _, err := worker.Reports(req); err != nil {
				t.Fatal(err)
			}
		}
	}); again > 10*600 {
		t.Fatalf("ten more reads of the same reports read %d bytes; the first read %d", again, first)
	}

	// A report written after the cache holds the others is read, and only it.
	write(8)
	var grown []record.RoleReport
	cost := read(worker, func() {
		if grown, err = worker.Reports(req); err != nil {
			t.Fatal(err)
		}
	})
	if len(grown) != 9 || cost > first/3 {
		t.Fatalf("after a 9th report: %d reports, %d bytes (the first read of 8 was %d)", len(grown), cost, first)
	}
}

func TestALogCacheHomeKeepsTheWholeLogVerifyAndTheLiveLeaseView(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	appendInputs(t, home, 0, 30)
	worker := workerHome(t, home)
	if _, err := worker.Events(req); err != nil {
		t.Fatal(err)
	}
	if p := worker.Verify(req); len(p) > 0 {
		t.Fatalf("verify: %v", p)
	}

	// An old event edited behind the trigger's back is found though the process holds the log and verified it before:
	// the merge and release gates check every event, every time.
	rows, err := home.DB.ReadEvents(t.Context(), record.RequestStream(req), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	lines := make([][]byte, len(rows))
	for i, r := range rows {
		lines[i] = r.Line
	}
	lines[3] = []byte(strings.Replace(string(lines[3]), `"i":2`, `"i":99`, 1))
	dbtest.RewriteEvents(t, home.DB, record.RequestStream(req), lines)
	if p := worker.Verify(req); len(p) == 0 || !strings.Contains(strings.Join(p, "; "), "was edited") {
		t.Fatalf("verify after an old event was edited: %v", p)
	}

	// A lock another process takes or lets go of is seen at once, not after a view's lifetime.
	const name = "home:logcache-test"
	if worker.LeaseHeld(name) {
		t.Fatal("a lease nobody holds reads as held")
	}
	l, err := home.DB.AcquireLease(t.Context(), name, db.NewOwner("other"), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !worker.LeaseHeld(name) {
		t.Fatal("a lease another process just took reads as free")
	}
	if err := l.Release(t.Context()); err != nil {
		t.Fatal(err)
	}
	if worker.LeaseHeld(name) {
		t.Fatal("a lease another process just released reads as held")
	}
}
