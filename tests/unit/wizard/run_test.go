package wizard_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var busyRow = map[string]any{"task_id": "gh-7", "phase": "tdd", "next": "red: red", "busy": true}

func (w *world) queueTask() {
	w.t.Helper()
	dir := filepath.Join(w.wd, "state", "queue")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gh-7.json"), []byte("{}"), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func TestRunUsesTheWorkspaceValuesWithoutFlags(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", map[string]any{"omp_model": "provider/model"})
	w.queueTask()
	w.board(busyRow)
	r := w.wizard("run")
	if r.code != 0 || r.out != "" {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	runner := callsOf(w.log(), "t12-runner")
	state := filepath.Join(w.wd, "state")
	want := []string{"--home", state, "--queue", filepath.Join(state, "queue"), "--omp-model", "provider/model"}
	if len(runner) != 1 || runner[0].Exe != w.tool("t12-runner") || !reflect.DeepEqual(runner[0].Args, want) {
		t.Fatalf("runner = %v, want %v", runner, want)
	}

	w = newWorld(t)
	w.workspace("main", map[string]any{"omp_cmd": "omp --fast", "omp_profile": "p1", "omp_model": "m"})
	w.queueTask()
	w.wizard("run")
	state = filepath.Join(w.wd, "state")
	want = []string{"--home", state, "--queue", filepath.Join(state, "queue"), "--omp-cmd", "omp --fast", "--omp-profile", "p1", "--omp-model", "m"}
	if got := callsOf(w.log(), "t12-runner"); len(got) != 1 || !reflect.DeepEqual(got[0].Args, want) {
		t.Fatalf("runner = %v, want %v", got, want)
	}
}

func TestRunPrintsProgressWhileAStepRunsAndRestartsTheCountWhenTheStepChanges(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	w.queueTask()
	w.board(busyRow,
		map[string]any{"task_id": "gh-8", "phase": "tdd", "next": "red: red", "busy": false},
		map[string]any{"task_id": "gh-9", "phase": "qc", "next": nil, "busy": true})
	w.env["T12_WIZARD_PROGRESS_SECS"] = "1"
	w.exec.Ticks = 3
	w.exec.OnTick = func(n int) {
		if n == 2 {
			w.board(map[string]any{"task_id": "gh-7", "phase": "tdd", "next": "green: green", "busy": true},
				map[string]any{"task_id": "gh-9", "phase": "qc", "next": nil, "busy": true})
		}
	}
	r := w.wizard("run")
	if r.code != 0 {
		t.Fatal(r.all())
	}
	want := []string{
		"gh-7: red: red, running for 1s", // tick 1: gh-8 is not busy and never shown
		"gh-9: qc, running for 1s",
		"gh-7: green: green, running for 1s", // tick 2: a new step counts from the start
		"gh-9: qc, running for 2s",
		"gh-7: green: green, running for 2s",
		"gh-9: qc, running for 3s",
	}
	if got := lines(r.out); !reflect.DeepEqual(got, want) {
		t.Fatalf("progress =\n%q\nwant\n%q", got, want)
	}
}

func TestRunWithNothingToDoSuggestsTake(t *testing.T) {
	t.Parallel()
	for name, setup := range map[string]func(w *world){
		"no queue folder": func(w *world) {},
		"a queue with no task files": func(w *world) {
			os.MkdirAll(filepath.Join(w.wd, "state", "queue"), 0o755)
			os.WriteFile(filepath.Join(w.wd, "state", "queue", "notes.txt"), nil, 0o644)
		},
		"a board that cannot be read": func(w *world) { w.env["FAKE_FAIL"] = "t12 board" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.workspace("main", nil)
			w.board()
			setup(w)
			r := w.wizard("run")
			got := lines(r.out)
			if r.code != 0 || len(got) != 1 || !strings.Contains(got[0], "take") {
				t.Fatalf("code %d: %s", r.code, r.all())
			}
			if len(callsOf(w.log(), "t12-runner")) != 0 {
				t.Fatal("the runner started with nothing to run")
			}
		})
	}
}

func TestRunStartsTheRunnerForActiveRunsEvenWhenTheQueueIsEmpty(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	w.board(busyRow)
	if r := w.wizard("run"); r.code != 0 {
		t.Fatal(r.all())
	}
	if len(callsOf(w.log(), "t12-runner")) != 1 {
		t.Fatal("the runner did not start for an active run")
	}
}

func TestRunFailureSaysWhatFailedAndHowToRetry(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	w.queueTask()
	w.board(busyRow)
	w.env["FAKE_RUNNER_FAIL"] = "1"
	r := w.wizard("run")
	want := "the runner failed (exit 2):\ngh-7: red step failed: boom\nretry: t12-wizard run\n"
	if r.code != 1 || r.errOut != want {
		t.Fatalf("code %d, stderr %q, want %q", r.code, r.errOut, want)
	}
}

func TestRunRefusesAProgressIntervalThatIsNotASecondCount(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"abc", "0", "-1"} {
		w := newWorld(t)
		w.workspace("main", nil)
		w.queueTask()
		w.env["T12_WIZARD_PROGRESS_SECS"] = bad
		r := w.wizard("run")
		if r.code != 1 || !strings.Contains(r.errOut, "T12_WIZARD_PROGRESS_SECS") || len(callsOf(w.log(), "t12-runner")) != 0 {
			t.Fatalf("%q: code %d: %s", bad, r.code, r.all())
		}
	}
}
