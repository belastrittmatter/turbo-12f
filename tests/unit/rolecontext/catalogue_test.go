package rolecontext_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

func webApp(m map[string]any) {
	m["defaults_used"] = []any{"performance-html", "accessibility"}
	reqs := m["change"].(map[string]any)["capabilities"].([]any)[0].(map[string]any)["requirements"].([]any)
	reqs[1].(map[string]any)["decision"] = "accessibility"
}

func TestAWebAppConversationKeepsItsCatalogueOnLaterTurns(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, webApp)}, {args(t, turn1, webApp, withMustHaves(t, turn2Musts))}}}
	opts := f.opts("omp")
	opts.ProjectType = "web-app"
	if _, err := rolecontext.Start(h, "r-1", request, opts); err != nil {
		t.Fatal(err)
	}
	res, err := rolecontext.Answer(h, "r-1", answerText, f.opts("omp"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.specs[1].Prompt, "account-deletion |") || strings.Contains(f.specs[1].Prompt, "rss |") {
		t.Fatalf("the second turn did not read the web-app catalogue:\n%s", f.specs[1].Prompt)
	}
	g, err := rolecontext.Gate(h, "r-1")
	if err != nil || !res.Ready || g.Open || g.ProjectType != "web-app" {
		t.Fatalf("result %+v, gate %+v, %v", res, g, err)
	}
}

func TestAResumedFirstTurnStillChoosesTheKind(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, failWith: "stopped"}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err == nil {
		t.Fatal("the stopped first turn did not fail")
	}
	f.failWith = ""
	chose := set("project_type", "web-app")
	f.turns = [][]map[string]any{nil, {args(t, turn1, webApp, chose), args(t, turn1, webApp, chose)}}
	if _, err := rolecontext.Answer(h, "r-1", "", f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.specs[1].Prompt, "## Kinds of project") {
		t.Fatalf("the resumed first turn is not offered the kinds:\n%s", f.specs[1].Prompt)
	}
	if g, err := rolecontext.Gate(h, "r-1"); err != nil || g.ProjectType != "web-app" {
		t.Fatalf("gate %+v, %v", g, err)
	}
}

func TestTheFirstTurnOfANewProjectChoosesItsKind(t *testing.T) {
	h := newHome(t)
	chose := set("project_type", "web-app")
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, webApp, chose), args(t, turn1, webApp, chose)}}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.specs[0].Prompt, "## Kinds of project") {
		t.Fatalf("the first turn of a new project is not offered the kinds:\n%s", f.specs[0].Prompt)
	}
	if first := f.messages[0][0]; !strings.Contains(first, "You chose web-app") || !strings.Contains(first, "account-deletion |") {
		t.Fatalf("choosing web-app did not hand over its catalogue: %q", first)
	}
	if f.messages[0][1] != "accepted" {
		t.Fatalf("the answer with the web-app catalogue was refused: %q", f.messages[0][1])
	}
	if g, err := rolecontext.Gate(h, "r-1"); err != nil || g.ProjectType != "web-app" {
		t.Fatalf("gate %+v, %v", g, err)
	}
}

func TestTheFirstTurnListsEachKindWithTheRuleForChoosingIt(t *testing.T) {
	h := newHome(t)
	chose := set("project_type", "web-app")
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, webApp, chose), args(t, turn1, webApp, chose)}}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	prompt := f.specs[0].Prompt
	at := map[string]int{}
	for _, kind := range []string{"web-blog", "web-app", "web-3d", "freeform"} {
		i := strings.Index(prompt, "\n- "+kind+": ")
		if i < 0 {
			t.Fatalf("the first turn does not list %s with its rule:\n%s", kind, prompt)
		}
		at[kind] = i
	}
	if !(at["web-blog"] < at["web-app"] && at["web-app"] < at["web-3d"] && at["web-3d"] < at["freeform"]) {
		t.Fatalf("the kinds are not in the order their rules are tried, freeform last: %v", at)
	}
	rule := func(kind string) string {
		line := prompt[at[kind]+1:]
		line, _, _ = strings.Cut(line, "\n")
		return line
	}
	for _, word := range []string{"3D", "WebGL", "Three.js"} {
		if !strings.Contains(rule("web-3d"), word) {
			t.Errorf("the web-3d rule does not say %q: %s", word, rule("web-3d"))
		}
	}
	for _, word := range []string{"none of web-blog, web-app and web-3d", "when unsure"} {
		if !strings.Contains(rule("freeform"), word) {
			t.Errorf("the freeform rule does not say %q: %s", word, rule("freeform"))
		}
	}
}

func TestChoosingANewKindHandsOverItsCatalogue(t *testing.T) {
	for _, tc := range []struct{ kind, entry string }{{"web-3d", "frame-loop |"}, {"freeform", "libraries |"}} {
		t.Run(tc.kind, func(t *testing.T) {
			h := newHome(t)
			chose := set("project_type", tc.kind)
			f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, webApp, chose), args(t, turn1, webApp, chose)}}}
			if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
				t.Fatal(err)
			}
			if first := f.messages[0][0]; !strings.Contains(first, "You chose "+tc.kind) || !strings.Contains(first, tc.entry) || strings.Contains(first, "account-deletion |") {
				t.Fatalf("choosing %s did not hand over its catalogue: %q", tc.kind, first)
			}
			if f.messages[0][1] != "accepted" {
				t.Fatalf("the answer with the %s catalogue was refused: %q", tc.kind, f.messages[0][1])
			}
			if g, err := rolecontext.Gate(h, "r-1"); err != nil || g.ProjectType != tc.kind {
				t.Fatalf("gate %+v, %v", g, err)
			}
		})
	}
}

func TestChoosingTheKindLeavesTheTurnItsUsualRefusalsOnAgy(t *testing.T) {
	h := newHome(t)
	chose := set("project_type", "web-app")
	invented := withMustHaves(t, `{"users": {"text": "Customers", "quote": "my customers love scones"}}`)
	calls := []map[string]any{args(t, turn1, webApp, chose), args(t, turn1, webApp, chose, invented), args(t, turn1, webApp, chose, invented), args(t, turn1, webApp, chose)}
	f := &fakeHarness{t: t}
	opts := f.opts("agy")
	opts.Session = func(spec omprpc.Spec) omprpc.Outcome {
		refused := 0
		for _, a := range calls {
			if ok, msg, _ := spec.OnCall(rolecontext.ToolName, a); ok {
				return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1, Calls: []omprpc.Call{}}
			} else if refused++; refused >= spec.MaxRejections {
				return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: msg, Calls: []omprpc.Call{}}
			}
		}
		return omprpc.Outcome{Status: omprpc.StatusRejected, Calls: []omprpc.Call{}}
	}
	if _, err := rolecontext.Start(h, "r-1", request, opts); err != nil {
		t.Fatalf("a first turn that chose web-app and then had 2 refused answers, as any turn may, failed: %v", err)
	}
	if g, err := rolecontext.Gate(h, "r-1"); err != nil || g.ProjectType != "web-app" {
		t.Fatalf("gate %+v, %v", g, err)
	}
}
