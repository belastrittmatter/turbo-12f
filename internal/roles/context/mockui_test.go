package rolecontext

import (
	"fmt"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/schema"
)

func layoutSpec(layout string) *MockUISpec {
	return &MockUISpec{
		Template: TemplateDashboard, Mood: "calm", Font: "sans", Brand: "Planner",
		Theme:   MockTheme{Background: "#ffffff", Surface: "#f8fafc", Text: "#111827", Muted: "#4b5563", Primary: "#4f46e5", Secondary: "#0f172a", Accent: "#4f46e5"},
		Screens: []MockScreen{{ID: "today", Name: "Today", Headline: "Today", Layout: layout}},
	}
}

func TestAScreenNamesOneOfTheLayoutsOrNone(t *testing.T) {
	for _, l := range append([]string{""}, MockLayouts...) {
		if err := checkMockUI(layoutSpec(l)); err != nil {
			t.Errorf("layout %q refused: %v", l, err)
		}
	}
	err := checkMockUI(layoutSpec("carousel"))
	if err == nil || !strings.Contains(err.Error(), "screens[0].layout") {
		t.Fatalf("an unknown layout was accepted: %v", err)
	}
}

func TestTheSchemaOffersTheLayoutsToTheFactory(t *testing.T) {
	screen := mockUISchema["properties"].(map[string]any)["screens"].(schema.S)["items"].(schema.S)["properties"].(map[string]any)["layout"].(schema.S)
	if fmt.Sprint(screen["enum"]) != fmt.Sprint(MockLayouts) {
		t.Fatalf("layout enum %v", screen["enum"])
	}
}

func validTurnArgs(withMock bool) map[string]any {
	args := map[string]any{
		"message":       "Updated the preview layout and colors.",
		"must_haves":    map[string]any{},
		"questions":     []any{},
		"defaults_used": []any{},
		"change": map[string]any{
			"id":      "planner-v1",
			"title":   "Planner",
			"project": "planner",
			"why":     "Track daily tasks in one calm view.",
			"capabilities": []any{
				map[string]any{
					"name":  "today-board",
					"story": "As a user, I want a today view, so that I can plan my day.",
					"type":  "feature",
					"requirements": []any{
						map[string]any{
							"id":       "PLN-REQ-001",
							"title":    "Show today tasks",
							"text":     "The app SHALL display today's tasks in a single list.",
							"priority": "must",
							"source":   "said",
							"turn":     1,
							"scenarios": []any{
								map[string]any{
									"id":    "PLN-SC-001",
									"name":  "Open today view",
									"given": []any{"The user opens the app"},
									"when":  []any{"The Today screen loads"},
									"then":  []any{"Today's tasks appear in order"},
								},
								map[string]any{
									"id":    "PLN-SC-002",
									"name":  "Empty task error",
									"given": []any{"The user is on the Today screen"},
									"when":  []any{"The user submits an empty task title"},
									"then":  []any{"An inline message asks for a task title"},
									"error": true,
								},
							},
						},
					},
				},
				map[string]any{
					"name":  "quality",
					"story": "As a user, I want the planner to load quickly and stay readable, so that I can use it daily.",
					"type":  "feature",
					"requirements": []any{
						map[string]any{
							"id":       "PLN-REQ-002",
							"title":    "Readable text contrast",
							"text":     "The app SHALL keep text contrast at least 4.5:1 on every screen.",
							"priority": "must",
							"source":   "said",
							"turn":     1,
							"scenarios": []any{
								map[string]any{
									"id":    "PLN-SC-003",
									"name":  "Check contrast on Today screen",
									"given": []any{"The user opens the Today screen"},
									"when":  []any{"The screen renders"},
									"then":  []any{"Body text meets 4.5:1 contrast"},
								},
							},
						},
					},
				},
			},
			"glossary": []any{
				map[string]any{"term": "Today", "meaning": "The main task screen.", "screen": "today"},
			},
		},
	}
	if withMock {
		args["mock_ui"] = map[string]any{
			"template": TemplateDashboard,
			"mood":     "calm",
			"font":     "sans",
			"brand":    "Planner",
			"theme": map[string]any{
				"background": "#0f172a",
				"surface":    "#1e293b",
				"text":       "#f8fafc",
				"muted":      "#94a3b8",
				"primary":    "#38bdf8",
				"secondary":  "#1e293b",
				"accent":     "#38bdf8",
			},
			"screens": []any{
				map[string]any{
					"id":       "today",
					"name":     "Today",
					"headline": "Today",
					"layout":   "board",
				},
			},
		}
	}
	return args
}

func TestCheckRequiresFreshMockUIOnWholeMockAndVisualEdits(t *testing.T) {
	st := &state{
		Turns:   2,
		MockRev: 1,
		MockUI:  layoutSpec("list"),
		Messages: []message{
			{From: "person", Turn: 1, Text: "build a calm planner app"},
		},
	}
	cat := loadedCatalogue{}
	words := "build a calm planner app; switch to dark mode"

	// Explicit redraw request from CommentsPanel must require mock_ui regardless of message text.
	panelReason := mockRedrawReason(st, "make it feel friendlier", 0, 0, true, false)
	if panelReason == "" {
		t.Fatal("expected redraw reason for explicit mock preview panel request")
	}
	if _, err := check(cat, turnCheckInput{State: st, Words: words, Request: "planner", RedrawReason: panelReason}, validTurnArgs(false)); err == nil || !strings.Contains(err.Error(), "mock_ui") {
		t.Fatalf("expected missing mock_ui rejection on whole-mock change, got %v", err)
	}

	// Genuine visual/layout chat edits without pins must require mock_ui.
	for _, edit := range []string{
		"Make it more minimal",
		"Switch to blue tones",
		"Make the header darker",
		"Use bigger text on the hero",
		"Redraw the preview in dark mode",
	} {
		reason := mockRedrawReason(st, edit, 0, 0, false, false)
		if reason == "" {
			t.Fatalf("expected visual edit %q to require mock_ui redraw", edit)
		}
	}

	// Reference image attachment must require mock_ui when a MockUI exists, but not before one exists.
	if reason := mockRedrawReason(st, "Use this as inspiration", 1, 0, false, false); !strings.Contains(reason, "reference image") {
		t.Fatalf("expected reference image redraw reason, got %q", reason)
	}
	if reason := mockRedrawReason(&state{Turns: 1}, "Use dark mode", 1, 0, false, false); reason != "" {
		t.Fatalf("must not require redraw when no MockUI exists yet, got %q", reason)
	}

	// Non-visual business requirements must NOT trigger false-positive redraws.
	for _, nonVisual := range []string{
		"yes, looks good",
		"support credit card payments",
		"send emails in a background job",
		"export CSV columns with headers",
		"cross-border transfers rounded to 2 decimals",
	} {
		if reason := mockRedrawReason(st, nonVisual, 0, 0, false, false); reason != "" {
			t.Fatalf("unexpected false-positive redraw for %q: %q", nonVisual, reason)
		}
	}

	// Already-approved mock should not force heuristic redraws on casual adjectives, only explicit mock requests.
	if reason := mockRedrawReason(st, "make it more minimal", 0, 0, false, true); reason != "" {
		t.Fatalf("approved mock should ignore heuristic visual edit, got %q", reason)
	}
	if reason := mockRedrawReason(st, "redraw the mock", 0, 0, false, true); reason == "" {
		t.Fatal("approved mock should still allow explicit mock redraw")
	}

	// PendingMockRedraw tracks request -> addressed lifecycle.
	events := []record.Event{
		{Type: EvMockRedraw},
	}
	if !PendingMockRedraw(events) {
		t.Fatal("expected PendingMockRedraw true after EvMockRedraw")
	}
	events = append(events, record.Event{Type: EvMockAddressed})
	if PendingMockRedraw(events) {
		t.Fatal("expected PendingMockRedraw false after EvMockAddressed")
	}

	// Main path: providing a fresh mock_ui passes check and returns the new MockUI.
	m, err := check(cat, turnCheckInput{State: st, Words: words, Request: "planner", RedrawReason: panelReason}, validTurnArgs(true))
	if err != nil {
		t.Fatalf("expected valid mock_ui edit to pass, got %v", err)
	}
	if m.MockUI == nil || m.MockUI.Theme.Background != "#0f172a" {
		t.Fatalf("unexpected merged MockUI: %+v", m.MockUI)
	}
	if prompt := mockPrompt(st.MockUI, nil, true); !strings.Contains(prompt, "Send an updated `mock_ui`") {
		t.Fatalf("mockPrompt should instruct redraw when redrawNeeded is true:\n%s", prompt)
	}
}
