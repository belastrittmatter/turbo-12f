package core

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
)

func pin(name, roles, when string) string {
	text := `"` + name + `": {"repo": "owner/repo", "rev": "` + strings.Repeat("a", 40) + `", "path": "skills/` + name +
		`", "include": ["SKILL.md"], "roles": ` + roles + `, "sha256": "` + strings.Repeat("b", 64) + `"`
	if when != "" {
		text += `, "when": ` + when
	}
	return text + "}"
}

func skillsProfile() string {
	return profileDoc(`"skills": {` + strings.Join([]string{
		pin("sec", `["reviewer-bugs"]`, ""),
		pin("vitest", `["reviewer-bugs"]`, `{"dependency": "vitest"}`),
		pin("plan", `["analyzer"]`, ""),
		pin("docs", `["reviewer-bugs"]`, `{"files": ["docs/**"]}`),
	}, ", ") + `}`)
}

func skillNames(t *testing.T, context map[string]any) []string {
	t.Helper()
	list, ok := context["skills"].([]any)
	if !ok {
		t.Fatalf("the context has no skills list: %v", context["skills"])
	}
	var names []string
	for _, s := range list {
		names = append(names, s.(map[string]any)["name"].(string))
	}
	return names
}

// Python test_context_lists_the_pinned_skills_the_role_gets_at_the_base_commit.
func TestContextListsThePinnedSkillsTheRoleGets(t *testing.T) {
	t.Parallel()
	w := newWorld(t, skillsProfile(), nil)
	context := w.context("reviewer-bugs")
	want := `[{"name":"sec","rev":"` + strings.Repeat("a", 40) + `","sha256":"` + strings.Repeat("b", 64) + `"}]`
	if got := toJSON(t, context["skills"]); got != want {
		t.Errorf("reviewer skills = %s, want %s", got, want)
	}
	if got := skillNames(t, w.context("analyzer")); strings.Join(got, ",") != "plan" {
		t.Errorf("analyzer skills = %v, want [plan]", got)
	}
	if got := toJSON(t, w.context("red")["skills"]); got != "[]" {
		t.Errorf("red skills = %s, want [] (a role with no pins gets an empty list, not null)", got)
	}
}

// The role's kind does not matter: a green or refactor context lists its pins too.
func TestEveryKindOfRoleListsItsSkills(t *testing.T) {
	t.Parallel()
	w := newWorld(t, profileDoc(`"skills": {`+pin("go", `["green", "refactor"]`, "")+`}`), nil)
	for _, role := range []string{"green", "refactor"} {
		if got := skillNames(t, w.context(role)); strings.Join(got, ",") != "go" {
			t.Errorf("%s skills = %v, want [go]", role, got)
		}
	}
}

// A pin's `when` is judged on the base commit's package.json and tracked files, never the trunk's.
func TestAPinsWhenIsJudgedAtTheBaseCommit(t *testing.T) {
	t.Parallel()
	w := newWorld(t, skillsProfile(), map[string]string{
		"package.json": `{"devDependencies": {"vitest": "1"}}`, "docs/guide.md": "# guide\n"})
	if got := skillNames(t, w.context("reviewer-bugs")); strings.Join(got, ",") != "docs,sec,vitest" {
		t.Errorf("reviewer skills = %v, want docs, sec, vitest (sorted by name)", got)
	}
	trunk := newWorld(t, skillsProfile(), nil)
	trunk.git.files[trunkCommit+":package.json"] = `{"dependencies": {"vitest": "1"}}`
	trunk.git.files[trunkCommit+":docs/guide.md"] = "# guide\n"
	if got := skillNames(t, trunk.context("reviewer-bugs")); strings.Join(got, ",") != "sec" {
		t.Errorf("a trunk that has the dependency and the files gave %v, want only [sec]", got)
	}
}

func TestABrokenPackageJSONAtTheBaseRefusesTheContext(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"not json", "[]"} {
		w := newWorld(t, skillsProfile(), map[string]string{"package.json": text})
		code, _, stderr := w.t12("context", "--home", w.home, "--task-id", "demo-1", "--role", "reviewer-bugs", "--phase", "ready")
		if code != 1 || !strings.Contains(stderr, "package.json at "+baseCommit[:12]) {
			t.Errorf("package.json %q: exit %d, %q", text, code, stderr)
		}
	}
}

// carry gives the run what `prepare --supersede --carry` records: the old run's answers, its
// unanswered questions and, when it left work, the patch as evidence.
func (w *world) carry(patch string, answers []any, open []any) {
	w.t.Helper()
	carried := map[string]any{"from": "demo-1.superseded-1", "answers": answers, "open_questions": open, "patch": nil}
	if patch != "" {
		ref, err := evidence.Write(w.home, "demo-1", "carried-demo-1.superseded-1.patch", []byte(patch))
		if err != nil {
			w.t.Fatal(err)
		}
		carried["patch"] = ref
	}
	w.run["carried"] = carried
	w.save()
}

var roles = []string{"analyzer", "red", "green", "refactor", "reviewer-bugs", "reviewer-quality"}

// Python test_supersede_carry_gives_the_analyzer_the_old_patch_and_everyone_the_answers.
func TestACarriedPatchGoesToTheAnalyzerAndTheAnswersToEveryRole(t *testing.T) {
	t.Parallel()
	w := newWorld(t, profileDoc(""), nil)
	answer := map[string]any{"question": "the test is wrong, which fix?", "answer": "use fix A"}
	w.carry("diff --git a/app.go b/app.go\n+// carried marker\n", []any{answer}, nil)
	patch := carriedPatch(t, w.context("analyzer"))
	if text := patch["text"].(string); !strings.Contains(text, "// carried marker") {
		t.Errorf("the analyzer's carried patch lacks the old work: %q", text)
	}
	if patch["truncated"] != false || patch["from"] != "demo-1.superseded-1" {
		t.Errorf("carried_patch = %v", patch)
	}
	for _, role := range roles {
		context := w.context(role)
		if got, want := toJSON(t, context["human_responses"]), toJSON(t, []any{answer}); got != want {
			t.Errorf("%s human_responses = %s, want %s", role, got, want)
		}
		if _, has := context["carried_patch"]; has != (role == "analyzer") {
			t.Errorf("%s has carried_patch = %v; only the analyzer gets the old patch", role, has)
		}
	}
}

func TestACarriedPatchPastTheLimitIsCutAndSaysSo(t *testing.T) {
	t.Parallel()
	w := newWorld(t, profileDoc(""), nil)
	w.carry(strings.Repeat("x", 12000)+"tail", nil, nil)
	patch := carriedPatch(t, w.context("analyzer"))
	if text := patch["text"].(string); len(text) != 12000 || strings.Contains(text, "tail") || patch["truncated"] != true {
		t.Errorf("carried_patch holds %d characters, truncated %v", len(text), patch["truncated"])
	}
}

// Python test_supersede_carry_passes_the_unanswered_question_to_the_roles_that_read_the_task.
func TestACarriedOpenQuestionGoesToTheRolesThatReadTheTask(t *testing.T) {
	t.Parallel()
	w := newWorld(t, profileDoc(""), nil)
	question := "green: the test never reaches demo-1"
	w.carry("", nil, []any{question})
	for _, role := range []string{"analyzer", "red", "reviewer-bugs", "reviewer-quality"} {
		if got := toJSON(t, w.context(role)["carried_open_questions"]); got != `["`+question+`"]` {
			t.Errorf("%s carried_open_questions = %s", role, got)
		}
	}
	for _, role := range roles {
		if got := toJSON(t, w.context(role)["human_responses"]); got != "[]" {
			t.Errorf("%s human_responses = %s, want [] (a question nobody answered is not a response)", role, got)
		}
	}
	for _, role := range []string{"green", "refactor"} {
		if _, has := w.context(role)["carried_open_questions"]; has {
			t.Errorf("%s reads no task text and must not get the carried questions", role)
		}
	}
}

// A run that was not carried starts clean: the old answers and patch do not leak in.
func TestARunThatWasNotCarriedHasNoCarriedKeys(t *testing.T) {
	t.Parallel()
	w := newWorld(t, profileDoc(""), nil)
	context := w.context("analyzer")
	if _, has := context["carried_patch"]; has || toJSON(t, context["human_responses"]) != "[]" || toJSON(t, context["carried_open_questions"]) != "[]" {
		t.Errorf("a run with no carry: %v", context)
	}
}

func carriedPatch(t *testing.T, context map[string]any) map[string]any {
	t.Helper()
	patch, ok := context["carried_patch"].(map[string]any)
	if !ok {
		t.Fatalf("the analyzer's context has no carried_patch: %v", context["carried_patch"])
	}
	return patch
}
