package unit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/delivery"
	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// deliver over the greet() task: the core records an adapter's report; it never talks to a forge.

// pdReportWith writes a delivery report with these fields.
func (a *actEnv) pdReportWith(fields map[string]any) string {
	a.t.Helper()
	return a.actFile(toJSON(a.t, fields), ".json")
}

// pdReport writes a report of an outcome for the head (and the adapter, and a ref when given).
func (a *actEnv) pdReport(outcome, head, adapter, ref string) string {
	fields := map[string]any{"adapter": adapter, "task_id": actTaskID, "head": head, "outcome": outcome, "detail": "test report"}
	if ref != "" {
		fields["ref"] = ref
	}
	return a.pdReportWith(fields)
}

func (a *actEnv) deliver(adapter, report string, extra ...string) res {
	return a.t12(a.base("deliver", append([]string{"--adapter", adapter, "--report", report}, extra...)...)...)
}

func (a *actEnv) pdDeliveries() []any {
	return model.List(a.record()["deliveries"])
}

func (a *actEnv) pdStatus() map[string]any {
	a.t.Helper()
	var status map[string]any
	if err := json.Unmarshal([]byte(a.t12(a.base("status")...).ok(a.t).out), &status); err != nil {
		a.t.Fatal(err)
	}
	return status
}

func TestPdDeliverRequiresLocalVerified(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	report := a.pdReport("confirmed", strings.Repeat("0", 40), "github", "")
	a.deliver("github", report).refused(t, "deliver requires phase 'local-verified', run is 'ready'")
	a.toQC()
	a.deliver("github", a.pdReport("confirmed", a.candidate(), "github", "")).refused(t, "deliver requires phase 'local-verified', run is 'qc'")
	if len(a.pdDeliveries()) != 0 {
		t.Errorf("deliveries %v", a.pdDeliveries())
	}
}

func TestPdDeliverRecordsConfirmed(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	candidate := a.candidate()
	r := a.deliver("github", a.pdReport("confirmed", candidate, "github", "https://example.invalid/pr/1")).ok(t)
	if r.out != "deliver: github confirmed ref=https://example.invalid/pr/1\n" {
		t.Errorf("deliver said %q", r.out)
	}
	if _, err := os.Stat(filepath.Join(a.home, "evidence", actTaskID, "delivery-github-1.json")); err != nil {
		t.Errorf("no delivery evidence: %v", err)
	}
	deliveries := model.List(a.pdStatus()["deliveries"])
	if len(deliveries) != 1 {
		t.Fatalf("status deliveries %v", deliveries)
	}
	d := model.Obj(deliveries[0])
	if d["outcome"] != "confirmed" || d["ref"] != "https://example.invalid/pr/1" || d["head"] != candidate || d["adapter"] != "github" {
		t.Errorf("delivery %v", d)
	}
	if got := model.Obj(a.lastEvent("delivered")["detail"]); got["adapter"] != "github" || got["outcome"] != "confirmed" ||
		got["head"] != candidate[:12] || got["ref"] != "https://example.invalid/pr/1" || got["resolves"] != false {
		t.Errorf("delivered detail %v", got)
	}
	if a.phase() != "local-verified" {
		t.Errorf("phase %s", a.phase())
	}
	a.t12(a.base("verify")...).ok(t)
}

func TestPdDeliverWithoutARefPrintsNoRef(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	if out := a.deliver("gitlab", a.pdReport("rejected", a.candidate(), "gitlab", "")).ok(t).out; out != "deliver: gitlab rejected\n" {
		t.Errorf("deliver said %q", out)
	}
	if out := a.deliver("gitlab", a.pdReport("denied", a.candidate(), "gitlab", "")).ok(t).out; out != "deliver: gitlab denied\n" {
		t.Errorf("deliver said %q: only uncertain blocks the next delivery", out)
	}
	if len(a.pdDeliveries()) != 2 {
		t.Errorf("deliveries %v", a.pdDeliveries())
	}
}

func TestPdDeliverPinsTheHead(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	other := strings.Repeat("f", 40)
	a.deliver("github", a.pdReport("confirmed", other, "github", "")).
		refused(t, "pinned to the reviewed head "+a.candidate()[:12]+"; the report claims ffffffffffff")
	a.deliver("github", a.pdReportWith(map[string]any{"adapter": "github", "outcome": "confirmed"})).
		refused(t, "the report claims None")
	if len(a.pdDeliveries()) != 0 {
		t.Errorf("a refused report was recorded: %v", a.pdDeliveries())
	}
}

func TestPdDeliverRejectsBadReports(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	candidate := a.candidate()
	text := func(s string) string { return a.actFile(s, ".json") }
	for _, c := range []struct {
		name, adapter, report, want string
	}{
		{"not json", "github", text("{not json"), "delivery report is not valid JSON"},
		{"empty file", "github", text(""), "delivery report is not valid JSON"},
		{"a list", "github", text("[1, 2]"), "delivery report must be a JSON object"},
		{"missing file", "github", filepath.Join(a.home, "no-such-report.json"), "delivery report not found"},
		{"unknown outcome", "github", a.pdReport("maybe", candidate, "github", ""), "delivery report has an unknown outcome: 'maybe'"},
		{"no outcome", "github", a.pdReportWith(map[string]any{"adapter": "github", "head": candidate}), "unknown outcome: None"},
		{"another adapter", "github", a.pdReport("confirmed", candidate, "asana", ""), "for adapter 'asana', not 'github'"},
		{"no adapter", "github", a.pdReportWith(map[string]any{"outcome": "confirmed", "head": candidate}), "for adapter None, not 'github'"},
		{"another task", "github", a.pdReportWith(map[string]any{"adapter": "github", "task_id": "other-task", "head": candidate, "outcome": "confirmed"}), "for task 'other-task', not 'demo-1'"},
		{"unknown adapter", "jira", a.pdReport("confirmed", candidate, "jira", ""), "unknown adapter 'jira'; adapters are ['github', 'gitlab', 'bitbucket', 'asana']"},
	} {
		if r := a.deliver(c.adapter, c.report); r.code != 1 || !strings.Contains(r.err, c.want) {
			t.Errorf("%s: exit %d, stderr %q, want %q", c.name, r.code, r.err, c.want)
		}
	}
	if len(a.pdDeliveries()) != 0 || a.pdStatus()["deliveries"] == nil {
		t.Errorf("deliveries %v, status %v", a.pdDeliveries(), a.pdStatus()["deliveries"])
	}
	a.deliver("github", a.pdReportWith(map[string]any{"adapter": "github", "head": candidate, "outcome": "confirmed"})).ok(t)
}

func TestPdUncertainBlocksAndResolves(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	candidate := a.candidate()
	uncertain := a.pdReportWith(map[string]any{"adapter": "github", "task_id": actTaskID, "head": candidate,
		"outcome": "uncertain", "detail": "timeout during create"})
	a.deliver("github", uncertain).ok(t)
	confirmed := a.pdReport("confirmed", candidate, "github", "https://example.invalid/pr/2")
	r := a.deliver("github", confirmed).refused(t, "blocked")
	if !strings.Contains(r.err, "uncertain") || !strings.Contains(r.err, "timeout during create") || !strings.Contains(r.err, "--resolves") {
		t.Errorf("stderr %q", r.err)
	}
	if len(a.pdDeliveries()) != 1 {
		t.Fatalf("a blocked delivery was recorded: %v", a.pdDeliveries())
	}
	// the block is per adapter
	a.deliver("asana", a.pdReport("confirmed", candidate, "asana", "")).ok(t)
	out := a.deliver("github", confirmed, "--resolves").ok(t).out
	if !strings.Contains(out, "github confirmed") {
		t.Errorf("deliver said %q", out)
	}
	if got := model.Obj(a.lastEvent("delivered")["detail"]); got["resolves"] != true {
		t.Errorf("delivered detail %v", got)
	}
	if len(a.pdDeliveries()) != 3 {
		t.Errorf("deliveries %v", a.pdDeliveries())
	}
	// after a resolved one, the lane is clear again
	a.deliver("github", a.pdReport("confirmed", candidate, "github", "")).ok(t)
	for _, name := range []string{"delivery-github-1.json", "delivery-github-2.json", "delivery-github-3.json", "delivery-asana-1.json"} {
		if _, err := os.Stat(filepath.Join(a.home, "evidence", actTaskID, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	a.t12(a.base("verify")...).ok(t)
}

func TestPdAnUncertainOutcomeStillBlocksAfterANewUncertainOne(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	uncertain := a.pdReport("uncertain", a.candidate(), "github", "")
	a.deliver("github", uncertain).ok(t)
	a.deliver("github", uncertain, "--resolves").ok(t)
	a.deliver("github", a.pdReport("confirmed", a.candidate(), "github", "")).refused(t, "blocked")
}

func TestPdVerifyCatchesATamperedDeliveryReport(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	a.deliver("github", a.pdReport("confirmed", a.candidate(), "github", "")).ok(t)
	a.t12(a.base("verify")...).ok(t)
	f, err := os.OpenFile(filepath.Join(a.home, "evidence", actTaskID, "delivery-github-1.json"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("forged\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	r := a.t12(a.base("verify")...)
	if r.code != 1 || !strings.Contains(r.out+r.err, "FAIL evidence-refs") || !strings.Contains(r.out, "delivery-github-1.json") {
		t.Errorf("verify: exit %d, stdout %q, stderr %q", r.code, r.out, r.err)
	}
}

func TestPdDeliverRefusesAMovedHead(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	candidate := a.candidate()
	a.pdMoveHead(map[string]string{"app.py": actApp2 + "# moved\n"})
	a.deliver("github", a.pdReport("confirmed", candidate, "github", "")).refused(t, "HEAD moved")
	if len(a.pdDeliveries()) != 0 {
		t.Errorf("deliveries %v", a.pdDeliveries())
	}
}

func TestPdDeliverRefusesWithoutQCPassedOnTheCandidate(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		qc   func(candidate string) any
	}{
		{"no QC result", func(string) any { return nil }},
		{"QC of another commit", func(string) any {
			return map[string]any{"step": "passed", "commit": strings.Repeat("c", 40)}
		}},
		{"a QC still at its static step", func(candidate string) any {
			return map[string]any{"step": "static", "commit": candidate}
		}},
		{"a QC still at its review step", func(candidate string) any {
			return map[string]any{"step": "review", "commit": candidate}
		}},
	} {
		a := newAct(t, actSetup{})
		a.toVerified()
		a.pdEdit(func(run model.Run) { run["qc"] = c.qc(a.candidate()) })
		a.deliver("github", a.pdReport("confirmed", a.candidate(), "github", "")).
			refused(t, "deliver requires QC passed on the candidate commit "+a.candidate()[:12])
		if len(a.pdDeliveries()) != 0 {
			t.Errorf("%s: deliveries %v", c.name, a.pdDeliveries())
		}
	}
}

func TestPdDeliverRefusesABrokenEventLog(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	a.toVerified()
	run := a.record()
	run["title"] = "edited by hand"
	if err := model.SaveRun(a.home, run); err != nil {
		t.Fatal(err)
	}
	a.deliver("github", a.pdReport("confirmed", a.candidate(), "github", "")).refused(t, "event log failed verification")
}

func TestPdDeliveryAllowedRules(t *testing.T) {
	t.Parallel()
	const c = "0123456789abcdef0123456789abcdef01234567"
	run := func(phase string, qc any, deliveries ...any) model.Run {
		return model.Run{"phase": phase, "candidate": map[string]any{"commit": c}, "qc": qc, "deliveries": deliveries}
	}
	passed := map[string]any{"step": "passed", "commit": c}
	uncertain := map[string]any{"adapter": "github", "outcome": "uncertain", "detail": "5xx"}
	confirmed := map[string]any{"adapter": "github", "outcome": "confirmed"}
	for _, tc := range []struct {
		name     string
		run      model.Run
		adapter  string
		resolves bool
		want     string
	}{
		{"passed QC", run("local-verified", passed), "github", false, ""},
		{"wrong phase", run("qc", passed), "github", false, "requires phase 'local-verified', run is 'qc'"},
		{"no QC", run("local-verified", nil), "github", false, "requires QC passed on the candidate commit 0123456789ab"},
		{"QC of another commit", run("local-verified", map[string]any{"step": "passed", "commit": "x"}), "github", false, "requires QC passed"},
		{"QC at review", run("local-verified", map[string]any{"step": "review", "commit": c}), "github", false, "requires QC passed"},
		{"uncertain blocks", run("local-verified", passed, uncertain), "github", false, "delivery via github is blocked: the last outcome was uncertain (5xx)"},
		{"uncertain, resolving", run("local-verified", passed, uncertain), "github", true, ""},
		{"uncertain of another adapter", run("local-verified", passed, uncertain), "gitlab", false, ""},
		{"confirmed after uncertain", run("local-verified", passed, uncertain, confirmed), "github", false, ""},
	} {
		err := delivery.CheckAllowed(tc.run, tc.adapter, tc.resolves)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: %v", tc.name, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}
