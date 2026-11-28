package unit

import (
	"maps"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/tools"
)

func toolsUnit() toolsObj {
	return toolsObj{"id": "U1", "owns": []any{"src/a.py"}, "tests": []any{"tests/test_a.py"}, "after": []any{}, "needed": ""}
}

func toolsUnitWith(over toolsObj) toolsObj {
	unit := toolsUnit()
	maps.Copy(unit, over)
	return unit
}

func toolsParseUnits(units any) (string, toolsObj, error) {
	args := toolsObj{"items": []any{toolsItemWith(toolsObj{"unit": "U1"})}, "gaps": []any{}, "directives": []any{}}
	if units != nil {
		args["units"] = units
	}
	return tools.Parse(toolsCall("test_list_ready", args), "analyzer")
}

func toolsUnitProblems(t *testing.T, units any) string {
	t.Helper()
	_, _, err := toolsParseUnits(units)
	if err == nil {
		t.Fatalf("units %v were accepted, want a refusal", units)
	}
	return err.Error()
}

func TestToolsUnitsAreOptionalAndSoIsAnItemsUnit(t *testing.T) {
	t.Parallel()
	toolsMustParse(t, toolsCall("test_list_ready", toolsObj{"items": []any{toolsItem()}, "gaps": []any{}, "directives": []any{}}), "analyzer")
	_, args, err := toolsParseUnits([]any{toolsUnit(), toolsUnitWith(toolsObj{"id": "U2", "needed": "own module"})})
	if err != nil {
		t.Fatal(err)
	}
	units := args["units"].([]any)
	if len(units) != 2 || units[0].(toolsObj)["id"] != "U1" || units[1].(toolsObj)["id"] != "U2" {
		t.Errorf("units = %v, want U1 and U2", units)
	}
	if got := args["items"].([]any)[0].(toolsObj)["unit"]; got != "U1" {
		t.Errorf("item unit = %v, want U1", got)
	}
}

func TestToolsUnitHasExactlyItsFields(t *testing.T) {
	t.Parallel()
	for _, field := range tools.UnitFields {
		unit := toolsUnit()
		delete(unit, field)
		toolsWant(t, toolsUnitProblems(t, []any{unit}), "units[0] is missing '"+field+"'")
	}
	toolsWant(t, toolsUnitProblems(t, []any{toolsUnitWith(toolsObj{"glob": "*"})}), "units[0] has unexpected 'glob'")
}

func TestToolsUnitFieldShapesAreChecked(t *testing.T) {
	t.Parallel()
	for _, bad := range []toolsObj{{"id": ""}, {"owns": "a.py"}, {"tests": []any{1}}, {"after": nil}, {"needed": 3}} {
		toolsWant(t, toolsUnitProblems(t, []any{toolsUnitWith(bad)}), "units[0]")
	}
	toolsWant(t, toolsUnitProblems(t, toolsObj{"id": "U1"}), "must be a list of units")
}

func TestToolsUnitRedMayNotNameAUnitInItsAddedItems(t *testing.T) {
	t.Parallel()
	message := toolsParseError(t, toolsCall("red_test_ready",
		toolsRedArgs(toolsObj{"add_items": []any{toolsItemWith(toolsObj{"unit": "U1"})}})), "red")
	toolsWant(t, message, "add_items[0] has unexpected 'unit'")
}
