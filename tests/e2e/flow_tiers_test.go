package e2e

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// tierSanity is a passing test of a tier's folder, so `go test ./<dir>/...` has a package at the base.
func tierSanity(pkg string) string {
	return "package " + pkg + "\n\nimport \"testing\"\n\nfunc TestSanity(t *testing.T) {}\n"
}

// tiersOptions is a Go toy with a unit tier in unit/ and an e2e tier in e2e/. qcTimeoutS is the e2e
// tier's time limit.
func tiersOptions(qcTimeoutS int) toyrepo.Options {
	tiers := map[string]any{
		"unit": toyrepo.Tier([]string{"unit/**/*_test.go"}, "go", "test", "-count=1", "./unit/..."),
		"e2e":  toyrepo.Tier([]string{"e2e/**/*_test.go"}, "go", "test", "-count=1", "./e2e/..."),
	}
	return toyrepo.Options{Tiers: tiers, Profile: map[string]any{"qc_timeout_s": qcTimeoutS},
		Extra: map[string]string{
			"warm_test.go":        warmTest,
			"unit/sanity_test.go": tierSanity("unit"),
			"e2e/sanity_test.go":  tierSanity("e2e"),
		}}
}

// tierTest is a test of package pkg that sleeps for the given time and then fails at its assertion.
func tierTest(pkg string, seconds int) string {
	return "package " + pkg + "\n\nimport (\n\t\"testing\"\n\t\"time\"\n\n\t\"toy\"\n)\n\n" +
		"func TestAddAcrossTheBoundary(t *testing.T) {\n\ttime.Sleep(" + strconv.Itoa(seconds) + " * time.Second)\n" +
		"\tif got := toy.Add(2, 3); got != 5 {\n\t\tt.Errorf(\"toy.Add(2, 3) = %d, want 5\", got)\n\t}\n}\n"
}

// toTierRed prepares the run and takes a list with one item of the tier.
func toTierRed(t *testing.T, r *toyrepo.Repo, tier string) {
	t.Helper()
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	if res := r.Analyze(toyrepo.Item("Add works across the boundary", tier, 0, 1)); res.Code != 0 {
		t.Fatalf("analyzer refused:\n%s", res.Out())
	}
}

// An e2e item has no fixed limit but qc_timeout_s: a test that outlasts it is killed there and
// the red is refused red-timeout (not red-slow, which is the unit limit's word).
// Not parallel, for the reason in flow_slow_test.go: it asserts how long the killed tier ran.
func TestAnE2EItemKilledAtTheQCTimeoutIsRefusedRedTimeout(t *testing.T) {
	r := flowRepo(t, tiersOptions(3))
	toTierRed(t, r, "e2e")
	const sleeps = 30 // the test's own sleep, far past the 3 s limit
	source := tierTest("e2e", sleeps)
	r.Write("e2e/add_test.go", source)
	res := r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", "e2e/add_test.go", "TestAddAcrossTheBoundary", lineOf(t, source, "t.Errorf")))
	if res.Code != 1 || !strings.Contains(res.Stderr, "refusing red: the test command timed out; a red test fails fast") {
		t.Fatalf("exit %d:\n%s", res.Code, res.Out())
	}
	// The act is the 3 s limit plus the tier's build and the core's own work, which a loaded host
	// stretches; the kill is proved by the act ending well before the test's sleep does.
	if res.Took < 3*time.Second || res.Took > (sleeps-5)*time.Second {
		t.Errorf("the act took %v, want the tier killed after 3 s, not after the test's %d s", res.Took, sleeps)
	}
	if r.LastError() != "red-timeout" || r.Attempts("red") != 1 {
		t.Errorf("last_error %q, red attempts %d", r.LastError(), r.Attempts("red"))
	}
	if text := r.Evidence("tdd-001-red.txt"); !strings.Contains(text, "$ go test -json -count=1 ./e2e/...") || !strings.Contains(text, "timed_out=True") {
		t.Errorf("the observation:\n%s", text)
	}
	if status := r.Status(); status["phase"] != "tdd" {
		t.Errorf("phase %v", status["phase"])
	}
}
