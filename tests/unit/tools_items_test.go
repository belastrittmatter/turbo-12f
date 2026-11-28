package unit

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/tools"
)

func toolsParseItems(t *testing.T, items any, tool string) (string, toolsObj, error) {
	t.Helper()
	if tool == "test_list_ready" {
		return tools.Parse(toolsCall(tool, toolsObj{"items": items, "gaps": []any{}, "directives": []any{}}), "analyzer")
	}
	return tools.Parse(toolsCall(tool, toolsRedArgs(toolsObj{"add_items": items})), "red")
}

func toolsItemProblems(t *testing.T, items any, tool string) string {
	t.Helper()
	_, _, err := toolsParseItems(t, items, tool)
	if err == nil {
		t.Fatalf("items %v were accepted, want a refusal", items)
	}
	return err.Error()
}

func TestToolsItemsOfEveryKindValueAreAccepted(t *testing.T) {
	t.Parallel()
	if want := []string{"behavior", "example", "edge", "error"}; !slices.Equal(tools.ItemKinds, want) {
		t.Errorf("ItemKinds = %v, want %v", tools.ItemKinds, want)
	}
	for _, kind := range tools.ItemKinds {
		if _, _, err := toolsParseItems(t, []any{toolsItemWith(toolsObj{"kind": kind})}, "test_list_ready"); err != nil {
			t.Errorf("kind %s: %v", kind, err)
		}
	}
	for _, items := range [][]any{
		{toolsItemWith(toolsObj{"needed": "", "criteria": []any{}})}, {},
	} {
		if _, _, err := toolsParseItems(t, items, "test_list_ready"); err != nil {
			t.Errorf("items %v: %v", items, err)
		}
	}
}

func TestToolsItemsEnumIsEnforcedOnEveryItem(t *testing.T) {
	t.Parallel()
	message := toolsItemProblems(t, []any{toolsItem(), toolsItemWith(toolsObj{"kind": "smoke"})}, "test_list_ready")
	toolsWant(t, message, "items[1].kind must be one of")
	if strings.Contains(message, "items[0]") {
		t.Errorf("message %q names the good item", message)
	}
}

func TestToolsItemsEveryRequiredFieldIsNamedWhenMissing(t *testing.T) {
	t.Parallel()
	if len(tools.ItemFields) == 0 || tools.ItemFields[len(tools.ItemFields)-1] != "tier" {
		t.Fatalf("ItemFields = %v, want tier last", tools.ItemFields)
	}
	for _, field := range tools.ItemFields {
		message := toolsItemProblems(t, []any{toolsItemWithout(field)}, "test_list_ready")
		toolsWant(t, message, "items[0] is missing '"+field+"'")
	}
}

func TestToolsItemsMissingTierIsNamed(t *testing.T) {
	t.Parallel()
	message := toolsItemProblems(t, []any{toolsItemWithout("tier")}, "test_list_ready")
	if message != "invalid 'test_list_ready' call: items[0] is missing 'tier'" {
		t.Errorf("message = %q", message)
	}
	toolsWant(t, toolsItemProblems(t, []any{toolsItemWithout("tier")}, "red_test_ready"), "add_items[0] is missing 'tier'")
}

func TestToolsItemsBadTierIsRefused(t *testing.T) {
	t.Parallel()
	if want := []string{"unit", "e2e"}; !slices.Equal(tools.Tiers, want) {
		t.Errorf("Tiers = %v, want %v", tools.Tiers, want)
	}
	for _, tier := range []any{"smoke", "", "Unit", 1, nil} {
		message := toolsItemProblems(t, []any{toolsItemWith(toolsObj{"tier": tier})}, "test_list_ready")
		toolsWant(t, message, "items[0].tier must be one of ['unit', 'e2e']")
	}
	toolsWant(t, toolsItemProblems(t, []any{toolsItemWith(toolsObj{"tier": "smoke"})}, "red_test_ready"),
		"add_items[0].tier must be one of ['unit', 'e2e']")
	for _, tier := range tools.Tiers {
		if _, _, err := toolsParseItems(t, []any{toolsItemWith(toolsObj{"tier": tier})}, "test_list_ready"); err != nil {
			t.Errorf("tier %s: %v", tier, err)
		}
	}
}

func TestToolsItemsUnexpectedFieldIsRefused(t *testing.T) {
	t.Parallel()
	toolsWant(t, toolsItemProblems(t, []any{toolsItemWith(toolsObj{"id": "T9"})}, "test_list_ready"),
		"items[0] has unexpected 'id'")
}

func TestToolsItemsFieldShapesAreChecked(t *testing.T) {
	t.Parallel()
	for _, bad := range []toolsObj{
		{"text": ""}, {"text": "  "}, {"source": ""}, {"needed": nil}, {"criteria": "0"},
		{"criteria": []any{"0"}}, {"criteria": []any{true}}, {"criteria": []any{1.5}},
	} {
		toolsWant(t, toolsItemProblems(t, []any{toolsItemWith(bad)}, "test_list_ready"), "items[0]")
	}
}

func TestToolsItemsNotAnObjectOrNotAListIsRefused(t *testing.T) {
	t.Parallel()
	toolsWant(t, toolsItemProblems(t, []any{"greets"}, "test_list_ready"), "items[0] must be an object")
	toolsWant(t, toolsItemProblems(t, toolsObj{"text": "x"}, "test_list_ready"), "list of test items")
}

func TestToolsItemsRedAddItemsAreValidatedTheSameWay(t *testing.T) {
	t.Parallel()
	toolsWant(t, toolsItemProblems(t, []any{toolsItemWith(toolsObj{"kind": "smoke"})}, "red_test_ready"),
		"add_items[0].kind must be one of")
}

func TestToolsItemsEveryBadItemIsReportedAtOnce(t *testing.T) {
	t.Parallel()
	message := toolsItemProblems(t, []any{toolsItemWith(toolsObj{"kind": "x"}), toolsItemWith(toolsObj{"text": ""})}, "test_list_ready")
	toolsWant(t, message, "items[0].kind", "items[1].text")
}
