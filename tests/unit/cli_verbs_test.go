package unit

import (
	"bytes"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

type cliRoutingCase struct {
	name       string
	args       []string
	chdirHome  bool
	wantCode   int
	wantStdout string
	wantStderr string
}

func runCLIRoutingCases(t *testing.T, homeDir string, cases []cliRoutingCase) {
	t.Helper()
	deps := cli.Real()
	deps.DB = dbtest.New(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.chdirHome {
				t.Chdir(homeDir)
			}
			var out, errOut bytes.Buffer
			code := cli.Main(tc.args, &out, &errOut, deps)
			if code != tc.wantCode {
				t.Errorf("%v: exit %d, want %d (stdout=%q stderr=%q)", tc.args, code, tc.wantCode, out.String(), errOut.String())
			}
			if tc.wantStdout != "" && !strings.Contains(out.String(), tc.wantStdout) {
				t.Errorf("%v: stdout=%q, want substring %q", tc.args, out.String(), tc.wantStdout)
			}
			if tc.wantStderr != "" && !strings.Contains(errOut.String(), tc.wantStderr) {
				t.Errorf("%v: stderr=%q, want substring %q", tc.args, errOut.String(), tc.wantStderr)
			}
			if tc.wantStderr == "" && errOut.String() != "" {
				t.Errorf("%v: unexpected stderr %q", tc.args, errOut.String())
			}
		})
	}
}

func TestStatusFlagRouting(t *testing.T) {
	homeDir := t.TempDir()
	runCLIRoutingCases(t, homeDir, []cliRoutingCase{
		{"equals task-id", []string{"status", "--home=" + homeDir, "--task-id=missing-1"}, false, 1, "", "no run"},
		{"single-dash equals task-id", []string{"status", "-home=" + homeDir, "-task-id=missing-1"}, false, 1, "", "no run"},
		{"single-dash space task-id", []string{"status", "--home", homeDir, "-task-id", "missing-1"}, false, 1, "", "no run"},
		{"space task-id", []string{"status", "--home", homeDir, "--task-id", "missing-1"}, false, 1, "", "no run"},
		{"task-id with unit", []string{"status", "--home=" + homeDir, "--task-id=missing-1", "--unit=u1"}, false, 1, "", "no run"},
		{"empty task-id", []string{"status", "--home=" + homeDir, "--task-id="}, false, 2, "", "--task-id is required"},
		{"unit without task-id", []string{"status", "--home=" + homeDir, "--unit", "u1"}, false, 2, "", "--unit requires --task-id"},
		{"detailed without request", []string{"status", "--home=" + homeDir, "--detailed"}, false, 2, "", "--detailed requires --request"},
		{"empty request with detailed", []string{"status", "--home=" + homeDir, "--request=", "--detailed"}, false, 2, "", "--detailed requires --request"},
		{"task-id combined with request", []string{"status", "--home=" + homeDir, "--task-id=missing-1", "--request=r1"}, false, 2, "", "cannot be combined"},
		{"detailed combined with task-id", []string{"status", "--home=" + homeDir, "--detailed", "--task-id=missing-1"}, false, 2, "", "cannot be combined"},
		{"equals request", []string{"status", "--home=" + homeDir, "--request=r-missing"}, false, 0, "## Your request", ""},
		{"equals request detailed", []string{"status", "--home=" + homeDir, "--request=r-missing", "--detailed"}, false, 0, "## Your request", ""},
		{"stop parsing before task-id", []string{"status", "--home", homeDir, "--", "--task-id"}, false, 0, "", ""},
		{"home value named --task-id", []string{"status", "--home", "--task-id"}, true, 0, "", ""},
	})
}

func TestReportFlagRouting(t *testing.T) {
	homeDir := t.TempDir()
	runCLIRoutingCases(t, homeDir, []cliRoutingCase{
		{"equals request", []string{"report", "--home=" + homeDir, "--request=r-missing"}, false, 0, "## Your request", ""},
		{"single-dash equals request", []string{"report", "-home=" + homeDir, "-request=r-missing"}, false, 0, "## Your request", ""},
		{"single-dash space request", []string{"report", "--home", homeDir, "-request", "r-missing"}, false, 0, "## Your request", ""},
		{"space request", []string{"report", "--home", homeDir, "--request", "r-missing"}, false, 0, "## Your request", ""},
		{"interleaved lane then request", []string{"report", "--home", homeDir, "--lane", "web", "--request", "r-missing"}, false, 1, "", "has no lane web"},
		{"detailed then request", []string{"report", "--home", homeDir, "--detailed", "--request", "r-missing"}, false, 0, "## r-missing (detailed)", ""},
		{"request combined with json", []string{"report", "--home=" + homeDir, "--request=r-missing", "--json"}, false, 2, "", "cannot be combined"},
		{"detailed combined with json", []string{"report", "--home=" + homeDir, "--detailed", "--json"}, false, 2, "", "cannot be combined"},
		{"lane combined with json", []string{"report", "--home=" + homeDir, "--lane=web", "--json"}, false, 2, "", "cannot be combined"},
		{"detailed combined with lane", []string{"report", "--home=" + homeDir, "--request=r-missing", "--detailed", "--lane=web"}, false, 2, "", "cannot be combined"},
		{"empty request", []string{"report", "--home=" + homeDir, "--request="}, false, 2, "", "--request is required"},
		{"detailed without request", []string{"report", "--home=" + homeDir, "--detailed"}, false, 2, "", "--request is required"},
		{"lane without request", []string{"report", "--home=" + homeDir, "--lane=web"}, false, 2, "", "--request is required"},
		{"missing home old flow", []string{"report", "--json"}, false, 2, "", "--home is required"},
		{"equals home old flow", []string{"report", "--home=" + homeDir}, false, 0, "not enough data", ""},
		{"stop parsing before request", []string{"report", "--home", homeDir, "--", "--request"}, false, 0, "not enough data", ""},
		{"home value named --request", []string{"report", "--home", "--request"}, true, 0, "not enough data", ""},
	})
}
