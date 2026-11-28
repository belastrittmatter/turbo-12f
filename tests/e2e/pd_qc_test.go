package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// pdReport writes a delivery report of the toy run for its candidate.
func pdReport(t *testing.T, r *toyrepo.Repo, outcome, detail string) string {
	t.Helper()
	candidate := model.Str(model.Obj(r.Run()["candidate"])["commit"])
	path := filepath.Join(t.TempDir(), "report.json")
	body := `{"adapter": "github", "task_id": "` + toyrepo.TaskID + `", "head": "` + candidate + `", "outcome": "` + outcome +
		`", "ref": "pr-9", "detail": "` + detail + `"}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A run paused while it is in QC resumes to QC and passes it; the certified run is delivered
// through an uncertain outcome that blocks the next delivery until a read-back resolves it.
// One run of the toy flow serves both, to keep the e2e tier short.
func TestPdAPauseInPhaseQCResumesAndAnUncertainDeliveryNeedsItsReadBack(t *testing.T) {
	t.Parallel()
	r := qcRepo(t, e2eAddAssertion)
	toQC(t, r)

	// pause at the static step; QC refuses until resume, which returns the run to QC
	r.Must(append([]string{"pause", "--reason", "lunch"}, r.Flags()...)...)
	if phase := r.Status()["phase"]; phase != "paused" {
		t.Fatalf("after pause the phase is %v", phase)
	}
	if res := r.T12(append([]string{"qc"}, r.Flags()...)...); res.Code != 1 || !strings.Contains(res.Stderr, "qc requires phase 'qc', run is 'paused'") {
		t.Errorf("qc while paused: exit %d, %q", res.Code, res.Stderr)
	}
	res := r.Must(append([]string{"resume"}, r.Flags()...)...)
	if !strings.Contains(res.Stdout, "resumed: task="+toyrepo.TaskID+" phase=qc") || r.Status()["phase"] != "qc" {
		t.Fatalf("resume said %q, phase %v", res.Stdout, r.Status()["phase"])
	}
	res = r.Must(append([]string{"qc"}, r.Flags()...)...)
	if !strings.Contains(res.Stdout, "static build: passed") {
		t.Errorf("qc said %q", res.Stdout)
	}
	r.Must(append([]string{"qc"}, r.Flags()...)...)
	mustAct(t, r.Verify("pass"))
	reviewAll(t, r)
	r.Must(append([]string{"check"}, r.Flags()...)...)
	if phase := r.Status()["phase"]; phase != "local-verified" {
		t.Fatalf("after check the phase is %v", phase)
	}

	// an uncertain delivery blocks the next one until --resolves
	deliver := func(report string, extra ...string) toyrepo.Result {
		return r.T12(append([]string{"deliver"}, append(r.Flags(), append([]string{"--adapter", "github", "--report", report}, extra...)...)...)...)
	}
	if res := deliver(pdReport(t, r, "uncertain", "timeout during create")); res.Code != 0 || !strings.Contains(res.Stdout, "deliver: github uncertain") {
		t.Fatalf("uncertain delivery: exit %d\n%s", res.Code, res.Out())
	}
	confirmed := pdReport(t, r, "confirmed", "read back")
	if res := deliver(confirmed); res.Code != 1 || !strings.Contains(res.Stderr, "blocked") || !strings.Contains(res.Stderr, "uncertain") {
		t.Errorf("a second delivery after an uncertain one: exit %d, %q", res.Code, res.Stderr)
	}
	if res := deliver(confirmed, "--resolves"); res.Code != 0 || !strings.Contains(res.Stdout, "deliver: github confirmed ref=pr-9") {
		t.Errorf("the resolving delivery: exit %d\n%s", res.Code, res.Out())
	}
	if got := len(model.List(r.Run()["deliveries"])); got != 2 {
		t.Errorf("deliveries recorded: %d, want 2 (the refused one is not recorded)", got)
	}
	out := r.Must(append([]string{"verify"}, r.Flags()...)...).Stdout
	for _, want := range []string{"PASS event-chain", "PASS evidence-refs", "PASS exit-codes", "PASS worktree"} {
		if !strings.Contains(out, want) {
			t.Errorf("verify lacks %q:\n%s", want, out)
		}
	}
}
