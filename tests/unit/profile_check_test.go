package unit

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

func profileCheckRepo(t *testing.T, text string) string {
	t.Helper()
	repo := t.TempDir()
	if text == "" {
		return repo
	}
	path := filepath.Join(repo, profile.Path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestProfileCheckAcceptsAValidProfileAndNamesItsProjects(t *testing.T) {
	t.Parallel()
	repo := profileCheckRepo(t, `{"version": 3, "projects": {"web": {"paths": ["web/**"]}, "api": {"paths": ["api/**"]}}}`)
	code, out, errOut := t12deps(cli.Deps{}, "profile-check", "--repo", repo)
	if code != 0 || !strings.Contains(out, "projects: api, web") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestProfileCheckRefusesAProfileThatDoesNotParseWithTheParserError(t *testing.T) {
	t.Parallel()
	repo := profileCheckRepo(t, `{"version": 3, "gatez": []}`)
	code, _, errOut := t12deps(cli.Deps{}, "profile-check", "--repo", repo)
	if code != 1 || !strings.Contains(errOut, "unknown keys [gatez]") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}

func TestProfileCheckRefusesARepoWithoutAProfile(t *testing.T) {
	t.Parallel()
	code, _, errOut := t12deps(cli.Deps{}, "profile-check", "--repo", profileCheckRepo(t, ""))
	if code != 1 || !strings.Contains(errOut, profile.Path) {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}

func TestProfileCheckRefusesACommandWhoseAbsoluteProgramDoesNotExist(t *testing.T) {
	t.Parallel()
	missing := filepath.Join(t.TempDir(), "bin", "node")
	repo := profileCheckRepo(t, `{"version": 3, "projects": {"web": {"paths": ["web/**"], "static": [{"name": "lint", "command": [`+strconv.Quote(missing)+`, "x"]}]}}}`)
	code, _, errOut := t12deps(cli.Deps{}, "profile-check", "--repo", repo)
	if code != 1 || !strings.Contains(errOut, "program "+missing+" does not exist") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}
