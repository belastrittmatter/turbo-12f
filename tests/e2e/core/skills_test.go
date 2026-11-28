package core

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

func skillPin(roles []any, when map[string]any) map[string]any {
	pin := map[string]any{"repo": "owner/repo", "rev": strings.Repeat("a", 40), "path": "skills/x",
		"include": []any{"SKILL.md"}, "roles": roles, "sha256": strings.Repeat("b", 64)}
	if when != nil {
		pin["when"] = when
	}
	return pin
}

// Python test_context_lists_the_pinned_skills_the_role_gets_at_the_base_commit over real git: the
// `when` of a pin is judged on the base commit's package.json and tracked files.
func TestContextListsThePinsWhoseWhenHoldsAtTheBaseCommitInRealGit(t *testing.T) {
	t.Parallel()
	skills := map[string]any{
		"sec":    skillPin([]any{"reviewer-bugs"}, nil),
		"vitest": skillPin([]any{"reviewer-bugs"}, map[string]any{"dependency": "vitest"}),
		"plan":   skillPin([]any{"analyzer"}, nil),
		"docs":   skillPin([]any{"reviewer-bugs"}, map[string]any{"files": []any{"docs/**"}}),
	}
	names := func(context map[string]any) string {
		var out []string
		for _, s := range context["skills"].([]any) {
			out = append(out, s.(map[string]any)["name"].(string))
		}
		return strings.Join(out, ",")
	}

	bare := flowRepo(t, toyrepo.Options{Profile: map[string]any{"skills": skills}})
	if res := bare.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	for role, want := range map[string]string{"reviewer-bugs": "sec", "reviewer-quality": "", "analyzer": "plan", "red": ""} {
		if got := names(contextOf(t, bare, role)); got != want {
			t.Errorf("a repo with no package.json and no docs: %s skills = %q, want %q", role, got, want)
		}
	}

	full := flowRepo(t, toyrepo.Options{Profile: map[string]any{"skills": skills}, Extra: map[string]string{
		"package.json": `{"devDependencies": {"vitest": "1"}}`, "docs/guide.md": "# guide\n"}})
	if res := full.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	if got := names(contextOf(t, full, "reviewer-bugs")); got != "docs,sec,vitest" {
		t.Errorf("a repo with vitest and docs: reviewer-bugs skills = %q, want docs,sec,vitest", got)
	}
}
