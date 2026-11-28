package drive_test

import (
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/drive"
)

// reviewBoard is the board of one run at its review step: both reviewers pending until each has
// recorded its review. A step records its review unless the role is in skip.
type reviewBoard struct {
	mu      sync.Mutex
	pending []string
	skip    map[string]bool
	gate    chan struct{}
	started []string
}

func newReviewBoard(t *testing.T) *reviewBoard {
	t.Helper()
	b := &reviewBoard{pending: []string{"reviewer-bugs: review", "reviewer-quality: review"}, skip: map[string]bool{}}
	t.Cleanup(func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.gate != nil {
			select {
			case <-b.gate:
			default:
				close(b.gate)
			}
		}
	})
	return b
}

func (b *reviewBoard) hold() {
	b.mu.Lock()
	b.gate = make(chan struct{})
	b.mu.Unlock()
}

func (b *reviewBoard) Rows() ([]drive.Row, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	row := drive.Row{TaskID: "t", Phase: "qc", QCStep: "review", TimeLeftS: new(100.0), OpsLeft: new(50), RepairsLeft: new(2), Next: "check"}
	if len(b.pending) > 0 {
		row.Next = b.pending[0]
	}
	if len(b.pending) > 0 {
		row.Parallel = slices.Clone(b.pending)
	}
	return []drive.Row{row}, nil
}

func (b *reviewBoard) Step(row drive.Row) drive.StepResult {
	b.mu.Lock()
	b.started = append(b.started, row.Action())
	gate := b.gate
	b.mu.Unlock()
	if gate != nil {
		<-gate
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.skip[row.Action()] {
		b.pending = slices.DeleteFunc(b.pending, func(s string) bool { return s == row.Action() })
	}
	return drive.StepResult{Line: "ok"}
}

func (b *reviewBoard) schedule() *drive.Scheduler {
	return drive.NewScheduler(b, b, drive.SchedulerOptions{LaneCap: 4, BackoffBase: 10, BackoffMax: 25,
		Sleep: func(time.Duration) {}, Now: time.Now, Out: io.Discard})
}

func steps(in *drive.Inflight) []string {
	var out []string
	for _, r := range in.Rows() {
		out = append(out, r.Action())
	}
	slices.Sort(out)
	return out
}

func TestBothReviewersStartAtOnceEvenWhenTheRunHasNoLanes(t *testing.T) {
	t.Parallel()
	b := newReviewBoard(t)
	b.hold()
	in := drive.NewInflight(4)
	if err := b.schedule().Fill(in, "t", map[drive.Key]bool{}, false, false); err != nil {
		t.Fatal(err)
	}
	if got, want := steps(in), []string{"reviewer-bugs: review", "reviewer-quality: review"}; !slices.Equal(got, want) {
		t.Errorf("in flight %v, want both reviewers %v", got, want)
	}
}

func TestReviewersRunInTurnWhenTheProviderHasRateLimitedThePool(t *testing.T) {
	t.Parallel()
	b := newReviewBoard(t)
	s := b.schedule()
	rows, _ := b.Rows()
	if _, err := s.Settle(rows[0], drive.StepResult{Line: "429", RateLimited: true}); err != nil {
		t.Fatal(err)
	}
	b.hold()
	in := drive.NewInflight(4)
	if err := s.Fill(in, "t", map[drive.Key]bool{}, false, false); err != nil {
		t.Fatal(err)
	}
	if got := steps(in); len(got) != 1 {
		t.Errorf("in flight %v: with the pool down to one the reviewers take turns", got)
	}
}

func TestARunPassesReviewOnlyAfterEachReviewerHasRecordedItsOwn(t *testing.T) {
	t.Parallel()
	b := newReviewBoard(t)
	moved, err := b.schedule().RunTask("t")
	if err != nil || !moved {
		t.Fatalf("moved %v, err %v", moved, err)
	}
	rows, _ := b.Rows()
	if rows[0].Next != "check" {
		t.Errorf("next %q, want check", rows[0].Next)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	slices.Sort(b.started)
	if want := "check,reviewer-bugs: review,reviewer-quality: review"; strings.Join(b.started, ",") != want {
		t.Errorf("steps taken %v, want one per reviewer, then check", b.started)
	}
}

func TestAReviewerThatRecordsNothingIsGivenUpOnWithoutHoldingBackTheOther(t *testing.T) {
	t.Parallel()
	b := newReviewBoard(t)
	b.skip["reviewer-bugs: review"] = true
	s := b.schedule()
	if _, err := s.RunTask("t"); err != nil {
		t.Fatal(err)
	}
	rows, _ := b.Rows()
	if rows[0].Next != "reviewer-bugs: review" || len(rows[0].Parallel) != 1 {
		t.Errorf("row %+v: the quality review should be recorded and the bugs review still wanted", rows[0])
	}
	why := s.Stuck()[drive.Key{Task: "t", Step: "reviewer-bugs: review"}]
	if !strings.Contains(why, "reviewer-bugs: review did not move the run") {
		t.Errorf("stuck reasons %v", s.Stuck())
	}
	if _, stuck := s.Stuck()[drive.Key{Task: "t", Step: "reviewer-quality: review"}]; stuck {
		t.Errorf("the reviewer that recorded its review was marked stuck: %v", s.Stuck())
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.started) != 2 {
		t.Errorf("steps taken %v, want one try for each reviewer and no more", b.started)
	}
}
