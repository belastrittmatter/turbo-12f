package unit

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// `verify` re-checks a run from its record alone: event-chain, evidence-refs, exit-codes,
// worktree and manifest. These tests drive a real run through the commands and then forge or
// disturb one thing; the check that must notice it is named in the output.

// rvVerifyFails runs verify and wants exit 1 with each line's text in the output.
func (a *actEnv) rvVerifyFails(want ...string) res {
	a.t.Helper()
	r := a.t12(a.base("verify")...)
	if r.code != 1 {
		a.t.Fatalf("verify exited %d, want 1: %q %q", r.code, r.out, r.err)
	}
	for _, line := range want {
		if !strings.Contains(r.out, line) {
			a.t.Errorf("verify printed %q, want a line with %q", r.out, line)
		}
	}
	return r
}

func TestRvVerifyPassesOnTheHappyPath(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	a.t12(a.base("manifest")...).ok(t)
	r := a.t12(a.base("verify")...).ok(t)
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	if len(lines) != 5 {
		t.Fatalf("verify printed %q, want five lines", r.out)
	}
	for i, name := range []string{"event-chain", "evidence-refs", "exit-codes", "worktree", "manifest"} {
		if !strings.HasPrefix(lines[i], "PASS "+name) {
			t.Errorf("line %d is %q, want PASS %s", i, lines[i], name)
		}
	}
	if !strings.HasPrefix(lines[4], "PASS manifest (matches issued sha256 ") {
		t.Errorf("manifest line %q", lines[4])
	}
}

func TestRvVerifyPassesInEveryPhaseOfTheRun(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	ok := func(step string) {
		t.Helper()
		if r := a.t12(a.base("verify")...); r.code != 0 || r.out != verifyAllPass {
			t.Fatalf("verify after %s (phase %s, step %s): exit %d, %q %q", step, a.phase(), a.step(), r.code, r.out, r.err)
		}
	}
	ok("prepare")
	a.analyze().ok(t)
	ok("the analyzer")
	a.redOK().ok(t)
	ok("red")
	a.greenOK().ok(t)
	ok("green")
	a.refactor(nil).ok(t)
	ok("refactor")
	a.noCheat().ok(t)
	ok("no_cheat_left")
	a.tddStep().ok(t)
	ok("tdd-step")
	a.qc().ok(t)
	ok("the static step")
	a.qc().ok(t)
	ok("the verification step")
	a.verifierCall("pass").ok(t)
	ok("the verifier")
	a.review("reviewer-bugs", "approve").ok(t)
	ok("the first review")
	a.review("reviewer-quality", "approve").ok(t)
	ok("the last review")
	a.check().ok(t)
	if r := a.t12(a.base("verify")...); r.code != 0 || strings.Contains(r.out, "FAIL") || !strings.Contains(r.out, "PASS manifest (matches issued sha256 ") {
		t.Fatalf("verify after check: exit %d, %q %q", r.code, r.out, r.err)
	}
}

func TestRvVerifyDoesNotChangeTheRun(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	read := func() (string, string) {
		run, err := model.ReadRun(a.h, actTaskID)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := a.h.DB.ReadEvents(context.Background(), model.RunStream(actTaskID), 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		var events strings.Builder
		for _, row := range rows {
			events.Write(row.Line)
			events.WriteByte('\n')
		}
		return toJSON(t, run), events.String()
	}
	run, events := read()
	a.t12(a.base("verify")...).ok(t)
	if r, e := read(); r != run || e != events {
		t.Error("verify wrote to the record or the event log")
	}
}

func TestRvVerifyFailsWhenALockedTestChanged(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.w.commits[a.candidate()][actTestPath] = actTestFile + "# loosened\n"
	a.w.files[actTestPath] = actTestFile + "# loosened\n"
	a.rvVerifyFails("PASS event-chain", "FAIL worktree: test files changed since the red commit: "+actTestPath)
}

func TestRvVerifyFailsWhenALockedTestWasDeletedInANewCommit(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	delete(a.w.files, actTestPath)
	a.w.head = a.w.snapshot()
	a.rvVerifyFails("FAIL worktree")
}

func TestRvVerifyFailsWhenHeadMovedFromThePhasesCommit(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	candidate := a.candidate()
	a.w.write("notes.txt", "extra\n")
	a.w.head = a.w.snapshot()
	a.rvVerifyFails("FAIL worktree: HEAD moved (expected " + candidate[:12] + ")")
	a.w.head = candidate
	a.t12(a.base("verify")...).ok(t)
}

func TestRvVerifyChecksAPausedRunAgainstThePhaseItPausedIn(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.t12(a.base("pause", "--reason", "lunch")...).ok(t)
	a.t12(a.base("verify")...).ok(t)
	a.w.write("notes.txt", "extra\n")
	a.w.head = a.w.snapshot()
	a.rvVerifyFails("FAIL worktree: HEAD moved (expected " + a.candidate()[:12] + ")")
}

func TestRvVerifyExemptsAStoppedRunFromThePinnedHead(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.t12(a.base("stop", "--reason", "enough")...).ok(t)
	a.w.write("notes.txt", "extra\n")
	a.w.head = a.w.snapshot()
	delete(a.git.repos, a.worktree)
	r := a.t12(a.base("verify")...).ok(t)
	if !strings.Contains(r.out, "PASS worktree (run stopped, HEAD not pinned)") {
		t.Errorf("verify printed %q", r.out)
	}
}

func TestRvVerifyFailsWhenTheWorktreeIsGoneOrOnAnotherBranch(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.git.worktrees[a.worktree] = "someone/elses"
	a.rvVerifyFails("FAIL worktree: worktree is on 'someone/elses', expected 'task/demo-1'")
	delete(a.git.repos, a.worktree)
	a.rvVerifyFails("FAIL worktree: worktree missing or not a git repo: " + a.worktree)
}

func TestRvVerifyFlagsAStaticCheckNotRunOnTheCandidate(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.rvEdit(func(run model.Run) {
		model.Obj(model.List(model.Obj(run["qc"])["static"])[0])["commit"] = strings.Repeat("0", 40)
	})
	a.rvVerifyFails("FAIL exit-codes", "static check 'unit' was not run on the candidate")
}

func TestRvVerifyFlagsAPassedStaticCheckWhoseObservationFailed(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.rvEdit(func(run model.Run) {
		static := model.Obj(model.List(model.Obj(run["qc"])["static"])[0])
		model.Obj(model.Obj(static["observation"])["observation"])["exit_code"] = 3
	})
	a.rvVerifyFails("FAIL exit-codes", "static check 'unit' passed but its observation failed or timed out")
}

func TestRvVerifyFlagsAVerificationThatPassedWithAFailingObservation(t *testing.T) {
	t.Parallel()
	a := newAct(t, rvE2E)
	a.toReview()
	a.t12(a.base("verify")...).ok(t)
	a.rvEdit(func(run model.Run) {
		verification := model.Obj(model.Obj(run["qc"])["verification"])
		model.Obj(model.Obj(verification["observation"])["observation"])["exit_code"] = 1
	})
	a.rvVerifyFails("PASS evidence-refs", "FAIL exit-codes: verification passed but its observation failed or timed out")
}

func TestRvVerifyFlagsAVerificationThatTimedOut(t *testing.T) {
	t.Parallel()
	a := newAct(t, rvE2E)
	a.toReview()
	a.rvEdit(func(run model.Run) {
		verification := model.Obj(model.Obj(run["qc"])["verification"])
		model.Obj(model.Obj(verification["observation"])["observation"])["timed_out"] = true
	})
	a.rvVerifyFails("FAIL exit-codes: verification passed but its observation failed or timed out")
}

func TestRvVerifyFlagsAQCRunOnAnotherCommit(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toQC()
	a.qc().ok(t)
	a.rvEdit(func(run model.Run) { model.Obj(run["qc"])["commit"] = strings.Repeat("0", 40) })
	a.rvVerifyFails("FAIL exit-codes: QC was not run on the candidate")
}

func TestRvVerifyFlagsARedThatPassedAndAFinalOnAnotherCommit(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toReview()
	a.rvEdit(func(run model.Run) {
		tddRecord := model.Obj(run["tdd"])
		red := model.Obj(model.Obj(model.List(tddRecord["history"])[0])["red"])
		model.Obj(red["observation"])["exit_code"] = 0
		model.Obj(tddRecord["final"])["commit"] = strings.Repeat("0", 40)
	})
	a.rvVerifyFails("FAIL exit-codes", "the red run did not fail", "tdd final run was not made on the candidate")
}

func TestRvVerifyCatchesAnEditedManifest(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	a.t12(a.base("manifest")...).ok(t)
	if r := a.t12(a.base("verify")...).ok(t); !strings.Contains(r.out, "PASS manifest") {
		t.Fatalf("verify printed %q", r.out)
	}
	rvAppendNamed(t, a.h, actTaskID, "manifest.txt", "tampered\n")
	a.rvVerifyFails("FAIL manifest: manifest.txt changed since issue")
	if _, err := a.h.DB.Exec(context.Background(), `DELETE FROM files WHERE scope = $1 AND path = $2`, model.RunScope(actTaskID), "manifest.txt"); err != nil {
		t.Fatal(err)
	}
	a.rvVerifyFails("FAIL manifest: manifest.txt missing")
}

func TestRvVerifyChecksTheManifestCheckIssued(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	r := a.t12(a.base("verify")...).ok(t)
	sha := model.Str(model.Obj(a.record()["manifest"])["sha256"])
	if !strings.Contains(r.out, "PASS manifest (matches issued sha256 "+sha[:12]+")") {
		t.Errorf("verify printed %q", r.out)
	}
	rvAppendNamed(t, a.h, actTaskID, "manifest.txt", "tampered\n")
	a.rvVerifyFails("FAIL manifest: manifest.txt changed since issue")
}

func TestRvVerifyDoesNotRehashAManifestWrittenOutsideTheStateHome(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toQC()
	out := filepath.Join(t.TempDir(), "manifest.txt")
	a.t12(a.base("manifest", "--out", out)...).ok(t)
	if f, err := os.OpenFile(out, os.O_APPEND|os.O_WRONLY, 0); err != nil {
		t.Fatal(err)
	} else {
		f.WriteString("tampered\n")
		f.Close()
	}
	r := a.t12(a.base("verify")...).ok(t)
	if !strings.Contains(r.out, "PASS manifest (issued to "+out+" (outside state home, not re-hashed))") {
		t.Errorf("verify printed %q", r.out)
	}
}

func TestRvVerifyWithNoManifestIssuedSaysSo(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toQC()
	if r := a.t12(a.base("verify")...).ok(t); !strings.Contains(r.out, "PASS manifest (not issued yet)") {
		t.Errorf("verify printed %q", r.out)
	}
}
