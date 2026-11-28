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
	opts.ProductType = "web-app"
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
	if err != nil || !res.Ready || g.Open || g.ProductType != "web-app" {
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
	chose := set("product_type", "web-app")
	f.turns = [][]map[string]any{nil, {args(t, turn1, webApp, chose), args(t, turn1, webApp, chose)}}
	if _, err := rolecontext.Answer(h, "r-1", "", f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.specs[1].Prompt, "## Kinds of product") {
		t.Fatalf("the resumed first turn is not offered the kinds:\n%s", f.specs[1].Prompt)
	}
	if g, err := rolecontext.Gate(h, "r-1"); err != nil || g.ProductType != "web-app" {
		t.Fatalf("gate %+v, %v", g, err)
	}
}

func TestTheFirstTurnOfANewProductChoosesItsKind(t *testing.T) {
	h := newHome(t)
	chose := set("product_type", "web-app")
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, webApp, chose), args(t, turn1, webApp, chose)}}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.specs[0].Prompt, "## Kinds of product") {
		t.Fatalf("the first turn of a new product is not offered the kinds:\n%s", f.specs[0].Prompt)
	}
	if first := f.messages[0][0]; !strings.Contains(first, "You chose web-app") || !strings.Contains(first, "account-deletion |") {
		t.Fatalf("choosing web-app did not hand over its catalogue: %q", first)
	}
	if f.messages[0][1] != "accepted" {
		t.Fatalf("the answer with the web-app catalogue was refused: %q", f.messages[0][1])
	}
	if g, err := rolecontext.Gate(h, "r-1"); err != nil || g.ProductType != "web-app" {
		t.Fatalf("gate %+v, %v", g, err)
	}
}

func TestChoosingTheKindLeavesTheTurnItsUsualRefusalsOnAgy(t *testing.T) {
	h := newHome(t)
	chose := set("product_type", "web-app")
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
	if g, err := rolecontext.Gate(h, "r-1"); err != nil || g.ProductType != "web-app" {
		t.Fatalf("gate %+v, %v", g, err)
	}
}
