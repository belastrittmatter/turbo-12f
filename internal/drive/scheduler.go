package drive

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What the board calls a run whose lanes are in flight, and a lane ready to be integrated.
const (
	BoardNextLanesInFlight = "lanes: in flight"
	BoardNextIntegrateLane = "tdd-step: integrate"
)

// Scheduler defaults.
const (
	LaneCap                        = 4
	BackoffBaseS                   = 30.0
	BackoffMaxS                    = 600.0
	MaxConsecutiveRateLimitRetries = 6
)

// Row is one line of `t12 board --json`: a run, or (Unit set) one lane of it. A null field reads
// as its zero value; the budget fields are pointers because null means "no budget left to count".
type Row struct {
	TaskID       string   `json:"task_id"`
	Unit         string   `json:"unit"`
	Phase        string   `json:"phase"`
	Candidate    string   `json:"candidate"`
	QCStep       string   `json:"qc_step"`
	TDDStep      string   `json:"tdd_step"`
	Cycle        int      `json:"cycle"`
	StaticPassed int      `json:"static_passed"`
	TimeLeftS    *float64 `json:"time_left_s"`
	OpsLeft      *int     `json:"ops_left"`
	RepairsLeft  *int     `json:"repairs_left"`
	Busy         bool     `json:"busy"`
	Next         string   `json:"next"`
	Waiting      string   `json:"waiting"`
	MaxLanes     int      `json:"max_lanes"`
	// Parallel lists the steps that may run at once, each one a step of its own: the reviews a
	// candidate still lacks. Next names the first of them. Empty off the review step.
	Parallel []string `json:"parallel"`
	// Step is the one of Parallel this copy of the row takes; empty for a row off the board.
	Step string `json:"-"`
}

// Key is a row's identity: the run, one lane of it, or one of the parallel steps of the run.
type Key struct{ Task, Unit, Step string }

// Position is where a run stands. A step that leaves it unchanged did not move the run, and
// taking it again would not either. The tdd step, QC step, cycle and passed-static count matter: a
// refactor that leads to the next red, or a static check passed with another still to run, leaves
// the phase and `next` alone.
type Position struct {
	Phase, Next, Candidate, QCStep, TDDStep string
	Cycle, StaticPassed                     int
}

func (r Row) Key() Key { return Key{r.TaskID, r.Unit, r.Step} }

// Action is the step the row takes: its Step when it is one of several parallel ones, else Next.
func (r Row) Action() string {
	if r.Step != "" {
		return r.Step
	}
	return r.Next
}

// parallelRows are the rows a board row stands for: one per step it lists as parallel (a step that
// is alone keeps its identity as the others finish), else the row itself.
func (r Row) parallelRows() []Row {
	if r.Unit != "" || len(r.Parallel) == 0 {
		return []Row{r}
	}
	rows := make([]Row, len(r.Parallel))
	for i, step := range r.Parallel {
		rows[i] = r
		rows[i].Step = step
	}
	return rows
}

// pending says the board row still lists step as one to take.
func (r Row) pending(step string) bool {
	return r.Next == step || slices.Contains(r.Parallel, step)
}

func (r Row) Position() Position {
	return Position{r.Phase, r.Next, r.Candidate, r.QCStep, r.TDDStep, r.Cycle, r.StaticPassed}
}

// Label is how a row is named in the log and in notifications: `task`, or `task@unit`.
func (r Row) Label() string {
	if r.Unit != "" {
		return r.TaskID + "@" + r.Unit
	}
	return r.TaskID
}

// UnitArgs are the `t12` arguments that aim a command at a lane row's lane; none for a run row.
func (r Row) UnitArgs() []string {
	if r.Unit != "" {
		return []string{"--unit", r.Unit}
	}
	return nil
}

// Steppable is whether a step can be taken for this row now. A run whose lanes are in flight,
// and a lane waiting for its `after` units, have no step of their own.
func (r Row) Steppable() bool {
	return !(r.Next == BoardNextLanesInFlight || r.Waiting != "" || strings.HasPrefix(r.Next, "waiting: ") ||
		r.Busy || r.WaitingReason() != "")
}

// WaitingReason is why no step can be taken for this run, or "" if one can.
func (r Row) WaitingReason() string {
	if strings.HasPrefix(r.Next, "human: ") || strings.HasPrefix(r.Next, "stopped: ") {
		return r.Next
	}
	if r.Busy {
		return ""
	}
	const stop = " budget exhausted; stop it or prepare it again with --supersede"
	switch {
	case r.TimeLeftS != nil && *r.TimeLeftS < 1:
		return "time" + stop
	case r.OpsLeft != nil && *r.OpsLeft < 1:
		return "operation" + stop
	case r.RepairsLeft != nil && *r.RepairsLeft < 0:
		return "repair" + stop
	}
	return ""
}

// StepResult is what a step left behind: a line for the log, and RateLimited when the provider
// refused the session, so no attempt was used and the step can run again later.
type StepResult struct {
	Line        string
	RateLimited bool
}

// Board lists the rows of every run.
type Board interface {
	Rows() ([]Row, error)
}

// Stepper takes the one step a row's `next` names.
type Stepper interface {
	Step(row Row) StepResult
}

// SchedulerOptions are the loop's tunables and its clock. Sleep and Now are injectable so a test
// runs a backoff without waiting. Out receives the log lines.
type SchedulerOptions struct {
	LaneCap                 int
	BackoffBase, BackoffMax float64 // seconds
	Sleep                   func(time.Duration)
	Now                     func() time.Time
	Out                     io.Writer
}

// Scheduler is the runner's loop state for one invocation: which steps did not move a row, when
// a rate-limited step may run again, and how far the pool has shrunk.
//
// A row is a run (no Unit) or one lane of a run. Steps of one run's lanes overlap, at most
// Limit at once; everything else runs one at a time per run, and runs are taken in turn. A step
// that leaves its row where it was is not taken again in this invocation, so a worker that
// cannot get past a refusal costs one call per invocation, not a loop.
//
// A Scheduler is used from one goroutine; the steps it starts run on their own.
type Scheduler struct {
	LaneCap                 int
	BackoffBase, BackoffMax float64
	Board                   Board
	Steps                   Stepper
	sleep                   func(time.Duration)
	now                     func() time.Time
	out                     io.Writer

	stuck     map[Key]string
	stuckList []Key
	readyAt   map[Key]time.Time
	rateHits  map[Key]int
	dropped   int
}

func NewScheduler(board Board, steps Stepper, o SchedulerOptions) *Scheduler {
	return &Scheduler{
		LaneCap: o.LaneCap, BackoffBase: o.BackoffBase, BackoffMax: o.BackoffMax,
		Board: board, Steps: steps, sleep: o.Sleep, now: o.Now, out: o.Out,
		stuck: map[Key]string{}, readyAt: map[Key]time.Time{}, rateHits: map[Key]int{},
	}
}

// Stuck is why each row given up on in this invocation was, by key.
func (s *Scheduler) Stuck() map[Key]string {
	out := make(map[Key]string, len(s.stuck))
	for k, v := range s.stuck {
		out[k] = v
	}
	return out
}

// StuckReason is why the first row of the run given up on was, or "".
func (s *Scheduler) StuckReason(taskID string) string {
	for _, k := range s.stuckList {
		if k.Task == taskID {
			return s.stuck[k]
		}
	}
	return ""
}

func (s *Scheduler) markStuck(k Key, why string) {
	if _, seen := s.stuck[k]; !seen {
		s.stuckList = append(s.stuckList, k)
	}
	s.stuck[k] = why
}

// Limit is how many steps of this run may be in flight: its max_lanes (or its parallel steps,
// when it has more) and the cap, less one for each rate limit met so far, never below one. With
// the pool down to one the parallel steps run one after the other.
func (s *Scheduler) Limit(rows []Row) int {
	width := 1
	for _, r := range rows {
		if r.Unit == "" {
			width = max(width, r.MaxLanes, len(r.Parallel))
			break
		}
	}
	return max(1, min(width, s.LaneCap)-s.dropped)
}

type flight struct {
	row    Row
	done   chan struct{}
	result StepResult
}

// Inflight is the steps one run has started and not yet settled.
type Inflight struct {
	flights  map[*flight]bool
	finished chan *flight
}

func NewInflight(capacity int) *Inflight {
	return &Inflight{flights: map[*flight]bool{}, finished: make(chan *flight, max(capacity, 1))}
}

// Rows are the rows of the steps in flight.
func (in *Inflight) Rows() []Row {
	var rows []Row
	for f := range in.flights {
		rows = append(rows, f.row)
	}
	return rows
}

// Wait blocks until every step in flight has finished. It settles nothing.
func (in *Inflight) Wait() {
	for f := range in.flights {
		<-f.done
	}
}

func (in *Inflight) start(steps Stepper, row Row) {
	f := &flight{row: row, done: make(chan struct{})}
	in.flights[f] = true
	go func() {
		f.result = steps.Step(row)
		close(f.done)
		in.finished <- f
	}()
}

func (s *Scheduler) rowsOf(taskID string) ([]Row, error) {
	all, err := s.Board.Rows()
	if err != nil {
		return nil, err
	}
	var rows []Row
	for _, r := range all {
		if r.TaskID == taskID {
			rows = append(rows, r)
		}
	}
	return rows, nil
}

// Fill starts every step this run can take now, up to its limit, and adds each row started to
// tried. freshOnly leaves out rows already in tried. With idleWait and nothing in flight, it waits
// out a rate-limit backoff rather than return empty-handed.
func (s *Scheduler) Fill(in *Inflight, taskID string, tried map[Key]bool, freshOnly, idleWait bool) error {
	for {
		rows, err := s.rowsOf(taskID)
		if err != nil {
			return err
		}
		running := map[Key]bool{}
		for f := range in.flights {
			running[f.row.Key()] = true
		}
		now := s.now()
		var delayed []Key
		for _, board := range rows {
			for _, row := range board.parallelRows() {
				k := row.Key()
				if _, stuck := s.stuck[k]; running[k] || stuck || !row.Steppable() || (freshOnly && tried[k]) {
					continue
				}
				if s.readyAt[k].After(now) {
					delayed = append(delayed, k)
					continue
				}
				if len(in.flights) >= s.Limit(rows) {
					break
				}
				if s.blocked(in, row) {
					continue
				}
				tried[k] = true
				in.start(s.Steps, row)
			}
		}
		if len(in.flights) > 0 || !(idleWait && len(delayed) > 0) {
			return nil
		}
		soonest := s.readyAt[delayed[0]]
		for _, k := range delayed[1:] {
			if s.readyAt[k].Before(soonest) {
				soonest = s.readyAt[k]
			}
		}
		s.sleep(max(0, soonest.Sub(now)))
	}
}

// blocked is whether the row must wait for what is in flight: a run-level step goes alone, except
// beside the other parallel steps of its run, and no lane starts beside one; only one lane
// integrates at a time.
func (s *Scheduler) blocked(in *Inflight, row Row) bool {
	if len(in.flights) == 0 {
		return false
	}
	if row.Step != "" {
		for f := range in.flights {
			if f.row.Step == "" {
				return true
			}
		}
		return false
	}
	if row.Unit == "" {
		return true
	}
	for f := range in.flights {
		if f.row.Unit == "" || row.Next == BoardNextIntegrateLane && f.row.Next == BoardNextIntegrateLane {
			return true
		}
	}
	return false
}

// Settle accounts for a finished step; true if it moved its row (or will be run again).
func (s *Scheduler) Settle(row Row, result StepResult) (bool, error) {
	k := row.Key()
	fmt.Fprintf(s.out, "%s: %s -> %s\n", row.Label(), row.Action(), result.Line)
	if result.RateLimited {
		s.rateHits[k]++
		hits := s.rateHits[k]
		s.dropped++
		if hits > MaxConsecutiveRateLimitRetries {
			why := fmt.Sprintf("%s was rate limited %d times: %s", row.Action(), hits, result.Line)
			s.markStuck(k, truncate(why, 200))
			return false, nil
		}
		delay := min(s.BackoffMax, s.BackoffBase*float64(int64(1)<<(hits-1)))
		s.readyAt[k] = s.now().Add(time.Duration(delay * float64(time.Second)))
		fmt.Fprintf(s.out, "%s: rate limited; trying again in %ss, %d fewer step(s) at once from now on\n",
			row.Label(), strconv.FormatFloat(delay, 'g', -1, 64), s.dropped)
		return true, nil
	}
	delete(s.rateHits, k)
	rows, err := s.rowsOf(row.TaskID)
	if err != nil {
		return false, err
	}
	for _, after := range rows {
		if after.TaskID != row.TaskID || after.Unit != row.Unit {
			continue
		}
		unmoved := after.Position() == row.Position()
		if row.Step != "" {
			unmoved = after.Phase == row.Phase && after.QCStep == row.QCStep && after.pending(row.Step)
		}
		if unmoved {
			s.markStuck(k, fmt.Sprintf("%s did not move the run: %s", row.Action(), result.Line))
			return false, nil
		}
	}
	return true, nil
}

// RunTask is one wave of steps for a run: each row it can step is stepped at least once. While a
// step is in flight, a lane that finishes starts its next one at once; when nothing is in flight
// only rows not yet stepped in this wave start, so a lane that keeps moving cannot starve one
// that has not had its turn. True if any step moved a row.
func (s *Scheduler) RunTask(taskID string) (bool, error) {
	in := NewInflight(s.LaneCap)
	tried := map[Key]bool{}
	moved := false
	if err := s.Fill(in, taskID, tried, false, true); err != nil {
		return moved, err
	}
	for len(in.flights) > 0 {
		batch := []*flight{<-in.finished}
	drain:
		for {
			select {
			case f := <-in.finished:
				batch = append(batch, f)
			default:
				break drain
			}
		}
		for _, f := range batch {
			delete(in.flights, f)
			ok, err := s.Settle(f.row, f.result)
			if err != nil {
				in.drainAll()
				return moved, err
			}
			moved = ok || moved
		}
		if err := s.Fill(in, taskID, tried, len(in.flights) == 0, false); err != nil {
			in.drainAll()
			return moved, err
		}
	}
	return moved, nil
}

// drainAll waits for every step still in flight, so none outlives the run's wave.
func (in *Inflight) drainAll() {
	in.Wait()
	in.flights = map[*flight]bool{}
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
