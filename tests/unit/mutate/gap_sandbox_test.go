package mutate_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

func TestVerificationEnvFailsWhenTheVerifyHomeCannotBeMade(t *testing.T) {
	t.Parallel()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.WriteFile(home, []byte("a file, not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	if env, err := sandbox.VerificationEnv(home, "demo-1"); err == nil || env != nil {
		t.Errorf("got %v, %v", env, err)
	}
}

func TestVerificationEnvFailsWhenOneOfItsDirectoriesCannotBeMade(t *testing.T) {
	t.Parallel()
	for _, sub := range []string{".config", ".cache", ".local/share", ".local/state"} {
		home := filepath.Join(t.TempDir(), "home")
		t.Cleanup(func() { _ = sandbox.RemoveTempDir(home, "demo-1") })
		verifyHome := sandbox.VerifyHome(home, "demo-1")
		if err := os.MkdirAll(filepath.Join(verifyHome, filepath.Dir(sub)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(verifyHome, sub), []byte("in the way"), 0o600); err != nil {
			t.Fatal(err)
		}
		if env, err := sandbox.VerificationEnv(home, "demo-1"); err == nil || env != nil {
			t.Errorf("%s blocked: got %v, %v", sub, env, err)
		}
	}
}

func TestToolchainDirsRefusesTheRealHomeWhenHomeIsReachedThroughASymlink(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	realHome := filepath.Join(root, "real")
	if err := os.Mkdir(realHome, 0o700); err != nil {
		t.Fatal(err)
	}
	// EvalSymlinks resolves the temp dir itself (/tmp may be a link), so ask it for the real path.
	resolved, err := filepath.EvalSymlinks(realHome)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(realHome, link); err != nil {
		t.Fatal(err)
	}
	getenv := func(string) string { return resolved }
	if dirs, err := sandbox.ToolchainDirs(getenv, link); err == nil {
		t.Errorf("the user's home, named by its real path, was accepted: %v", dirs)
	}
}
