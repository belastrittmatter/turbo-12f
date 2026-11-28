package adapterprofile_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

// repoAt is a repo in memory: the tracked files at each commit.
type repoAt map[string]map[string]string

func (r repoAt) FileAt(commit, path string) ([]byte, error) {
	text, ok := r[commit][path]
	if !ok {
		return nil, nil
	}
	return []byte(text), nil
}

func (r repoAt) Paths(commit string) ([]string, error) {
	var paths []string
	for path := range r[commit] {
		paths = append(paths, path)
	}
	return paths, nil
}

func applicablePin(roles []any, when obj) obj {
	return pin(obj{"path": "skills/x", "include": []any{"SKILL.md"}, "roles": roles, "when": when})
}

func names(t *testing.T, p profile.Profile, role string, src profile.Source, commit string) []string {
	t.Helper()
	refs, err := p.ApplicableSkills(role, src, commit)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, r := range refs {
		out = append(out, r.Name)
	}
	return out
}

func TestTheRolesPinsComeBackAsNameRevAndSha(t *testing.T) {
	t.Parallel()
	p, err := parse(t, obj{"skills": obj{"zeta": applicablePin([]any{"green"}, nil),
		"alpha": applicablePin([]any{"green", "red"}, nil), "only_red": applicablePin([]any{"red"}, nil)}})
	if err != nil {
		t.Fatal(err)
	}
	src := repoAt{"c1": {"a.txt": "a\n"}}
	got, err := p.ApplicableSkills("green", src, "c1")
	want := []profile.SkillRef{{Name: "alpha", Rev: rev, SHA256: sha}, {Name: "zeta", Rev: rev, SHA256: sha}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("green = %v, %v; want %v", got, err, want)
	}
	if got := names(t, p, "analyzer", src, "c1"); len(got) != 0 {
		t.Errorf("analyzer = %v, want none", got)
	}
	none, _ := profile.Parse(nil)
	if got := names(t, none, "red", src, "c1"); len(got) != 0 {
		t.Errorf("no profile = %v, want none", got)
	}
}

func TestADependencyIsReadFromPackageJSONAtTheCommit(t *testing.T) {
	t.Parallel()
	p, err := parse(t, obj{"skills": obj{"vitest": applicablePin([]any{"red"}, obj{"dependency": "vitest"})}})
	if err != nil {
		t.Fatal(err)
	}
	pkg := func(table, name string) map[string]string {
		data, _ := json.Marshal(obj{table: obj{name: "^2"}})
		return map[string]string{"package.json": string(data)}
	}
	src := repoAt{"none": {"a.txt": "a\n"}, "dev": pkg("devDependencies", "vitest"),
		"prod": pkg("dependencies", "vitest"), "other": pkg("dependencies", "jest"),
		"later": pkg("devDependencies", "vitest")}
	got := map[string][]string{}
	for _, c := range []string{"none", "dev", "prod", "other"} {
		got[c] = names(t, p, "red", src, c)
	}
	want := map[string][]string{"none": {}, "dev": {"vitest"}, "prod": {"vitest"}, "other": {}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// A later commit that adds the dependency does not change what an earlier commit says.
	if got := names(t, p, "red", src, "other"); len(got) != 0 {
		t.Errorf("other = %v after a later commit added vitest", got)
	}
}

func TestFilesMatchTrackedPathsAtTheCommitWithT12Globs(t *testing.T) {
	t.Parallel()
	p, err := parse(t, obj{"skills": obj{"ui": applicablePin([]any{"green"}, obj{"files": []any{"**/*.tsx", "*.vue"}})}})
	if err != nil {
		t.Fatal(err)
	}
	src := repoAt{"plain": {"src/a.ts": "a\n"}, "tsx": {"src/a.ts": "a\n", "web/deep/App.tsx": "x\n"},
		"vue": {"Root.vue": "x\n"}}
	for commit, want := range map[string][]string{"plain": {}, "tsx": {"ui"}, "vue": {"ui"}} {
		if got := names(t, p, "green", src, commit); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", commit, got, want)
		}
	}
}

func TestABrokenPackageJSONIsAnErrorNotASilentSkip(t *testing.T) {
	t.Parallel()
	p, err := parse(t, obj{"skills": obj{"vitest": applicablePin([]any{"red"}, obj{"dependency": "vitest"})}})
	if err != nil {
		t.Fatal(err)
	}
	src := repoAt{"bad": {"package.json": "{not json"}, "listy": {"package.json": "[]"}}
	keys := []string{}
	for commit := range src {
		keys = append(keys, commit)
	}
	slices.Sort(keys)
	for _, commit := range keys {
		if _, err := p.ApplicableSkills("red", src, commit); err == nil || !strings.Contains(err.Error(), "package.json") {
			t.Errorf("%s: err = %v, want a package.json error", commit, err)
		}
	}
}
