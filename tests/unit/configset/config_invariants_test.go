package configset_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestAWaitingSafetyChangeCommitsToItsOwnRepoWhateverFolderTheOperatorApprovesFrom(t *testing.T) {
	repo := projectRepo(t)
	home, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(repo))
	code, out := run(t, "config", "set", "--repo", filepath.Base(repo), "--home", home.Dir,
		"--key", "budgets.retry_tokens_per_task", "--value", "4", "--by", "lan", "--why", "busy week")
	if code != 0 || !strings.Contains(out, "waits for an Operator") {
		t.Fatalf("set: %d %s", code, out)
	}
	name := strings.Fields(out[strings.Index(out, "--proposal "):])[1]
	before := git(t, repo, "rev-parse", "staging")

	t.Chdir(t.TempDir())
	if code, out := run(t, "config", "approve", "--home", home.Dir, "--proposal", name, "--by", "lan", "--operator-checked", "--why", "ok"); code != 0 {
		t.Fatalf("approve from another folder: %d %s", code, out)
	}
	if git(t, repo, "rev-parse", "staging~1") != before || stagingPrefs(t, repo)["budgets"].(map[string]any)["retry_tokens_per_task"] != 4.0 {
		t.Fatalf("the approval did not land on %s: %v", repo, stagingPrefs(t, repo)["budgets"])
	}
}
