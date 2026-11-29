package unit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func initFixture(t *testing.T) (string, record.Home, *fakeGit) {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	return repo, recordtest.New(t), newFakeGit(repo, "main", "develop")
}

func TestInitBindsAStateHomeToARepoAndTrunk(t *testing.T) {
	t.Parallel()
	repo, home, git := initFixture(t)
	if code, _, stderr := t12(home, git, "init", "--repo", repo, "--home", home.Dir); code != 0 {
		t.Fatalf("init exited %d: %s", code, stderr)
	}
	config, bound, err := home.Config()
	if err != nil || !bound {
		t.Fatalf("config = %v, bound %v, %v", config, bound, err)
	}
	if config["repo"] != repo || config["trunk"] != "main" {
		t.Errorf("config = %v", config)
	}
	for _, sub := range []string{"", "worktrees"} {
		info, err := os.Stat(filepath.Join(home.Dir, sub))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("%s/%s: %v %v, want a private folder", home.Dir, sub, info, err)
		}
	}
	if code, _, stderr := t12(home, git, "init", "--repo", repo, "--home", home.Dir); code != 0 {
		t.Errorf("running init again exited %d: %s", code, stderr)
	}
}

func TestInitRefusesWhatWouldMisbindAStateHome(t *testing.T) {
	t.Parallel()
	repo, home, git := initFixture(t)
	other := filepath.Join(filepath.Dir(repo), "other")
	git.addRepo(other, "main")
	if code, _, stderr := t12(home, git, "init", "--repo", repo, "--home", home.Dir); code != 0 {
		t.Fatalf("init exited %d: %s", code, stderr)
	}
	cases := map[string]struct {
		args []string
		want string
	}{
		"another trunk":      {[]string{"--repo", repo, "--home", home.Dir, "--trunk", "develop"}, `already follows trunk "main", not "develop"`},
		"another repo":       {[]string{"--repo", other, "--home", home.Dir}, "already bound to " + repo},
		"home inside repo":   {[]string{"--repo", repo, "--home", filepath.Join(repo, "state")}, "outside the project repo"},
		"repo inside home":   {[]string{"--repo", repo, "--home", filepath.Dir(repo)}, "outside the project repo"},
		"not a repo":         {[]string{"--repo", filepath.Join(home.Dir, "x"), "--home", home.Dir}, "not a git repository"},
		"trunk that is gone": {[]string{"--repo", other, "--home", filepath.Join(filepath.Dir(repo), "h2"), "--trunk", "nope"}, "unknown ref refs/heads/nope"},
	}
	for name, c := range cases {
		code, _, stderr := t12(home, git, append([]string{"init"}, c.args...)...)
		if code != 1 || !strings.Contains(stderr, c.want) {
			t.Errorf("%s: exit %d, stderr %q, want 1 and %q", name, code, stderr, c.want)
		}
	}
}

func TestACommandWithoutItsRequiredFlagsIsAUsageError(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	for _, args := range [][]string{{}, {"nope"}, {"init", "--home", "h"}, {"verify", "--home", "h"}, {"status", "--task-id", "x"}} {
		if code, _, _ := t12(home, newFakeGit(""), args...); code != 2 {
			t.Errorf("t12 %q exited %d, want 2", args, code)
		}
	}
}
