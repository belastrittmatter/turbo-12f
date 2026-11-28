package unit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

func ctxFactory() fstest.MapFS {
	return fstest.MapFS{
		"prompts/tdd-analyzer.md":      {Data: []byte("Analyzer prompt.\n")},
		"prompts/tdd-red.md":           {Data: []byte("Red prompt.\n")},
		"prompts/tdd-green.md":         {Data: []byte("Green prompt.\n")},
		"prompts/tdd-refactor.md":      {Data: []byte("Refactor prompt.\n")},
		"prompts/reviewer-bugs.md":     {Data: []byte("Bug reviewer prompt.\n")},
		"prompts/reviewer-quality.md":  {Data: []byte("Quality reviewer prompt.\n")},
		"skills/orchestrator/SKILL.md": {Data: []byte("Factory orchestrator skill.\n")},
		"skills/reviewer/SKILL.md":     {Data: []byte("Factory reviewer skill.\n")},
	}
}

var ctxUXRole = map[string]any{"roles": map[string]any{"ux-copy": map[string]any{
	"kind": "review", "prompt": "ux-copy.md", "skills": []any{"reviewer", "orchestrator"}}}}

func TestContextPrintsThePromptThenEachSkillThenTheContextAsJSON(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{profile: ctxUXRole, factory: ctxFactory(),
		task: map[string]any{"acceptance_criteria": []any{"greet() returns <b>Hello</b> & more", actCriteria1}},
		gitFiles: map[string]string{
			".t12/prompts/ux-copy.md":       "Check every label against the glossary.\n",
			".t12/skills/reviewer/SKILL.md": "Project reviewer skill.\n",
		}})
	r := a.t12(a.base("context", "--role", "ux-copy", "--phase", "review")...).ok(t)
	head := "Check every label against the glossary.\n\n" +
		"--- skill: .t12/skills/reviewer/SKILL.md (project) ---\nProject reviewer skill.\n\n" +
		"--- skill: skills/orchestrator/SKILL.md (factory) ---\nFactory orchestrator skill.\n\n" +
		"--- context (JSON) ---\n{\n"
	if !strings.HasPrefix(r.out, head) {
		t.Fatalf("output starts:\n%q\nwant\n%q", r.out[:min(len(r.out), len(head)+40)], head)
	}
	printed := strings.TrimPrefix(r.out, strings.TrimSuffix(head, "{\n"))
	// keys sorted, two-space indent, no HTML escaping, one trailing newline
	dec := json.NewDecoder(strings.NewReader(printed))
	dec.UseNumber()
	var context map[string]any
	if err := dec.Decode(&context); err != nil {
		t.Fatal(err)
	}
	var again bytes.Buffer
	enc := json.NewEncoder(&again)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(context); err != nil || again.String() != printed {
		t.Errorf("the JSON part is not sorted, two-space indented and unescaped:\n%s", printed)
	}
	if !strings.Contains(printed, "<b>Hello</b> & more") {
		t.Error("HTML characters were escaped")
	}
	want := []any{
		map[string]any{"path": ".t12/prompts/ux-copy.md", "sha256": instrSHA("Check every label against the glossary.\n"), "source": "project"},
		map[string]any{"path": ".t12/skills/reviewer/SKILL.md", "sha256": instrSHA("Project reviewer skill.\n"), "source": "project"},
		map[string]any{"path": "skills/orchestrator/SKILL.md", "sha256": instrSHA("Factory orchestrator skill.\n"), "source": "factory"},
	}
	if got := toJSON(t, context["instructions"]); got != toJSON(t, want) {
		t.Errorf("instructions %s\nwant %s", got, toJSON(t, want))
	}
	if strings.Contains(printed, "Project reviewer skill.") || strings.Contains(printed, "Check every label") {
		t.Error("an instruction's text is in the context JSON; only its source, path and sha256 belong there")
	}
	if context["role"] != "ux-copy" || context["requested_phase"] != "review" {
		t.Errorf("role %v requested_phase %v", context["role"], context["requested_phase"])
	}
}

func TestContextTakesEachRolesPromptFromTheFactory(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{factory: ctxFactory()})
	prompts := map[string]string{"analyzer": "Analyzer prompt.", "red": "Red prompt.", "green": "Green prompt.", "refactor": "Refactor prompt.", "reviewer-bugs": "Bug reviewer prompt.", "reviewer-quality": "Quality reviewer prompt."}
	for _, role := range ctxRoles {
		r := a.t12(a.base("context", "--role", role, "--phase", "ready")...).ok(t)
		if !strings.HasPrefix(r.out, prompts[role]+"\n\n--- context (JSON) ---\n") {
			t.Errorf("%s: output starts %q", role, r.out[:min(len(r.out), 60)])
		}
	}
}

func TestContextNamesTheInstructionsOfTheRolesThatSeeTheTask(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{factory: ctxFactory()})
	a.analyze().ok(t)
	a.redOK().ok(t)
	for _, role := range ctxRoles {
		_, context := a.context(role)
		_, has := context["instructions"]
		blind := role == "green" || role == "refactor"
		if has == blind {
			t.Errorf("%s: instructions present = %v", role, has)
		}
		if !blind {
			entries := context["instructions"].([]any)
			if len(entries) != 1 || model.Obj(entries[0])["source"] != "factory" || model.Obj(entries[0])["path"] == nil {
				t.Errorf("%s: instructions %v", role, entries)
			}
		}
	}
}

func TestContextRefusesARoleWhosePromptIsMissing(t *testing.T) {
	t.Parallel()
	factory := ctxFactory()
	delete(factory, "prompts/tdd-red.md")
	a := newAct(t, actSetup{factory: factory})
	a.t12(a.base("context", "--role", "red", "--phase", "ready")...).refused(t, "the red role's prompt prompts/tdd-red.md is missing")
}

func TestContextCarriesWhatASupersededRunHandedOver(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	patch := "=== app.py\n" + strings.Repeat("x", 13000)
	ref := a.writeReport("carried-demo-1.superseded-1.patch", patch)
	run := a.record()
	run["carried"] = map[string]any{"from": "demo-1.superseded-1", "patch": ref,
		"answers":        []any{map[string]any{"question": "Q1?", "answer": "A1"}},
		"open_questions": []any{"Q2?"}}
	run["escalations"] = []any{map[string]any{"question": "Q3?", "answer": "A3", "asked_at": 1, "answered_at": 2},
		map[string]any{"question": "Q4?", "answer": nil}}
	a.save(run, "carried", map[string]any{})
	_, context := a.context("analyzer")
	carried := model.Obj(context["carried_patch"])
	text := model.Str(carried["text"])
	if carried["from"] != "demo-1.superseded-1" || carried["truncated"] != true || len([]rune(text)) != 12000 || !strings.HasPrefix(text, "=== app.py\nxx") {
		t.Errorf("carried_patch from %v truncated %v, %d chars", carried["from"], carried["truncated"], len([]rune(text)))
	}
	if got := toJSON(t, context["carried_open_questions"]); got != `["Q2?"]` {
		t.Errorf("carried_open_questions %s", got)
	}
	want := `[{"answer":"A1","question":"Q1?"},{"answer":"A3","question":"Q3?"}]`
	for _, role := range ctxRoles {
		_, c := a.context(role)
		if got := toJSON(t, c["human_responses"]); got != want {
			t.Errorf("%s: human_responses %s, want the carried answers then the run's own: %s", role, got, want)
		}
	}
	short := a.record()
	short["carried"] = map[string]any{"from": "x", "patch": a.writeReport("carried-short.patch", "=== app.py\nok\n"), "answers": []any{}, "open_questions": []any{}}
	a.save(short, "carried", map[string]any{})
	_, context = a.context("analyzer")
	if c := model.Obj(context["carried_patch"]); c["truncated"] != false || c["text"] != "=== app.py\nok\n" {
		t.Errorf("a short carried patch: %v", c)
	}
	if _, red := a.context("red"); red["carried_patch"] != nil {
		t.Error("the red context carries the patch")
	}
}

func TestContextRefusesATamperedCarriedPatch(t *testing.T) {
	t.Parallel()
	a := newAct(t, actSetup{})
	ref := a.writeReport("carried-x.patch", "=== app.py\nok\n")
	run := a.record()
	run["carried"] = map[string]any{"from": "x", "patch": ref, "answers": []any{}, "open_questions": []any{}}
	a.save(run, "carried", map[string]any{})
	ref["sha256"] = strings.Repeat("0", 64)
	run = a.record()
	model.Obj(run["carried"])["patch"] = ref
	a.save(run, "carried", map[string]any{})
	a.t12(a.base("context", "--role", "analyzer", "--phase", "ready")...).refused(t, fmt.Sprintf("evidence changed: %s", "carried-x.patch"))
}
