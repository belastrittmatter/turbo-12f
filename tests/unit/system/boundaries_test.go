package system

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func gitRepo(t *testing.T, branch string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	for _, args := range [][]string{
		{"init", "-q", "-b", branch, repo},
		{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "base"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return repo
}

func TestRealGitAnswersWhatInitAsks(t *testing.T) {
	t.Parallel()
	repo := gitRepo(t, "main")
	if !cli.Real().Git.IsRepo(repo) || cli.Real().Git.IsRepo(t.TempDir()) {
		t.Error("IsRepo did not tell a repo from a plain folder")
	}
	if sha, err := cli.Real().Git.RevParse(repo, "refs/heads/main"); err != nil || len(sha) != 40 {
		t.Errorf("RevParse main = %q, %v", sha, err)
	}
	if _, err := cli.Real().Git.RevParse(repo, "refs/heads/develop"); err == nil {
		t.Error("RevParse found a branch that does not exist")
	}
}

func TestInitRefusesATrunkTheRepoDoesNotHave(t *testing.T) {
	t.Parallel()
	repo := gitRepo(t, "trunk")
	h := recordtest.New(t)
	deps := cli.Real()
	deps.DB = h.DB
	var stderr bytes.Buffer
	code := cli.Main([]string{"init", "--repo", repo, "--home", h.Dir}, &bytes.Buffer{}, &stderr, deps)
	if code != 1 || !strings.Contains(stderr.String(), "refs/heads/main") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}
