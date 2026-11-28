package system

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// noGitIdentity makes git find no author: an empty home with no config, no system config, and no
// name or address in the environment. useConfigOnly stops git from guessing one from the account
// (macOS does). The factory withholds GIT_CONFIG_* from the git it starts, so the home is what
// removes the identity.
func noGitIdentity(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tuseConfigOnly = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, key := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL"} {
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTreeCommitAllAndMergeCommitOnAHostWithNoGitIdentity(t *testing.T) {
	noGitIdentity(t)
	repo := sbxRepo(t)
	tree := treeAt(repo)

	snapshot, err := tree.CommitAll("tdd(demo-1): snapshot")
	if err != nil {
		t.Fatalf("CommitAll with no git identity: %v", err)
	}
	if who := sbxGit(t, repo, "log", "-1", "--format=%an <%ae> / %cn <%ce>", snapshot); !strings.HasPrefix(who, "t12 factory <t12@localhost>") {
		t.Errorf("the snapshot's author and committer are %q", who)
	}

	sbxGit(t, repo, "branch", "side")
	sbxGit(t, repo, "checkout", "-q", "side")
	sbxWrite(t, repo, "side.txt", "s\n")
	sbxGit(t, repo, "add", "-A")
	sbxGit(t, repo, "commit", "-q", "-m", "side")
	sbxGit(t, repo, "checkout", "-q", "main")
	sbxWrite(t, repo, "main.txt", "m\n")
	sbxGit(t, repo, "add", "-A")
	sbxGit(t, repo, "commit", "-q", "-m", "main")

	merged, conflicts, err := tree.Merge("side", "tdd(demo-1): merge side")
	if err != nil || len(conflicts) != 0 || merged == "" {
		t.Fatalf("Merge with no git identity: %q, conflicts %v, %v", merged, conflicts, err)
	}
}

func TestTreeCommitAllKeepsTheIdentityGitHas(t *testing.T) {
	repo := sbxRepo(t)
	sbxGit(t, repo, "config", "user.name", "Ada L")
	sbxGit(t, repo, "config", "user.email", "ada@example.com")
	commit, err := treeAt(repo).CommitAll("snapshot")
	if err != nil {
		t.Fatal(err)
	}
	if who := sbxGit(t, repo, "log", "-1", "--format=%an <%ae>", commit); who != "Ada L <ada@example.com>" {
		t.Errorf("author %q, want the configured identity", who)
	}
}
