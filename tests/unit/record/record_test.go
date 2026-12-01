package record_test

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

const req = "r-1"

func newHome(t *testing.T) record.Home {
	t.Helper()
	home := recordtest.New(t)
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestParallelLanesWritingTheSameRoleAndStepKeepEveryReport(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	const lanes = 4
	var wg sync.WaitGroup
	for i := range lanes {
		wg.Go(func() {
			_, err := home.WriteReport(record.RoleReport{
				Role: "qc", Step: "static", Request: req, Lane: string(rune('a' + i)),
				Verdict: record.Pass, Did: []string{"x"}, Next: "y",
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if p := home.Verify(req); len(p) > 0 {
		t.Fatalf("verify: %v", p)
	}
	reports, err := home.Reports(req)
	if err != nil || len(reports) != lanes {
		t.Fatalf("want %d reports, got %d (%v)", lanes, len(reports), err)
	}
}

// A write killed after its blob and before its event leaves a file no event names; the next write for the same
// role and step takes that name over, and a blob an event does name is never rewritten.
func TestAReportBlobLeftByAKilledWriteIsReplacedAndAHashedOneIsNot(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	if _, err := home.Blob(req, "reports/0002-qc-static.json", []byte("half a report")); err != nil {
		t.Fatal(err)
	}
	report := record.RoleReport{Role: "qc", Step: "static", Request: req, Lane: "a", Verdict: record.Pass, Did: []string{"x"}, Next: "y"}
	first, err := home.WriteReport(report)
	if err != nil {
		t.Fatalf("the write after the killed one: %v", err)
	}
	if first.Path != "reports/0002-qc-static.json" {
		t.Fatalf("path %q, want the name the killed write left", first.Path)
	}
	second, err := home.WriteReport(report)
	if err != nil || second.Path == first.Path {
		t.Fatalf("second report %+v (%v): want its own name", second, err)
	}
	if p := home.Verify(req); len(p) > 0 {
		t.Fatalf("verify: %v", p)
	}
	if reports, err := home.Reports(req); err != nil || len(reports) != 2 {
		t.Fatalf("want 2 reports, got %d (%v)", len(reports), err)
	}
}

// Two writers appending at once never fork the chain: every event lands, once, in one unbroken chain.
func TestConcurrentAppendsKeepOneUnbrokenChain(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	const writers, each = 8, 20
	var wg sync.WaitGroup
	for w := range writers {
		wg.Go(func() {
			for i := range each {
				if _, err := home.Append(req, record.Event{Type: record.EvInput, Detail: map[string]any{"w": w, "i": i}}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if p := home.Verify(req); len(p) > 0 {
		t.Fatalf("verify: %v", p)
	}
	events, err := home.Events(req)
	if err != nil || len(events) != 1+writers*each {
		t.Fatalf("want %d events, got %d (%v)", 1+writers*each, len(events), err)
	}
	seen := map[string]bool{}
	for _, e := range events[1:] {
		key := fmt.Sprint(e.Detail["w"], "/", e.Detail["i"])
		if seen[key] {
			t.Fatalf("event %s landed twice", key)
		}
		seen[key] = true
	}
}

func TestAppendNeedsAnOpenRequestAndCreateRefusesADuplicate(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	if _, err := home.Append("r-nope", record.Event{Type: record.EvInput}); err == nil || !strings.Contains(err.Error(), "no request") {
		t.Fatalf("append to a request nobody opened: %v", err)
	}
	if _, err := home.Create(req, nil); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("create twice: %v", err)
	}
	if _, err := home.Create("../x", nil); err == nil {
		t.Fatal("a request id with a slash was accepted")
	}
	ids, err := home.Requests()
	if err != nil || !slices.Equal(ids, []string{req}) {
		t.Fatalf("requests = %v (%v)", ids, err)
	}
}

// An evidence file takes its name from the event's seq, so two writes of one name never collide, and the ref it
// returns verifies and reads back until someone changes what the database holds.
func TestEvidenceRefsVerifyReadBackAndDetectATamperedFile(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	a, err := home.Evidence(req, "u1", "engineer", "out.txt", []byte("one"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := home.Evidence(req, "u1", "engineer", "out.txt", []byte("two"))
	if err != nil {
		t.Fatal(err)
	}
	if a.Path == b.Path || !strings.HasPrefix(a.Path, "evidence/0002-") || !strings.HasPrefix(b.Path, "evidence/0003-") {
		t.Fatalf("paths %q %q", a.Path, b.Path)
	}
	data, err := home.ReadBlob(req, a)
	if err != nil || string(data) != "one" {
		t.Fatalf("read back %q (%v)", data, err)
	}
	if p := home.Verify(req); len(p) > 0 {
		t.Fatalf("verify: %v", p)
	}
	// someone points the file at other bytes: the event still names the old hash
	if _, err := home.Blob(req, a.Path, []byte("forged")); err != nil {
		t.Fatal(err)
	}
	if err := home.VerifyRef(req, a); err == nil || !strings.Contains(err.Error(), "was changed") {
		t.Fatalf("VerifyRef after tampering: %v", err)
	}
	if _, err := home.ReadBlob(req, a); err == nil {
		t.Fatal("ReadBlob returned tampered bytes")
	}
	if p := home.Verify(req); len(p) != 1 || !strings.Contains(p[0], "event 2") {
		t.Fatalf("verify after tampering: %v", p)
	}
	for _, bad := range []string{"../x", "/etc/passwd", ""} {
		if _, err := home.Blob(req, bad, nil); err == nil {
			t.Errorf("blob path %q was accepted", bad)
		}
	}
}

// The web server checks a log on every page and reads only what it has not checked yet; it must still find a file
// pointed at other bytes, the last checked event edited behind the trigger's back, and a log that was cut.
func TestTheWebServersVerifyStillFindsTamperingAfterAPrefixChecksOut(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	web := home.WithEventCache()
	a, err := home.Evidence(req, "u1", "engineer", "out.txt", []byte("one"))
	if err != nil {
		t.Fatal(err)
	}
	if p := web.Verify(req); len(p) > 0 {
		t.Fatalf("verify: %v", p)
	}
	if _, err := home.Append(req, record.Event{Type: record.EvInput, Detail: map[string]any{"text": "later"}}); err != nil {
		t.Fatal(err)
	}
	if p := web.Verify(req); len(p) > 0 {
		t.Fatalf("verify after a new event: %v", p)
	}
	if _, err := home.Blob(req, a.Path, []byte("forged")); err != nil {
		t.Fatal(err)
	}
	if p := web.Verify(req); len(p) != 1 || !strings.Contains(p[0], "event 2") {
		t.Fatalf("verify after a file was replaced: %v", p)
	}

	other := "r-2"
	if _, err := home.Create(other, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if _, err := home.Append(other, record.Event{Type: record.EvInput, Detail: map[string]any{"i": i}}); err != nil {
			t.Fatal(err)
		}
	}
	if p := web.Verify(other); len(p) > 0 {
		t.Fatalf("verify: %v", p)
	}
	rows, err := home.DB.ReadEvents(t.Context(), record.RequestStream(other), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	lines := make([][]byte, len(rows))
	for i, r := range rows {
		lines[i] = r.Line
	}
	original := lines[3]
	lines[3] = []byte(strings.Replace(string(lines[3]), `"i":2`, `"i":9`, 1))
	dbtest.RewriteEvents(t, home.DB, record.RequestStream(other), lines)
	if p := web.Verify(other); len(p) == 0 || !strings.Contains(strings.Join(p, "; "), "event 4 was edited") {
		t.Fatalf("verify after the last checked event was edited: %v", p)
	}
	lines[3] = original
	dbtest.RewriteEvents(t, home.DB, record.RequestStream(other), lines)
	if p := web.Verify(other); len(p) > 0 {
		t.Fatalf("verify after the log was put back: %v", p)
	}
	dbtest.ClearEvents(t, home.DB, record.RequestStream(other))
	if p := web.Verify(other); len(p) != 1 || !strings.Contains(p[0], "has no events") {
		t.Fatalf("verify after the log was lost: %v", p)
	}
}

func TestHomeIsLockedReportsLeaseState(t *testing.T) {
	t.Parallel()
	if (record.Home{}).IsLocked("context-" + req) {
		t.Fatal("empty Home reported locked")
	}
	home := newHome(t)
	for _, invalid := range []string{"", "../x"} {
		if home.IsLocked(invalid) {
			t.Fatalf("invalid lock name %q reported locked", invalid)
		}
	}
	const lockName = "context-" + req
	if home.IsLocked(lockName) {
		t.Fatal("absent lock reported locked")
	}
	locked := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	var lockErr error
	var once sync.Once
	unlock := func() { once.Do(func() { close(release) }) }
	go func() {
		defer close(done)
		lockErr = home.Lock(lockName, func() error {
			close(locked)
			<-release
			return nil
		})
	}()
	t.Cleanup(func() {
		unlock()
		<-done
	})
	select {
	case <-locked:
	case <-done:
		t.Fatalf("Lock failed before acquiring: %v", lockErr)
	}
	if !home.IsLocked(lockName) {
		t.Fatal("IsLocked returned false while Lock was held")
	}
	if home.IsLocked("confirm-" + req) {
		t.Fatal("unrelated lock reported locked")
	}
	unlock()
	<-done
	if lockErr != nil {
		t.Fatal(lockErr)
	}
	if home.IsLocked(lockName) {
		t.Fatal("IsLocked returned true after Lock was released")
	}
}

func TestLockRefusesASecondHolderAfterItsWaitAndLockWaitTakesTurns(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	held, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- home.LockWait("turns", func() error {
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	got := make(chan error, 1)
	go func() { got <- home.LockWait("turns", func() error { return nil }) }()
	select {
	case err := <-got:
		t.Fatalf("a second LockWait ran while the first held the lock: %v", err)
	default:
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-got; err != nil {
		t.Fatalf("the waiting LockWait after the release: %v", err)
	}
}

func TestHomeLockRequestAndRequestLockedCoverAllRequestLockKinds(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	kinds := []record.RequestLock{
		record.LockContext,
		record.LockAsk,
		record.LockConfirm,
		record.LockRun,
		record.LockRunMerge,
		record.LockRelease,
	}
	wantNames := map[record.RequestLock]string{
		record.LockContext:  "context-" + req,
		record.LockAsk:      "ask-" + req,
		record.LockConfirm:  "confirm-" + req,
		record.LockRun:      "run-" + req,
		record.LockRunMerge: "run-merge-" + req,
		record.LockRelease:  "release-" + req,
	}
	for _, kind := range kinds {
		if got := kind.Name(req); got != wantNames[kind] {
			t.Fatalf("%s.Name(%q) = %q, want %q", kind, req, got, wantNames[kind])
		}
		if home.RequestLocked(kind, req) {
			t.Fatalf("absent %s lock reported locked", kind)
		}
		var inside bool
		if err := home.LockRequest(kind, req, func() error {
			inside = home.RequestLocked(kind, req)
			if home.RequestLocked(kind, "r-other") {
				t.Fatalf("%s reported locked for unrelated request", kind)
			}
			for _, other := range kinds {
				if other != kind && home.RequestLocked(other, req) {
					t.Fatalf("unrelated lock %s reported locked while %s held", other, kind)
				}
			}
			return nil
		}); err != nil {
			t.Fatalf("LockRequest(%s): %v", kind, err)
		}
		if !inside {
			t.Fatalf("RequestLocked(%s) returned false inside LockRequest", kind)
		}
		if home.RequestLocked(kind, req) {
			t.Fatalf("RequestLocked(%s) returned true after LockRequest returned", kind)
		}
	}
}
