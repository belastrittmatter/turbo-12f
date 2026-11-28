package unit

import (
	"os"
	"path/filepath"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// Helpers of the static-check tests. A static check runs through Deps.Run; the tests name each
// check's command by its first word and say what the fake run does, as a function of how many times
// that command ran and of the commit it ran on.

type runnerObs = runner.Observation

// gtRun is one run of a static command the fake was asked for.
type gtRun struct {
	// N counts the runs of this command, from 1.
	N int
	// Commit is the commit of the checkout the run is in.
	Commit string
	// Files are the files of that commit.
	Files map[string]string
	Spec  runner.Spec
}

// gtBehave maps the first word of a command to what its run does.
type gtBehave map[string]func(gtRun) runner.Observation

// gtRuns makes Deps.Run play the behaviours; a command that is not named exits 0.
func (a *actEnv) gtRuns(b gtBehave) {
	counts := map[string]int{}
	a.runFn = func(spec runner.Spec) runner.Observation {
		name := spec.Argv[0]
		counts[name]++
		commit := a.ag.lastCommit()
		if behave, ok := b[name]; ok {
			return behave(gtRun{N: counts[name], Commit: commit, Files: a.w.commits[commit], Spec: spec})
		}
		return runner.Observation{}
	}
}

func gtPass() runner.Observation { return runner.Observation{} }

func gtFail(code int, output string) runner.Observation {
	return runner.Observation{ExitCode: code, Stdout: output}
}

// gtAlways is a command that exits with the code on every run.
func gtAlways(code int) func(gtRun) runner.Observation {
	return func(gtRun) runner.Observation { return runner.Observation{ExitCode: code} }
}

// gtStatic is a static check whose command is one word, so a test can name it in gtRuns.
func gtStatic(name string) map[string]any { return cmdStatic(name, name) }

// gtCalls counts how many times the command ran.
func (a *actEnv) gtCalls(command string) int {
	n := 0
	for _, argv := range a.ranArgv() {
		if argv == command {
			n++
		}
	}
	return n
}

func gtDetail(e model.Event) map[string]any { return model.Obj(e["detail"]) }

// gtStatuses are the statuses of the QC record's static checks, in order.
func (a *actEnv) gtStatuses() []string {
	var out []string
	for _, g := range model.List(model.Obj(a.record()["qc"])["static"]) {
		out = append(out, model.Str(model.Obj(g)["status"]))
	}
	return out
}

func (a *actEnv) gtRepairs() int { return a.budget("repairs_used") }

// gtLastEscalation is the run's latest escalation.
func (a *actEnv) gtLastEscalation() map[string]any {
	a.t.Helper()
	list := model.List(a.record()["escalations"])
	if len(list) == 0 {
		a.t.Fatal("the run has no escalation")
	}
	return model.Obj(list[len(list)-1])
}

// gtEvidence is the text of an evidence file of the run.
func (a *actEnv) gtEvidence(name string) string {
	a.t.Helper()
	data, err := os.ReadFile(filepath.Join(a.home, "evidence", actTaskID, name))
	if err != nil {
		a.t.Fatal(err)
	}
	return string(data)
}

func (a *actEnv) gtHasEvidence(name string) bool {
	_, err := os.Stat(filepath.Join(a.home, "evidence", actTaskID, name))
	return err == nil
}

// gtEdit saves a hand-edited run record and appends an event, so the state digest of the event
// chain matches the edit and a command meets the edited record, not a chain error.
func (a *actEnv) gtEdit(run model.Run) {
	a.t.Helper()
	if err := model.SaveRun(a.home, run); err != nil {
		a.t.Fatal(err)
	}
	if _, err := model.AppendEvent(a.home, run, "probe", map[string]any{"edited": true}); err != nil {
		a.t.Fatal(err)
	}
}
