package adapterprofile_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

const (
	sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	rev = "d524ed287eef22757297827ce42e3cad88abd20c"
)

type obj = map[string]any

// pin is a valid skill pin; with replaces or (with nil) removes keys.
func pin(with obj) obj {
	p := obj{"repo": "antfu/skills", "rev": rev, "path": "skills/vitest",
		"include": []any{"SKILL.md", "references/**"}, "roles": []any{"red"},
		"when": obj{"dependency": "vitest"}, "sha256": sha}
	for k, v := range with {
		if v == nil {
			delete(p, k)
		} else {
			p[k] = v
		}
	}
	return p
}

func doc(t *testing.T, fields obj) string {
	t.Helper()
	fields["version"] = profile.Version
	data, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func parse(t *testing.T, fields obj) (profile.Profile, error) {
	t.Helper()
	return profile.Parse([]byte(doc(t, fields)))
}

func TestAValidSkillsMapIsParsedWithDefaultsFilled(t *testing.T) {
	t.Parallel()
	wrapped := obj{"repo": "o/n", "rev": rev, "path": ".claude/commands/x.md", "wrap": true,
		"roles": []any{"reviewer-bugs", "red", "red"}, "sha256": sha}
	p, err := parse(t, obj{"skills": obj{"vitest": pin(nil), "wrapped": wrapped}})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(p.Skills)
	want := `{"vitest":{"repo":"antfu/skills","rev":"` + rev + `","path":"skills/vitest",` +
		`"include":["SKILL.md","references/**"],"wrap":false,"roles":["red"],` +
		`"when":{"dependency":"vitest"},"sha256":"` + sha + `"},` +
		`"wrapped":{"repo":"o/n","rev":"` + rev + `","path":".claude/commands/x.md","include":[],` +
		`"wrap":true,"roles":["reviewer-bugs","red"],"when":null,"sha256":"` + sha + `"}}`
	if string(got) != want {
		t.Errorf("skills =\n%s\nwant\n%s", got, want)
	}
	none, err := profile.Parse(nil)
	if err != nil || none.Skills != nil {
		t.Errorf("a repo without a profile has skills %v (%v)", none.Skills, err)
	}
}

func TestAMalformedSkillIsRefused(t *testing.T) {
	t.Parallel()
	bad := map[string]any{
		"repo without owner":      pin(obj{"repo": "antfu"}),
		"repo with space":         pin(obj{"repo": "a b/c"}),
		"repo not a string":       pin(obj{"repo": 3}),
		"short rev":               pin(obj{"rev": "d524ed2"}),
		"upper rev":               pin(obj{"rev": strings.Repeat("D", 40)}),
		"null rev":                pin(obj{"rev": nil}),
		"empty path":              pin(obj{"path": ""}),
		"absolute path":           pin(obj{"path": "/abs"}),
		"dotdot path":             pin(obj{"path": "a/../b"}),
		"backslash path":          pin(obj{"path": `a\b`}),
		"empty include":           pin(obj{"include": []any{}}),
		"include a string":        pin(obj{"include": "SKILL.md"}),
		"include escapes":         pin(obj{"include": []any{"../x"}}),
		"include blank":           pin(obj{"include": []any{""}}),
		"wrap a string":           pin(obj{"wrap": "yes"}),
		"wrap with include":       pin(obj{"wrap": true}),
		"no roles":                pin(obj{"roles": []any{}}),
		"unknown role":            pin(obj{"roles": []any{"nobody"}}),
		"roles a string":          pin(obj{"roles": "red"}),
		"empty when":              pin(obj{"when": obj{}}),
		"dependency not a string": pin(obj{"when": obj{"dependency": 3}}),
		"files empty":             pin(obj{"when": obj{"files": []any{}}}),
		"files a string":          pin(obj{"when": obj{"files": "*.ts"}}),
		"two whens":               pin(obj{"when": obj{"dependency": "a", "files": []any{"*"}}}),
		"unknown when":            pin(obj{"when": obj{"other": "x"}}),
		"when a string":           pin(obj{"when": "always"}),
		"short sha":               pin(obj{"sha256": "abc"}),
		"upper sha":               pin(obj{"sha256": strings.ToUpper(sha)}),
		"null sha":                pin(obj{"sha256": nil}),
		"missing sha":             pin(obj{"sha256": nil}),
		"extra key":               pin(obj{"extra": 1}),
		"pin a string":            "vitest",
		"pin null":                nil,
	}
	for name, p := range bad {
		if _, err := parse(t, obj{"skills": obj{"vitest": p}}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := parse(t, obj{"skills": obj{"../escape": pin(nil)}}); err == nil {
		t.Error("a skill name with a slash was accepted")
	}
	for _, skills := range []any{[]any{}, "x", nil} {
		if _, err := parse(t, obj{"skills": skills}); err == nil {
			t.Errorf("skills %v accepted", skills)
		}
	}
}

func TestARoleTheProjectDefinesCanGetASkill(t *testing.T) {
	t.Parallel()
	p, err := parse(t, obj{"roles": obj{"docs": obj{"kind": "green"}},
		"skills": obj{"x": pin(obj{"roles": []any{"docs"}})}})
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Skills["x"].Roles; !reflect.DeepEqual(got, []string{"docs"}) {
		t.Errorf("roles = %v", got)
	}
}

func TestATaskFileCannotBringSkills(t *testing.T) {
	t.Parallel()
	base, err := parse(t, obj{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = profile.Apply(base, obj{"skills": obj{"x": pin(nil)}})
	if err == nil || !strings.Contains(err.Error(), "skills belongs in") {
		t.Errorf("Apply = %v, want a refusal naming skills", err)
	}
}

func TestIntakeAndDeliveryAreChecked(t *testing.T) {
	t.Parallel()
	good := []obj{
		{"intake": obj{"adapter": "github-issues", "repo": "o/n", "label": "t12"}},
		{"intake": obj{"adapter": "github-issues", "repo": "o/n"}},
		{"intake": obj{"adapter": "asana-tasks", "project": "123", "tag": "approved"}},
		{"delivery": obj{"adapter": "gitlab"}},
	}
	for _, fields := range good {
		if _, err := parse(t, fields); err != nil {
			t.Errorf("%v: %v", fields, err)
		}
	}
	bad := []obj{
		{"intake": "github"},
		{"intake": obj{"adapter": "github-issues", "repo": "nope"}},
		{"intake": obj{"adapter": "github-issues", "repo": "o /n"}},
		{"intake": obj{"adapter": "github-issues", "repo": "o/n", "label": " "}},
		{"intake": obj{"adapter": "github-issues", "repo": "o/n", "extra": 1}},
		{"intake": obj{"adapter": "bad adapter", "repo": "o/n"}},
		{"intake": obj{"adapter": "asana-tasks", "project": "1"}},
		{"intake": obj{"adapter": "asana-tasks", "project": " ", "tag": "t"}},
		{"intake": obj{"adapter": "asana-tasks", "project": "1", "tag": "t", "repo": "o/n"}},
		{"delivery": obj{"adapter": "asana"}},
		{"delivery": obj{"adapter": "github", "extra": 1}},
		{"delivery": "github"},
		{"delivery": obj{}},
	}
	for _, fields := range bad {
		if _, err := parse(t, fields); err == nil {
			t.Errorf("%v: accepted", fields)
		}
	}
}
