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
