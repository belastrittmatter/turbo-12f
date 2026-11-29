// Package flows holds the end-to-end flows that run in this process: several commands on one run
// (prepare, red, green, final, qc, review, check, verify) through cli.Main, over real git, the
// real sandbox and the real timed runner. The project is a few shell files so a test tier costs
// milliseconds; the built binaries and real `go test` are in the other e2e packages.
package flows

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// The flow tests drive `act` through cli.Main with the real git, sandbox and timed runner. The
// project is a few shell files so a test tier costs milliseconds; real `go test` is in e2e.

// appV1 is the production file: greet says v1, unless an ignored override.sh says otherwise.
const appV1 = "greet() { echo v1; }\nif [ -f ./override.sh ]; then . ./override.sh; fi\n"

// greetTest is the red test; its failing assertion is on line 3.
const greetTest = ". ./app.sh\n[ \"$(greet)\" = v2 ] && exit 0\necho \"FAIL t.sh:3: greet is not v2\" >&2\nexit 1\n"

const greetTestFile = "tests/unit/t.sh"

// unitCommand runs every tests/unit/*.sh and fails at the first that fails.
const unitCommand = `for f in tests/unit/*.sh; do [ -e "$f" ] || continue; sh "$f" || exit 1; done`

// flowDeps are the real boundaries with a timed-run lock of the test's own.
func flowDeps(lock string, c *db.Client) cli.Deps {
	return cli.Deps{DB: c, Git: gitio.Exec, Host: sandbox.OSHost, Tiers: runner.Tiers{Lock: runner.TimedLock{Path: lock}},
		Run: runner.Run, Trees: cli.TreeOf}
}

// flowRepo is a shell toy: app.sh and a unit tier that runs tests/unit/*.sh.
func flowRepo(t *testing.T, o toyrepo.Options) *toyrepo.Repo {
	t.Helper()
	if o.Home.DB == nil {
		o.Home = recordtest.New(t)
	}
	deps := flowDeps(filepath.Join(t.TempDir(), "timed.lock"), o.Home.DB)
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := cli.Main(args, &stdout, &stderr, deps)
		return code, stdout.String(), stderr.String()
	}
	return flowRepoWith(t, run, o)
}

func flowRepoWith(t *testing.T, run toyrepo.Runner, o toyrepo.Options) *toyrepo.Repo {
	t.Helper()
	if o.Files == nil {
		o.Files = map[string]string{"app.sh": appV1}
	}
	if o.Tiers == nil {
		o.Tiers = map[string]any{"unit": toyrepo.Tier([]string{"tests/unit/**"}, "sh", "-c", unitCommand)}
	}
	if o.Profile == nil {
		o.Profile = map[string]any{}
	}
	if _, ok := o.Profile["assertion_pattern"]; !ok {
		o.Profile["assertion_pattern"] = "FAIL"
	}
	return toyrepo.New(t, run, o)
}

// toRed prepares the run and takes the analyzer's one-item list.
func toRed(t *testing.T, r *toyrepo.Repo) {
	t.Helper()
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	if res := r.Analyze(toyrepo.Item("greet says v2", "unit", 0, 1)); res.Code != 0 {
		t.Fatalf("analyzer refused:\n%s", res.Out())
	}
}

// redOK writes the greet test and takes it as the red.
func redOK(t *testing.T, r *toyrepo.Repo) {
	t.Helper()
	r.Write(greetTestFile, greetTest)
	res := r.Call("red", "red_test_ready", toyrepo.RedArgs("T1", greetTestFile, "t.sh", 3))
	if res.Code != 0 {
		t.Fatalf("red exited %d:\n%s", res.Code, res.Out())
	}
}

// boardRow is the board's line of the toy's run.
func boardRow(t *testing.T, r *toyrepo.Repo) string {
	t.Helper()
	for line := range strings.SplitSeq(r.Must("board", "--home", r.Home).Stdout, "\n") {
		if strings.HasPrefix(line, r.ID+" ") {
			return line
		}
	}
	t.Fatalf("the board has no row for %s", r.ID)
	return ""
}

// qcToReview runs the QC steps before review on a run that has just been pinned (phase qc): the
// static step, then the verification, which is skipped because the toy has no e2e tier, then the
// verifier, whose passing `verification_done` opens the reviews. The board shows the step the run is
// at along the way.
func qcToReview(t *testing.T, r *toyrepo.Repo) {
	t.Helper()
	for _, want := range []string{"qc:static", "qc:verification", "qc:verifier", "qc:review"} {
		if row := boardRow(t, r); !strings.Contains(row, want+" ") {
			t.Fatalf("the board row is %q, want %s", row, want)
		}
		switch want {
		case "qc:verifier":
			mustAct(t, r.Verify("pass"))
		case "qc:review":
		default:
			r.Must(append([]string{"qc"}, r.Flags()...)...)
		}
	}
	if row := boardRow(t, r); !strings.HasSuffix(row, " reviewer-bugs: review") {
		t.Fatalf("the board row is %q, want the first reviewer next", row)
	}
}

// mustAct fails the test unless the `act` result exited 0.
func mustAct(t *testing.T, res toyrepo.Result) toyrepo.Result {
	t.Helper()
	if res.Code != 0 {
		t.Fatalf("act exited %d:\n%s", res.Code, res.Out())
	}
	return res
}
