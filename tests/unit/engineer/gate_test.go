package engineer_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
)

const gatedSlug = "export const slugify = (s: string) => s.toLowerCase();\n"

func TestAQCFindingIsFixedInsideTheSameSession(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var refusals []string
	in := w.input(func(spec omprpc.Spec) omprpc.Outcome {
		write(t, spec.Dir, "src/slug.ts", gatedSlug)
		write(t, spec.Dir, "src/slug.test.ts", slugTestNoComment)
		ok, msg, _ := spec.OnCall(engineer.ToolDone, done("src/slug.test.ts"))
		if ok {
			t.Fatal("the gate's finding did not refuse the first engineer_done")
		}
		refusals = append(refusals, msg)
		write(t, spec.Dir, "src/slug.ts", gatedSlug+"export const SEPARATOR = \"-\";\n")
		return accepted(spec, done("src/slug.test.ts"))
	})
	var gated []string
	in.Gate = func(candidate string) ([]record.Finding, error) {
		gated = append(gated, candidate)
		if len(gated) == 1 {
			return []record.Finding{{Severity: record.Blocking, Rule: "qc-mutation", Path: "src/slug.test.ts",
				Message: "no test in src/slug.test.ts kills a mutant of the changed lines"}}, nil
		}
		return nil, nil
	}
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass || res.Sessions != 1 || res.FixAttemptsUsed != 1 {
		t.Fatalf("verdict %s, %d session(s), %d fix attempt(s): want a pass in one session after one fix", res.Verdict, res.Sessions, res.FixAttemptsUsed)
	}
	if len(refusals) != 1 || !strings.Contains(refusals[0], "kills a mutant") {
		t.Fatalf("the refusal did not carry the gate's finding: %q", refusals)
	}
	if len(gated) != 2 || gated[0] == gated[1] || res.Candidate != gated[1] {
		t.Fatalf("gated candidates %v, result candidate %s: want both handed-over candidates checked, the last one kept", gated, res.Candidate)
	}
}

func TestTheGateDoesNotRunOnACandidateTheEngineersOwnChecksRefuse(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := w.input(session(w, map[string]string{"src/slug.ts": gatedSlug, "BROKEN": "x\n", "src/slug.test.ts": slugTestNoComment}, "src/slug.test.ts"))
	in.FixAttempts = -1
	in.Gate = func(string) ([]record.Finding, error) {
		t.Fatal("the gate ran on a candidate whose build fails")
		return nil, nil
	}
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail {
		t.Fatalf("verdict %s, want fail on the broken build", res.Verdict)
	}
}

func TestAnOverCapSessionMayTrimOnceAndThenFinishesForTheSplit(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	big := strings.Repeat("export const x = 1;\n", 30)
	var refusal string
	in := w.input(func(spec omprpc.Spec) omprpc.Outcome {
		write(t, spec.Dir, "src/slug.ts", gatedSlug+big)
		write(t, spec.Dir, "src/slug.test.ts", slugTestNoComment)
		ok, msg, _ := spec.OnCall(engineer.ToolDone, done("src/slug.test.ts"))
		if ok {
			t.Fatal("the first over-cap engineer_done was accepted without the chance to trim")
		}
		refusal = msg
		return accepted(spec, done("src/slug.test.ts"))
	})
	in.DiffCapLines = 20
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refusal, "over the cap of 20") || !strings.Contains(refusal, "keeps your code") {
		t.Fatalf("the refusal does not say the size or that the code is kept: %q", refusal)
	}
	if res.Verdict != record.Fail || !res.DiffCap || res.Sessions != 1 {
		t.Fatalf("verdict %s, diff cap %v, %d session(s): want the over-cap candidate handed to the split after one session", res.Verdict, res.DiffCap, res.Sessions)
	}
}

func TestARefusalSaysHowMuchOfTheCapIsUsed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var refusal string
	in := w.input(func(spec omprpc.Spec) omprpc.Outcome {
		write(t, spec.Dir, "src/slug.ts", gatedSlug)
		write(t, spec.Dir, "src/slug.test.ts", slugTestNoComment)
		_, refusal, _ = spec.OnCall(engineer.ToolDone, done("src/slug.test.ts"))
		return accepted(spec, done("src/slug.test.ts"))
	})
	gated := 0
	in.Gate = func(string) ([]record.Finding, error) {
		gated++
		if gated == 1 {
			return []record.Finding{{Severity: record.Blocking, Rule: "qc-typecheck", Message: "typecheck fails"}}, nil
		}
		return nil, nil
	}
	if _, err := engineer.Run(in); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(refusal, "Size so far: 1 of the 200") {
		t.Fatalf("the refusal does not say how much of the cap is used: %q", refusal)
	}
}
