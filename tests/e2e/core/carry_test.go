package core

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

var roles = []string{"analyzer", "red", "green", "refactor", "reviewer-bugs", "reviewer-quality"}

// carryRepo is a run that reached red, was asked a question, and has uncommitted work in its worktree.
func carryRepo(t *testing.T) *toyrepo.Repo {
	t.Helper()
	r := flowRepo(t, toyrepo.Options{})
	toRed(t, r)
	redOK(t, r)
	return r
}

// Python test_supersede_carry_gives_the_analyzer_the_old_patch_and_everyone_the_answers, through
// the real `escalate`, `resume`, `stop` and `prepare --supersede --carry` over real git.
func TestACarriedRunGivesTheAnalyzerTheOldPatchAndEveryoneTheAnswers(t *testing.T) {
	t.Parallel()
	r := carryRepo(t)
	r.Must(append([]string{"escalate", "--question", "the test is wrong, which fix?"}, r.Flags()...)...)
	r.Must(append([]string{"resume", "--answer", "use fix A"}, r.Flags()...)...)
	r.Write("app.sh", appV1+"# carried marker\n")
	r.Write(greetTestFile, greetTest+"# old defective test\n")
	r.Must(append([]string{"stop", "--reason", "test defect"}, r.Flags()...)...)
	if res := r.Prepare("--supersede", "--carry"); res.Code != 0 {
		t.Fatalf("prepare --supersede --carry exited %d:\n%s", res.Code, res.Out())
	}

	patch, ok := contextOf(t, r, "analyzer")["carried_patch"].(map[string]any)
	if !ok {
		t.Fatal("the analyzer's context has no carried_patch")
	}
	text := patch["text"].(string)
	if !strings.Contains(text, "# carried marker") {
		t.Errorf("the analyzer's carried patch lacks the old work:\n%s", text)
	}
	if strings.Contains(text, "old defective test") || strings.Contains(text, "t.sh") {
		t.Errorf("the carried patch holds a test file:\n%s", text)
	}
	if patch["truncated"] != false {
		t.Errorf("a short patch is marked truncated: %v", patch)
	}
	want := `[{"answer":"use fix A","question":"the test is wrong, which fix?"}]`
	for _, role := range roles {
		context := contextOf(t, r, role)
		if got := jsonOf(t, context["human_responses"]); got != want {
			t.Errorf("%s human_responses = %s, want %s", role, got, want)
		}
		if _, has := context["carried_patch"]; has != (role == "analyzer") {
			t.Errorf("%s has carried_patch = %v; only the analyzer gets the old patch", role, has)
		}
	}
	r.Must(append([]string{"verify"}, r.Flags()...)...)
}

// Python test_supersede_carry_passes_the_unanswered_question_to_the_roles_that_read_the_task.
func TestACarriedRunPassesTheUnansweredQuestionToTheRolesThatReadTheTask(t *testing.T) {
	t.Parallel()
	r := carryRepo(t)
	question := "green: the test never reaches demo-1"
	r.Must(append([]string{"escalate", "--question", question}, r.Flags()...)...)
	r.Must(append([]string{"stop", "--reason", "retry"}, r.Flags()...)...)
	if res := r.Prepare("--supersede", "--carry"); res.Code != 0 {
		t.Fatalf("prepare --supersede --carry exited %d:\n%s", res.Code, res.Out())
	}
	for _, role := range []string{"analyzer", "red", "reviewer-bugs", "reviewer-quality"} {
		if got := jsonOf(t, contextOf(t, r, role)["carried_open_questions"]); got != `["`+question+`"]` {
			t.Errorf("%s carried_open_questions = %s", role, got)
		}
	}
	for _, role := range roles {
		if got := jsonOf(t, contextOf(t, r, role)["human_responses"]); got != "[]" {
			t.Errorf("%s human_responses = %s, want []", role, got)
		}
	}
}
