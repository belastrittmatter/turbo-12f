package drive_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/drive"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

// world is a board with a few runs and the commands that move them along a fixed flow.
type world struct {
	r     *rig
	mu    sync.Mutex
	tasks []string
	next  map[string]string
	phase map[string]string
	// flow is where a step that moves a run leaves it: next, phase.
	flow map[string][2]string
	// stays makes the named step leave its run where it was.
	stays map[string]bool
	// queue is what each call of t12-queue prints; started adds demo-1.
	queue []string
	// boardErr makes the board fail.
	boardErr string
}

func newWorld(t *testing.T) *world {
	r := newRig(t)
	w := &world{r: r, next: map[string]string{}, phase: map[string]string{}, stays: map[string]bool{},
		flow: map[string][2]string{"qc": {"human: merge", "local-verified"}, "red: red": {"human: merge", "local-verified"}}}
	r.cmd.handle = w.handle
	r.act = func([]string) drive.Result { w.advance("demo-1"); return drive.Result{Stdout: "accepted\n"} }
	return w
}

func (w *world) add(task, next, phase string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tasks = append(w.tasks, task)
	w.next[task], w.phase[task] = next, phase
	w.r.writeRun(task, obj{"phase": phase})
}

func (w *world) advance(task string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	to := w.flow[w.next[task]]
	w.next[task], w.phase[task] = to[0], to[1]
}

func (w *world) rowsJSON() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var rows []obj
	for _, task := range w.tasks {
		rows = append(rows, obj{"task_id": task, "unit": nil, "phase": w.phase[task], "candidate": nil, "tdd_step": "red",
			"cycle": 0, "qc_step": nil, "static_passed": 0, "time_left_s": 100, "ops_left": 50, "repairs_left": 2, "busy": false,
			"next": w.next[task], "waiting": nil, "max_lanes": 1})
	}
	data, _ := json.Marshal(rows)
	return string(data)
}

func (w *world) handle(argv []string, dir string) (drive.Result, error) {
	switch filepath.Base(argv[0]) {
	case "t12-queue":
		w.mu.Lock()
		out := ""
		if len(w.queue) > 0 {
			out, w.queue = w.queue[0], w.queue[1:]
		}
		w.mu.Unlock()
		if strings.Contains(out, "started demo-1") {
			w.add("demo-1", "qc", "qc")
		}
		return drive.Result{Stdout: out}, nil
	case "t12":
		switch argv[1] {
		case "board":
			if w.boardErr != "" {
				return drive.Result{Stderr: w.boardErr + "\n", Code: 1}, nil
			}
			return drive.Result{Stdout: w.rowsJSON()}, nil
		case "tdd-step", "check", "qc":
			task := argv[5]
			w.mu.Lock()
			stays := w.stays[w.next[task]]
			w.mu.Unlock()
			if !stays {
				w.advance(task)
			}
			return drive.Result{Stdout: argv[1] + " ran\n"}, nil
		}
	}
	return w.r.defaultHandle(argv, dir)
}

func (w *world) drive(t *testing.T) error {
	t.Helper()
	return w.r.d.Drive()
}

func TestTheLoopStepsEveryRunThenReportsWhatWaitsForAPerson(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.add("demo-1", "qc", "qc")
	w.r.d.NotifyCmd = []string{"notify"}
	if err := w.drive(t); err != nil {
		t.Fatal(err)
	}
	want := "demo-1: qc -> qc ran\n" +
		"demo-1: local-verified and ready to deliver by hand (the profile sets no delivery adapter)\n" +
		"waiting demo-1: human: merge\n"
	if got := w.r.out.String(); got != want {
		t.Errorf("output\n%s\nwant\n%s", got, want)
	}
	if got := w.r.cmd.of("notify"); !reflect.DeepEqual(got, [][]string{{"waiting demo-1: human: merge"}}) {
		t.Errorf("notifications = %v", got)
	}
	runs := 0
	for _, c := range w.r.cmd.of(bin + "/t12") {
		if c[0] == "qc" {
			runs++
		}
	}
	if runs != 1 {
		t.Errorf("qc ran %d times, want once", runs)
	}
}

func TestQueueAdmissionPrintsItsLinesAndAStartedRunCountsAsMoved(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.r.d.Queue, w.r.d.MaxActive = "/the/queue", 2
	w.queue = []string{"started demo-1\nskipped demo-2: busy\n", "nothing to start\n"}
	if err := w.drive(t); err != nil {
		t.Fatal(err)
	}
	if got := w.r.cmd.of(bin + "/t12-queue"); !reflect.DeepEqual(got, [][]string{
		{"--home", w.r.home, "--queue", "/the/queue", "--max", "2"}, {"--home", w.r.home, "--queue", "/the/queue", "--max", "2"}}) {
		t.Errorf("t12-queue calls = %v", got)
	}
	out := w.r.out.String()
	for _, line := range []string{"queue: started demo-1\n", "queue: skipped demo-2: busy\n", "queue: nothing to start\n",
		"demo-1: qc -> qc ran\n"} {
		if !strings.Contains(out, line) {
			t.Errorf("no %q in\n%s", line, out)
		}
	}
	if strings.Index(out, "queue: started demo-1") > strings.Index(out, "demo-1: qc ->") {
		t.Errorf("a run is stepped after it is admitted:\n%s", out)
	}
}

func TestQueueLinesThatStartNothingDoNotMakeAnotherPass(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.r.d.Queue = "/the/queue"
	w.queue = []string{"waiting: demo-1 started late\n", "never asked\n"}
	if err := w.drive(t); err != nil {
		t.Fatal(err)
	}
	if got := len(w.r.cmd.of(bin + "/t12-queue")); got != 1 {
		t.Errorf("t12-queue ran %d times, want once", got)
	}
}

func TestNoQueueMeansNoAdmission(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.add("demo-1", "qc", "qc")
	if err := w.drive(t); err != nil {
		t.Fatal(err)
	}
	if got := w.r.cmd.of(bin + "/t12-queue"); len(got) != 0 {
		t.Errorf("t12-queue ran: %v", got)
	}
}

func TestAStepThatLeavesItsRunWhereItWasIsNotTakenAgainAndIsReportedWaiting(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.add("demo-1", "qc", "qc")
	w.stays["qc"] = true
	if err := w.drive(t); err != nil {
		t.Fatal(err)
	}
	runs := 0
	for _, c := range w.r.cmd.of(bin + "/t12") {
		if c[0] == "qc" {
			runs++
		}
	}
	if runs != 1 {
		t.Errorf("qc ran %d times, want once", runs)
	}
	if want := "waiting demo-1: qc did not move the run: qc ran\n"; !strings.HasSuffix(w.r.out.String(), want) {
		t.Errorf("output %q does not end with %q", w.r.out.String(), want)
	}
}

func TestARunThatIsLocalVerifiedIsDeliveredOncePerInvocation(t *testing.T) {
	t.Parallel()
	r, f := newForge(t, "gitlab")
	f.outcome = "rejected"
	w := &world{r: r, next: map[string]string{"demo-1": "human: merge"}, phase: map[string]string{"demo-1": "local-verified"},
		tasks: []string{"demo-1"}, stays: map[string]bool{}, flow: map[string][2]string{}}
	r.cmd.handle = func(argv []string, dir string) (drive.Result, error) {
		if filepath.Base(argv[0]) == "t12-queue" {
			return w.handle(argv, dir)
		}
		if len(argv) > 1 && argv[1] == "board" {
			return drive.Result{Stdout: w.rowsJSON()}, nil
		}
		return f.handle(argv, dir)
	}
	r.d.Queue = "/q"
	w.queue = []string{"started demo-2\n", "idle\n"}
	if err := r.d.Drive(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(r.out.String(), "did not confirm the delivery"); got != 1 {
		t.Errorf("delivery tried %d times in one invocation, want once:\n%s", got, r.out.String())
	}
	if got := len(r.cmd.of(bin + "/t12-queue")); got != 2 {
		t.Errorf("t12-queue ran %d times, want 2 passes", got)
	}
}

func TestABoardThatCannotBeReadStopsTheRunner(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.boardErr = "no such state home"
	err := w.drive(t)
	if err == nil || err.Error() != "board failed: no such state home" {
		t.Errorf("Drive = %v", err)
	}
}

func TestAQueueCommandThatCannotStartStopsTheRunner(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.r.d.Queue = "/q"
	inner := w.r.cmd.handle
	w.r.cmd.handle = func(argv []string, dir string) (drive.Result, error) {
		if filepath.Base(argv[0]) == "t12-queue" {
			return drive.Result{}, errors.New("no such file")
		}
		return inner(argv, dir)
	}
	if err := w.drive(t); err == nil || !strings.Contains(err.Error(), "t12-queue: no such file") {
		t.Errorf("Drive = %v", err)
	}
}

func TestARateLimitedWorkerIsRunAgainAfterTheBackoffWithTheSleepInjected(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.add("demo-1", "red: red", "tdd")
	w.r.d.BackoffBase, w.r.d.BackoffMax = 30, 600
	attempts := 0
	w.r.session = func(spec omprpc.Spec) omprpc.Outcome {
		attempts++
		if attempts < 3 {
			return omprpc.Outcome{Status: omprpc.StatusRateLimited, Detail: "429"}
		}
		spec.OnCall("red_ready", nil)
		return omprpc.Outcome{Status: omprpc.StatusAccepted}
	}
	if err := w.drive(t); err != nil {
		t.Fatal(err)
	}
	if want := []time.Duration{30 * time.Second, 60 * time.Second}; !reflect.DeepEqual(w.r.slept, want) {
		t.Errorf("slept %v, want %v", w.r.slept, want)
	}
	out := w.r.out.String()
	if !strings.Contains(out, "demo-1: rate limited; trying again in 30s, 1 fewer step(s) at once from now on\n") ||
		!strings.Contains(out, "trying again in 60s, 2 fewer step(s)") {
		t.Errorf("output\n%s", out)
	}
	if w.phase["demo-1"] != "local-verified" {
		t.Errorf("phase = %q", w.phase["demo-1"])
	}
}

// logEvent appends an event to the run's log the way t12 does, one JSON object per line.
func (r *rig) logEvent(task, kind string, detail obj) {
	r.t.Helper()
	line, err := json.Marshal(obj{"type": kind, "ts": 1700000000.5, "task_id": task, "detail": detail})
	if err != nil {
		r.t.Fatal(err)
	}
	_, err = r.h.DB.AppendChained(context.Background(), model.RunStream(task), model.GenesisPrev(task), func(seq int64, prev string) (db.EventRow, error) {
		return db.EventRow{Hash: db.BlobHash(line), Line: line}, nil
	})
	if err != nil {
		r.t.Fatal(err)
	}
}

// A run at QC step review is stepped by the two built-in review roles one after the other; once both
// approved, the next step is the deterministic check.
func TestBothReviewRolesStepTheRunInOrderAndThenCheckRunsIt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.add("demo-1", "reviewer-bugs: review", "qc")
	w.r.writeRun("demo-1", obj{"phase": "qc", "role_map": roleMap(), "qc": obj{"step": "review"},
		"candidate": obj{"commit": "abc"}, "required_reviews": []any{"reviewer-bugs", "reviewer-quality"}})
	w.flow["reviewer-bugs: review"] = [2]string{"reviewer-quality: review", "qc"}
	w.flow["reviewer-quality: review"] = [2]string{"check", "qc"}
	w.flow["check"] = [2]string{"human: merge", "local-verified"}
	w.r.session = func(spec omprpc.Spec) omprpc.Outcome {
		spec.OnCall("review", nil)
		return omprpc.Outcome{Status: omprpc.StatusAccepted}
	}
	if err := w.drive(t); err != nil {
		t.Fatal(err)
	}
	var roles, commands []string
	for _, c := range w.r.cmd.of(bin + "/t12") {
		switch c[0] {
		case "context":
			roles = append(roles, c[slices.Index(c, "--role")+1])
		case "check", "qc":
			commands = append(commands, c[0])
		}
	}
	if want := []string{"reviewer-bugs", "reviewer-quality"}; !reflect.DeepEqual(roles, want) {
		t.Errorf("review roles stepped = %v, want %v", roles, want)
	}
	if want := []string{"check"}; !reflect.DeepEqual(commands, want) {
		t.Errorf("deterministic commands = %v, want %v", commands, want)
	}
	if got := w.phase["demo-1"]; got != "local-verified" {
		t.Errorf("phase = %s", got)
	}
}
