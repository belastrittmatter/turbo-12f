package unit

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// What a static check leaves behind: evidence, events, the op count, and how a run that did not end
// by itself is judged.

// staticEvents are the static events of the run, as "type:check" strings, in order.
func (a *actEnv) staticEvents() []string {
	var out []string
	for _, e := range a.events() {
		d := gtDetail(e)
		switch e["type"] {
		case "static-passed", "static-failed":
			out = append(out, model.Str(e["type"])+":"+model.Str(d["static"]))
		case "static-cleared", "verification-skipped", "tdd-repair", "repair-cap":
			out = append(out, model.Str(e["type"]))
		}
	}
	return out
}

func TestGtAPassingStaticCheckStoresItsRunAsEvidenceNamedByTheCheck(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("lint")))
	a.gtRuns(gtBehave{"lint": func(gtRun) runnerObs { return gtFail(0, "all clean\n") }})
	a.toQC()
	a.qc().ok(t)
	ref := model.Obj(a.staticRecord("lint")["observation"])
	if ref["name"] != "static-lint-output.txt" {
		t.Fatalf("observation %v", ref)
	}
	if err := evidence.VerifyRef(a.h, actTaskID, ref); err != nil {
		t.Errorf("the check's evidence does not verify: %v", err)
	}
	text := a.gtEvidence("static-lint-output.txt")
	if !strings.Contains(text, "$ lint") || !strings.Contains(text, "exit=0") || !strings.Contains(text, "all clean") {
		t.Errorf("evidence text:\n%s", text)
	}
	if o := evidence.Observed(ref); model.Int(o["exit_code"]) != 0 {
		t.Errorf("the ref's observation %v", o)
	}
}

func TestGtAFailedStaticCheckStoresItsRunAsEvidenceNamedByTheRepairCount(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("lint")))
	a.gtRuns(gtBehave{"lint": gtAlways(4)})
	a.toQC()
	a.qc().refused(t, "failed")
	ref := model.Obj(a.staticRecord("lint")["observation"])
	if ref["name"] != "static-lint-failed-1.txt" {
		t.Fatalf("observation %v", ref)
	}
	if err := evidence.VerifyRef(a.h, actTaskID, ref); err != nil {
		t.Errorf("the failure evidence does not verify: %v", err)
	}
	if o := evidence.Observed(ref); model.Int(o["exit_code"]) != 4 {
		t.Errorf("the ref's observation %v, want exit 4", o)
	}
	if a.gtHasEvidence("static-lint-output.txt") {
		t.Error("a failed check wrote the passing evidence name")
	}
	// a tampered file no longer verifies
	if _, err := a.h.WriteFile(model.RunScope(actTaskID), model.Str(ref["name"]), []byte("rewritten")); err != nil {
		t.Fatal(err)
	}
	if err := evidence.VerifyRef(a.h, actTaskID, ref); err == nil || !strings.Contains(err.Error(), "evidence changed") {
		t.Errorf("VerifyRef of a rewritten file = %v", err)
	}
}

func TestGtTheEvidenceOfARepairedStaticCheckIsNumberedByTheRepairsUsed(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("lint")))
	a.gtRuns(gtBehave{"lint": gtAlways(1)})
	a.toQC()
	a.qc().refused(t, "failed")
	a.green(map[string]string{"app.py": actApp2 + "# second try\n"}).ok(t)
	a.refactor(nil).ok(t)
	a.tddStep().ok(t)
	a.qc().refused(t, "repairs used 2/")
	for _, name := range []string{"static-lint-failed-1.txt", "static-lint-failed-2.txt"} {
		if !a.gtHasEvidence(name) {
			t.Errorf("missing %s", name)
		}
	}
}

func TestGtTheStaticEventsFollowTheOrderOfWhatHappened(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("one"), gtStatic("two"), gtStatic("bad")))
	a.gtRuns(gtBehave{"bad": gtAlways(1)})
	a.toQC()
	a.qc().refused(t, "failed")
	want := "static-passed:one,static-passed:two,static-failed:bad,tdd-repair"
	if got := strings.Join(a.staticEvents(), ","); got != want {
		t.Errorf("static events\n got %s\nwant %s", got, want)
	}
}

func TestGtStaticClearedFollowsTheLastPassingCheck(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("one"), gtStatic("two")))
	a.toQC()
	a.qc().ok(t)
	want := "static-passed:one,static-passed:two,static-cleared"
	if got := strings.Join(a.staticEvents(), ","); got != want {
		t.Errorf("static events\n got %s\nwant %s", got, want)
	}
	if d := gtDetail(a.lastEvent("static-cleared")); d["commit"] != a.candidate()[:12] || model.Int(d["checks"]) != 2 {
		t.Errorf("static-cleared detail %v", d)
	}
}

func TestGtAStaticEventCarriesTheExitCodeTheDurationAndTheOutput(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("bad")))
	a.gtRuns(gtBehave{"bad": func(gtRun) runnerObs {
		return runnerObs{ExitCode: 7, Stdout: "out\n", Stderr: "err\n", DurationS: 1.5}
	}})
	a.toQC()
	a.qc().refused(t, "exit=7")
	d := gtDetail(a.lastEvent("static-failed"))
	if d["step"] != "bad" || d["static"] != "bad" || model.Int(d["exit_code"]) != 7 || d["output"] != "out\nerr\n" {
		t.Errorf("static-failed detail %v", d)
	}
	if fmt.Sprint(d["duration_s"]) != "1.5" {
		t.Errorf("duration_s %v", d["duration_s"])
	}
}

func TestGtAFailedStaticChecksOutputTailInTheEventIsTheLast4000Characters(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("bad")))
	head := "HEAD-MARKER\n"
	body := strings.Repeat("é", 4000) // multi-byte: the cut counts characters, not bytes
	tail := "THE-END\n"
	a.gtRuns(gtBehave{"bad": func(gtRun) runnerObs { return gtFail(1, head+body+tail) }})
	a.toQC()
	a.qc().refused(t, "failed")
	out := model.Str(gtDetail(a.lastEvent("static-failed"))["output"])
	if n := utf8.RuneCountInString(out); n != 4000 {
		t.Errorf("the event output has %d characters, want 4000", n)
	}
	if !strings.HasSuffix(out, tail) || strings.Contains(out, "HEAD-MARKER") {
		t.Errorf("the event output is not the tail of the run (starts %.20q, ends %.20q)", out, out[len(out)-20:])
	}
	if full := a.gtEvidence("static-bad-failed-1.txt"); !strings.Contains(full, head) || !strings.Contains(full, tail) {
		t.Error("the evidence file must keep the whole output")
	}
}

func TestGtAShortOutputIsKeptWholeInTheEvent(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("bad")))
	a.gtRuns(gtBehave{"bad": func(gtRun) runnerObs { return gtFail(1, "short\n") }})
	a.toQC()
	a.qc().refused(t, "failed")
	if out := gtDetail(a.lastEvent("static-failed"))["output"]; out != "short\n" {
		t.Errorf("output %q", out)
	}
}

// ---- the operation count ----

func TestGtEveryStaticCheckRunCountsOneOperation(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("pass"), gtStatic("also"), gtStatic("bad")))
	a.gtRuns(gtBehave{"bad": gtAlways(1)})
	a.toQC()
	ops := a.opsUsed()
	a.qc().refused(t, "failed")
	if got := a.opsUsed() - ops; got != 3 {
		t.Errorf("%d operations for three check runs, want 3", got)
	}
}

// ---- a run that does not end by itself ----

func TestGtAStaticCheckKilledByTheTimeLeftOfTheRunIsAFailureEvenWithExitZero(t *testing.T) {
	t.Parallel()
	for name, obs := range map[string]runnerObs{
		"timed out, exit 0":  {TimedOut: true, ExitCode: 0, Stdout: "partial\n"},
		"killed by a signal": {TimedOut: true, ExitCode: -1},
		"timed out, exit 1":  {TimedOut: true, ExitCode: 1},
	} {
		a := newAct(t, staticTask(gtStatic("slow")))
		a.gtRuns(gtBehave{"slow": func(gtRun) runnerObs { return obs }})
		a.toQC()
		a.qc().refused(t, "static check 'slow' failed")
		if g := a.staticRecord("slow"); g["status"] != "failed" || a.phase() != "tdd" || a.gtRepairs() != 1 {
			t.Errorf("%s: check %v phase %s repairs %d", name, g, a.phase(), a.gtRepairs())
		}
	}
}

func TestGtAStaticChecksTimeoutIsWhatIsLeftOfTheRunsTimeBudget(t *testing.T) {
	t.Parallel()
	setup := staticTask(gtStatic("unit"))
	setup.task["time_limit_s"] = 1000
	a := newAct(t, setup)
	var timeout time.Duration
	a.gtRuns(gtBehave{"unit": func(r gtRun) runnerObs {
		timeout = r.Spec.Timeout
		return gtPass()
	}})
	a.toQC()
	a.qc().ok(t)
	if timeout <= 900*time.Second || timeout > 1000*time.Second {
		t.Errorf("the check's timeout is %v, want what is left of 1000s", timeout)
	}
}

func TestGtAStaticCheckRunsInTheSandboxOfADetachedCheckoutNotTheWorktree(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(gtStatic("unit")))
	a.gtRuns(gtBehave{"unit": func(r gtRun) runnerObs {
		if r.Spec.Sandbox == nil || r.Spec.Sandbox.Worktree != r.Spec.Dir || r.Spec.Dir == a.worktree {
			t.Errorf("the check ran in %q with sandbox %+v", r.Spec.Dir, r.Spec.Sandbox)
		}
		if r.Spec.Env["HOME"] == "" || r.Spec.Env["HOME"] != r.Spec.Sandbox.VerifyHome {
			t.Errorf("HOME %q, verify home %q", r.Spec.Env["HOME"], r.Spec.Sandbox.VerifyHome)
		}
		return gtPass()
	}})
	a.toQC()
	a.qc().ok(t)
	if a.gtCalls("unit") != 1 {
		t.Error("the check did not run")
	}
}
