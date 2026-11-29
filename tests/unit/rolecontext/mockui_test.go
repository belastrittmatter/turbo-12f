package rolecontext_test

import (
	"strings"
	"testing"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

func countdownMock(headline string, edits ...func(map[string]any)) map[string]any {
	m := map[string]any{
		"template": "countdown", "mood": "festive", "font": "display", "brand": "Midnight 2027",
		"theme": map[string]any{
			"background": "#12062b", "surface": "#24104d", "text": "#fff7e0", "muted": "#c9b8ff",
			"primary": "#7c3aed", "secondary": "#ec4899", "accent": "#fbbf24",
		},
		"screens": []any{map[string]any{
			"id": "home", "name": "Countdown", "eyebrow": "Happy New Year", "headline": headline,
			"tagline": "Count down with us to midnight.", "cta": "Join the party", "target": "2027-01-01T00:00:00",
			"items": []any{map[string]any{"title": "Fireworks", "text": "Over the harbour at midnight", "meta": "00:00", "emoji": "🎆"}},
		}},
	}
	for _, e := range edits {
		e(m)
	}
	return m
}

func pin(note string) rolecontext.MockComment {
	return rolecontext.MockComment{
		Screen: "home", Device: "mobile", Selector: "body > main:nth-of-type(1) > section:nth-of-type(1) > h1:nth-of-type(1)",
		Label: "Welcome 2027", X: 0.25, Y: 0.5, PageX: 0.2, PageY: 0.1, ViewW: 390, ViewH: 1200, Note: note, By: "rosa@example.com",
	}
}

func TestTheFactoryPicksAMockTemplateAndKeepsIt(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, set("mock_ui", countdownMock("Welcome 2027")))}}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	c, err := rolecontext.View(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	if c.MockUI == nil || c.MockUI.Template != rolecontext.TemplateCountdown || c.MockUI.Mood != "festive" || c.MockRev != 1 {
		t.Fatalf("mock %+v rev %d", c.MockUI, c.MockRev)
	}
	if c.MockUI.Screens[0].Headline != "Welcome 2027" || c.MockUI.Screens[0].Items[0].Emoji != "🎆" {
		t.Fatalf("screen %+v", c.MockUI.Screens[0])
	}
}

func TestAMockThatCannotBeReadOrIsMadeUpIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		edit func(map[string]any)
		want string
	}{
		"low contrast":     {func(m map[string]any) { m["theme"].(map[string]any)["text"] = "#2a1060" }, "contrast"},
		"unknown template": {set("template", "spreadsheet"), "template"},
		"bad date":         {func(m map[string]any) { m["screens"].([]any)[0].(map[string]any)["target"] = "next friday" }, "target"},
		"bad color":        {func(m map[string]any) { m["theme"].(map[string]any)["primary"] = "purple" }, "primary"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHome(t)
			f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, set("mock_ui", countdownMock("Welcome 2027", tc.edit)))}}}
			if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err == nil {
				t.Fatal("the draft was accepted")
			}
			if len(f.messages) == 0 || !strings.Contains(strings.ToLower(strings.Join(f.messages[0], "\n")), tc.want) {
				t.Fatalf("refusal %v lacks %q", f.messages, tc.want)
			}
		})
	}
}

func TestPinnedCommentsReachTheNextTurnAndTheFactoryMustRedrawTheMock(t *testing.T) {
	h := newHome(t)
	redrawn := countdownMock("Welcome 2027, with fireworks", set("mood", "dark"))
	f := &fakeHarness{t: t, turns: [][]map[string]any{
		{args(t, turn1, set("mock_ui", countdownMock("Welcome 2027")))},
		{completeDraft(t), completeDraft(t, set("mock_ui", redrawn))},
	}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}

	first, err := rolecontext.AddMockComment(h, "r-1", pin("Make this title bigger and gold"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := rolecontext.AddMockComment(h, "r-1", pin("Add a party hat"))
	if err != nil {
		t.Fatal(err)
	}
	if first.N != 1 || second.N != 2 || first.ID == second.ID {
		t.Fatalf("pins %+v %+v", first, second)
	}
	if err := rolecontext.DeleteMockComment(h, "r-1", second.ID); err != nil {
		t.Fatal(err)
	}
	third, err := rolecontext.AddMockComment(h, "r-1", pin("Use the confetti colors"))
	if err != nil || third.N != 3 {
		t.Fatalf("a deleted pin number is reused: %+v %v", third, err)
	}
	if err := rolecontext.ResolveMockComment(h, "r-1", third.ID, true); err != nil {
		t.Fatal(err)
	}
	fourth, err := rolecontext.AddMockComment(h, "r-1", pin("Say 2027 not 2026"))
	if err != nil {
		t.Fatal(err)
	}

	if n := len(f.specs); n != 1 {
		t.Fatalf("%d sessions before the comments were sent", n)
	}
	sent, err := rolecontext.SubmitMockComments(h, "r-1", "rosa@example.com")
	if err != nil || len(sent) != 2 {
		t.Fatalf("sent %+v %v", sent, err)
	}
	if _, err := rolecontext.SubmitMockComments(h, "r-1", "rosa@example.com"); err == nil {
		t.Fatal("the same comments were sent twice")
	}

	if _, err := rolecontext.Answer(h, "r-1", answerText, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	prompt := f.specs[1].Prompt
	for _, want := range []string{
		"## Change requests the person pinned on the mock UI",
		"Pin 1 on screen \"home\" (mobile, 390 px wide)", "Make this title bigger and gold",
		"Pin 4", fourth.Note, "h1:nth-of-type(1)", `showing "Welcome 2027"`,
		"## Your earlier mock UI", "Midnight 2027",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the turn's prompt lacks %q:\n%s", want, prompt)
		}
	}
	for _, not := range []string{"Add a party hat", "Use the confetti colors"} {
		if strings.Contains(prompt, not) {
			t.Errorf("the prompt carries %q, a comment that was deleted or resolved", not)
		}
	}
	if len(f.messages[1]) != 2 || !strings.Contains(f.messages[1][0], "pinned 2 change requests") {
		t.Fatalf("a draft that ignored the pins was accepted: %v", f.messages[1])
	}

	c, err := rolecontext.View(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	if c.MockUI.Mood != "dark" || c.MockUI.Screens[0].Headline != "Welcome 2027, with fireworks" || c.MockRev != 2 {
		t.Fatalf("the redrawn mock was not kept: %+v rev %d", c.MockUI, c.MockRev)
	}
	all, err := rolecontext.MockComments(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rolecontext.PendingMockComments(all)) != 0 {
		t.Fatalf("comments still waiting after the turn: %+v", rolecontext.PendingMockComments(all))
	}
	var got []rolecontext.MockComment
	for _, c := range all {
		if c.Addressed != 0 {
			got = append(got, c)
		}
	}
	if len(got) != 2 || got[0].Addressed != 2 || got[0].N != 1 || got[1].N != 4 {
		t.Fatalf("addressed comments %+v", got)
	}
	if types := eventTypes(t, h, "r-1"); count(types, rolecontext.EvMockSubmitted) != 1 || count(types, rolecontext.EvMockAddressed) != 1 {
		t.Fatalf("events %v", types)
	}
}

func TestACommentNeedsAPlaceAndWords(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*rolecontext.MockComment){
		"no words":    func(c *rolecontext.MockComment) { c.Note = "  " },
		"no device":   func(c *rolecontext.MockComment) { c.Device = "watch" },
		"no spot":     func(c *rolecontext.MockComment) { c.Selector = "" },
		"script spot": func(c *rolecontext.MockComment) { c.Selector = "x`; rm -rf /" },
		"no size":     func(c *rolecontext.MockComment) { c.ViewW = 0 },
	} {
		c := pin("Bigger")
		edit(&c)
		if _, err := rolecontext.AddMockComment(h, "r-1", c); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := rolecontext.ResolveMockComment(h, "r-1", "mc-nope", true); err == nil {
		t.Error("resolved a comment that does not exist")
	}
}
