package unit

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

// The reviewer's context is read from a run record that already holds a QC record, a candidate, a
// final run and reviews. The tdd half is made by driving the real loop through `act`; the static
// and review records, which belong to later commands, are written by hand the way those commands save them.

func (a *actEnv) toCandidate() {
	a.t.Helper()
	a.toFinal()
	a.tddStep().ok(a.t)
}

func (a *actEnv) save(run model.Run, event string, detail map[string]any) {
	a.t.Helper()
	if err := model.SaveRun(a.home, run); err != nil {
		a.t.Fatal(err)
	}
	if _, err := model.AppendEvent(a.home, run, event, detail); err != nil {
		a.t.Fatal(err)
	}
}

func (a *actEnv) candidate() string {
	return model.Str(model.Obj(a.record()["candidate"])["commit"])
}

// setStatic records a static check run on the current candidate, as `qc` does.
func (a *actEnv) setStatic(index int, status string, exit int, stdout string) evidence.Ref {
	a.t.Helper()
	run := a.record()
	check := model.Obj(model.List(model.Obj(run["qc"])["static"])[index])
	name := fmt.Sprintf("static-%v-output.txt", check["name"])
	ref, err := evidence.WriteObservation(a.home, actTaskID, name,
		runner.Observation{Argv: model.StringList(check["command"]), ExitCode: exit, Stdout: stdout, Sandbox: "none"}, nil)
	if err != nil {
		a.t.Fatal(err)
	}
	check["status"], check["commit"], check["observation"] = status, a.candidate(), ref
	a.save(run, "static-"+status, map[string]any{"static": check["name"]})
	return ref
}

func (a *actEnv) passStatic() evidence.Ref { return a.setStatic(0, "passed", 0, "ok\n") }

var ctxFindings = []any{
	map[string]any{"id": "F1", "class": "contract", "severity": "major", "where": "app.py:2", "finding": "greet() drops the name", "owner": "green"},
	map[string]any{"id": "F2", "class": "docs", "severity": "minor", "where": "app.py:1", "finding": "greet() has no docstring", "owner": "refactor"},
	map[string]any{"id": "F3", "class": "naming", "severity": "minor", "where": "app.py:1", "finding": "default name is unclear", "owner": "refactor"},
}

func (a *actEnv) writeReport(name, text string) evidence.Ref {
	a.t.Helper()
	ref, err := evidence.Write(a.home, actTaskID, name, []byte(text))
	if err != nil {
		a.t.Fatal(err)
	}
	return ref
}

// reviewCall is a review report as the act command stores it: the worker's tool call.
func reviewCall(t *testing.T, findings []any, verification string) string {
	return toJSON(t, map[string]any{"tool": "review", "args": map[string]any{
		"verdict": "blocked", "findings": findings, "verification": verification}})
}

// addReview appends a review of the current candidate, as `review` does.
func (a *actEnv) addReview(verdict string, report evidence.Ref) {
	a.t.Helper()
	run := a.record()
	n := len(model.List(run["reviews"])) + 1
	run["reviews"] = append(model.List(run["reviews"]), map[string]any{
		"role": "reviewer-bugs", "session": "sess-reviewer-bugs", "verdict": verdict, "commit": a.candidate(), "report": report,
		"prior_review": nil, "voided": false, "voided_reason": nil, "at": float64(n)})
	a.save(run, "reviewed", map[string]any{"role": "reviewer-bugs", "verdict": verdict})
}

// requestChanges is the state `review` leaves a run in when it asks for changes: back at the
// analyzer in review-fix mode, with its report as the findings.
func (a *actEnv) requestChanges(report evidence.Ref) {
	a.t.Helper()
	a.addReview("changes-requested", report)
	run := a.record()
	run["phase"] = "tdd"
	record := model.Obj(run["tdd"])
	record["step"], record["mode"] = "analyzer", "review-fix"
	record["findings"] = map[string]any{"source": "review", "report": report}
	model.Obj(run["budgets"])["repairs_used"] = 1
	a.save(run, "tdd-repair", map[string]any{"source": "review"})
}

// answerReview is the analyzer, refactor and final steps that answer a review's findings with a new candidate.
func (a *actEnv) answerReview(directives ...string) {
	a.t.Helper()
	list := make([]any, len(directives))
	for i, d := range directives {
		list[i] = d
	}
	a.call("analyzer", "test_list_ready", map[string]any{"items": []any{}, "gaps": []any{}, "directives": list}, nil).ok(a.t)
	a.refactor(map[string]string{"app.py": actApp2 + "# addressed review\n"}).ok(a.t)
	a.noCheat().ok(a.t)
	a.tddStep().ok(a.t)
}

func (a *actEnv) reviewerContext() map[string]any {
	a.t.Helper()
	_, context := a.context("reviewer-bugs")
	return context
}

func TestTheReviewerContext(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toCandidate()
	a.passStatic()
	context := a.reviewerContext()
	candidate := a.candidate()
	if context["candidate"] != candidate || candidate == "" {
		t.Errorf("candidate %v, record %q", context["candidate"], candidate)
	}
	if got := toJSON(t, context["acceptance_criteria"]); got != toJSON(t, []string{actCriteria0, actCriteria1}) {
		t.Errorf("acceptance_criteria %s", got)
	}
	record := model.Obj(context["tdd"])
	if fmt.Sprint(record["cycles"]) != "1" {
		t.Errorf("tdd.cycles %v", record["cycles"])
	}
	item := model.Obj(model.List(record["items"])[0])
	if item["test_name"] != "test_default" || item["defeats"] != actNeeded || item["tier"] != "unit" || item["status"] != "done" || item["test_file"] != actTestPath {
		t.Errorf("tdd.items[0] %v", item)
	}
	final := model.Obj(record["final"])
	tests := model.Obj(final["tests"])
	if final["commit"] != candidate || fmt.Sprint(tests["exit_code"]) != "0" {
		t.Errorf("tdd.final %v", final)
	}
	if got := toJSON(t, context["security_paths_touched"]); got != "[]" {
		t.Errorf("security_paths_touched %s", got)
	}
	if context["prior_review"] != nil {
		t.Errorf("prior_review %v", context["prior_review"])
	}
	if got := toolNames(context); !reflect.DeepEqual(got, []string{"review", "escalate"}) {
		t.Errorf("tools %v", got)
	}
	for key, want := range map[string]any{"base": "main", "task_id": actTaskID, "title": "Add greet()", "phase": "qc"} {
		if context[key] != want {
			t.Errorf("%s %v, want %v", key, context[key], want)
		}
	}
	if context["last_compacted_error"] != nil || context["verification"] != nil || toJSON(t, context["changed_files"]) != "[]" {
		t.Errorf("last_compacted_error %v verification %v mutation %v changed_files %v", context["last_compacted_error"], context["verification"], context["mutation"], context["changed_files"])
	}
	if mutation := model.Obj(context["mutation"]); mutation["outcome"] != "not-supported" || mutation["summary"] == nil {
		t.Errorf("mutation %v: a Python unit tier is not mutated", context["mutation"])
	}
	if _, gone := context["gates"]; gone {
		t.Error("the context still has gates")
	}
	if _, gone := context["advisory_gates"]; gone {
		t.Error("the context still has advisory_gates")
	}
	_, hasLint := record["lint_command"]
	if !hasLint {
		t.Error("tdd.lint_command is missing")
	}
}

func TestReviewerContextPassesObservedResultsNotAWorkersSummary(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	const planted = "ZEBRA-7731 green swears every edge case is handled"
	a.analyze().ok(t)
	a.redOK().ok(t)
	a.call("green", "green_ready", map[string]any{"summary": planted}, new(patchOf(map[string]string{"app.py": actApp2}))).ok(t)
	a.refactor(nil).ok(t)
	a.noCheat().ok(t)
	a.tddStep().ok(t)
	static := a.passStatic()
	run := a.record()
	candidate := a.candidate()
	r := a.t12(a.base("context", "--role", "reviewer-bugs", "--phase", "review")...).ok(t)
	if strings.Contains(r.out, "ZEBRA-7731") {
		t.Error("the reviewer context leaks the green role's summary")
	}
	context := a.reviewerContext()
	var entry map[string]any
	for _, g := range context["static"].([]any) {
		if model.Obj(g)["name"] == "unit" {
			entry = model.Obj(g)
		}
	}
	if entry == nil || toJSON(t, entry["command"]) != `["true"]` || fmt.Sprint(entry["exit_code"]) != "0" || entry["commit"] != candidate || entry["sha256"] != static["sha256"] || entry["status"] != "passed" {
		t.Errorf("static check 'unit' in the context: %v", entry)
	}
	final := model.Obj(model.Obj(context["tdd"])["final"])
	ran := model.Obj(final["tests"])
	finalRef := model.Obj(model.Obj(model.Obj(run["tdd"])["final"])["tests"])
	if toJSON(t, ran["command"]) != toJSON(t, actTestCommand) || fmt.Sprint(ran["exit_code"]) != "0" || final["commit"] != candidate || ran["sha256"] != finalRef["sha256"] {
		t.Errorf("final test run in the context: %v, record %v", ran, finalRef)
	}
	// the summary is on record where it was said: in the stored output of the green call
	var stored string
	for _, e := range a.events() {
		detail := model.Obj(e["detail"])
		if e["type"] == "worker-output" && detail["tool"] == "green_ready" {
			out := model.Obj(detail["output"])
			if err := evidence.VerifyRef(a.home, out); err != nil {
				t.Fatal(err)
			}
			data, _ := os.ReadFile(model.Str(out["path"]))
			stored = string(data)
		}
	}
	var call struct{ Args struct{ Summary string } }
	if err := json.Unmarshal([]byte(stored), &call); err != nil || call.Args.Summary != planted {
		t.Errorf("stored green output %q, %v", stored, err)
	}
}

func TestReviewerContextDropsResultsOfASupersededCandidate(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toCandidate()
	oldStatic := a.passStatic()
	old := a.record()
	oldCommit := a.candidate()
	oldFinal := model.Str(model.Obj(model.Obj(model.Obj(old["tdd"])["final"])["tests"])["sha256"])
	a.requestChanges(a.writeReport("review-reviewer-bugs-1.md", reviewCall(t, ctxFindings, "re-ran the red test")))
	a.answerReview("F1: tidy greet", "F2: tidy greet", "F3: tidy greet")
	if a.candidate() == oldCommit {
		t.Fatal("the candidate did not change")
	}
	context := a.reviewerContext()
	for _, g := range context["static"].([]any) {
		check := model.Obj(g)
		if check["status"] != "pending" || check["commit"] != nil || check["sha256"] != nil || check["exit_code"] != nil {
			t.Errorf("a static result of the superseded candidate is in the context: %v", check)
		}
	}
	newStatic := a.passStatic()
	context = a.reviewerContext()
	entry := model.Obj(context["static"].([]any)[0])
	if entry["commit"] != a.candidate() || entry["sha256"] != newStatic["sha256"] {
		t.Errorf("static entry %v", entry)
	}
	final := model.Obj(model.Obj(context["tdd"])["final"])
	if final["commit"] != a.candidate() {
		t.Errorf("tdd.final %v", final)
	}
	if text := toJSON(t, context["static"]) + toJSON(t, context["tdd"]); strings.Contains(text, oldCommit) {
		t.Errorf("the superseded commit is in the static checks or the final run: %s", text)
	}
	newFinal := model.Str(model.Obj(model.Obj(final)["tests"])["sha256"])
	for _, sha := range []string{oldFinal, model.Str(oldStatic["sha256"])} {
		if sha != newFinal && sha != newStatic["sha256"] && strings.Contains(toJSON(t, context), sha) {
			t.Errorf("evidence %.12s of the superseded candidate is in the context", sha)
		}
	}
}

func TestSecurityPathsTouchedReachTheReviewerContext(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{profile: map[string]any{"security_review_paths": []any{"app.py"}}})
	a.analyze().ok(t)
	a.redOK().ok(t)
	a.green(map[string]string{"app.py": actApp2, ".t12/project.json": `{"version": 1}`}).ok(t)
	a.refactor(nil).ok(t)
	a.noCheat().ok(t)
	a.tddStep().ok(t)
	a.passStatic()
	record := a.record()
	if got := toJSON(t, record["required_reviews"]); got != `["reviewer-bugs","reviewer-quality"]` {
		t.Errorf("required_reviews %s", got)
	}
	want := `[".t12/project.json","app.py"]`
	if got := toJSON(t, record["security_paths_touched"]); got != want {
		t.Errorf("security_paths_touched in the record: %s, want %s", got, want)
	}
	if got := toJSON(t, a.reviewerContext()["security_paths_touched"]); got != want {
		t.Errorf("security_paths_touched in the context: %s, want %s", got, want)
	}
}

func TestReReviewContextCarriesThePriorFindingsAndWhyTheReviewWasVoided(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toCandidate()
	a.passStatic()
	reviewed := a.candidate()
	if a.reviewerContext()["prior_review"] != nil {
		t.Fatal("a prior review before any review")
	}
	a.requestChanges(a.writeReport("review-reviewer-bugs-1.md", reviewCall(t, ctxFindings, "re-ran the red test")))
	a.answerReview("F1: drop-the-name fix", "F2: docstring", "F3: rename")
	prior := model.Obj(a.reviewerContext()["prior_review"])
	findings, _ := prior["findings"].([]any)
	var ids []string
	for _, f := range findings {
		ids = append(ids, model.Str(model.Obj(f)["id"]))
	}
	if !reflect.DeepEqual(ids, []string{"F1", "F2", "F3"}) {
		t.Fatalf("prior findings %v", prior["findings"])
	}
	if model.Obj(findings[0])["finding"] != "greet() drops the name" {
		t.Errorf("findings[0] %v", findings[0])
	}
	if prior["verdict"] != "changes-requested" || prior["commit"] != reviewed || prior["report"] != "review-reviewer-bugs-1.md" || prior["voided"] != true {
		t.Errorf("prior_review %v", prior)
	}
	if !strings.HasPrefix(model.Str(prior["voided_reason"]), "superseded by ") || !strings.Contains(model.Str(prior["voided_reason"]), a.candidate()[:12]) {
		t.Errorf("voided_reason %v does not say why the review was voided", prior["voided_reason"])
	}
}

func TestReReviewContextRefusesATamperedPriorReport(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toCandidate()
	a.passStatic()
	report := a.writeReport("review-reviewer-bugs-1.md", reviewCall(t, ctxFindings, "x"))
	a.requestChanges(report)
	a.answerReview("F1: a", "F2: b", "F3: c")
	f, err := os.OpenFile(model.Str(report["path"]), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("\n")
	f.Close()
	a.t12(a.base("context", "--role", "reviewer-bugs", "--phase", "review")...).refused(t, "review-reviewer-bugs-1.md")
}

func TestReReviewContextPassesALargeReportAsFindingsOnly(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toCandidate()
	a.passStatic()
	a.requestChanges(a.writeReport("review-reviewer-bugs-1.md", reviewCall(t, ctxFindings, strings.Repeat("LONG-VERIFICATION-LOG ", 3000))))
	a.answerReview("F1: a", "F2: b", "F3: c")
	prior := model.Obj(a.reviewerContext()["prior_review"])
	blob := toJSON(t, prior)
	if n := len(model.List(prior["findings"])); n != 3 {
		t.Errorf("%d findings", n)
	}
	if strings.Contains(blob, "LONG-VERIFICATION-LOG") || len(blob) >= 20000 {
		t.Errorf("the prior review is %d bytes and holds the verification log", len(blob))
	}
}

func TestPriorReviewOfAPlainTextReportIsItsLastFourThousandCharacters(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toCandidate()
	a.passStatic()
	body := "START-OF-REPORT " + strings.Repeat("é", 5000) + " END-OF-REPORT\n"
	a.addReview("approve", a.writeReport("review-reviewer-bugs-1.md", body))
	prior := model.Obj(a.reviewerContext()["prior_review"])
	text, _ := prior["findings"].(string)
	if len([]rune(text)) != 4000 || !strings.HasSuffix(text, "END-OF-REPORT\n") || strings.Contains(text, "START-OF-REPORT") {
		t.Errorf("findings %d runes, %q...", len([]rune(text)), text[:min(len(text), 20)])
	}
	if prior["verdict"] != "approve" || prior["voided"] != false || prior["voided_reason"] != nil {
		t.Errorf("prior_review %v", prior)
	}
}

func TestReviewerContextListsEveryStaticCheckWithItsStatus(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(cmdStatic("unit", "true"), cmdStatic("lint-soft", "lint-soft")))
	a.toCandidate()
	a.setStatic(0, "passed", 0, "ok\n")
	a.setStatic(1, "failed", 3, "style-marker-xyz\n")
	names := []string{}
	for _, g := range a.reviewerContext()["static"].([]any) {
		names = append(names, model.Str(model.Obj(g)["name"])+":"+model.Str(model.Obj(g)["status"])+":"+fmt.Sprint(model.Obj(g)["exit_code"]))
	}
	if !reflect.DeepEqual(names, []string{"unit:passed:0", "lint-soft:failed:3"}) {
		t.Errorf("static %v", names)
	}
}

func TestReviewerContextCarriesTheVerificationAndTheMutationCheck(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toCandidate()
	run := a.record()
	model.Obj(run["qc"])["verification"] = map[string]any{"status": "skipped", "reason": "the profile has no e2e tier"}
	model.Obj(model.Obj(run["tdd"])["final"])["mutation"] = map[string]any{"outcome": "killed", "summary": "5 mutants, all killed", "evidence": nil}
	a.save(run, "probed", map[string]any{})
	context := a.reviewerContext()
	if got := toJSON(t, context["verification"]); got != `{"reason":"the profile has no e2e tier","status":"skipped"}` {
		t.Errorf("verification %s", got)
	}
	if got := toJSON(t, context["mutation"]); got != `{"outcome":"killed","summary":"5 mutants, all killed"}` {
		t.Errorf("mutation %s", got)
	}
}

func TestReviewerContextHoldsTheLastRefusalAndTheFilesChangedInTheWorktree(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	var output strings.Builder
	for i := range 60 {
		fmt.Fprintf(&output, "AssertionError: line %d\n", i)
	}
	a.ts.tests = func(files map[string]string, tier string, argv []string) tdd.Outcome {
		return failing(output.String())
	}
	a.red(actTestPath, actTestFile, actLastLine).refused(t, "refusing red")
	a.w.write("NOTES.md", "uncommitted\n")
	context := a.reviewerContext()
	last := model.Obj(context["last_compacted_error"])
	tail := model.StringList(last["output_tail"])
	if last["event"] != "red-failed" || last["step"] != "red" || len(tail) != 40 || tail[0] != "AssertionError: line 20" || tail[39] != "AssertionError: line 59" {
		t.Errorf("last_compacted_error %v (%d tail lines)", last, len(tail))
	}
	if fmt.Sprint(last["exit_code"]) != "1" {
		t.Errorf("exit_code %v", last["exit_code"])
	}
	if got := toJSON(t, context["changed_files"]); got != `["NOTES.md","tests/test_greet.py"]` {
		t.Errorf("changed_files %s", got)
	}
	if err := os.RemoveAll(a.worktree); err != nil {
		t.Fatal(err)
	}
	if got := toJSON(t, a.reviewerContext()["changed_files"]); got != "[]" {
		t.Errorf("changed_files of a missing worktree: %s", got)
	}
}

func TestAnalyzerContextOfAReviewFixRunCarriesTheFindingsAndTheListMustAnswerThem(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toCandidate()
	a.passStatic()
	a.requestChanges(a.writeReport("review-reviewer-bugs-1.md", reviewCall(t, ctxFindings, "x")))
	_, context := a.context("analyzer")
	if context["mode"] != "review-fix" {
		t.Errorf("mode %v", context["mode"])
	}
	var ids []string
	for _, f := range context["findings"].([]any) {
		ids = append(ids, model.Str(model.Obj(f)["id"]))
	}
	if !reflect.DeepEqual(ids, []string{"F1", "F2", "F3"}) {
		t.Errorf("findings %v", context["findings"])
	}
	a.call("analyzer", "test_list_ready", map[string]any{"items": []any{}, "gaps": []any{}, "directives": []any{"F1: tidy greet"}}, nil).refused(t, "F2")
	if a.phase() != "tdd" || a.lastCheck() != "finding-coverage" {
		t.Errorf("phase %s check %q", a.phase(), a.lastCheck())
	}
}

func TestReviewerContextShowsAStaticResultOnlyForTheCandidateItRanOn(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toCandidate()
	a.passStatic()
	run := a.record()
	check := model.Obj(model.List(model.Obj(run["qc"])["static"])[0])
	check["commit"] = strings.Repeat("b", 40)
	model.Obj(run["tdd"])["final"].(map[string]any)["commit"] = strings.Repeat("b", 40)
	a.save(run, "tampered", map[string]any{})
	context := a.reviewerContext()
	entry := model.Obj(context["static"].([]any)[0])
	if entry["status"] != "passed" || entry["command"] != nil || entry["commit"] != nil || entry["sha256"] != nil || entry["exit_code"] != nil {
		t.Errorf("a static check run on another commit is shown as a result: %v", entry)
	}
	if model.Obj(context["tdd"])["final"] != nil {
		t.Errorf("a final run of another commit is shown: %v", model.Obj(context["tdd"])["final"])
	}
}

func TestReviewerContextAddsTheAcceptanceCriteriaUnderCriteriaToo(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	context := a.reviewerContext()
	if got := toJSON(t, context["criteria"]); got != toJSON(t, []string{actCriteria0, actCriteria1}) {
		t.Errorf("criteria %s", got)
	}
}

func TestReviewerContextKeepsTheLastFortyLinesOfTheLastRefusalEvent(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	run := a.record()
	var output []string
	for i := range 60 {
		output = append(output, fmt.Sprintf("line %d", i))
	}
	a.save(run, "static-failed", map[string]any{"step": "unit", "exit_code": 1, "output": strings.Join(output, "\n")})
	a.save(run, "tdd-final-failed-not-a-refusal-kind", map[string]any{"output": "ignored"})
	last := model.Obj(a.reviewerContext()["last_compacted_error"])
	tail := model.StringList(last["output_tail"])
	if last["event"] != "static-failed" || last["step"] != "unit" || len(tail) != 40 || tail[0] != "line 20" || tail[39] != "line 59" {
		t.Errorf("last_compacted_error %v (%d lines)", last, len(tail))
	}
}

func TestPriorReviewIsTheLatestReviewOfThatRoleOnly(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toCandidate()
	a.passStatic()
	a.addReview("changes-requested", a.writeReport("review-reviewer-bugs-1.md", reviewCall(t, ctxFindings[:1], "first")))
	a.addReview("changes-requested", a.writeReport("review-reviewer-bugs-2.md", reviewCall(t, ctxFindings[1:], "second")))
	run := a.record()
	reviews := model.List(run["reviews"])
	other := map[string]any{}
	maps.Copy(other, model.Obj(reviews[0]))
	other["role"] = "ux-copy"
	run["reviews"] = append(reviews, other)
	a.save(run, "reviewed", map[string]any{})
	prior := model.Obj(a.reviewerContext()["prior_review"])
	if prior["report"] != "review-reviewer-bugs-2.md" || len(model.List(prior["findings"])) != 2 {
		t.Errorf("prior_review %v: want the reviewer's latest report", prior)
	}
}
