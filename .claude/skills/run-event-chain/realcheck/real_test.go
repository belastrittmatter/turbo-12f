// Package realcheck runs the real t12 code against the properties of ../model/RunChain.tla.
// It is not part of `go test ./...` (a directory under .claude is skipped by wildcards); run it
// with ../check.sh or `go -C factory test ./.claude/skills/run-event-chain/realcheck/`.
//
// TestChain* tests must pass (they include the regression test of the fixed finding F1). TestFinding*
// tests state a property the code is known to break at the sync commit (F3, see ../SKILL.md, findings);
// they are expected to fail until the code is fixed.
package realcheck

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/tests/support/lanestate"
)

// rounds is how many fresh runs the stress test drives. The model checker covers every order; this
// samples real schedules of the real locks, so more rounds make a missed lock more likely to show.
var rounds = envInt("RUN_EVENT_CHAIN_ROUNDS", 30)

func envInt(key string, fallback int) int {
	var n int
	if _, err := fmt.Sscan(os.Getenv(key), &n); err != nil || n < 1 {
		return fallback
	}
	return n
}

// fixture is a state home holding a run in phase tdd with one active lane per unit, and the
// "prepared" event prepare.go writes. Nothing else about the run matters to the lock protocol.
func fixture(t *testing.T, units ...string) (home string, run model.Run) {
	t.Helper()
	home = lanestate.Home(t)
	run = lanestate.Run(t)
	for _, u := range units {
		lane := lanestate.Lane(home, run, u, "active", nil)
		lanestate.Save(t, home, lane)
		model.SyncLaneRow(run, lane)
	}
	if err := model.SaveRun(home, run); err != nil {
		t.Fatal(err)
	}
	if _, err := model.AppendEvent(home, run, "prepared", nil); err != nil {
		t.Fatal(err)
	}
	return home, run
}

// t12 runs one real command of the CLI in this process and reports its exit code and stderr.
func t12(home string, args ...string) (int, string) {
	var out, errOut bytes.Buffer
	full := append(append([]string{}, args[0]), "--home", home, "--task-id", lanestate.Task)
	full = append(full, args[1:]...)
	code := cli.Main(full, &out, &errOut, cli.Deps{})
	return code, errOut.String()
}

// verifyNow is what `t12 verify` does for the event chain: under the run lock, VerifyChain on the stored run.
func verifyNow(home string) ([]string, error) {
	var problems []string
	err := model.WithRunLock(home, lanestate.Task, func() error {
		run, err := model.LoadRun(home, lanestate.Task)
		if err != nil {
			return err
		}
		problems = model.VerifyChain(home, run)
		return nil
	})
	return problems, err
}

// serialWrite stands in for a serial command that holds the run lock for its whole length (cmdProbe,
// pause.go runCommand): load, edit, SaveRun, AppendEvent, all under WithRunLock.
func serialWrite(home string, n int) (bool, error) {
	err := model.WithRunLock(home, lanestate.Task, func() error {
		run, err := model.LoadRun(home, lanestate.Task)
		if err != nil {
			return err
		}
		run["probes"] = []any{map[string]any{"name": fmt.Sprint("p", n), "passed": true}}
		if err := model.SaveRun(home, run); err != nil {
			return err
		}
		_, err = model.AppendEvent(home, run, "probed", map[string]any{"n": n})
		return err
	})
	return err == nil, err
}

func canonical(t *testing.T, v any) string {
	t.Helper()
	b, err := store.Canonical(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestChainSurvivesConcurrentLaneAndRunCommands is P1, P2 and P3 of the model on the real code: lane
// commands (`escalate --unit`, which saves through stepHost.saveWith's lane branch), a serial writer, one
// `pause`, and a verifier all run at once on one run; afterwards, and while they run, the log is one intact
// chain, `verify` is clean, every command that succeeded left exactly one event, and each lane's row in the
// run record equals its lane record.
func TestChainSurvivesConcurrentLaneAndRunCommands(t *testing.T) {
	units := []string{"U1", "U2", "U3"}
	for round := range rounds {
		home, _ := fixture(t, units...)
		var wg sync.WaitGroup
		var mu sync.Mutex
		succeeded := 0
		ok := func() { mu.Lock(); succeeded++; mu.Unlock() }
		var verifyProblems []string
		stop := make(chan struct{})
		verifierDone := make(chan struct{})
		go func() {
			defer close(verifierDone)
			for {
				select {
				case <-stop:
					return
				default:
					time.Sleep(time.Millisecond)
				}
				if problems, err := verifyNow(home); err == nil && len(problems) > 0 {
					mu.Lock()
					verifyProblems = append(verifyProblems, problems...)
					mu.Unlock()
				}
			}
		}()
		for _, u := range units {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range 3 {
					if code, _ := t12(home, "escalate", "--unit", u, "--question", fmt.Sprint("q", i)); code == 0 {
						ok()
					}
				}
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 2 {
				if done, _ := serialWrite(home, i); done {
					ok()
				}
			}
		}()
		if round%3 == 0 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				time.Sleep(time.Duration(round%5) * time.Millisecond)
				if code, _ := t12(home, "pause", "--reason", "stress"); code == 0 {
					ok()
				}
			}()
		}
		wg.Wait()
		close(stop)
		<-verifierDone

		run, err := model.LoadRun(home, lanestate.Task)
		if err != nil {
			t.Fatal(err)
		}
		if problems := model.VerifyChain(home, run); len(problems) > 0 {
			t.Fatalf("round %d: the event log is not one intact chain: %q", round, problems)
		}
		if len(verifyProblems) > 0 {
			t.Fatalf("round %d: `verify` reported a problem while commands were running: %q", round, verifyProblems)
		}
		events, err := model.ReadEvents(model.EventsPath(home, lanestate.Task), lanestate.Task)
		if err != nil {
			t.Fatal(err)
		}
		if want := 1 + succeeded; len(events) != want {
			t.Fatalf("round %d: %d events in the log, want %d (the prepared event and one per command that succeeded)", round, len(events), want)
		}
		rows := map[string]any{}
		for _, entry := range model.List(run["lanes"]) {
			rows[model.Str(model.Obj(entry)["unit"])] = entry
		}
		for _, u := range units {
			lane, err := model.LoadLane(home, lanestate.Task, u)
			if err != nil {
				t.Fatal(err)
			}
			if got, want := canonical(t, rows[u]), canonical(t, model.LaneRow(lane)); got != want {
				t.Fatalf("round %d: lane %s: the run record's row is %s, the lane's own record gives %s (an update was lost)", round, u, got, want)
			}
		}
	}
}

// TestChainLaneEventNotRecordedAfterPause is F1, fixed: `pause` (or `stop`) ran between a lane command's
// early phase check and its save, and the lane command's result must not be recorded. The lane branch of
// saveWith reloads the run under the lock and refuses a paused, stopped or local-verified run (runMoved)
// before it saves the lane, the run or an event.
// The test holds the run lock the way a running serial command would, lets a real `escalate --unit` pass its
// phase check and wait for that lock, then pauses the run (the load, Transition, SaveRun, AppendEvent that
// cmdPause performs) and releases the lock.
func TestChainLaneEventNotRecordedAfterPause(t *testing.T) {
	home, _ := fixture(t, "U1")
	before, err := model.LoadLane(home, lanestate.Task, "U1")
	if err != nil {
		t.Fatal(err)
	}
	want := canonical(t, before)
	started, proceed, held := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		held <- model.WithRunLock(home, lanestate.Task, func() error {
			close(started)
			<-proceed
			run, err := model.LoadRun(home, lanestate.Task)
			if err != nil {
				return err
			}
			if err := model.Transition(run, "paused"); err != nil {
				return err
			}
			if err := model.SaveRun(home, run); err != nil {
				return err
			}
			_, err = model.AppendEvent(home, run, "paused", map[string]any{"reason": "operator"})
			return err
		})
	}()
	<-started
	type result struct {
		code int
		msg  string
	}
	lane := make(chan result, 1)
	go func() {
		code, msg := t12(home, "escalate", "--unit", "U1", "--question", "late")
		lane <- result{code, msg}
	}()
	time.Sleep(500 * time.Millisecond) // long enough for escalate to pass its phase check and block on the run lock
	close(proceed)
	if err := <-held; err != nil {
		t.Fatal(err)
	}
	res := <-lane
	events, err := model.ReadEvents(model.EventsPath(home, lanestate.Task), lanestate.Task)
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, e := range events {
		types = append(types, model.Str(e["type"]))
	}
	halted := false
	for _, typ := range types {
		if halted && typ == "human-contact" {
			t.Fatalf("F1: a lane's result was recorded after the run was paused: events %s; escalate exited %d %q",
				strings.Join(types, " -> "), res.code, strings.TrimSpace(res.msg))
		}
		halted = halted || typ == "paused"
	}
	if res.code == 0 {
		t.Fatalf("F1: escalate reported success on a run paused under it: events %s", strings.Join(types, " -> "))
	}
	after, err := model.LoadLane(home, lanestate.Task, "U1")
	if err != nil {
		t.Fatal(err)
	}
	if got := canonical(t, after); got != want {
		t.Fatalf("F1: the lane record changed although nothing was recorded: %s, was %s", got, want)
	}
}

// TestFindingConcurrentRejectionsForkTheArchivedLog is F3: a worker that started on a run that has since been
// superseded is turned away by RejectSuperseded, which appends "worker-output-rejected" to the archived run's
// log. A lane call (`act --unit`) holds only its own lane lock, so rejections from different lanes append to
// that one log with no common lock, and two of them can read the same tail.
// The check is the real model.VerifyChain on the archived log, copied under a live name.
func TestFindingConcurrentRejectionsForkTheArchivedLog(t *testing.T) {
	units := []string{"U1", "U2", "U3", "U4", "U5", "U6"}
	for round := range rounds {
		home, run := fixture(t, units...)
		run["run_id"] = "new-run"
		if err := model.SaveRun(home, run); err != nil {
			t.Fatal(err)
		}
		old := model.Clone(run)
		old["run_id"] = "old-run"
		archived := model.EventsPath(home, lanestate.Task+".superseded-1")
		if err := store.SaveJSON(model.RunPath(home, lanestate.Task+".superseded-1"), old); err != nil {
			t.Fatal(err)
		}
		if _, err := model.AppendEventTo(archived, old, "prepared", nil); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for _, u := range units {
			wg.Add(1)
			go func() {
				defer wg.Done()
				t12(home, "act", "--unit", u, "--role", "red", "--session", "s", "--input", "x.json", "--run-id", "old-run")
			}()
		}
		wg.Wait()

		copyHome := lanestate.Home(t)
		data, err := os.ReadFile(archived)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(model.EventsPath(copyHome, lanestate.Task), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if problems := model.VerifyChain(copyHome, old); len(problems) > 0 {
			t.Fatalf("FINDING F3: round %d: %d concurrent rejections left the superseded run's archived log broken: %q", round, len(units), problems)
		}
	}
}
