package analyzer_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func bugPlan() map[string]any {
	plan := goodPlan()
	plan["root_cause"] = "the list query ignores the published flag"
	plan["cause_class"] = "qc-miss"
	plan["repro"] = map[string]any{"test": "test/repro.test.ts", "name": "drafts are hidden"}
	return plan
}

func writeRepro(t *testing.T, worktree string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(worktree, "test", "repro.test.ts"), []byte("it('hides drafts', () => {});\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTheReproTheSessionWritesStaysInTheWorktreeForTheEngineer(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	in := f.input()
	in.Type = "bug"
	in.Session = func(spec omprpc.Spec) omprpc.Outcome {
		writeRepro(t, f.worktree)
		if ok, msg, _ := spec.OnCall(analyzer.ToolPlan, bugPlan()); !ok {
			t.Fatalf("the plan was refused: %s", msg)
		}
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
	}
	res, err := analyzer.Run(in)
	if err != nil || res.Verdict != record.Pass {
		t.Fatalf("%v %+v", err, res)
	}
	if data, err := os.ReadFile(filepath.Join(f.worktree, "test", "repro.test.ts")); err != nil || !strings.Contains(string(data), "hides drafts") {
		t.Fatalf("the repro is gone from the worktree: %q %v", data, err)
	}
}

func TestAReproThatTimesOutOnBaseIsRefusedNotTakenForAFailure(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	in := f.input()
	in.Type = "bug"
	in.Exec = func(runner.Spec) (runner.Observation, error) {
		return runner.Observation{ExitCode: -1, TimedOut: true, Sandbox: "docker"}, nil
	}
	var refusal string
	in.Session = func(spec omprpc.Spec) omprpc.Outcome {
		writeRepro(t, f.worktree)
		ok, msg, _ := spec.OnCall(analyzer.ToolPlan, bugPlan())
		if ok {
			t.Fatal("a repro that timed out on base was accepted")
		}
		refusal = msg
		return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: msg}
	}
	if _, err := analyzer.Run(in); err != nil {
		t.Logf("run: %v", err)
	}
	if !strings.Contains(refusal, "timed out on base") {
		t.Fatalf("refusal %q", refusal)
	}
}
