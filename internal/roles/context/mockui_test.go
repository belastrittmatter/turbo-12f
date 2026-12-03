package rolecontext

import (
	"fmt"
	"strings"
	"testing"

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
	words := "build a calm planner app; Update the mock UI: switch to dark mode with a two-column layout"

	// Failure case: omitting mock_ui on a whole-mock edit must be rejected.
	_, err := check(cat, st, words, "planner", nil, "", "Update the mock UI: switch to dark mode", 0, 0, validTurnArgs(false))
	if err == nil || !strings.Contains(err.Error(), "mock_ui") {
		t.Fatalf("expected missing mock_ui rejection on whole-mock change, got %v", err)
	}

	// Failure case: omitting mock_ui on a visual chat turn (without pins) must be rejected.
	_, err = check(cat, st, words, "planner", nil, "", "Make the header darker and use a two-column grid", 0, 0, validTurnArgs(false))
	if err == nil || !strings.Contains(err.Error(), "mock_ui") {
		t.Fatalf("expected missing mock_ui rejection on visual edit, got %v", err)
	}

	// Failure case: omitting mock_ui when a reference image is attached must be rejected.
	_, err = check(cat, st, words, "planner", nil, "", "Use this as inspiration", 1, 0, validTurnArgs(false))
	if err == nil || !strings.Contains(err.Error(), "reference image") {
		t.Fatalf("expected missing mock_ui rejection when reference image attached, got %v", err)
	}

	// Main path: providing a fresh mock_ui passes check and returns the new MockUI.
	m, err := check(cat, st, words, "planner", nil, "", "Update the mock UI: switch to dark mode", 0, 0, validTurnArgs(true))
	if err != nil {
		t.Fatalf("expected valid mock_ui edit to pass, got %v", err)
	}
	if m.MockUI == nil || m.MockUI.Theme.Background != "#0f172a" {
		t.Fatalf("unexpected merged MockUI: %+v", m.MockUI)
	}

	// Non-visual reply should not force a mock_ui redraw.
	if reason := mockRedrawReason(st, "yes, looks good", 0, 0); reason != "" {
		t.Fatalf("unexpected redraw requirement for non-visual reply: %q", reason)
	}
	if prompt := mockPrompt(st.MockUI, nil, true); !strings.Contains(prompt, "Send an updated `mock_ui`") {
		t.Fatalf("mockPrompt should instruct redraw when redrawNeeded is true:\n%s", prompt)
	}
}
