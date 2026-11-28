package unit

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

func TestStaticChecksRunInOrderOnTheCandidateAndClearTheStep(t *testing.T) {
	t.Parallel()
	a := newAct(t, staticTask(cmdStatic("lint", "true"), cmdStatic("build", "true")))
	a.runFn = exits(0)
	a.toQC()
	out := a.qc().ok(t)
	if !strings.Contains(out.out, "static lint: passed") || !strings.Contains(out.out, "static build: passed") ||
		!strings.Contains(out.out, "verification next") || a.qcStep() != "verification" {
		t.Errorf("qc: %q, step %s", out.out, a.qcStep())
	}
	if g := a.staticRecord("lint"); g["status"] != "passed" || g["commit"] != model.Str(model.Obj(a.record()["candidate"])["commit"]) {
		t.Errorf("static record %v", g)
	}
	if got := strings.Join(a.ranArgv(), "|"); got != "true|true" {
		t.Errorf("commands run: %s", got)
	}
}
