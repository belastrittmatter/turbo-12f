package unit

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/tools"
)

func TestActEscalateByABlindRolePausesTheRunWithAnOpenQuestion(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.analyze().ok(t)
	a.redOK().ok(t)
	ops := a.opsUsed()
	r := a.call("green", "escalate", map[string]any{"question": "which greeting?"}, nil).ok(t)
	if r.out != "escalated to human (run paused): which greeting?\n" {
		t.Errorf("stdout %q", r.out)
	}
	run := a.record()
	if run["phase"] != "paused" || run["prior_phase"] != "tdd" || a.step() != "green" {
		t.Errorf("phase %v prior %v step %s", run["phase"], run["prior_phase"], a.step())
	}
	open := model.List(run["escalations"])
	if len(open) != 1 || model.Obj(open[0])["question"] != "which greeting?" || model.Obj(open[0])["answer"] != nil {
		t.Errorf("escalations %v", open)
	}
	if a.opsUsed() != ops {
		t.Errorf("an escalation cost %d operations", a.opsUsed()-ops)
	}
	types := a.eventTypes()
	if got := types[len(types)-2:]; got[0] != "worker-output" || got[1] != "human-contact" {
		t.Errorf("last events %v", got)
	}
	if tool := model.Obj(a.lastEvent("worker-output")["detail"])["tool"]; tool != "escalate" {
		t.Errorf("worker-output tool %v", tool)
	}
	if q := model.Obj(a.lastEvent("human-contact")["detail"])["question"]; q != "which greeting?" {
		t.Errorf("human-contact question %v", q)
	}
	if model.Obj(model.Obj(run["roles"])["green"])["session"] != "sess-green" {
		t.Errorf("the escalating session was not bound: %v", run["roles"])
	}
	// the human answers (the resume command is step 5): the next context carries the answer
	answered := a.record()
	model.Obj(model.List(answered["escalations"])[0])["answer"] = "plain"
	answered["phase"] = "tdd"
	if err := model.SaveRun(a.home, answered); err != nil {
		t.Fatal(err)
	}
	if a.step() != "green" {
		t.Errorf("tdd step %s after the answer", a.step())
	}
	_, context := a.context("green")
	want := `[{"answer":"plain","question":"which greeting?"}]`
	if got := toJSON(t, context["human_responses"]); got != want {
		t.Errorf("human_responses %s, want %s", got, want)
	}
}

func TestActEscalateInTheReadyPhaseKeepsTheAnalyzerWaiting(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.call("analyzer", "escalate", map[string]any{"question": "Should greet() strip whitespace?"}, nil).ok(t)
	run := a.record()
	if run["phase"] != "paused" || run["prior_phase"] != "ready" || a.step() != "analyzer" {
		t.Errorf("phase %v prior %v step %s", run["phase"], run["prior_phase"], a.step())
	}
	run["phase"] = "ready"
	model.Obj(model.List(run["escalations"])[0])["answer"] = "No, keep it as given."
	if err := model.SaveRun(a.home, run); err != nil {
		t.Fatal(err)
	}
	_, context := a.context("analyzer")
	if got := toJSON(t, context["human_responses"]); got != `[{"answer":"No, keep it as given.","question":"Should greet() strip whitespace?"}]` {
		t.Errorf("human_responses %s", got)
	}
	if !containsString(toolNames(context), "test_list_ready") {
		t.Errorf("tools %v", toolNames(context))
	}
}

func containsString(list []string, want string) bool {
	return slices.Contains(list, want)
}

// The reviewer's `review` tool call is a review: the tool's verdict maps to the verdict the core
// records, the act input file (the call itself) is the report, and the run moves as the verdict says.
func TestActAReviewCallInTheQCStepReviewRecordsAReviewWithTheMappedVerdict(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ tool, verdict, phase string }{
		{"merge-ready", "approve", "qc"},
		{"blocked", "changes-requested", "tdd"},
		{"unverified", "changes-requested", "tdd"},
		{"human-gated", "human-gated", "paused"},
	} {
		t.Run(c.tool, func(t *testing.T) {
			t.Parallel()
			a := newAct(t, actSetup{})
			a.toReview()
			findings := rvFindings
			if c.tool == "merge-ready" {
				findings = []any{}
			}
			call := toJSON(t, map[string]any{"tool": "review", "args": map[string]any{
				"verdict": c.tool, "findings": findings, "verification": "unit gate re-run: OK"}})
			a.act(actCall{role: "reviewer-bugs", session: "sess-reviewer-bugs", output: call}).ok(t)
			reviews := a.rvReviews()
			if len(reviews) != 1 || reviews[0]["verdict"] != c.verdict || reviews[0]["commit"] != a.candidate() || reviews[0]["session"] != "sess-reviewer-bugs" {
				t.Fatalf("reviews %v, want one %s review of the candidate", reviews, c.verdict)
			}
			if report := reviews[0]["report"]; model.Obj(report)["name"] != "review-reviewer-bugs-1.md" || rvReadEvidence(t, report) != call {
				t.Errorf("report %v holds %q, want the act input", report, rvReadEvidence(t, report))
			}
			if a.phase() != c.phase {
				t.Errorf("phase %s, want %s", a.phase(), c.phase)
			}
			types := a.eventTypes()
			if tool := model.Obj(a.lastEvent("worker-output")["detail"])["tool"]; tool != "review" || indexOf(types, "worker-output") > indexOf(types, "reviewed") {
				t.Errorf("events %v: the call is logged as a review output before the review", types)
			}
		})
	}
}

func TestActRefusesAReviewCallOutOfPhaseAndOnlyLogsIt(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	ops := a.opsUsed()
	a.call("reviewer-bugs", "review", map[string]any{"verdict": "merge-ready", "findings": []any{}, "verification": "unit gate re-run: OK"}, nil).
		refused(t, "review requires phase 'qc', run is 'ready'")
	if tool := model.Obj(a.lastEvent("worker-output")["detail"])["tool"]; tool != "review" {
		t.Errorf("the call was not recorded as a review: %v", a.eventTypes())
	}
	if a.opsUsed() != ops || a.phase() != "ready" || len(model.List(a.record()["reviews"])) != 0 || count(a.eventTypes(), "reviewed") != 0 {
		t.Errorf("ops %d, phase %s, reviews %v: nothing may change but the log", a.opsUsed(), a.phase(), a.record()["reviews"])
	}
	if model.Obj(model.Obj(a.record()["roles"])["reviewer-bugs"])["session"] != "sess-reviewer-bugs" {
		t.Errorf("session not bound: %v", a.record()["roles"])
	}
}

func TestActStoresTheWholeReplyAndHowTheOutputWasTaken(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	reply := "Here is my answer:\n```json\n{\"tool\": \"escalate\"}\n```\n"
	rawPath := a.actFile(reply, ".txt")
	a.act(actCall{role: "analyzer", session: "s", output: "not json", extra: []string{"--raw", rawPath, "--parsed-by", "extracted"}}).
		refused(t, "not valid JSON")
	detail := model.Obj(a.lastEvent("worker-output-rejected")["detail"])
	raw := model.Obj(detail["raw"])
	if data, err := os.ReadFile(model.Str(raw["path"])); err != nil || string(data) != reply {
		t.Errorf("stored reply %q, %v", data, err)
	}
	if !strings.HasPrefix(model.Str(raw["name"]), "worker-raw-") || !strings.HasSuffix(model.Str(raw["name"]), ".txt") {
		t.Errorf("raw evidence name %v", raw["name"])
	}
	if detail["parsed_by"] != "extracted" {
		t.Errorf("parsed_by %v", detail["parsed_by"])
	}
	// the same sequence number names the output and the reply
	outName := model.Str(model.Obj(detail["output"])["name"])
	if strings.TrimPrefix(strings.TrimSuffix(outName, ".json"), "worker-output-") != strings.TrimPrefix(strings.TrimSuffix(model.Str(raw["name"]), ".txt"), "worker-raw-") {
		t.Errorf("%s and %s are not one sequence number", outName, raw["name"])
	}
	for _, how := range []string{"raw", "schema", "extracted", "host-tool"} {
		a.act(actCall{role: "analyzer", session: "s", output: "x", extra: []string{"--parsed-by", how}}).refused(t, "not valid JSON")
		if got := model.Obj(a.lastEvent("worker-output-rejected")["detail"])["parsed_by"]; got != how {
			t.Errorf("--parsed-by %s recorded as %v", how, got)
		}
	}
	a.act(actCall{role: "analyzer", session: "s", output: "x"}).refused(t, "not valid JSON")
	detail = model.Obj(a.lastEvent("worker-output-rejected")["detail"])
	if detail["parsed_by"] != "raw" || detail["raw"] != nil {
		t.Errorf("default detail %v", detail)
	}
}

func TestActRefusesAParsedByValueItDoesNotKnow(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	events := len(a.events())
	r := a.act(actCall{role: "analyzer", session: "s", output: "x", extra: []string{"--parsed-by", "guess"}})
	if r.code != 2 || !strings.Contains(r.err, "--parsed-by must be one of [raw schema extracted host-tool]") || !strings.Contains(r.err, "usage: t12 act") {
		t.Errorf("exit %d stderr %q", r.code, r.err)
	}
	if len(a.events()) != events || a.opsUsed() != 0 {
		t.Error("a usage error was recorded")
	}
}

func TestCommandsOfThisLayerExitTwoOnUsageErrors(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"act without a session", []string{"act", "--home", a.home, "--task-id", actTaskID, "--role", "analyzer", "--input", "x"}, "--session is required"},
		{"act without an input", []string{"act", "--home", a.home, "--task-id", actTaskID, "--role", "analyzer", "--session", "s"}, "--input is required"},
		{"context without a phase", []string{"context", "--home", a.home, "--task-id", actTaskID, "--role", "analyzer"}, "--phase is required"},
		{"tool-schema without a role", []string{"tool-schema", "--home", a.home, "--task-id", actTaskID}, "--role is required"},
		{"tdd-step without a task", []string{"tdd-step", "--home", a.home}, "--task-id is required"},
		{"an unknown flag", []string{"tdd-step", "--home", a.home, "--task-id", actTaskID, "--bogus", "u1"}, "flag provided but not defined: -bogus"},
	}
	for _, c := range cases {
		r := a.t12(c.args...)
		if r.code != 2 || !strings.Contains(r.err, c.want) || !strings.Contains(r.err, "usage: t12 "+c.args[0]) || r.out != "" {
			t.Errorf("%s: exit %d stdout %q stderr %q; want exit 2 naming %q and the usage line", c.name, r.code, r.out, r.err, c.want)
		}
	}
}

func TestActRejectsTheOutputOfASupersededRunAndLogsItOnTheArchivedLog(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	oldID := model.Str(a.record()["run_id"])
	a.setPhase(actTaskID, "stopped")
	a.mustPrepare("--supersede")
	newID := model.Str(a.record()["run_id"])
	if newID == oldID {
		t.Fatal("supersede kept the run id")
	}
	live := len(a.events())
	r := a.act(actCall{role: "analyzer", session: "s", output: "{}", extra: []string{"--run-id", oldID}})
	r.refused(t, "run "+oldID+" was superseded; its output is not accepted")
	if len(a.events()) != live || a.opsUsed() != 0 {
		t.Errorf("the live run saw the old worker: events %v, ops %d", a.eventTypes(), a.opsUsed())
	}
	archives := a.archives()
	if len(archives) != 1 {
		t.Fatalf("archives %v", archives)
	}
	log := strings.TrimSuffix(archives[0], ".json") + ".events.jsonl"
	events, err := model.ReadEvents(log, actTaskID)
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1]
	detail := model.Obj(last["detail"])
	if last["type"] != "worker-output-rejected" || detail["run_id"] != oldID || !strings.Contains(model.Str(detail["error"]), "was superseded") {
		t.Errorf("last archived event: %v", last)
	}
	// the output of the current run is taken, with its id or without one
	a.act(actCall{role: "analyzer", session: "s", output: "x", extra: []string{"--run-id", newID}}).refused(t, "not valid JSON")
	a.act(actCall{role: "analyzer", session: "s", output: "x"}).refused(t, "not valid JSON")
}

func TestToolSchemaPrintsTheRegistrysSchemaForTheRolesKind(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{profile: map[string]any{"roles": map[string]any{"ux-copy": map[string]any{"kind": "review"}}}})
	roles := map[string]string{"analyzer": "analyzer", "red": "red", "green": "green", "refactor": "refactor", "reviewer-bugs": "review", "reviewer-quality": "review", "ux-copy": "review"}
	for role, kind := range roles {
		if got, want := a.t12(a.base("tool-schema", "--role", role)...).ok(t).out, jsonLine(t, tools.JSONSchema(kind)); got != want {
			t.Errorf("%s schema:\n%s\nwant\n%s", role, got, want)
		}
		if got, want := a.t12(a.base("tool-schema", "--role", role, "--host-tools")...).ok(t).out, jsonLine(t, tools.HostTools(kind)); got != want {
			t.Errorf("%s host tools:\n%s\nwant\n%s", role, got, want)
		}
	}
}

// jsonLine is how the commands print JSON: no HTML escaping, one line.
func jsonLine(t *testing.T, v any) string {
	t.Helper()
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestToolSchemaOfAnUnknownRunIsAnError(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	r := a.t12("tool-schema", "--home", a.home, "--task-id", "nope-1", "--role", "red")
	if r.code != 1 || r.out != "" || r.err == "" {
		t.Errorf("exit %d stdout %q stderr %q", r.code, r.out, r.err)
	}
	if _, err := os.Stat(filepath.Join(a.home, "runs", "nope-1.json")); err == nil {
		t.Error("tool-schema created a run")
	}
}
