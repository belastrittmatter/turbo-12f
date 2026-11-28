package unit

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/tools"
)

// toolsArgSchemas returns the anyOf branches of a kind's JSON schema.
func toolsArgSchemas(kind string) []toolsObj {
	return tools.JSONSchema(kind)["properties"].(toolsObj)["args"].(toolsObj)["anyOf"].([]toolsObj)
}

func toolsBranchWith(t *testing.T, kind, property string) toolsObj {
	t.Helper()
	var found []toolsObj
	for _, branch := range toolsArgSchemas(kind) {
		if _, ok := branch["properties"].(toolsObj)[property]; ok {
			found = append(found, branch)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s: %d schema branches have %s, want 1", kind, len(found), property)
	}
	return found[0]
}

func toolsSortedKeys(m toolsObj) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func toolsSorted(values []string) []string {
	out := slices.Clone(values)
	slices.Sort(out)
	return out
}

func TestToolsSchemaEveryToolAndArgOfAKindIsInIt(t *testing.T) {
	t.Parallel()
	for _, kind := range tools.Kinds {
		schema := tools.JSONSchema(kind)
		if schema["type"] != "object" || schema["additionalProperties"] != false ||
			!reflect.DeepEqual(schema["required"], []string{"tool", "args"}) {
			t.Errorf("%s: root = %v, want a closed object requiring tool and args", kind, schema)
		}
		if got := schema["properties"].(toolsObj)["tool"].(toolsObj)["enum"]; !reflect.DeepEqual(got, tools.ToolNames(kind)) {
			t.Errorf("%s: tool enum = %v, want %v", kind, got, tools.ToolNames(kind))
		}
		hosts := tools.HostTools(kind)
		branches := toolsArgSchemas(kind)
		if len(branches) != len(hosts) {
			t.Fatalf("%s: %d branches for %d tools", kind, len(branches), len(hosts))
		}
		for i, branch := range branches {
			params := hosts[i]["parameters"].(toolsObj)
			if !reflect.DeepEqual(branch, params) {
				t.Errorf("%s: branch %d differs from its host tool parameters", kind, i)
			}
			if branch["additionalProperties"] != false {
				t.Errorf("%s: branch %d is open", kind, i)
			}
		}
	}
	analyzer := toolsBranchWith(t, "analyzer", "items")
	if got, want := analyzer["required"], []string{"items", "gaps", "directives"}; !reflect.DeepEqual(got, want) {
		t.Errorf("analyzer required = %v, want %v (units is optional)", got, want)
	}
	if got, want := toolsSortedKeys(analyzer["properties"].(toolsObj)), []string{"directives", "gaps", "items", "units"}; !reflect.DeepEqual(got, want) {
		t.Errorf("analyzer properties = %v, want %v", got, want)
	}
	escalate := toolsBranchWith(t, "red", "question")
	if got := escalate["required"]; !reflect.DeepEqual(got, []string{"question"}) {
		t.Errorf("escalate required = %v", got)
	}
}

func TestToolsSchemaEnumArgIsClosedToItsValues(t *testing.T) {
	t.Parallel()
	verdict := toolsBranchWith(t, "review", "verdict")["properties"].(toolsObj)["verdict"].(toolsObj)
	if want := []string{"merge-ready", "blocked", "human-gated", "unverified"}; !reflect.DeepEqual(verdict["enum"], want) {
		t.Errorf("verdict enum = %v, want %v", verdict["enum"], want)
	}
}

func TestToolsSchemaItemIntsAndBoolsHaveJSONTypes(t *testing.T) {
	t.Parallel()
	analyzer := toolsBranchWith(t, "analyzer", "items")["properties"].(toolsObj)["items"].(toolsObj)
	if analyzer["type"] != "array" {
		t.Errorf("items type = %v, want array", analyzer["type"])
	}
	item := analyzer["items"].(toolsObj)
	if !reflect.DeepEqual(item["required"], tools.ItemFields) {
		t.Errorf("item required = %v, want %v", item["required"], tools.ItemFields)
	}
	props := item["properties"].(toolsObj)
	if got, want := toolsSortedKeys(props), toolsSorted(append(slices.Clone(tools.ItemFields), "unit")); !reflect.DeepEqual(got, want) {
		t.Errorf("item properties = %v, want %v", got, want)
	}
	if item["additionalProperties"] != false {
		t.Errorf("an item must be closed")
	}
	if !reflect.DeepEqual(props["kind"].(toolsObj)["enum"], tools.ItemKinds) {
		t.Errorf("kind enum = %v", props["kind"])
	}
	if want := (toolsObj{"type": "array", "items": toolsObj{"type": "integer"}}); !reflect.DeepEqual(props["criteria"], want) {
		t.Errorf("criteria = %v, want %v", props["criteria"], want)
	}
	red := toolsBranchWith(t, "red", "last_assertion_line")["properties"].(toolsObj)
	if want := (toolsObj{"type": "integer"}); !reflect.DeepEqual(red["last_assertion_line"], want) {
		t.Errorf("last_assertion_line = %v, want %v", red["last_assertion_line"], want)
	}
	redItem := toolsCopy(item)
	redProps := toolsCopy(props)
	delete(redProps, "unit")
	redItem["properties"] = redProps
	if got := red["add_items"].(toolsObj)["items"]; !reflect.DeepEqual(got, redItem) {
		t.Errorf("add_items item = %v, want the item without unit %v", got, redItem)
	}
	refactor := toolsBranchWith(t, "refactor", "changed")["properties"].(toolsObj)
	if want := (toolsObj{"type": "boolean"}); !reflect.DeepEqual(refactor["changed"], want) {
		t.Errorf("changed = %v, want %v", refactor["changed"], want)
	}
}

func toolsCopy(m toolsObj) toolsObj {
	out := toolsObj{}
	maps.Copy(out, m)
	return out
}

func TestToolsSchemaItemPropertiesIncludeTierWithItsEnum(t *testing.T) {
	t.Parallel()
	for _, branch := range []toolsObj{toolsBranchWith(t, "analyzer", "items"), toolsBranchWith(t, "red", "add_items")} {
		props := branch["properties"].(toolsObj)
		key := "items"
		if _, ok := props["add_items"]; ok {
			key = "add_items"
		}
		item := props[key].(toolsObj)["items"].(toolsObj)
		tier, ok := item["properties"].(toolsObj)["tier"].(toolsObj)
		if !ok {
			t.Fatalf("%s: item properties have no tier: %v", key, item["properties"])
		}
		if want := (toolsObj{"type": "string", "enum": []string{"unit", "e2e"}}); !reflect.DeepEqual(tier, want) {
			t.Errorf("%s: tier = %v, want %v", key, tier, want)
		}
		if !slices.Contains(item["required"].([]string), "tier") {
			t.Errorf("%s: tier is not required: %v", key, item["required"])
		}
	}
}

func TestToolsSchemaForAndHostToolsCoverEveryKind(t *testing.T) {
	t.Parallel()
	for _, kind := range tools.Kinds {
		names := []string{}
		for _, spec := range tools.SchemaFor(kind) {
			names = append(names, spec["name"].(string))
		}
		hostNames := []string{}
		for _, host := range tools.HostTools(kind) {
			hostNames = append(hostNames, host["name"].(string))
			if host["label"] != host["name"] || host["description"] == "" {
				t.Errorf("%s: host tool %v has no label or description", kind, host["name"])
			}
		}
		if !reflect.DeepEqual(names, hostNames) || !reflect.DeepEqual(toolsSorted(names), tools.ToolNames(kind)) {
			t.Errorf("%s: SchemaFor %v, HostTools %v, ToolNames %v", kind, names, hostNames, tools.ToolNames(kind))
		}
	}
	for _, host := range tools.HostTools("analyzer") {
		if host["name"] != "test_list_ready" {
			continue
		}
		params := host["parameters"].(toolsObj)
		if got, want := params["required"], []string{"items", "gaps", "directives"}; !reflect.DeepEqual(got, want) {
			t.Errorf("test_list_ready required = %v, want %v", got, want)
		}
		if got, want := toolsSortedKeys(params["properties"].(toolsObj)), []string{"directives", "gaps", "items", "units"}; !reflect.DeepEqual(got, want) {
			t.Errorf("test_list_ready properties = %v, want %v", got, want)
		}
	}
	for _, kind := range tools.Kinds {
		if _, err := json.Marshal([]any{tools.SchemaFor(kind), tools.JSONSchema(kind), tools.HostTools(kind)}); err != nil {
			t.Errorf("%s: schemas do not marshal: %v", kind, err)
		}
	}
	var analyzer toolsObj
	for _, spec := range tools.SchemaFor("analyzer") {
		if spec["name"] == "test_list_ready" {
			analyzer = spec["args"].(toolsObj)
		}
	}
	items := analyzer["items"].(toolsObj)["list of test items (unit: only with units)"].(toolsObj)
	if !reflect.DeepEqual(items["kind"], tools.ItemKinds) || !reflect.DeepEqual(items["tier"], tools.Tiers) {
		t.Errorf("item kind and tier = %v and %v, want the enums", items["kind"], items["tier"])
	}
	if items["unit"] != "string" {
		t.Errorf("item unit = %v, want string", items["unit"])
	}
	if got := analyzer["units"].(toolsObj)["list of units (optional: omit for one lane)"].(toolsObj)["owns"]; got != "list of strings" {
		t.Errorf("unit owns = %v, want list of strings", got)
	}
	if got := analyzer["gaps"]; got != "list of strings" {
		t.Errorf("gaps = %v", got)
	}
}
