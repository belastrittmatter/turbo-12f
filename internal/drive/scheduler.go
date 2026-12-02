package drive

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	BoardNextLanesInFlight = "lanes: in flight"
	BoardNextIntegrateLane = "tdd-step: integrate"
)

const (
	LaneCap                        = 4
	BackoffBaseS                   = 30.0
	BackoffMaxS                    = 600.0
	MaxConsecutiveRateLimitRetries = 6
)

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
	Parallel     []string `json:"parallel"`
	Step         string   `json:"-"`
}

type Key struct{ Task, Unit, Step string }

type Position struct {
	Phase, Next, Candidate, QCStep, TDDStep string
	Cycle, StaticPassed                     int
}

func (r Row) Key() Key { return Key{r.TaskID, r.Unit, r.Step} }

func (r Row) Action() string {
	if r.Step != "" {
		return r.Step
	}
	return r.Next
}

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

func (r Row) pending(step string) bool {
	return r.Next == step || slices.Contains(r.Parallel, step)
}

func (r Row) Position() Position {
	return Position{r.Phase, r.Next, r.Candidate, r.QCStep, r.TDDStep, r.Cycle, r.StaticPassed}
}

func (r Row) Label() string {
	if r.Unit != "" {
		return r.TaskID + "@" + r.Unit
	}
	return r.TaskID
}

func (r Row) UnitArgs() []string {
	if r.Unit != "" {
		return []string{"--unit", r.Unit}
	}
	return nil
}

func (r Row) Steppable() bool {
	return !(r.Next == BoardNextLanesInFlight || r.Waiting != "" || strings.HasPrefix(r.Next, "waiting: ") ||
		r.Busy || r.WaitingReason() != "")
}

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

type StepResult struct {
	Line        string
	RateLimited bool
}

type Board interface {
	Rows() ([]Row, error)
}

type Stepper interface {
	Step(row Row) StepResult
}

type SchedulerOptions struct {
	LaneCap                 int
	BackoffBase, BackoffMax float64
	Sleep                   func(time.Duration)
	Now                     func() time.Time
	Out                     io.Writer
}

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

func (s *Scheduler) Stuck() map[Key]string {
	out := make(map[Key]string, len(s.stuck))
	for k, v := range s.stuck {
		out[k] = v
	}
	return out
}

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

type Inflight struct {
	flights  map[*flight]bool
	finished chan *flight
}

func NewInflight(capacity int) *Inflight {
	return &Inflight{flights: map[*flight]bool{}, finished: make(chan *flight, max(capacity, 1))}
}

func (in *Inflight) Rows() []Row {
	var rows []Row
	for f := range in.flights {
		rows = append(rows, f.row)
	}
	return rows
}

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
