package rules_test

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func TestAChangeToStagingNeverOverwritesAMergeThatLandedWhileItWasMade(t *testing.T) {
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	cat, err := product.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	if err := product.Write(repo, cat.NewProduct("bakery-blog"), product.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "product")
	git(t, repo, "branch", "staging")
	before := git(t, repo, "rev-parse", "staging")

	script := filepath.Join(t.TempDir(), "race.sh")
	race := "#!/bin/sh\n" +
		"cat\n" +
		"[ -e '" + script + ".done' ] && exit 0\n" +
		": > '" + script + ".done'\n" +
		"g=\"git --git-dir=" + filepath.Join(repo, ".git") + "\"\n" +
		"tip=$($g rev-parse staging)\n" +
		"new=$($g -c user.name=lane -c user.email=lane@t commit-tree -p \"$tip\" -m 'a lane merged meanwhile' \"$tip^{tree}\")\n" +
		"$g update-ref refs/heads/staging \"$new\"\n"
	if err := exefile.Write(script, []byte(race), 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "config", "filter.race.clean", script)
	if err := os.WriteFile(filepath.Join(repo, ".git", "info", "attributes"), []byte(product.PreferencesPath+" filter=race\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	home, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	const req = "r-20261101-000000-0001"
	if _, err := home.Create(req, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	name := strategist.ProposalName("ui-review/blocking=engineer")
	if err := os.MkdirAll(strategist.ProposalDir(home), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := strategist.SaveProposal(home, name, strategist.RuleProposal{Kind: "strategist-rule", Rule: "ui-review/blocking=engineer", Window: "2026-10-23",
		Count: 2, Status: "proposed", Evidence: []string{req + "/d-1"}, Propose: "Route ui-review to the engineer"}); err != nil {
		t.Fatal(err)
	}
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	code, out := run(t, "rules", "approve", "--home", home.Dir, "--proposal", name, "--product-dir", repo, "--by", me.Username, "--why", "twice")
	if code == 0 || !strings.Contains(out, "staging moved") {
		t.Fatalf("the approval went through over a moved staging: %d %s", code, out)
	}
	if got := git(t, repo, "log", "-1", "--format=%s", "staging"); got != "a lane merged meanwhile" {
		t.Fatalf("staging tip is %q: the merge that landed meanwhile was overwritten", got)
	}
	if git(t, repo, "rev-parse", "staging~1") != before {
		t.Fatal("staging lost a commit")
	}
	proposals, err := strategist.Proposals(home)
	if err != nil || proposals[name].Status != "proposed" {
		t.Fatalf("proposal %+v %v: a refused change must stay waiting", proposals[name], err)
	}
}
