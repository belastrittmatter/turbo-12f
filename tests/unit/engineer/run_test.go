package engineer_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
)

func ruleOf(r engineer.Result) []string {
	var rules []string
	for _, f := range r.Findings {
		rules = append(rules, f.Rule)
	}
	return rules
}

func TestAGoodCandidatePassesEveryCheck(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	res, err := engineer.Run(w.input(session(w, map[string]string{
		"src/slug.ts": "export const slugify = (s: string) => s.toLowerCase();\n", "src/slug.test.ts": slugTestNoComment,
	}, "src/slug.test.ts")))
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass || len(res.Findings) != 0 {
		t.Fatalf("verdict %s findings %+v", res.Verdict, res.Findings)
	}
	if head := git(t, w.Worktree, "rev-parse", "HEAD"); head != res.Candidate || head == w.Base {
		t.Fatalf("lane branch at %s, candidate %s, base %s", head, res.Candidate, w.Base)
	}
	if status := git(t, w.Worktree, "status", "--porcelain"); status != "" {
		t.Fatalf("the worktree is dirty after the commit: %s", status)
	}
	if res.Sessions != 1 || res.FixAttemptsUsed != 0 || !slices.Equal(res.Tests, []string{"src/slug.test.ts"}) {
		t.Fatalf("%+v", res)
	}
	if res.Backend != "none" || res.Cost.Tokens != 175 || res.Cost.Harness != "agy" || res.Cost.Seconds <= 0 {
		t.Fatalf("backend %q cost %+v", res.Backend, res.Cost)
	}
	if res.Cost.Thinking != "medium" {
		t.Fatalf("cost thinking = %q, want medium", res.Cost.Thinking)
	}
	reports, err := w.Home.Reports(w.Request)
	if err != nil || len(reports) != 1 {
		t.Fatalf("reports %v %v", reports, err)
	}
	rep := reports[0]
	if rep.Role != "engineer" || rep.Step != "engineer" || rep.Verdict != record.Pass || rep.Lane != "lane1" || len(rep.Done) != 7 || len(rep.NotDone) != 0 {
		t.Fatalf("%+v", rep)
	}
	if !strings.Contains(rep.Next, res.Candidate[:12]) {
		t.Fatalf("next %q", rep.Next)
	}
	var names []string
	for _, ref := range rep.Evidence {
		_, name, _ := strings.Cut(filepath.Base(ref.Path), "-")
		names = append(names, name)
		if err := w.Home.VerifyRef(w.Request, ref); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"engineer-lane1-candidate.diff", "engineer-lane1-a1-build.txt", "engineer-lane1-a1-candidate-tests.txt",
		"engineer-lane1-a1-base-src_slug.test.ts.txt", "engineer-lane1-summary.md"} {
		if !slices.Contains(names, want) {
			t.Errorf("evidence lacks %s: %v", want, names)
		}
	}
	if problems := w.Home.Verify(w.Request); len(problems) != 0 {
		t.Fatalf("%v", problems)
	}
}

func TestATestThatPassesOnBaseIsCaughtAndRefusedAfterTheFixAttempts(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	files := map[string]string{"src/slug.ts": "export const slugify = 1;\n", "src/slug.test.ts": "no requirement here\n"}
	in := w.input(session(w, files, "src/slug.test.ts"), session(w, files, "src/slug.test.ts"), session(w, files, "src/slug.test.ts"))
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || res.Sessions != 3 || res.FixAttemptsUsed != 2 {
		t.Fatalf("verdict %s sessions %d used %d", res.Verdict, res.Sessions, res.FixAttemptsUsed)
	}
	if len(res.Findings) != 1 || res.Findings[0].ID != "engineer:fails-on-base:src/slug.test.ts" || res.Findings[0].Severity != record.Blocking {
		t.Fatalf("%+v", res.Findings)
	}
	rep := res.Report
	if len(rep.NotDone) != 1 || !strings.Contains(rep.NotDone[0], "passes on the base commit") || !strings.Contains(rep.Next, "Strategist") {
		t.Fatalf("%+v", rep)
	}
}

func TestTheFixSessionIsToldTheFailureAndOneAttemptIsSpent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var second string
	bad := session(w, map[string]string{"src/slug.ts": "export const slugify = 1;\n", "src/slug.test.ts": "passes anywhere\n"}, "src/slug.test.ts")
	fix := func(spec omprpc.Spec) omprpc.Outcome {
		second = spec.Prompt
		return session(w, map[string]string{"src/slug.test.ts": slugTestNoComment}, "src/slug.test.ts")(spec)
	}
	res, err := engineer.Run(w.input(bad, fix))
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass || res.Sessions != 2 || res.FixAttemptsUsed != 1 {
		t.Fatalf("verdict %s sessions %d used %d findings %+v", res.Verdict, res.Sessions, res.FixAttemptsUsed, res.Findings)
	}
	for _, want := range []string{"The script refused your last attempt", "src/slug.test.ts passes on the base commit", "SLUG-1-S1 plain title"} {
		if !strings.Contains(second, want) {
			t.Errorf("the fix prompt lacks %q", want)
		}
	}
	log := git(t, w.Worktree, "log", "--format=%s", w.Base+"..HEAD")
	if strings.Count(log, "engineer(lane1)") != 2 {
		t.Fatalf("commits on the lane: %s", log)
	}
}

func TestAnAddedCommentIsRefusedUntilItIsGone(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	files := map[string]string{"src/slug.ts": "// make the slug\nexport const slugify = 1;\n", "src/slug.test.ts": slugTestNoComment}
	in := w.input(session(w, files, "src/slug.test.ts"), session(w, map[string]string{"src/slug.ts": "export const slugify = 1;\n"}, "src/slug.test.ts"))
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass || res.FixAttemptsUsed != 1 || res.Sessions != 2 {
		t.Fatalf("%+v", res)
	}
	exhausted := newWorld(t)
	in = exhausted.input(session(exhausted, files, "src/slug.test.ts"))
	in.FixAttempts = -1
	res, err = engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || !slices.Equal(ruleOf(res), []string{engineer.CheckComments}) || res.Findings[0].Path != "src/slug.ts" ||
		!strings.Contains(res.Findings[0].Message, "src/slug.ts:1: make the slug") {
		t.Fatalf("%+v", res.Findings)
	}
}

func TestADiffOverTheCapNeedsASplitAndSpendsNoFixAttempt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	big := strings.Repeat("export const x = 1;\n", 60)
	in := w.input(session(w, map[string]string{"src/slug.ts": big, "src/slug.test.ts": slugTestNoComment}, "src/slug.test.ts"))
	in.DiffCapLines = 50
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || !res.DiffCap || res.Sessions != 1 || res.FixAttemptsUsed != 0 || res.DiffLines != 60 {
		t.Fatalf("%+v", res)
	}
	if !strings.Contains(res.Report.Next, "Analyzer splits") || !slices.Equal(ruleOf(res), []string{engineer.CheckDiffCap}) {
		t.Fatalf("%q %v", res.Report.Next, ruleOf(res))
	}
	msg := res.Findings[0].Message
	for _, want := range []string{"added source lines", "budgets.diff_cap_lines", "Preferences", "t12 config set"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("finding %q lacks %q", msg, want)
		}
	}
	if !slices.ContainsFunc(res.Report.Evidence, func(ref record.Ref) bool { return strings.HasSuffix(ref.Path, "candidate.diff") }) {
		t.Fatalf("missing candidate.diff evidence: %+v", res.Report.Evidence)
	}
}

func TestLockfilesDoNotCountTowardTheDiffCap(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := w.input(session(w, map[string]string{"src/slug.ts": "export const s = 1;\n", "src/slug.test.ts": slugTestNoComment,
		"package-lock.json": strings.Repeat("{}\n", 500)}, "src/slug.test.ts"))
	in.DiffCapLines = 20
	res, err := engineer.Run(in)
	if err != nil || res.Verdict != record.Pass || res.DiffLines != 1 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestNoNewTestFileIsAFailure(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	write(t, w.Worktree, "src/old.test.ts", "REQUIRES src/index.ts\n")
	git(t, w.Worktree, "add", "-A")
	git(t, w.Worktree, "commit", "-qm", "an old test")
	w.Base = git(t, w.Worktree, "rev-parse", "HEAD")
	in := w.input(session(w, map[string]string{"src/slug.ts": "export const s = 1;\n"}, "src/old.test.ts"))
	in.FixAttempts = -1
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || !slices.Equal(ruleOf(res), []string{engineer.CheckNewTest}) {
		t.Fatalf("%+v", res.Findings)
	}
}

func TestModifiedExistingTestFileFailingOnBasePasses(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	write(t, w.Worktree, "src/old.test.ts", "REQUIRES src/index.ts\n")
	git(t, w.Worktree, "add", "-A")
	git(t, w.Worktree, "commit", "-qm", "an old test")
	w.Base = git(t, w.Worktree, "rev-parse", "HEAD")
	in := w.input(session(w, map[string]string{"src/slug.ts": "export const s = 1;\n", "src/old.test.ts": "REQUIRES src/slug.ts\n"}, "src/old.test.ts"))
	in.FixAttempts = -1
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass {
		t.Fatalf("expected pass for modified existing test failing on base, got verdict=%s findings=%+v", res.Verdict, res.Findings)
	}
}

func TestModifiedExistingTestFilePassingOnBaseFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	write(t, w.Worktree, "src/old.test.ts", "REQUIRES src/index.ts\n")
	git(t, w.Worktree, "add", "-A")
	git(t, w.Worktree, "commit", "-qm", "an old test")
	w.Base = git(t, w.Worktree, "rev-parse", "HEAD")
	in := w.input(session(w, map[string]string{"src/slug.ts": "export const s = 1;\n", "src/old.test.ts": "REQUIRES src/index.ts\nREQUIRES src/index.ts\n"}, "src/old.test.ts"))
	in.FixAttempts = -1
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || !slices.Equal(ruleOf(res), []string{engineer.CheckFailsOnBase}) {
		t.Fatalf("expected fails-on-base, got verdict=%s findings=%+v", res.Verdict, res.Findings)
	}
}

func TestABrokenBuildAndAChangedProtectedPathAreFindings(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := w.input(session(w, map[string]string{"src/slug.ts": "export const s = 1;\n", "src/slug.test.ts": slugTestNoComment,
		"BROKEN": "x", ".github/workflows/ci.yml": "name: other\n"}, "src/slug.test.ts"))
	in.FixAttempts = -1
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	rules := ruleOf(res)
	slices.Sort(rules)
	if res.Verdict != record.Fail || !slices.Equal(rules, []string{engineer.CheckBuild, engineer.CheckProtected}) {
		t.Fatalf("%+v", res.Findings)
	}
}

// `.agents/` is protected even when the product's list omits it: agy runs it on the host.
func TestAChangeUnderAgentsAndAnOutwardSymlinkAreProtectedPathFindings(t *testing.T) {
	t.Parallel()
	files := map[string]string{"src/slug.ts": "export const s = 1;\n", "src/slug.test.ts": slugTestNoComment}
	for name, plant := range map[string]func(dir string) error{
		"agents": func(dir string) error {
			write(t, dir, ".agents/hooks.json", "{}\n")
			return nil
		},
		"symlink":          func(dir string) error { return os.Symlink("../../outside/secret", filepath.Join(dir, "src", "leak")) },
		"absolute symlink": func(dir string) error { return os.Symlink("/etc/hosts", filepath.Join(dir, "src", "hosts")) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			in := w.input(func(spec omprpc.Spec) omprpc.Outcome {
				for rel, text := range files {
					write(t, spec.Dir, rel, text)
				}
				if err := plant(spec.Dir); err != nil {
					t.Fatal(err)
				}
				return accepted(spec, done("src/slug.test.ts"))
			})
			in.FixAttempts, in.ProtectedPaths = -1, []string{".t12/**"}
			res, err := engineer.Run(in)
			if err != nil {
				t.Fatal(err)
			}
			if res.Verdict != record.Fail || !slices.Equal(ruleOf(res), []string{engineer.CheckProtected}) {
				t.Fatalf("%+v", res.Findings)
			}
		})
	}
}

func TestACandidateWhoseTestsFailAndAnInfraTimeoutOnBaseAreFindings(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := w.input(session(w, map[string]string{"src/slug.test.ts": slugTestNoComment}, "src/slug.test.ts"))
	in.FixAttempts = -1
	res, err := engineer.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || !slices.Equal(ruleOf(res), []string{engineer.CheckPassesOnCandidate}) {
		t.Fatalf("%+v", res.Findings)
	}
	if !strings.Contains(res.Findings[0].Message, "cannot find src/slug.ts") {
		t.Fatalf("the finding should carry the test output: %s", res.Findings[0].Message)
	}
}

func TestNewTestsRunOnlyFromABaseCheckoutWithOnlyTheTestFilesCopiedIn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	res, err := engineer.Run(w.input(session(w, map[string]string{"src/slug.ts": "export const s = 1;\n", "src/slug.test.ts": slugTestNoComment,
		"src/other.test.ts": slugTestNoComment}, "src/slug.test.ts", "src/other.test.ts")))
	if err != nil || res.Verdict != record.Pass {
		t.Fatalf("%v %+v", err, res.Findings)
	}
	var baseRuns, candidateRuns int
	for _, spec := range w.execs {
		if spec.Argv[0] != "unit" {
			continue
		}
		if strings.Contains(spec.Dir, "base-a1") {
			baseRuns++
			if len(spec.Argv) != 2 {
				t.Errorf("a base run should name one file: %v", spec.Argv)
			}
		} else {
			candidateRuns++
			if len(spec.Argv) != 3 {
				t.Errorf("the candidate run names every new file: %v", spec.Argv)
			}
		}
	}
	if baseRuns != 2 || candidateRuns != 1 {
		t.Fatalf("base runs %d, candidate runs %d", baseRuns, candidateRuns)
	}
}

func TestASessionThatNeverFinishesIsABlockedExecutionFailure(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	limited := func(omprpc.Spec) omprpc.Outcome {
		return omprpc.Outcome{Status: omprpc.StatusRateLimited, Detail: "429 overloaded"}
	}
	res, err := engineer.Run(w.input(limited))
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Blocked || !res.ExecutionFailure || !res.RateLimited || res.Candidate != "" || res.SessionStatus != omprpc.StatusRateLimited {
		t.Fatalf("%+v", res)
	}
	if head := git(t, w.Worktree, "rev-parse", "HEAD"); head != w.Base {
		t.Fatal("nothing should be committed")
	}
	if !strings.Contains(res.Report.Next, "retries") || len(res.Report.NotDone) != 1 {
		t.Fatalf("%+v", res.Report)
	}
}

func TestAnEscalationPausesForAPerson(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	ask := func(spec omprpc.Spec) omprpc.Outcome {
		ok, msg, final := spec.OnCall(engineer.ToolEscalate, map[string]any{"question": "Should slugs keep accents?"})
		if !ok || !final {
			t.Fatalf("%v %s", ok, msg)
		}
		return omprpc.Outcome{Status: omprpc.StatusAccepted}
	}
	res, err := engineer.Run(w.input(ask))
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Blocked || res.Question != "Should slugs keep accents?" || res.ExecutionFailure || res.Sessions != 1 {
		t.Fatalf("%+v", res)
	}
}

func TestABadFinalAnswerIsRefusedInTheSessionSoTheModelCanFixIt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var refusal string
	retry := func(spec omprpc.Spec) omprpc.Outcome {
		write(t, spec.Dir, "src/slug.ts", "export const s = 1;\n")
		write(t, spec.Dir, "src/slug.test.ts", slugTestNoComment)
		args := done("src/missing.test.ts")
		args["requirements"] = []any{"SLUG-9"}
		ok, msg, final := spec.OnCall(engineer.ToolDone, args)
		if ok || final {
			t.Fatalf("a bad answer must be refused but not end the session: %v %v", ok, final)
		}
		refusal = msg
		return accepted(spec, done("src/slug.test.ts"))
	}
	res, err := engineer.Run(w.input(retry))
	if err != nil || res.Verdict != record.Pass {
		t.Fatalf("%v %+v", err, res)
	}
	for _, want := range []string{`"src/missing.test.ts" is not a file in the worktree`, `"SLUG-9" does not appear in the brief`} {
		if !strings.Contains(refusal, want) {
			t.Errorf("refusal %q lacks %q", refusal, want)
		}
	}
}

func TestResumeNeedsAWorktreeThatMovedPastBase(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	write(t, w.Worktree, "src/slug.ts", "export const s = 1;\n")
	write(t, w.Worktree, "src/slug.test.ts", slugTestNoComment)
	git(t, w.Worktree, "add", "-A")
	git(t, w.Worktree, "commit", "-qm", "earlier candidate")
	var prompt string
	in := w.input(func(spec omprpc.Spec) omprpc.Outcome {
		prompt = spec.Prompt
		return accepted(spec, done("src/slug.test.ts"))
	})
	in.Resume = "R1: slugify must trim spaces"
	res, err := engineer.Run(in)
	if err != nil || res.Verdict != record.Pass {
		t.Fatalf("%v %+v", err, res)
	}
	if !strings.Contains(prompt, "Finding to fix first") || !strings.Contains(prompt, "R1: slugify must trim spaces") {
		t.Fatalf("the prompt lacks the finding:\n%s", prompt)
	}
	if _, err := engineer.Run(newWorld(t).inputMoved(t)); err == nil {
		t.Fatal("a worktree off the base without a Resume must be refused")
	}
}

func (w *world) inputMoved(t *testing.T) engineer.Input {
	write(t, w.Worktree, "src/x.ts", "export const x = 1;\n")
	git(t, w.Worktree, "add", "-A")
	git(t, w.Worktree, "commit", "-qm", "moved")
	return w.input()
}

func TestInputIsValidatedBeforeAnythingRuns(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for name, change := range map[string]func(*engineer.Input){
		"no test globs":      func(in *engineer.Input) { in.TestGlobs = nil },
		"unit without files": func(in *engineer.Input) { in.Commands.UnitFiles = []string{"unit"} },
		"no build":           func(in *engineer.Input) { in.Commands.Build = nil },
		"bad harness":        func(in *engineer.Input) { in.Harness = "gpt" },
		"empty brief":        func(in *engineer.Input) { in.Brief = " " },
		"relative worktree":  func(in *engineer.Input) { in.Worktree = "lane" },
	} {
		in := w.input()
		change(&in)
		if _, err := engineer.Run(in); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestAFixedPromptCarriesTheBriefTheCommandsAndTheRules(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var prompt string
	_, err := engineer.Run(w.input(func(spec omprpc.Spec) omprpc.Outcome {
		prompt = spec.Prompt
		return omprpc.Outcome{Status: omprpc.StatusTimeout}
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"SLUG-1-S1 plain title", "`build`", "`unit {files}`", "**/*.test.ts", "200 added production source lines", ".github/workflows/**", "No comments"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if _, err := os.Stat(w.Worktree); err != nil {
		t.Fatal(err)
	}
}

func TestALaneRebasedOntoAGrownStagingIsMeasuredFromTheStagingItTookIn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	write(t, w.Main, "src/other.ts", strings.Repeat("export const y = 1;\n", 80))
	git(t, w.Main, "add", "-A")
	git(t, w.Main, "commit", "-qm", "staging grows")
	rebased := func(spec omprpc.Spec) omprpc.Outcome {
		git(t, spec.Dir, "merge", "-q", "--ff-only", "main")
		return session(w, map[string]string{"src/slug.ts": "export const s = 1;\n", "src/slug.test.ts": slugTestNoComment}, "src/slug.test.ts")(spec)
	}
	in := w.input(rebased)
	in.DiffCapLines = 50
	in.Staging = "main"
	res, err := engineer.Run(in)
	if err != nil || res.Verdict != record.Pass || res.DiffLines != 1 {
		t.Fatalf("%v %+v", err, res)
	}
	w2 := newWorld(t)
	write(t, w2.Main, "src/other.ts", strings.Repeat("export const y = 1;\n", 80))
	git(t, w2.Main, "add", "-A")
	git(t, w2.Main, "commit", "-qm", "staging grows")
	in = w2.input(func(spec omprpc.Spec) omprpc.Outcome {
		git(t, spec.Dir, "merge", "-q", "--ff-only", "main")
		return session(w2, map[string]string{"src/slug.ts": "export const s = 1;\n", "src/slug.test.ts": slugTestNoComment}, "src/slug.test.ts")(spec)
	})
	in.DiffCapLines = 50
	if res, err = engineer.Run(in); err != nil || !res.DiffCap {
		t.Fatalf("without Staging the staging lines count against the cap: %v %+v", err, res)
	}
}

func TestAFixSessionThatNeverFinishesPutsTheLaneBackOnBaseAndKeepsTheFiles(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	bad := session(w, map[string]string{"src/slug.ts": "export const slugify = 1;\n", "src/slug.test.ts": "passes anywhere\n"}, "src/slug.test.ts")
	limited := func(omprpc.Spec) omprpc.Outcome {
		return omprpc.Outcome{Status: omprpc.StatusRateLimited, Detail: "429 overloaded"}
	}
	res, err := engineer.Run(w.input(bad, limited))
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Blocked || !res.ExecutionFailure || res.Candidate != "" || len(res.Report.Done) != 0 {
		t.Fatalf("%+v", res)
	}
	if head := git(t, w.Worktree, "rev-parse", "HEAD"); head != w.Base {
		t.Fatalf("the branch is at %s, not at base", head)
	}
	if _, err := os.Stat(filepath.Join(w.Worktree, "src/slug.test.ts")); err != nil {
		t.Fatal("the earlier candidate's files must stay in the worktree")
	}
	rerun := w.input(limited)
	if _, err := engineer.Run(rerun); err != nil {
		t.Fatalf("the rerun must get past prepare: %v", err)
	}
}

func TestASessionOutOfTurnsIsAFailureThatAsksToContinueFromTheWorkLeftInTheWorktree(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	bad := session(w, map[string]string{"src/slug.ts": "export const slugify = 1;\n", "src/slug.test.ts": "passes anywhere\n"}, "src/slug.test.ts")
	capped := func(omprpc.Spec) omprpc.Outcome {
		return omprpc.Outcome{Status: omprpc.StatusTurnCap, Detail: "more than 60 turns without an accepted call"}
	}
	res, err := engineer.Run(w.input(bad, capped))
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Fail || !res.TurnCap || res.ExecutionFailure || res.Candidate != "" || len(res.Findings) != 1 ||
		res.Findings[0].Rule != engineer.CheckTurnCap || !strings.Contains(res.Findings[0].Message, "continue from it") {
		t.Fatalf("%+v", res)
	}
	if _, err := os.Stat(filepath.Join(w.Worktree, "src/slug.test.ts")); err != nil {
		t.Fatal("the work must stay in the worktree for the next session")
	}
}

func TestDiffCapZeroDisablesSizeLimitAndNegativeIsRejected(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	big := strings.Repeat("export const x = 1;\n", 60)

	var disabledPrompt string
	inDisabled := w.input(func(spec omprpc.Spec) omprpc.Outcome {
		disabledPrompt = spec.Prompt
		return session(w, map[string]string{"src/slug.ts": big, "src/slug.test.ts": slugTestNoComment}, "src/slug.test.ts")(spec)
	})
	inDisabled.DiffCapLines = 0
	resDisabled, err := engineer.Run(inDisabled)
	if err != nil || resDisabled.Verdict != record.Pass || resDisabled.DiffCap || resDisabled.DiffLines != 60 {
		t.Fatalf("disabled diff cap failed: err=%v res=%+v", err, resDisabled)
	}
	if strings.Contains(disabledPrompt, "added production source lines") {
		t.Fatalf("prompt should omit diff cap rule when disabled:\n%s", disabledPrompt)
	}

	w2 := newWorld(t)
	var cappedPrompt string
	inCap := w2.input(func(spec omprpc.Spec) omprpc.Outcome {
		cappedPrompt = spec.Prompt
		return session(w2, map[string]string{"src/slug.ts": big, "src/slug.test.ts": slugTestNoComment}, "src/slug.test.ts")(spec)
	})
	inCap.DiffCapLines = 20
	resCap, err := engineer.Run(inCap)
	if err != nil || resCap.Verdict != record.Fail || !resCap.DiffCap || resCap.DiffLines != 60 {
		t.Fatalf("enforced diff cap failed: err=%v res=%+v", err, resCap)
	}
	if !strings.Contains(cappedPrompt, "20 added production source lines") {
		t.Fatalf("prompt should include diff cap limit when positive:\n%s", cappedPrompt)
	}

	bad := w2.input()
	bad.DiffCapLines = -1
	if _, err := engineer.Run(bad); err == nil {
		t.Fatal("negative DiffCapLines must be rejected")
	}
}

func TestEngineerLoadsPromptAndSkillsOnceWithoutLegacyHeaders(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	var prompt string
	in := w.input(func(spec omprpc.Spec) omprpc.Outcome {
		prompt = spec.Prompt
		return session(w, map[string]string{"src/slug.ts": "export const s = 1;\n", "src/slug.test.ts": slugTestNoComment}, "src/slug.test.ts")(spec)
	})
	res, err := engineer.Run(in)
	if err != nil || res.Verdict != record.Pass {
		t.Fatalf("%v %+v", err, res)
	}
	if n := strings.Count(prompt, "### Skill: engineer"); n != 1 {
		t.Errorf("prompt has %d `### Skill: engineer` headers, want 1", n)
	}
	if strings.Contains(prompt, "\n## Skill:") {
		t.Errorf("prompt contains legacy `## Skill:` header")
	}
	wantPrefix := "Gave the session instructions from prompts/engineer-v2.md (sha256 "
	if !slices.ContainsFunc(res.Report.Did, func(s string) bool { return strings.HasPrefix(s, wantPrefix) }) {
		t.Errorf("Report.Did = %+v, want entry starting with %q", res.Report.Did, wantPrefix)
	}
}
