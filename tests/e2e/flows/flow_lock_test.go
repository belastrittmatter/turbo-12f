package flows

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// Ten commands at once on one run: each either takes the lock and rejects the bad output, or finds
// the run busy. The log holds one rejection event per rejection, each cost one operation, and the
// chain verifies.
func TestConcurrentCommandsOnOneRunKeepTheLogIntact(t *testing.T) {
	t.Parallel()
	r := flowRepo(t, toyrepo.Options{})
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	const callers = 10
	results := make([]toyrepo.Result, callers)
	var wg sync.WaitGroup
	for i := range callers {
		wg.Go(func() {
			results[i] = r.T12(append([]string{"act"}, append(r.Flags(), "--role", "analyzer", "--session", "s", "--input", bad)...)...)
		})
	}
	wg.Wait()
	rejected, busy := 0, 0
	for _, res := range results {
		switch {
		case strings.Contains(res.Stderr, "not valid JSON"):
			rejected++
		case strings.Contains(res.Stderr, "is busy"):
			busy++
		default:
			t.Errorf("neither rejected nor busy: exit %d:\n%s", res.Code, res.Out())
		}
	}
	if rejected+busy != callers || rejected == 0 {
		t.Fatalf("%d rejected, %d busy of %d", rejected, busy, callers)
	}
	r.Must(append([]string{"verify"}, r.Flags()...)...)
	events := 0
	for _, typ := range r.Events() {
		if typ == "worker-output-rejected" {
			events++
		}
	}
	if used := model.Int(model.Obj(r.Run()["budgets"])["ops_used"]); events != rejected || used != rejected {
		t.Errorf("%d rejections: %d events, %d operations used", rejected, events, used)
	}
}

// slowGreetTest is greetTest with 0.6 s of work before the assertion; the assertion is on line 4.
const slowGreetTest = ". ./app.sh\nsleep 0.6\n[ \"$(greet)\" = v2 ] && exit 0\necho \"FAIL t.sh:4: greet is not v2\" >&2\nexit 1\n"

// Two tasks in one state home prove their reds at the same time. The machine-wide lock lets one
// timed run use the machine at a time: the second waits, and the wait is not counted in its time.
func TestTwoTasksRunAtTheSameTimeAndTheSecondTimedRunWaitsForTheFirst(t *testing.T) {
	t.Parallel()
	first := flowRepo(t, toyrepo.Options{})
	second := first.Another("toy-2")
	for _, r := range []*toyrepo.Repo{first, second} {
		toRed(t, r)
		r.Write(greetTestFile, slowGreetTest)
	}
	results := make([]toyrepo.Result, 2)
	var wg sync.WaitGroup
	started := time.Now()
	for i, r := range []*toyrepo.Repo{first, second} {
		wg.Go(func() {
			results[i] = r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", greetTestFile, "t.sh", 4))
		})
	}
	wg.Wait()
	elapsed := time.Since(started)
	for i, r := range []*toyrepo.Repo{first, second} {
		if results[i].Code != 0 {
			t.Fatalf("%s red exited %d:\n%s", r.ID, results[i].Code, results[i].Out())
		}
		observed := model.Float(model.Obj(model.Obj(model.Obj(r.TDD()["red"])["output"])["observation"])["duration_s"])
		if observed < 0.6 || observed >= 1.15 {
			t.Errorf("%s: the timed run took %.2f s, want about 0.6 s (the wait for the lock is not timed)", r.ID, observed)
		}
		r.Must(append([]string{"verify"}, r.Flags()...)...)
	}
	if elapsed < 1200*time.Millisecond {
		t.Errorf("both reds took %v: two 0.6 s timed runs cannot have overlapped", elapsed)
	}
}
