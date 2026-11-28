package record_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const req = "r-1"

func newHome(t *testing.T) record.Home {
	t.Helper()
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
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
	orphan := home.RequestDir(req) + "/reports/0002-qc-static.json"
	if err := os.MkdirAll(home.RequestDir(req)+"/reports", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(orphan, []byte("half a report"), 0o600); err != nil {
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

func TestATornLastLineIsIgnoredAndCutOffByTheNextAppend(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	path := home.RequestDir(req) + "/events.jsonl"
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"seq":2,"type":"evid`); err != nil {
		t.Fatal(err)
	}
	f.Close()
	events, err := home.Events(req)
	if err != nil || len(events) != 1 {
		t.Fatalf("want the one whole event, got %d (%v)", len(events), err)
	}
	if _, err := home.Append(req, record.Event{Type: record.EvEvidence}); err != nil {
		t.Fatal(err)
	}
	if p := home.Verify(req); len(p) > 0 {
		t.Fatalf("verify: %v", p)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), `"evid`+"\n") || strings.Count(string(data), "\n") != 2 {
		t.Fatalf("torn bytes were not cut off:\n%s", data)
	}
}

func TestHomeIsLockedReportsExternalLockStateWithoutCreatingFiles(t *testing.T) {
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
	lockPath := filepath.Join(home.Dir, lockName+".lock")
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("IsLocked created lock file %s: err=%v", lockPath, err)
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
	if _, err := os.Stat(filepath.Join(home.Dir, "confirm-"+req+".lock")); !os.IsNotExist(err) {
		t.Fatalf("IsLocked created unrelated lock file: %v", err)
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
		lockPath := filepath.Join(home.Dir, kind.Name(req)+".lock")
		if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
			t.Fatalf("RequestLocked created lock file %s: err=%v", lockPath, err)
		}

		var inside bool
		if err := home.LockRequest(kind, req, func() error {
			inside = home.RequestLocked(kind, req)
			if !home.IsLocked(kind.Name(req)) {
				t.Fatalf("IsLocked(%q) returned false inside LockRequest", kind.Name(req))
			}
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
