package mutate_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	gapprofile "github.com/huyle-gradion/turbo-12f/internal/profile"
)

const (
	gapProfRev = "0123456789abcdef0123456789abcdef01234567"
	gapProfSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

// gapProfPin is a valid skill pin for the green role; over replaces or adds members, a nil value drops one.
func gapProfPin(over map[string]any) map[string]any {
	pin := map[string]any{"repo": "o/r", "rev": gapProfRev, "path": "skills/x", "include": []any{"SKILL.md"},
		"roles": []any{"green"}, "sha256": gapProfSHA}
	for k, v := range over {
		if v == nil {
			delete(pin, k)
		} else {
			pin[k] = v
		}
	}
	return pin
}

func gapProfSkillsDoc(t *testing.T, skills map[string]any) string {
	t.Helper()
	text, err := json.Marshal(skills)
	if err != nil {
		t.Fatal(err)
	}
	return gapProfDoc(`"skills": ` + string(text))
}

// gapProfSource is a repo in memory whose reads can fail.
type gapProfSource struct {
	files    map[string]string
	paths    []string
	filesErr error
	pathsErr error
}

func (s gapProfSource) FileAt(_, path string) ([]byte, error) {
	if s.filesErr != nil {
		return nil, s.filesErr
	}
	text, ok := s.files[path]
	if !ok {
		return nil, nil
	}
	return []byte(text), nil
}

func (s gapProfSource) Paths(string) ([]string, error) { return s.paths, s.pathsErr }

func TestIntakeTakesANullLabelAsNoLabel(t *testing.T) {
	t.Parallel()
	p := gapProfParse(t, gapProfDoc(`"intake": {"adapter": "github", "repo": "a/b", "label": null}`))
	if want := (gapprofile.Intake{Adapter: "github", Repo: "a/b"}); *p.Intake != want {
		t.Errorf("intake = %+v, want %+v", *p.Intake, want)
	}
}

func TestIntakeRefusesARepoPartThatStartsWithASpace(t *testing.T) {
	t.Parallel()
	for _, repo := range []string{" a/b", "a/ b", "a/b /c", "a /b"} {
		gapProfExpectRefusal(t, gapProfDoc(fmt.Sprintf(`"intake": {"adapter": "github", "repo": %q}`, repo)),
			".t12/project.json: intake: repo must look like owner/name")
	}
}

func TestSkillWhenRefusesAnEmptyDependencyName(t *testing.T) {
	t.Parallel()
	doc := gapProfSkillsDoc(t, map[string]any{"s": gapProfPin(map[string]any{"when": map[string]any{"dependency": ""}})})
	gapProfExpectRefusal(t, doc, `.t12/project.json: skill "s": when.dependency must be a package name`)
}

func TestSkillsAreCheckedInNameOrder(t *testing.T) {
	t.Parallel()
	skills := map[string]any{}
	for _, name := range []string{"s8", "s7", "s6", "s5", "s4", "s3", "s2", "s1"} {
		skills[name] = map[string]any{}
	}
	doc := gapProfSkillsDoc(t, skills)
	for range gapProfRepeat {
		gapProfExpectRefusal(t, doc, `.t12/project.json: skill "s1": repo must look like owner/name`)
	}
}

func TestSkillRolesErrorListsTheRunsRolesSorted(t *testing.T) {
	t.Parallel()
	doc := gapProfSkillsDoc(t, map[string]any{"s": gapProfPin(map[string]any{"roles": []any{}})})
	const want = `.t12/project.json: skill "s": roles must be a non-empty list of this run's roles [analyzer engineer green red refactor reviewer-bugs reviewer-quality verifier]`
	for range gapProfRepeat {
		gapProfExpectRefusal(t, doc, want)
	}
	unknown := gapProfSkillsDoc(t, map[string]any{"s": gapProfPin(map[string]any{"roles": []any{"nobody"}})})
	for range gapProfRepeat {
		gapProfExpectRefusal(t, unknown, want)
	}
}

func TestAWrappedSkillTakesNoIncludeEvenOfOneEntry(t *testing.T) {
	t.Parallel()
	doc := gapProfSkillsDoc(t, map[string]any{"s": gapProfPin(map[string]any{"wrap": true, "include": []any{"a.md"}})})
	gapProfExpectRefusal(t, doc, `.t12/project.json: skill "s": a wrapped skill is one file; it takes no include`)
	wrapped := gapProfSkillsDoc(t, map[string]any{"s": gapProfPin(map[string]any{"wrap": true, "include": nil})})
	if s := gapProfParse(t, wrapped).Skills["s"]; !s.Wrap || len(s.Include) != 0 {
		t.Errorf("skill = %+v, want a wrapped skill without include", s)
	}
}

func TestSkillShapeErrorListsTheKeysSorted(t *testing.T) {
	t.Parallel()
	const want = `.t12/project.json: skill "s" must be an object of [include path repo rev roles sha256 when wrap]`
	for _, pin := range []any{"text", gapProfPin(map[string]any{"extra": 1})} {
		doc := gapProfSkillsDoc(t, map[string]any{"s": pin})
		gapProfExpectRefusal(t, doc, want)
	}
}

func TestJobsMustBeAListNotNull(t *testing.T) {
	t.Parallel()
	const want = ".t12/project.json: jobs must be a list"
	for _, jobs := range []string{"null", `"x"`, "{}", "5"} {
		gapProfExpectRefusal(t, gapProfDoc(`"jobs": `+jobs), want)
	}
	if p := gapProfParse(t, gapProfDoc(`"jobs": []`)); p.Jobs == nil || len(p.Jobs) != 0 {
		t.Errorf("jobs = %#v, want an empty list", p.Jobs)
	}
}

func TestJobListsItsUnknownKeysSorted(t *testing.T) {
	t.Parallel()
	doc := gapProfDoc(`"jobs": [{"name": "j", "command": ["x"], "k8": 1, "k7": 1, "k6": 1, "k5": 1, "k4": 1, "k3": 1, "k2": 1, "k1": 1}]`)
	for range gapProfRepeat {
		gapProfExpectRefusal(t, doc, `.t12/project.json: job "j" has unknown keys [k1 k2 k3 k4 k5 k6 k7 k8]`)
	}
}

func TestJobCommandGivenAsAStringIsRefusedByWhatIsWrongWithIt(t *testing.T) {
	t.Parallel()
	for command, want := range map[string]string{
		`""`:                  `.t12/project.json: job "j": command must not be empty`,
		`"   "`:               `.t12/project.json: job "j": command must not be empty`,
		`"make"`:              `.t12/project.json: job "j": command must be a list, not a string`,
		`"make test"`:         `.t12/project.json: job "j": command must be a list, not a string`,
		`"make --no-sandbox"`: `.t12/project.json: job "j": permission bypass flag "--no-sandbox" is forbidden by factory policy`,
	} {
		gapProfExpectRefusal(t, gapProfDoc(`"jobs": [{"name": "j", "command": `+command+`}]`), want)
	}
}

func TestApplicableSkillsComeBackSortedByName(t *testing.T) {
	t.Parallel()
	names := []string{"s9", "s8", "s7", "s6", "s5", "s4", "s3", "s2", "s1", "s0"}
	skills := map[string]any{}
	for _, name := range names {
		skills[name] = gapProfPin(nil)
	}
	p := gapProfParse(t, gapProfSkillsDoc(t, skills))
	want := slices.Sorted(slices.Values(names))
	for range gapProfRepeat {
		refs, err := p.ApplicableSkills("green", gapProfSource{}, "c1")
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, len(refs))
		for i, r := range refs {
			got[i] = r.Name
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("skills = %v, want %v", got, want)
		}
	}
}

func TestApplicableSkillsReturnTheErrorOfAFailedRead(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	byFiles := gapProfParse(t, gapProfSkillsDoc(t, map[string]any{"s": gapProfPin(map[string]any{
		"when": map[string]any{"files": []any{"*.go"}}})}))
	if refs, err := byFiles.ApplicableSkills("green", gapProfSource{pathsErr: boom}, "c1"); !errors.Is(err, boom) {
		t.Errorf("paths failure: refs %v, err %v; want boom", refs, err)
	}
	byDep := gapProfParse(t, gapProfSkillsDoc(t, map[string]any{"s": gapProfPin(map[string]any{
		"when": map[string]any{"dependency": "react"}})}))
	if refs, err := byDep.ApplicableSkills("green", gapProfSource{filesErr: boom}, "c1"); !errors.Is(err, boom) {
		t.Errorf("package.json failure: refs %v, err %v; want boom", refs, err)
	}
}

func TestApplicableSkillsNameTheShortCommitWhenPackageJSONIsBroken(t *testing.T) {
	t.Parallel()
	p := gapProfParse(t, gapProfSkillsDoc(t, map[string]any{"s": gapProfPin(map[string]any{
		"when": map[string]any{"dependency": "react"}})}))
	for commit, at := range map[string]string{
		"0123456789abcdef0123": "0123456789ab",
		"0123456789ab":         "0123456789ab",
		"abc":                  "abc",
	} {
		_, err := p.ApplicableSkills("green", gapProfSource{files: map[string]string{"package.json": "{"}}, commit)
		if want := fmt.Sprintf("package.json at %s is not valid JSON", at); err == nil || err.Error() != want {
			t.Errorf("commit %s: err = %v, want %q", commit, err, want)
		}
	}
	_, err := p.ApplicableSkills("green", gapProfSource{files: map[string]string{"package.json": "[]"}}, "0123456789abcdef0123")
	if err == nil || !strings.Contains(err.Error(), "package.json at 0123456789ab must be a JSON object") {
		t.Errorf("err = %v", err)
	}
}
