package drive_test

import (
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/drive"
)

// board is an in-memory board and the step that works on it, like Python's SchedulerCase: a step
// that is not rate limited moves its row to `human: done`.
type board struct {
	mu      sync.Mutex
	rows    []*drive.Row
	script  map[drive.Key][]drive.StepResult
	started []drive.Key
	gate    chan struct{}
	// block holds the steps of one row until its channel closes.
	block map[drive.Key]chan struct{}
	// events hears of every step as it starts.
	events chan drive.Key
	// nextAfter is the `next` a row's steps leave it at, one per step; then `human: done`.
	nextAfter map[drive.Key][]string
	// refuse makes every step leave its row where it was.
	refuse bool
}

func (b *board) Rows() ([]drive.Row, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]drive.Row, len(b.rows))
	for i, r := range b.rows {
		out[i] = *r
	}
	return out, nil
}

func (b *board) Step(row drive.Row) drive.StepResult {
	k := row.Key()
	b.mu.Lock()
	b.started = append(b.started, k)
	gate := b.gate
	if own := b.block[k]; own != nil {
		gate = own
	}
	b.mu.Unlock()
	select {
	case b.events <- k:
	default:
	}
	if gate != nil {
		<-gate
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	result := drive.StepResult{Line: "ok"}
	if queue := b.script[k]; len(queue) > 0 {
		result, b.script[k] = queue[0], queue[1:]
	}
	if b.refuse {
		return drive.StepResult{Line: "refused"}
	}
	if !result.RateLimited {
		next := "human: done"
		if queue := b.nextAfter[k]; len(queue) > 0 {
			next, b.nextAfter[k] = queue[0], queue[1:]
		}
		b.find(k).Next = next
	}
	return result
}

func (b *board) find(k drive.Key) *drive.Row {
	for _, r := range b.rows {
		if r.Key() == k {
			return r
		}
	}
	return nil
}

func (b *board) startedKeys() []drive.Key {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.started)
}

func newBoard(t *testing.T) *board {
	t.Helper()
	b := &board{script: map[drive.Key][]drive.StepResult{}, block: map[drive.Key]chan struct{}{},
		nextAfter: map[drive.Key][]string{}, events: make(chan drive.Key, 64)}
	t.Cleanup(func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, ch := range append([]chan struct{}{b.gate}, slices.Collect(maps.Values(b.block))...) {
			if ch == nil {
				continue
			}
			select {
			case <-ch:
			default:
				close(ch)
			}
		}
	})
	return b
}

// hold makes every step wait until the test ends (or release is called).
func (b *board) hold() {
	b.mu.Lock()
	b.gate = make(chan struct{})
	b.mu.Unlock()
}

// row adds a row with Python's defaults.
func (b *board) row(unit, nxt string, edit func(*drive.Row)) *drive.Row {
	r := &drive.Row{TaskID: "t", Unit: unit, Phase: "tdd", TDDStep: "red", TimeLeftS: new(100.0), OpsLeft: new(50),
		RepairsLeft: new(2), Next: nxt}
	if edit != nil {
		edit(r)
	}
	b.rows = append(b.rows, r)
	return r
}

func (b *board) lanes(maxLanes int, units ...string) {
	b.row("", drive.BoardNextLanesInFlight, func(r *drive.Row) { r.MaxLanes = maxLanes })
	for _, u := range units {
		b.row(u, "red: red", nil)
	}
}

type sched struct {
	*drive.Scheduler
	slept []time.Duration
	now   time.Duration
}

func newSched(b *board) *sched {
	s := &sched{}
	s.Scheduler = drive.NewScheduler(b, b, drive.SchedulerOptions{
		LaneCap: 4, BackoffBase: 10, BackoffMax: 25,
		Sleep: func(d time.Duration) { s.slept, s.now = append(s.slept, d), s.now+d },
		Now:   func() time.Time { return time.Unix(0, 0).Add(s.now) },
		Out:   io.Discard,
	})
	return s
}

func keys(in *drive.Inflight) []drive.Key {
	var out []drive.Key
	for _, r := range in.Rows() {
		out = append(out, r.Key())
	}
	slices.SortFunc(out, func(a, b drive.Key) int { return strings.Compare(a.Unit, b.Unit) })
	return out
}

func untilQuiet(t *testing.T, s *sched, task string) {
	t.Helper()
	for range 100 {
		moved, err := s.RunTask(task)
		if err != nil {
			t.Fatal(err)
		}
		if !moved {
			return
		}
	}
	t.Fatal("the scheduler never settled")
}

func limited() drive.StepResult {
	return drive.StepResult{Line: "red rate-limited: 429", RateLimited: true}
}

func TestARateLimitedRowWaitsOutADoublingCappedBackoffAndUsesNoAttempt(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.row("", "red: red", nil)
	b.script[drive.Key{Task: "t"}] = []drive.StepResult{limited(), limited(), limited(), limited()}
	s := newSched(b)
	untilQuiet(t, s, "t")
	if want := []time.Duration{10 * time.Second, 20 * time.Second, 25 * time.Second, 25 * time.Second}; !reflect.DeepEqual(s.slept, want) {
		t.Errorf("sleeps = %v, want %v", s.slept, want)
	}
	if got := b.startedKeys(); len(got) != 5 {
		t.Errorf("%d steps started, want 5", len(got))
	}
	if next := b.rows[0].Next; next != "human: done" {
		t.Errorf("next = %q", next)
	}
	if stuck := s.Stuck(); len(stuck) != 0 {
		t.Errorf("stuck = %v", stuck)
	}
}

func TestTheBackoffDoublesWithEachRefusalOfTheSameStepAndStartsOverAfterAStepGoesThrough(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.row("", "red: red", nil)
	k := drive.Key{Task: "t"}
	b.script[k] = []drive.StepResult{limited(), limited(), limited(), limited(), {Line: "ok"}, limited(), limited()}
	b.nextAfter[k] = []string{"red: green", "red: refactor"}
	s := newSched(b)
	s.BackoffMax = 1000
	untilQuiet(t, s, "t")
	var want []time.Duration
	for _, sec := range []int{10, 20, 40, 80, 10, 20} {
		want = append(want, time.Duration(sec)*time.Second)
	}
	if !reflect.DeepEqual(s.slept, want) {
		t.Errorf("sleeps = %v, want %v", s.slept, want)
	}
}

func TestARowRefusedOverAndOverIsGivenUpOnAsStuck(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.row("", "red: red", nil)
	for range 20 {
		b.script[drive.Key{Task: "t"}] = append(b.script[drive.Key{Task: "t"}], limited())
	}
	s := newSched(b)
	untilQuiet(t, s, "t")
	if got := len(b.startedKeys()); got != drive.MaxConsecutiveRateLimitRetries+1 {
		t.Errorf("%d steps, want %d", got, drive.MaxConsecutiveRateLimitRetries+1)
	}
	why := s.Stuck()[drive.Key{Task: "t"}]
	if !strings.Contains(why, "rate limited") || !strings.Contains(why, "429") || s.StuckReason("t") != why {
		t.Errorf("stuck = %q, reason %q", why, s.StuckReason("t"))
	}
	if s.StuckReason("other") != "" {
		t.Error("another run is stuck too")
	}
}

func TestAStuckReasonIsCutAt200Characters(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.row("", "red: red", nil)
	long := drive.StepResult{Line: strings.Repeat("é", 300), RateLimited: true}
	for range 8 {
		b.script[drive.Key{Task: "t"}] = append(b.script[drive.Key{Task: "t"}], long)
	}
	s := newSched(b)
	untilQuiet(t, s, "t")
	if got := len([]rune(s.StuckReason("t"))); got != 200 {
		t.Errorf("reason has %d characters, want 200", got)
	}
}

func TestARateLimitLowersThePoolByOneDownToOne(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.lanes(3, "U1", "U2", "U3")
	s := newSched(b)
	rows, _ := b.Rows()
	if got := s.Limit(rows); got != 3 {
		t.Fatalf("limit = %d, want 3", got)
	}
	settle := func(unit string) {
		if _, err := s.Settle(*b.find(drive.Key{Task: "t", Unit: unit}), limited()); err != nil {
			t.Fatal(err)
		}
	}
	settle("U1")
	if got := s.Limit(rows); got != 2 {
		t.Errorf("after one rate limit: limit = %d, want 2", got)
	}
	settle("U2")
	settle("U3")
	if got := s.Limit(rows); got != 1 {
		t.Errorf("after three: limit = %d, want 1", got)
	}
}

func TestLaneStepsStartUpToTheRunsMaxLanesAndTheCap(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.lanes(2, "U1", "U2", "U3")
	b.hold()
	s := newSched(b)
	in := drive.NewInflight(4)
	if err := s.Fill(in, "t", map[drive.Key]bool{}, false, false); err != nil {
		t.Fatal(err)
	}
	want := []drive.Key{{Task: "t", Unit: "U1"}, {Task: "t", Unit: "U2"}}
	if got := keys(in); !reflect.DeepEqual(got, want) {
		t.Errorf("started %v, want %v", got, want)
	}
	rows, _ := b.Rows()
	s.LaneCap = 1
	if got := s.Limit(rows); got != 1 {
		t.Errorf("limit with a cap of 1 = %d", got)
	}
	s.LaneCap = 8
	if got := s.Limit(rows); got != 2 {
		t.Errorf("limit with a cap of 8 = %d, want max_lanes 2", got)
	}
}

func TestALaneThatWasRateLimitedIsNotStartedBeforeItsBackoffEnds(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.lanes(2, "U1", "U2")
	s := newSched(b)
	if _, err := s.Settle(*b.find(drive.Key{Task: "t", Unit: "U1"}), limited()); err != nil {
		t.Fatal(err)
	}
	in := drive.NewInflight(4)
	if err := s.Fill(in, "t", map[drive.Key]bool{}, false, false); err != nil {
		t.Fatal(err)
	}
	if got, want := keys(in), []drive.Key{{Task: "t", Unit: "U2"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("started %v, want only %v", got, want)
	}
	in.Wait()
	s.now += 9 * time.Second
	early := drive.NewInflight(4)
	if err := s.Fill(early, "t", map[drive.Key]bool{}, false, false); err != nil {
		t.Fatal(err)
	}
	if got := keys(early); len(got) != 0 {
		t.Errorf("started %v one second before the backoff ended", got)
	}
	s.now += time.Second
	again := drive.NewInflight(4)
	if err := s.Fill(again, "t", map[drive.Key]bool{}, false, false); err != nil {
		t.Fatal(err)
	}
	if got, want := keys(again), []drive.Key{{Task: "t", Unit: "U1"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("started %v, want %v", got, want)
	}
}

func TestRowsWithNoStepOfTheirOwnAreNeitherSteppedNorStuck(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.lanes(4, "U1", "U2", "U3", "U4")
	b.find(drive.Key{Task: "t", Unit: "U2"}).Next, b.find(drive.Key{Task: "t", Unit: "U2"}).Waiting = "waiting: after U1", "after U1"
	b.find(drive.Key{Task: "t", Unit: "U3"}).Next = "human: answer 'q'"
	b.find(drive.Key{Task: "t", Unit: "U4"}).Busy = true
	s := newSched(b)
	moved, err := s.RunTask("t")
	if err != nil || !moved {
		t.Fatalf("RunTask = %v, %v", moved, err)
	}
	if got, want := b.startedKeys(), []drive.Key{{Task: "t", Unit: "U1"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("started %v, want %v", got, want)
	}
	if stuck := s.Stuck(); len(stuck) != 0 {
		t.Errorf("stuck = %v", stuck)
	}
	if got := b.find(drive.Key{Task: "t", Unit: "U3"}).WaitingReason(); got != "human: answer 'q'" {
		t.Errorf("waiting reason = %q", got)
	}
	if got := b.find(drive.Key{Task: "t", Unit: "U2"}).WaitingReason(); got != "" {
		t.Errorf("a lane waiting for its after units has reason %q", got)
	}
}

func TestIntegrationGoesOneLaneAtATimeAndAloneAmongRunSteps(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.lanes(3, "U1", "U2", "U3")
	b.find(drive.Key{Task: "t", Unit: "U1"}).Next = drive.BoardNextIntegrateLane
	b.find(drive.Key{Task: "t", Unit: "U2"}).Next = drive.BoardNextIntegrateLane
	b.hold()
	s := newSched(b)
	in := drive.NewInflight(4)
	if err := s.Fill(in, "t", map[drive.Key]bool{}, false, false); err != nil {
		t.Fatal(err)
	}
	if got, want := keys(in), []drive.Key{{Task: "t", Unit: "U1"}, {Task: "t", Unit: "U3"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("started %v, want %v", got, want)
	}

	b2 := newBoard(t)
	b2.row("", "tdd-step", func(r *drive.Row) { r.MaxLanes = 3 })
	b2.row("U1", "red: red", nil)
	b2.hold()
	in = drive.NewInflight(4)
	if err := newSched(b2).Fill(in, "t", map[drive.Key]bool{}, false, false); err != nil {
		t.Fatal(err)
	}
	if got, want := keys(in), []drive.Key{{Task: "t"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("a run step started with %v, want it alone", got)
	}
}

func TestARunStepWaitsForTheLanesInFlightAndNoLaneStartsBesideIt(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.row("U1", "red: red", nil)
	b.row("", "tdd-step", func(r *drive.Row) { r.MaxLanes = 3 })
	b.hold()
	in := drive.NewInflight(4)
	if err := newSched(b).Fill(in, "t", map[drive.Key]bool{}, false, false); err != nil {
		t.Fatal(err)
	}
	if got, want := keys(in), []drive.Key{{Task: "t", Unit: "U1"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("started %v, want the lane alone", got)
	}
}

func TestAStepThatLeavesItsLaneWhereItWasIsNotRetriedAndStarvesNoSibling(t *testing.T) {
	t.Parallel()
	for _, maxLanes := range []int{1, 2} {
		b := newBoard(t)
		b.refuse = true
		b.lanes(maxLanes, "U1", "U2")
		s := newSched(b)
		untilQuiet(t, s, "t")
		got := b.startedKeys()
		slices.SortFunc(got, func(a, b drive.Key) int { return strings.Compare(a.Unit, b.Unit) })
		if want := []drive.Key{{Task: "t", Unit: "U1"}, {Task: "t", Unit: "U2"}}; !reflect.DeepEqual(got, want) {
			t.Errorf("max_lanes %d: started %v, want each lane once", maxLanes, got)
		}
		if len(s.Stuck()) != 2 || !strings.Contains(s.Stuck()[drive.Key{Task: "t", Unit: "U1"}], "did not move the run") {
			t.Errorf("max_lanes %d: stuck = %v", maxLanes, s.Stuck())
		}
	}
}

func TestALaneThatKeepsMovingCannotStarveOneThatHasNotHadItsTurn(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.lanes(1, "U1", "U2")
	u1, u2 := drive.Key{Task: "t", Unit: "U1"}, drive.Key{Task: "t", Unit: "U2"}
	b.nextAfter[u1] = []string{"red: green", "red: refactor", "red: final"}
	s := newSched(b)
	if moved, err := s.RunTask("t"); err != nil || !moved {
		t.Fatalf("RunTask = %v, %v", moved, err)
	}
	got := b.startedKeys()
	if len(got) < 2 || got[0] != u1 || got[1] != u2 {
		t.Errorf("steps started in the order %v: U2 must get its turn before U1's second step", got)
	}
}

func TestALaneThatFinishesAStepStartsItsNextWhileASiblingStillRuns(t *testing.T) {
	t.Parallel()
	b := newBoard(t)
	b.lanes(2, "U1", "U2")
	u1, u2 := drive.Key{Task: "t", Unit: "U1"}, drive.Key{Task: "t", Unit: "U2"}
	b.nextAfter[u1] = []string{"red: green"}
	siblingGate := make(chan struct{})
	b.block[u2] = siblingGate
	s := newSched(b)
	finished := make(chan error, 1)
	go func() {
		_, err := s.RunTask("t")
		finished <- err
	}()
	var heard []drive.Key
	for len(heard) < 3 {
		select {
		case k := <-b.events:
			heard = append(heard, k)
		case <-time.After(10 * time.Second):
			t.Fatalf("only %v started while U2 was still running", heard)
		}
	}
	select {
	case err := <-finished:
		t.Fatalf("RunTask ended (%v) while U2 was still running", err)
	default:
	}
	close(siblingGate)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	count := map[drive.Key]int{}
	for _, k := range heard {
		count[k]++
	}
	if count[u1] != 2 || count[u2] != 1 {
		t.Errorf("steps started: %v, want U1 twice and U2 once", heard)
	}
}

func TestThePositionOfARowCountsTheTddStepCycleAndQC(t *testing.T) {
	t.Parallel()
	base := drive.Row{Phase: "tdd", Next: "red: red", TDDStep: "refactor", Cycle: 0}
	next := base
	next.Cycle = 1
	if base.Position() == next.Position() {
		t.Error("a refactor into the next red must count as moving the run")
	}
	passed := base
	passed.StaticPassed = 1
	if base.Position() == passed.Position() {
		t.Error("a static check passed must count as moving the run")
	}
	reviewing := base
	reviewing.QCStep = "review"
	if base.Position() == reviewing.Position() {
		t.Error("a new QC step must count as moving the run")
	}
	cand := base
	cand.Candidate = "abc"
	if base.Position() == cand.Position() {
		t.Error("a new candidate must count as moving the run")
	}
}

func TestWaitingReasonNamesTheBudgetThatIsSpent(t *testing.T) {
	t.Parallel()
	const stop = " budget exhausted; stop it or prepare it again with --supersede"
	ok := func() drive.Row {
		return drive.Row{Next: "red: red", TimeLeftS: new(1.0), OpsLeft: new(1), RepairsLeft: new(0)}
	}
	cases := []struct {
		name string
		edit func(*drive.Row)
		want string
	}{
		{"all left", func(*drive.Row) {}, ""},
		{"time 0", func(r *drive.Row) { r.TimeLeftS = new(0.0) }, "time" + stop},
		{"time just under 1", func(r *drive.Row) { r.TimeLeftS = new(0.5) }, "time" + stop},
		{"ops 0", func(r *drive.Row) { r.OpsLeft = new(0) }, "operation" + stop},
		{"repairs -1", func(r *drive.Row) { r.RepairsLeft = new(-1) }, "repair" + stop},
		{"time first", func(r *drive.Row) { r.TimeLeftS, r.OpsLeft, r.RepairsLeft = new(0.0), new(0), new(-1) }, "time" + stop},
		{"ops before repairs", func(r *drive.Row) { r.OpsLeft, r.RepairsLeft = new(0), new(-1) }, "operation" + stop},
		{"no budget on the row", func(r *drive.Row) { r.TimeLeftS, r.OpsLeft, r.RepairsLeft = nil, nil, nil }, ""},
		{"busy hides a spent budget", func(r *drive.Row) { r.Busy, r.OpsLeft = true, new(0) }, ""},
		{"a person has it", func(r *drive.Row) { r.Next, r.OpsLeft = "human: answer 'q'", new(0) }, "human: answer 'q'"},
		{"stopped", func(r *drive.Row) { r.Next = "stopped: x" }, "stopped: x"},
	}
	for _, c := range cases {
		row := ok()
		c.edit(&row)
		if got := row.WaitingReason(); got != c.want {
			t.Errorf("%s: reason %q, want %q", c.name, got, c.want)
		}
	}
}

func TestOnlyARowWithAStepOfItsOwnIsSteppable(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		row  drive.Row
		want bool
	}{
		"plain":            {drive.Row{Next: "red: red"}, true},
		"lanes in flight":  {drive.Row{Next: drive.BoardNextLanesInFlight}, false},
		"waiting field":    {drive.Row{Next: "red: red", Waiting: "after U1"}, false},
		"waiting next":     {drive.Row{Next: "waiting: after U1"}, false},
		"busy":             {drive.Row{Next: "red: red", Busy: true}, false},
		"human":            {drive.Row{Next: "human: merge"}, false},
		"budget spent":     {drive.Row{Next: "qc", OpsLeft: new(0)}, false},
		"deterministic ok": {drive.Row{Next: "qc"}, true},
	}
	for name, c := range cases {
		if got := c.row.Steppable(); got != c.want {
			t.Errorf("%s: steppable = %v, want %v", name, got, c.want)
		}
	}
}

func TestALaneRowIsNamedAndAimedAtItsLane(t *testing.T) {
	t.Parallel()
	lane := drive.Row{TaskID: "demo-1", Unit: "U2"}
	run := drive.Row{TaskID: "demo-1"}
	if lane.Label() != "demo-1@U2" || lane.Key() != (drive.Key{Task: "demo-1", Unit: "U2"}) ||
		!reflect.DeepEqual(lane.UnitArgs(), []string{"--unit", "U2"}) {
		t.Errorf("lane: %q %v %v", lane.Label(), lane.Key(), lane.UnitArgs())
	}
	if run.Label() != "demo-1" || run.UnitArgs() != nil {
		t.Errorf("run: %q %v", run.Label(), run.UnitArgs())
	}
}
