package unit

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/tools"
)

type toolsObj = map[string]any

func toolsCall(tool string, args toolsObj) string {
	data, _ := json.Marshal(toolsObj{"tool": tool, "args": args})
	return string(data)
}

func toolsItem() toolsObj {
	return toolsObj{"text": "greets by name", "kind": "behavior", "source": "AC 1", "needed": "a greet()",
		"criteria": []any{0}, "tier": "unit"}
}

func toolsItemWith(over toolsObj) toolsObj {
	item := toolsItem()
	maps.Copy(item, over)
	return item
}

func toolsItemWithout(field string) toolsObj {
	item := toolsItem()
	delete(item, field)
	return item
}

func toolsRedArgs(over toolsObj) toolsObj {
	args := toolsObj{"item_id": "T1", "test_file": "t.py", "test_name": "n", "last_assertion_line": 3,
		"defeats": "d", "add_items": []any{}}
	maps.Copy(args, over)
	return args
}

func toolsParseError(t *testing.T, text, kind string) string {
	t.Helper()
	_, _, err := tools.Parse(text, kind)
	if err == nil {
		t.Fatalf("Parse(%s, %s) = nil error, want a refusal", text, kind)
	}
	return err.Error()
}

func toolsMustParse(t *testing.T, text, kind string) (string, toolsObj) {
	t.Helper()
	tool, args, err := tools.Parse(text, kind)
	if err != nil {
		t.Fatalf("Parse(%s, %s): %v", text, kind, err)
	}
	return tool, args
}

func toolsWant(t *testing.T, message string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(message, part) {
			t.Errorf("message %q does not contain %q", message, part)
		}
	}
}

func TestToolsRegistryKindsAndTheirTools(t *testing.T) {
	t.Parallel()
	if want := []string{"analyzer", "red", "green", "refactor", "review", "verifier", "engineer"}; !reflect.DeepEqual(tools.Kinds, want) {
		t.Errorf("Kinds = %v, want %v", tools.Kinds, want)
	}
	want := map[string][]string{
		"analyzer": {"escalate", "test_list_ready"},
		"red":      {"escalate", "mutant_equivalent", "no_cheat_left", "red_test_ready"},
		"green":    {"escalate", "green_ready"},
		"refactor": {"escalate", "refactor_done"},
		"review":   {"escalate", "review"},
		"verifier": {"escalate", "verification_done"},
		"engineer": {"engineer_done", "escalate", "mutant_equivalent"},
	}
	for kind, names := range want {
		if got := tools.ToolNames(kind); !reflect.DeepEqual(got, names) {
			t.Errorf("ToolNames(%s) = %v, want %v", kind, got, names)
		}
	}
	for _, kind := range tools.Kinds {
		for _, gone := range []string{"implementation_ready", "qa_report"} {
			if slices.Contains(tools.ToolNames(kind), gone) {
				t.Errorf("%s still has %s", kind, gone)
			}
		}
	}
}

func TestToolsRegistryToolOfAnotherKindIsRefused(t *testing.T) {
	t.Parallel()
	message := toolsParseError(t, toolsCall("green_ready", toolsObj{"summary": "x"}), "red")
	toolsWant(t, message, "not allowed for a red role",
		"tool 'green_ready' is not allowed for a red role; it may call ['escalate', 'mutant_equivalent', 'no_cheat_left', 'red_test_ready']")
}

func TestToolsRegistryCallOfEveryKindParses(t *testing.T) {
	t.Parallel()
	calls := map[string]string{
		"analyzer": toolsCall("test_list_ready", toolsObj{"items": []any{toolsItem()}, "gaps": []any{}, "directives": []any{"split it"}}),
		"red": toolsCall("red_test_ready", toolsObj{"item_id": "T1", "test_file": "tests/a_test.go",
			"test_name": "TestA", "last_assertion_line": 12, "defeats": "a constant",
			"add_items": []any{toolsItem()}}),
		"green":    toolsCall("green_ready", toolsObj{"summary": "done"}),
		"refactor": toolsCall("refactor_done", toolsObj{"summary": "renamed", "changed": true}),
		"review":   toolsCall("review", toolsObj{"verdict": "merge-ready", "findings": []any{}, "verification": "ran"}),
	}
	for kind, text := range calls {
		tool, args := toolsMustParse(t, text, kind)
		var decoded any
		if err := store.Decode([]byte(text), &decoded); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(decoded, toolsObj{"tool": tool, "args": args}) {
			t.Errorf("%s: parsed call %v %v is not the text %s", kind, tool, args, text)
		}
	}
	if tool, _ := toolsMustParse(t, toolsCall("no_cheat_left", toolsObj{"reason": "all covered"}), "red"); tool != "no_cheat_left" {
		t.Errorf("tool = %s, want no_cheat_left", tool)
	}
	if tool, _ := toolsMustParse(t, toolsCall("escalate", toolsObj{"question": "which?"}), "refactor"); tool != "escalate" {
		t.Errorf("tool = %s, want escalate", tool)
	}
}

func TestToolsRegistryScalarShapesAreChecked(t *testing.T) {
	t.Parallel()
	bad := []toolsObj{
		{"last_assertion_line": "3"}, {"last_assertion_line": true}, {"last_assertion_line": 3.5},
		{"item_id": ""}, {"add_items": nil},
	}
	for _, over := range bad {
		toolsParseError(t, toolsCall("red_test_ready", toolsRedArgs(over)), "red")
	}
	for _, changed := range []any{1, "true", nil} {
		toolsParseError(t, toolsCall("refactor_done", toolsObj{"summary": "x", "changed": changed}), "refactor")
	}
	toolsMustParse(t, toolsCall("refactor_done", toolsObj{"summary": "x", "changed": false}), "refactor")
}

// An integration test name is appended to the tier command, so a name that is a flag, or holds
// whitespace or a control character, is refused.
func TestToolsRegistryTestNameIsNotAFlagAndHasNoWhitespace(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"--collect-only", "-x", "TestA TestB", "Test\tA", "TestA\n", "Test\x00A", " TestA", ""} {
		message := toolsParseError(t, toolsCall("red_test_ready", toolsRedArgs(toolsObj{"test_name": name})), "red")
		toolsWant(t, message, "test_name must be a string")
	}
	for _, name := range []string{"TestA", "test_a", "tests.test_greet.TestGreet.test_named", "TestA/sub_case", "a-b"} {
		toolsMustParse(t, toolsCall("red_test_ready", toolsRedArgs(toolsObj{"test_name": name})), "red")
	}
}

func TestToolsRegistryAnIntegerIsAJSONIntegerLiteral(t *testing.T) {
	t.Parallel()
	for _, literal := range []string{"3.0", "1e2", "true", "null", `"3"`} {
		text := `{"tool":"red_test_ready","args":{"item_id":"T1","test_file":"t.py","test_name":"n",` +
			`"last_assertion_line":` + literal + `,"defeats":"d","add_items":[]}}`
		toolsWant(t, toolsParseError(t, text, "red"), "last_assertion_line must be an integer")
	}
	for _, literal := range []string{"3", "-1", "123456789012345678901234567890"} {
		text := `{"tool":"red_test_ready","args":{"item_id":"T1","test_file":"t.py","test_name":"n",` +
			`"last_assertion_line":` + literal + `,"defeats":"d","add_items":[]}}`
		toolsMustParse(t, text, "red")
	}
}

func TestToolsRegistryMissingOrUnexpectedArgIsListed(t *testing.T) {
	t.Parallel()
	message := toolsParseError(t, toolsCall("test_list_ready", toolsObj{"items": []any{}, "extra": 1}), "analyzer")
	toolsWant(t, message, "missing arg 'gaps'", "missing arg 'directives'", "unexpected arg 'extra'",
		"invalid 'test_list_ready' call: ")
	if strings.Contains(message, "missing arg 'units'") {
		t.Errorf("units is optional, but %q names it", message)
	}
}

func TestToolsRegistryOutputThatIsNotACallIsRefused(t *testing.T) {
	t.Parallel()
	toolsWant(t, toolsParseError(t, "not json", "green"), "worker output is not valid JSON: ")
	toolsWant(t, toolsParseError(t, "", "green"), "worker output is not valid JSON: ")
	toolsWant(t, toolsParseError(t, toolsCall("green_ready", toolsObj{"summary": "x"})+" trailing", "green"),
		"worker output is not valid JSON: ")
	exact := `worker output must be exactly {"tool": ..., "args": {...}}`
	for _, text := range []string{
		`[]`, `null`, `"green_ready"`, `{}`, `{"tool":"green_ready"}`, `{"args":{}}`,
		`{"tool":"green_ready","args":{"summary":"x"},"extra":1}`,
		`{"tool":1,"args":{}}`, `{"tool":"green_ready","args":[]}`, `{"tool":"green_ready","args":null}`,
	} {
		if message := toolsParseError(t, text, "green"); message != exact {
			t.Errorf("Parse(%s) = %q, want %q", text, message, exact)
		}
	}
}

func TestToolsRegistryUnknownToolListsTheTools(t *testing.T) {
	t.Parallel()
	message := toolsParseError(t, toolsCall("implementation_ready", toolsObj{}), "green")
	want := "unknown tool 'implementation_ready'; tools are ['engineer_done', 'escalate', 'green_ready', 'mutant_equivalent', 'no_cheat_left', " +
		"'red_test_ready', 'refactor_done', 'review', 'test_list_ready', 'verification_done']"
	if message != want {
		t.Errorf("message = %q, want %q", message, want)
	}
}
