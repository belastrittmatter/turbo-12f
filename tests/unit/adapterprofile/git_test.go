package adapterprofile_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) *repo {
	r := &repo{t: t, dir: t.TempDir()}
	r.git("init", "-q")
	return r
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *repo) commit(files map[string]string) string {
	for name, text := range files {
		path := filepath.Join(r.dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "c")
	return r.git("rev-parse", "HEAD")
}

func runProfile(t *testing.T, skills obj) profile.Profile {
	t.Helper()
	data, _ := json.Marshal(obj{"version": profile.Version, "skills": skills})
	p, err := profile.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func pinIO(roles []any, when obj) obj {
	return obj{"repo": "o/n", "rev": rev, "path": "skills/x", "include": []any{"SKILL.md"},
		"roles": roles, "when": when, "sha256": sha}
}

func namesIO(t *testing.T, p profile.Profile, role, dir, commit string) []string {
	t.Helper()
	refs, err := p.ApplicableSkills(role, profile.GitSource(dir), commit)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, r := range refs {
		out = append(out, r.Name)
	}
	return out
}

func TestADependencyIsReadFromPackageJSONAtTheCommitInRealGit(t *testing.T) {
	r := newRepo(t)
	p := runProfile(t, obj{"vitest": pinIO([]any{"red"}, obj{"dependency": "vitest"})})
	pkg := func(table, name string) string {
		data, _ := json.Marshal(obj{table: obj{name: "^2"}})
		return string(data)
	}
	none := r.commit(map[string]string{"a.txt": "a\n"})
	dev := r.commit(map[string]string{"package.json": pkg("devDependencies", "vitest")})
	prod := r.commit(map[string]string{"package.json": pkg("dependencies", "vitest")})
	other := r.commit(map[string]string{"package.json": pkg("dependencies", "jest")})
	got := map[string][]string{}
	for _, c := range []string{none, dev, prod, other} {
		got[c] = namesIO(t, p, "red", r.dir, c)
	}
	want := map[string][]string{none: {}, dev: {"vitest"}, prod: {"vitest"}, other: {}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	r.commit(map[string]string{"package.json": pkg("devDependencies", "vitest")})
	if got := namesIO(t, p, "red", r.dir, other); len(got) != 0 {
		t.Errorf("an earlier commit now says %v", got)
	}
}

func TestFilesMatchTrackedPathsOnlyInRealGit(t *testing.T) {
	r := newRepo(t)
	p := runProfile(t, obj{"ui": pinIO([]any{"green"}, obj{"files": []any{"**/*.tsx", "*.vue"}})})
	plain := r.commit(map[string]string{"src/a.ts": "a\n"})
	tsx := r.commit(map[string]string{"web/deep/App.tsx": "x\n"})
	vue := r.commit(map[string]string{"Root.vue": "x\n"})
	for commit, want := range map[string][]string{plain: {}, tsx: {"ui"}, vue: {"ui"}} {
		if got := namesIO(t, p, "green", r.dir, commit); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", commit[:7], got, want)
		}
	}
	if err := os.WriteFile(filepath.Join(r.dir, "Untracked.tsx"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := namesIO(t, p, "green", r.dir, plain); len(got) != 0 {
		t.Errorf("an untracked file matched: %v", got)
	}
}

func TestABrokenPackageJSONIsAnErrorInRealGit(t *testing.T) {
	r := newRepo(t)
	p := runProfile(t, obj{"vitest": pinIO([]any{"red"}, obj{"dependency": "vitest"})})
	bad := r.commit(map[string]string{"package.json": "{not json"})
	listy := r.commit(map[string]string{"package.json": "[]"})
	for _, commit := range []string{bad, listy} {
		if _, err := p.ApplicableSkills("red", profile.GitSource(r.dir), commit); err == nil {
			t.Errorf("%s: no error", commit[:7])
		}
	}
}
