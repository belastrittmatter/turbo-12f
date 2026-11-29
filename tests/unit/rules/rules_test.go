package rules_test

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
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

func run(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := cli.Main(args, &out, &errOut, cli.Real())
	return code, out.String() + errOut.String()
}

func TestOnlyTheOperatorApprovesARuleAndItLandsOnStagingWithADecision(t *testing.T) {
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
	before := git(t, repo, "rev-parse", "staging")

	home, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create("r-20261101-000000-0001", map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	name := strategist.ProposalName("ui-review/blocking=engineer")
	if err := os.MkdirAll(strategist.ProposalDir(home), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := strategist.SaveProposal(home, name, strategist.RuleProposal{Kind: "strategist-rule", Rule: "ui-review/blocking=engineer", Window: "2026-10-23",
		Count: 2, Status: "proposed", Evidence: []string{"r-20261101-000000-0001/d-1"}, Propose: "Route ui-review to the engineer"}); err != nil {
		t.Fatal(err)
	}
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	base := []string{"rules", "approve", "--home", home.Dir, "--proposal", name, "--project-dir", repo, "--why", "the agent chose it twice and both merged"}
	if code, out := run(t, append(base, "--by", "someone-else")...); code == 0 || !strings.Contains(out, "only an Operator") {
		t.Fatalf("a non-Operator approved: %d %s", code, out)
	}
	code, out := run(t, append(base, "--by", me.Username)...)
	if code != 0 {
		t.Fatalf("approve: %d %s", code, out)
	}
	after := git(t, repo, "rev-parse", "staging")
	if after == before || git(t, repo, "rev-parse", "staging~1") != before {
		t.Fatalf("staging did not move by one commit: %s -> %s", before, after)
	}
	var prefs map[string]any
	if err := json.Unmarshal([]byte(git(t, repo, "show", "staging:"+project.PreferencesPath)), &prefs); err != nil {
		t.Fatal(err)
	}
	if rules := prefs["strategist"].(map[string]any)["rules"].([]any); len(rules) != 1 || rules[0] != "ui-review/blocking=engineer" {
		t.Fatalf("preferences on staging: %v", prefs["strategist"])
	}
	if msg := git(t, repo, "log", "-1", "--format=%B", "staging"); !strings.Contains(msg, "Approved by "+me.Username) {
		t.Fatalf("commit message %q", msg)
	}
	ds, err := home.Decisions("r-20261101-000000-0001")
	if err != nil || len(ds) != 1 || ds[0].Choice != "approve" || ds[0].By != "person:"+me.Username {
		t.Fatalf("decision %+v %v", ds, err)
	}
	proposals, err := strategist.Proposals(home)
	if err != nil || proposals[name].Status != "approved" || proposals[name].Commit != after {
		t.Fatalf("proposal %+v %v", proposals[name], err)
	}
	if code, out := run(t, append(base, "--by", me.Username)...); code == 0 || !strings.Contains(out, "already approved") {
		t.Fatalf("a second approval went through: %d %s", code, out)
	}
}
