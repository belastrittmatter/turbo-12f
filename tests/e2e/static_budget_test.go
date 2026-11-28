package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// A static check that outlives what is left of the run's time budget is killed at that budget and
// fails. The check sleeps for a minute; the test leaves the run three seconds.
func TestAStaticCheckThatOutlivesWhatIsLeftOfTheRunsTimeBudgetIsKilledAndFails(t *testing.T) {
	t.Parallel()
	sleeper := map[string]any{"name": "sleeper", "command": []any{"sh", "-c", "sleep 60"}}
	r := flowRepo(t, toyrepo.Options{Task: map[string]any{"static": []any{sleeper}}})
	toQC(t, r)
	run := r.Run()
	b := model.Obj(run["budgets"])
	b["started_at"] = float64(time.Now().Unix()) - float64(model.Int(b["time_limit_s"])) + 3
	if err := model.SaveRun(r.Home, run); err != nil {
		t.Fatal(err)
	}
	if _, err := model.AppendEvent(r.Home, run, "probe", map[string]any{"edited": true}); err != nil {
		t.Fatal(err)
	}
	res := r.T12(append([]string{"qc"}, r.Flags()...)...)
	if res.Code != 1 || !strings.Contains(res.Stderr, "static check 'sleeper' failed") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	if res.Took > 20*time.Second {
		t.Errorf("the check took %v: it was not killed at the time budget", res.Took)
	}
	run = r.Run()
	status := ""
	for _, s := range model.List(model.Obj(run["qc"])["static"]) {
		if model.Obj(s)["name"] == "sleeper" {
			status = model.Str(model.Obj(s)["status"])
		}
	}
	if status != "failed" || run["phase"] != "tdd" {
		t.Errorf("static %s phase %v", status, run["phase"])
	}
}
