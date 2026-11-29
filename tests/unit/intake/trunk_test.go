package intake

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheProfileIsReadFromTheCommittedTrunkOfARealRepo(t *testing.T) {
	t.Parallel()
	q := newQueue(t)
	repo := filepath.Join(q.tmp, "project")
	trunkRepo(t, repo, profileText("o/r", "factory"), profileText("x/y", "uncommitted"))
	q.forge.Items = list(issueIO(4, goodBodyIO))
	res := q.runAdapter("github-issues", map[string]string{"GITHUB_TOKEN": "t"},
		"intake", "--out-dir", q.out, "--api-base", q.server.URL, "--trunk-repo", repo, "--trunk", "main")
	if res.code != 0 {
		t.Fatalf("exit %d: %s%s", res.code, res.stdout, res.stderr)
	}
	equal(t, q.files(), []string{"gh-4.json"}, "files")
	if !strings.HasPrefix(q.uris[0], "/repos/o/r/issues?state=open&labels=factory") {
		t.Errorf("first request %q: the working tree profile was read, not the committed one", q.uris[0])
	}
}

func TestAMissingBranchOrProfileIsNamedByRealGit(t *testing.T) {
	t.Parallel()
	q := newQueue(t)
	repo := filepath.Join(q.tmp, "project")
	trunkRepo(t, repo, profileText("o/r", "factory"), "")
	refused := func(extra ...string) string {
		t.Helper()
		args := append([]string{"intake", "--out-dir", q.out, "--api-base", "http://127.0.0.1:9"}, extra...)
		res := q.runAdapter("github-issues", map[string]string{"GITHUB_TOKEN": "t"}, args...)
		if res.code == 0 {
			t.Fatalf("exit 0: %s", res.stdout)
		}
		if _, err := os.Stat(q.out); !os.IsNotExist(err) {
			t.Error("the queue directory exists")
		}
		return res.stderr
	}
	mustContain(t, refused("--trunk-repo", repo, "--trunk", "no-such-branch"), "no-such-branch")
	stderr := refused("--trunk-repo", repo, "--trunk", "bare")
	mustContain(t, stderr, "bare")
	mustContain(t, stderr, ".t12/project.json")
	mustContain(t, refused("--trunk-repo", filepath.Join(q.tmp, "not-a-repo"), "--trunk", "main"), "does not exist")
}

func TestARepoConfigAndTrunkTogetherAreRefusedByRealGit(t *testing.T) {
	t.Parallel()
	q := newQueue(t)
	repo := filepath.Join(q.tmp, "project")
	trunkRepo(t, repo, profileText("o/r", "factory"), "")
	res := q.runAdapter("github-issues", map[string]string{"GITHUB_TOKEN": "t"}, "intake", "--out-dir", q.out,
		"--api-base", "http://127.0.0.1:9", "--repo-config", filepath.Join(repo, ".t12", "project.json"),
		"--trunk-repo", repo, "--trunk", "main")
	if res.code == 0 {
		t.Fatalf("exit 0: %s", res.stdout)
	}
	mustContain(t, res.stderr, "--repo-config")
	mustContain(t, res.stderr, "--trunk")
}
