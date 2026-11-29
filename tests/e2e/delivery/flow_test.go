package delivery_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagehost"
	"github.com/huyle-gradion/turbo-12f/tests/support/forgecontract"
	"github.com/huyle-gradion/turbo-12f/tests/support/forgefake"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

const (
	addTest  = "package toy\n\nimport \"testing\"\n\nfunc TestAddSumsTwoNumbers(t *testing.T) {\n\tgot := Add(2, 3)\n\tif got != 5 {\n\t\tt.Errorf(\"Add(2, 3) = %d, want 5\", got)\n\t}\n}\n"
	addFixed = "package toy\n\n// Add returns the sum of a and b.\nfunc Add(a, b int) int {\n\treturn a + b\n}\n"
	warmTest = "package toy\n\nimport (\n\t\"os\"\n\t\"path/filepath\"\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestWarm(t *testing.T) {\n\t_, _ = os.Stat(filepath.Join(\"a\", \"b\"))\n\t_ = time.Second\n}\n"
)

// factoryRepo is a toy repo whose commands run the built t12 with the toolchain the cage may read.
func factoryRepo(t *testing.T) *toyrepo.Repo {
	t.Helper()
	cagehost.SkipUnlessUnixSocketsDenied(t) // the run must pass its probes to reach local-verified
	goRoot, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatalf("go env GOROOT: %v", err)
	}
	lock := filepath.Join(t.TempDir(), "timed.lock")
	h := recordtest.New(t)
	dbEnv := recordtest.Env(h)
	run := func(args ...string) (int, string, string) {
		cmd := exec.Command(t12Bin, args...)
		cmd.Env = append(append(os.Environ(), dbEnv...), "T12_TIMED_LOCK="+lock, "T12_TOOLCHAIN_DIRS="+strings.TrimSpace(string(goRoot)))
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		code := 0
		if err := cmd.Run(); err != nil {
			exit, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatalf("t12 %v: %v", args, err)
			}
			code = exit.ExitCode()
		}
		return code, stdout.String(), stderr.String()
	}
	return toyrepo.New(t, run, toyrepo.Options{
		Home:  h,
		Extra: map[string]string{"warm_test.go": warmTest},
		Task: map[string]any{"branch": "factory/demo-1", "github_repo": "o/r",
			"gitlab_project": "g/sub/n", "bitbucket_repo": "ws/slug"},
	})
}

// toCandidate takes a toy task through analyzer, red, green, refactor and final, so the run
// has the candidate commit the adapters deliver.
func toCandidate(t *testing.T, r *toyrepo.Repo) string {
	t.Helper()
	must := func(res toyrepo.Result) {
		t.Helper()
		if res.Code != 0 {
			t.Fatalf("exit %d:\n%s", res.Code, res.Out())
		}
	}
	must(r.Prepare())
	must(r.Analyze(toyrepo.Item("Add sums two numbers", "unit", 0, 1)))
	r.Write("add_test.go", addTest)
	must(r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", "add_test.go", "TestAddSumsTwoNumbers", 8)))
	must(r.CallPatch("green", "green_ready", map[string]any{"summary": "add instead of subtract"},
		r.Diff(map[string]*string{"add.go": new(addFixed)})))
	must(r.CallPatch("refactor", "refactor_done", map[string]any{"summary": "nothing to tidy", "changed": false}, ""))
	must(r.Call("red", "no_cheat_left", map[string]any{"reason": "the criteria are covered"}))
	must(r.T12(append([]string{"tdd-step"}, r.Flags()...)...))
	candidate, _ := r.Status()["candidate"].(string)
	if candidate == "" {
		t.Fatal("the run has no candidate")
	}
	return candidate
}

// adapterReport runs the built adapter of the forge against a fake in the scenario, for the
// run of r, and returns the path of the report it wrote.
func adapterReport(t *testing.T, r *toyrepo.Repo, forge forgecontract.Forge, scenario forgefake.Scenario) (report map[string]any, path string, c *forgecontract.Ctx) {
	t.Helper()
	c = &forgecontract.Ctx{T: t, H: newHarness(t), F: forge, Dir: t.TempDir()}
	res, out := c.Run(r.H, scenario, "--task-id", r.ID)
	if res.Code != 0 {
		t.Fatalf("adapter exit %d: %s", res.Code, res.Stderr)
	}
	return forgecontract.ReadReport(t, out), out, c
}

// deliveries are the run's recorded deliveries through one adapter.
func deliveries(r *toyrepo.Repo, adapter string) []map[string]any {
	var found []map[string]any
	for _, d := range model.List(r.Run()["deliveries"]) {
		if model.Obj(d)["adapter"] == adapter {
			found = append(found, model.Obj(d))
		}
	}
	return found
}

func deliver(r *toyrepo.Repo, adapter, report string, extra ...string) toyrepo.Result {
	args := append([]string{"deliver"}, r.Flags()...)
	args = append(args, "--adapter", adapter, "--report", report)
	return r.T12(append(args, extra...)...)
}

// The Python EndToEndCase: a real factory run reaches local-verified, each forge's adapter
// delivers exactly that commit and reports it confirmed, `t12 deliver` records the report
// (ref, outcome, head), and verify still passes.
func TestAFactoryRunDeliversItsCandidateThroughEachForge(t *testing.T) {
	r := factoryRepo(t)
	candidate := toCandidate(t, r)
	toLocalVerified(t, r)
	for _, forge := range forgecontract.Forges {
		t.Run(forge.Name, func(t *testing.T) {
			scenario := forgefake.Scenario{ReadbackHead: candidate, BranchTip: candidate}
			if forge.Name == "Bitbucket" {
				scenario.ReadbackHead = candidate[:12]
			}
			report, path, c := adapterReport(t, r, forge, scenario)
			if report["outcome"] != "confirmed" || report["head"] != candidate || report["ref"] != forge.RefPrefix+"/7" {
				t.Errorf("report %v", report)
			}
			if posts := c.Posts(); len(posts) != 1 {
				t.Errorf("%d creates, want 1", len(posts))
			}
			res := deliver(r, forge.Adapter, path)
			if res.Code != 0 || !strings.Contains(res.Stdout, forge.Adapter+" confirmed") {
				t.Fatalf("deliver exited %d:\n%s", res.Code, res.Out())
			}
			recorded := deliveries(r, forge.Adapter)
			if len(recorded) != 1 || recorded[0]["ref"] != forge.RefPrefix+"/7" || recorded[0]["outcome"] != "confirmed" ||
				recorded[0]["head"] != candidate {
				t.Errorf("recorded deliveries: %v", recorded)
			}
			r.Must(append([]string{"verify"}, r.Flags()...)...)
		})
	}
}

// An uncertain delivery blocks the next one through that adapter until a read-back is
// recorded with --resolves; the other adapters are not blocked.
func TestAnUncertainDeliveryBlocksTheNextUntilAReadBackResolvesIt(t *testing.T) {
	r := factoryRepo(t)
	candidate := toCandidate(t, r)
	toLocalVerified(t, r)
	github := forgecontract.Forges[0]

	_, uncertain, _ := adapterReport(t, r, github, forgefake.Scenario{CreateStatus: 503})
	if res := deliver(r, "github", uncertain); res.Code != 0 || !strings.Contains(res.Stdout, "github uncertain") {
		t.Fatalf("deliver exited %d:\n%s", res.Code, res.Out())
	}

	existing := forgefake.Scenario{Existing: &forgefake.Existing{Number: 3, Head: candidate}}
	readBack, readBackPath, _ := adapterReport(t, r, github, existing)
	if readBack["outcome"] != "confirmed" {
		t.Fatalf("the read-back is %v", readBack)
	}
	blocked := deliver(r, "github", readBackPath)
	if blocked.Code == 0 || !strings.Contains(blocked.Out(), "blocked") || !strings.Contains(blocked.Out(), "--resolves") {
		t.Errorf("a second delivery after an uncertain one exited %d:\n%s", blocked.Code, blocked.Out())
	}
	if n := len(deliveries(r, "github")); n != 1 {
		t.Errorf("%d deliveries recorded after the refused one, want 1", n)
	}

	gitlab := forgecontract.Forges[1]
	_, other, _ := adapterReport(t, r, gitlab, forgefake.Scenario{ReadbackHead: candidate})
	if res := deliver(r, "gitlab", other); res.Code != 0 {
		t.Errorf("another adapter is blocked too:\n%s", res.Out())
	}

	resolved := deliver(r, "github", readBackPath, "--resolves")
	if resolved.Code != 0 || !strings.Contains(resolved.Stdout, "github confirmed ref="+forgefake.GitHubURL+"/3") {
		t.Fatalf("--resolves exited %d:\n%s", resolved.Code, resolved.Out())
	}
	recorded := deliveries(r, "github")
	if len(recorded) != 2 || recorded[0]["outcome"] != "uncertain" || recorded[1]["outcome"] != "confirmed" {
		t.Errorf("recorded deliveries: %v", recorded)
	}
	r.Must(append([]string{"verify"}, r.Flags()...)...)
}

// toLocalVerified takes the run on from its candidate through probes, QC, both reviews and
// check, to phase local-verified, which is where `t12 deliver` starts.
func toLocalVerified(t *testing.T, r *toyrepo.Repo) {
	t.Helper()
	review := filepath.Join(t.TempDir(), "review.txt")
	if err := os.WriteFile(review, []byte("read the diff; no findings\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"probe"}, {"qc"}, {"qc"}, {"verifier"},
		{"review", "--role", "reviewer-bugs", "--session", "reviewer-bugs-session", "--verdict", "approve", "--report", review},
		{"review", "--role", "reviewer-quality", "--session", "reviewer-quality-session", "--verdict", "approve", "--report", review},
		{"check"}, {"manifest"},
	} {
		res := toyrepo.Result{}
		if args[0] == "verifier" {
			res = r.Verify("pass")
		} else {
			res = r.T12(append([]string{args[0]}, append(r.Flags(), args[1:]...)...)...)
		}
		if res.Code != 0 {
			t.Fatalf("t12 %s exited %d:\n%s", args[0], res.Code, res.Out())
		}
	}
	if phase := r.Status()["phase"]; phase != "local-verified" {
		t.Fatalf("phase %v, want local-verified", phase)
	}
}
