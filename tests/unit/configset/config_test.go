package configset_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
)

func TestMain(m *testing.M) { os.Exit(privatetmp.Run(m)) }

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func run(t *testing.T, h record.Home, args ...string) (int, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	deps := cli.Real()
	deps.DB = h.DB
	code := cli.Main(args, &out, &errOut, deps)
	return code, out.String() + errOut.String()
}

func projectRepo(t *testing.T) string {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	if err := project.Write(repo, cat.NewProject("bakery-blog"), project.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "project")
	git(t, repo, "branch", "staging")
	return repo
}

func stagingPrefs(t *testing.T, repo string) map[string]any {
	t.Helper()
	var prefs map[string]any
	if err := json.Unmarshal([]byte(git(t, repo, "show", "staging:"+project.PreferencesPath)), &prefs); err != nil {
		t.Fatal(err)
	}
	return prefs
}

func TestAPreferenceChangeIsACommitAndASafetyKeyWaitsForTheOperator(t *testing.T) {
	repo := projectRepo(t)
	home := recordtest.New(t)
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	set := func(by, key, value string) (int, string) {
		return run(t, home, "config", "set", "--repo", repo, "--home", home.Dir, "--key", key, "--value", value, "--by", by, "--why", "busy week")
	}
	if code, out := set("lan", "capacity.agent_slots", "99"); code == 0 || !strings.Contains(out, "between 1 and 16") {
		t.Fatalf("an out-of-range value was set: %d %s", code, out)
	}
	before := git(t, repo, "rev-parse", "staging")
	if code, out := set("lan", "capacity.agent_slots", "2"); code != 0 || !strings.Contains(out, "set to 2 on staging") {
		t.Fatalf("set: %d %s", code, out)
	}
	if git(t, repo, "rev-parse", "staging~1") != before || stagingPrefs(t, repo)["capacity"].(map[string]any)["agent_slots"] != 2.0 {
		t.Fatalf("staging: %v", stagingPrefs(t, repo)["capacity"])
	}

	afterSet := git(t, repo, "rev-parse", "staging")
	code, out := set("lan", "budgets.retry_tokens_per_task", "4")
	if code != 0 || !strings.Contains(out, "waits for an Operator") || git(t, repo, "rev-parse", "staging") != afterSet {
		t.Fatalf("a safety key someone else set went through: %d %s", code, out)
	}
	name := strings.Fields(out[strings.Index(out, "--proposal "):])[1]
	if code, out := run(t, home, "config", "approve", "--home", home.Dir, "--proposal", name, "--by", "lan", "--why", "ok"); code == 0 || !strings.Contains(out, "only an Operator") {
		t.Fatalf("a non-Operator approved: %d %s", code, out)
	}
	if code, out := run(t, home, "config", "approve", "--home", home.Dir, "--proposal", name, "--by", me.Username, "--why", "a busy week"); code != 0 {
		t.Fatalf("approve: %d %s", code, out)
	}
	if v := stagingPrefs(t, repo)["budgets"].(map[string]any)["retry_tokens_per_task"]; v != 4.0 {
		t.Fatalf("retry_tokens_per_task on staging = %v", v)
	}
	if msg := git(t, repo, "log", "-1", "--format=%B", "staging"); !strings.Contains(msg, "By lan: busy week") || !strings.Contains(msg, "Approved by "+me.Username) {
		t.Fatalf("commit message %q", msg)
	}
	var decisions int
	row, err := home.DB.QueryRow(context.Background(), `SELECT count(*) FROM decisions WHERE scope = ''`)
	if err == nil {
		err = row.Scan(&decisions)
	}
	if err != nil || decisions != 2 {
		t.Fatalf("decision records %d %v: one per change that landed", decisions, err)
	}
	if code, out := set(me.Username, "merge_policy.mode", "auto"); code != 0 || !strings.Contains(out, "set to auto") {
		t.Fatalf("the Operator's own safety change: %d %s", code, out)
	}
}

func TestSetPreferenceReadsTheValueByTheKeysKind(t *testing.T) {
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	projectJSON, err := project.Marshal(cat.NewProject("bakery-blog"))
	if err != nil {
		t.Fatal(err)
	}
	out, safety, err := project.SetPreference(projectJSON, nil, "merge_policy.approvers", "lan, rosa")
	if err != nil || !safety || !strings.Contains(string(out), `"approvers": [`) || !strings.Contains(string(out), `"rosa"`) {
		t.Fatalf("%v %t %s", err, safety, out)
	}
	if _, safety, err := project.SetPreference(projectJSON, out, "capacity.overlap", "wait"); err != nil || safety {
		t.Fatalf("overlap: %v %t", err, safety)
	}
	for _, bad := range [][2]string{{"capacity.overlap", "sometimes"}, {"no.such.key", "1"}, {"schema", "2"}, {"budgets.fix_attempts_per_lane", "0"}} {
		if _, _, err := project.SetPreference(projectJSON, nil, bad[0], bad[1]); err == nil {
			t.Errorf("%s = %s was accepted", bad[0], bad[1])
		}
	}
}

func TestEveryReportCarriesTheRequestsPreferencesSnapshot(t *testing.T) {
	home := recordtest.New(t)
	if _, err := home.Create("r-1", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	home.Preferences = "abc123"
	now := time.Now()
	if _, err := home.WriteReport(record.RoleReport{Role: "qc", Request: "r-1", Step: "qc", Verdict: record.Pass, Did: []string{"x"}, Next: "y", Started: now, Ended: now}); err != nil {
		t.Fatal(err)
	}
	reports, err := home.Reports("r-1")
	if err != nil || len(reports) != 1 || reports[0].Preferences != "abc123" {
		t.Fatalf("reports %+v %v", reports, err)
	}
}

func TestConfigSetAndExplainValidateDiffCapRange(t *testing.T) {
	repo := projectRepo(t)
	home := recordtest.New(t)
	for _, okVal := range []string{"0", "1200"} {
		if code, out := run(t, home, "config", "set", "--repo", repo, "--home", home.Dir, "--key", "budgets.diff_cap_lines", "--value", okVal, "--by", "lan", "--why", "tune diff cap"); code != 0 {
			t.Fatalf("set %s failed: %d %s", okVal, code, out)
		}
	}
	for _, badVal := range []string{"-1", "10001"} {
		if code, out := run(t, home, "config", "set", "--repo", repo, "--home", home.Dir, "--key", "budgets.diff_cap_lines", "--value", badVal, "--by", "lan", "--why", "bad"); code == 0 || !strings.Contains(out, "between 0 and 10000") {
			t.Fatalf("set %s should fail with range error: %d %s", badVal, code, out)
		}
	}
	if code, out := run(t, home, "config", "set", "--repo", repo, "--home", home.Dir, "--key", "budgets.diff_cap_lines", "--value", "abc", "--by", "lan", "--why", "bad"); code == 0 || !strings.Contains(out, "whole number") {
		t.Fatalf("set abc should fail: %d %s", code, out)
	}
	code, explain := run(t, home, "config", "explain", "--repo", repo)
	if code != 0 || !strings.Contains(explain, "budgets.diff_cap_lines") || !strings.Contains(explain, "0 disables") {
		t.Fatalf("explain missing diff cap help: %d %s", code, explain)
	}
}

// Setting a preference to the value staging already holds is done, not a failed empty commit.
func TestSettingAPreferenceToItsCurrentValueSucceedsWithoutACommit(t *testing.T) {
	repo := projectRepo(t)
	home := recordtest.New(t)
	set := func() (int, string) {
		return run(t, home, "config", "set", "--repo", repo, "--home", home.Dir, "--key", "flow", "--value", "team", "--by", "lan", "--why", "try the team")
	}
	if code, out := set(); code != 0 {
		t.Fatalf("first set: %d %s", code, out)
	}
	head := git(t, repo, "rev-parse", "staging")
	if code, out := set(); code != 0 || !strings.Contains(out, "already team") {
		t.Fatalf("setting the same value again: %d %s", code, out)
	}
	if again := git(t, repo, "rev-parse", "staging"); again != head {
		t.Fatalf("staging moved from %s to %s for an unchanged value", head, again)
	}
	if got := stagingPrefs(t, repo)["flow"]; got != "team" {
		t.Fatalf("flow on staging = %v", got)
	}
}
