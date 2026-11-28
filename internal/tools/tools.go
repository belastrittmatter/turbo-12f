// Package tools checks worker outputs as tool calls (Factor 4). A worker's
// whole output is one JSON object, {"tool": name, "args": {...}}, checked here
// against the registry before anything acts on it. The registry mirrors the
// output contracts in prompts/*.md. Pure: no I/O, no run state.
package tools

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

var (
	// Kinds are the roles that finish a step with a tool call.
	Kinds = []string{"analyzer", "red", "green", "refactor", "review", "verifier", "engineer"}
	// ItemKinds are the values of a test item's kind.
	ItemKinds = []string{"behavior", "example", "edge", "error"}
	// Tiers are the values of a test item's tier.
	Tiers = []string{"unit", "e2e"}
	// ItemFields are the fields of a test item, in order; all are required.
	ItemFields = names(itemFields)
	// UnitFields are the fields of a unit; all are required.
	UnitFields = names(unitFields)
	// Outcomes are the values of a verification's outcome; FeatureResults those of a feature's result.
	Outcomes       = []string{"pass", "fail", "blocked"}
	FeatureResults = []string{"pass", "fail", "blocked"}
)

type shapeKind int

const (
	kStr shapeKind = iota
	kText
	kStrList
	kInt
	kBool
	kIntList
	kFindings
	kItems
	kUnitItems
	kUnits
	kEnum
	kTestName
	kFeatures
	kFormal
)

// descriptions double as the wording of "must be a <description>" problems.
var descriptions = map[shapeKind]string{
	kStr:       "string",
	kText:      "string, may be empty",
	kTestName:  "string, a test name: no leading '-', no whitespace or control characters",
	kStrList:   "list of strings",
	kInt:       "integer",
	kBool:      "boolean",
	kIntList:   "list of integers",
	kFindings:  "list of findings",
	kItems:     "list of test items",
	kUnitItems: "list of test items (unit: only with units)",
	kUnits:     "list of units (optional: omit for one lane)",
	kFeatures:  "list of features",
	kFormal:    "object {ran, result}",
}

type shape struct {
	kind shapeKind
	enum []string
}

type field struct {
	name     string
	shape    shape
	optional bool
}

type tool struct {
	name string
	args []field
}

var (
	str       = shape{kind: kStr}
	testName  = shape{kind: kTestName}
	text      = shape{kind: kText}
	strList   = shape{kind: kStrList}
	integer   = shape{kind: kInt}
	boolean   = shape{kind: kBool}
	intList   = shape{kind: kIntList}
	findings  = shape{kind: kFindings}
	items     = shape{kind: kItems}
	unitItems = shape{kind: kUnitItems}
	units     = shape{kind: kUnits}
	features  = shape{kind: kFeatures}
	formal    = shape{kind: kFormal}
)

func enum(values []string) shape { return shape{kind: kEnum, enum: values} }

func arg(name string, s shape) field { return field{name: name, shape: s} }

var findingFieldSpecs = []field{
	arg("id", text), arg("class", text), arg("severity", text),
	arg("where", text), arg("finding", text), arg("owner", text),
}

var itemFields = []field{
	arg("text", str), arg("kind", enum(ItemKinds)), arg("source", str), arg("needed", text),
	arg("criteria", intList), arg("tier", enum(Tiers)),
}

var featureFields = []field{arg("name", str), arg("result", enum(FeatureResults)), arg("evidence", str)}

var formalFields = []field{arg("ran", boolean), arg("result", text)}

var unitItemFields = append(slices.Clone(itemFields), arg("unit", str))

var unitFields = []field{
	arg("id", str), arg("owns", strList), arg("tests", strList), arg("after", strList), arg("needed", text),
}

var escalate = tool{"escalate", []field{arg("question", str)}}

// mutantEquivalent is the answer to a surviving mutant that no input can tell from the original; the
// core refuses it when no mutant is pending.
var mutantEquivalent = tool{"mutant_equivalent", []field{arg("reason", str)}}

var registry = map[string][]tool{
	"analyzer": {
		{"test_list_ready", []field{
			arg("items", unitItems), arg("gaps", strList), arg("directives", strList),
			{name: "units", shape: units, optional: true},
		}},
		escalate,
	},
	"red": {
		{"red_test_ready", []field{
			arg("item_id", str), arg("test_file", str), arg("test_name", testName),
			arg("last_assertion_line", integer), arg("defeats", str), arg("add_items", items),
		}},
		{"no_cheat_left", []field{arg("reason", str)}},
		mutantEquivalent,
		escalate,
	},
	"green":    {{"green_ready", []field{arg("summary", str)}}, escalate},
	"refactor": {{"refactor_done", []field{arg("summary", str), arg("changed", boolean)}}, escalate},
	"review": {
		{"review", []field{
			arg("verdict", enum([]string{"merge-ready", "blocked", "human-gated", "unverified"})),
			arg("findings", findings), arg("verification", str),
		}},
		escalate,
	},
	"engineer": {{"engineer_done", []field{arg("summary", str), arg("tests", strList)}}, mutantEquivalent, escalate},
	"verifier": {
		{"verification_done", []field{
			arg("outcome", enum(Outcomes)), arg("features", features), arg("formal", formal), arg("summary", str),
		}},
		escalate,
	},
}

var allTools = func() []string {
	var all []string
	for _, kind := range Kinds {
		for _, t := range registry[kind] {
			if !slices.Contains(all, t.name) {
				all = append(all, t.name)
			}
		}
	}
	slices.Sort(all)
	return all
}()

func names(fields []field) []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = f.name
	}
	return out
}

// ToolNames lists the tools a kind may call, sorted.
func ToolNames(kind string) []string {
	out := make([]string, len(registry[kind]))
	for i, t := range registry[kind] {
		out[i] = t.name
	}
	slices.Sort(out)
	return out
}

func repr(values []string) string {
	list := make([]any, len(values))
	for i, v := range values {
		list[i] = v
	}
	return profile.Repr(list)
}

// objectSpec is the fields of an object shape and the ones it requires.
func objectSpec(s shape) (fields, required []field) {
	switch s.kind {
	case kFindings:
		return findingFieldSpecs, findingFieldSpecs
	case kItems:
		return itemFields, itemFields
	case kUnitItems:
		return unitItemFields, itemFields
	case kFeatures:
		return featureFields, featureFields
	case kFormal:
		return formalFields, formalFields
	}
	return unitFields, unitFields
}

// isInt is true for a JSON integer literal: not 3.0, 1e2 or true.
func isInt(v any) bool {
	n, ok := v.(json.Number)
	return ok && !strings.ContainsAny(string(n), ".eE")
}

func allOf(v any, ok func(any) bool) bool {
	list, isList := v.([]any)
	if !isList {
		return false
	}
	for _, e := range list {
		if !ok(e) {
			return false
		}
	}
	return true
}

// validTestName is a name that may be given to a test command: a leading '-' would turn it into
// a flag of that command, and whitespace or control characters are never in a name.
func validTestName(v string) bool {
	return v != "" && v[0] != '-' && !strings.ContainsFunc(v, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

func isString(v any) bool { _, ok := v.(string); return ok }

// check returns "" when value has the shape, else what is wrong with it.
func check(name string, value any, s shape) string {
	switch s.kind {
	case kEnum:
		if v, ok := value.(string); ok && slices.Contains(s.enum, v) {
			return ""
		}
		return fmt.Sprintf("%s must be one of %s", name, repr(s.enum))
	case kStr:
		if v, ok := value.(string); ok && strings.TrimSpace(v) != "" {
			return ""
		}
		return name + " must be a non-empty string"
	case kText:
		if isString(value) {
			return ""
		}
		return name + " must be a string"
	case kTestName:
		if v, ok := value.(string); ok && validTestName(v) {
			return ""
		}
		return name + " must be a " + descriptions[kTestName]
	case kStrList, kIntList:
		ok := isString
		if s.kind == kIntList {
			ok = isInt
		}
		if allOf(value, ok) {
			return ""
		}
		return fmt.Sprintf("%s must be a %s", name, descriptions[s.kind])
	case kInt:
		if isInt(value) {
			return ""
		}
		return name + " must be an integer"
	case kBool:
		if _, ok := value.(bool); ok {
			return ""
		}
		return name + " must be true or false"
	case kFindings, kItems, kUnitItems, kUnits, kFeatures:
		return checkObjects(name, value, s)
	case kFormal:
		fields, required := objectSpec(s)
		return strings.Join(checkEntry(name, value, fields, required), "; ")
	}
	return fmt.Sprintf("%s has unknown shape %d", name, s.kind)
}

func checkObjects(name string, value any, s shape) string {
	list, ok := value.([]any)
	if !ok {
		return fmt.Sprintf("%s must be a %s", name, descriptions[s.kind])
	}
	fields, required := objectSpec(s)
	var problems []string
	for i, e := range list {
		problems = append(problems, checkEntry(fmt.Sprintf("%s[%d]", name, i), e, fields, required)...)
	}
	return strings.Join(problems, "; ")
}

// checkEntry lists what is wrong with one object: not an object, a missing required field, an
// unexpected one, a field of the wrong shape.
func checkEntry(where string, e any, fields, required []field) []string {
	entry, ok := e.(map[string]any)
	if !ok {
		return []string{where + " must be an object"}
	}
	var problems []string
	for _, f := range required {
		if _, has := entry[f.name]; !has {
			problems = append(problems, fmt.Sprintf("%s is missing %s", where, profile.Repr(f.name)))
		}
	}
	for _, k := range sortedKeys(entry) {
		if !slices.Contains(names(fields), k) {
			problems = append(problems, fmt.Sprintf("%s has unexpected %s", where, profile.Repr(k)))
		}
	}
	for _, f := range fields {
		if v, has := entry[f.name]; has {
			if p := check(where+"."+f.name, v, f.shape); p != "" {
				problems = append(problems, p)
			}
		}
	}
	return problems
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Parse checks a worker's output text against the registry: exactly
// {"tool": name, "args": {...}}. It returns the tool name and its args, or an
// error listing every problem. Numbers in args are json.Number.
func Parse(text, kind string) (string, map[string]any, error) {
	var raw json.RawMessage
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return "", nil, fmt.Errorf("worker output is not valid JSON: %w", err)
	}
	var data any
	if err := store.Decode(raw, &data); err != nil {
		return "", nil, fmt.Errorf("worker output is not valid JSON: %w", err)
	}
	obj, _ := data.(map[string]any)
	name, nameIsString := obj["tool"].(string)
	args, argsIsObject := obj["args"].(map[string]any)
	if len(obj) != 2 || !nameIsString || !argsIsObject {
		return "", nil, errors.New(`worker output must be exactly {"tool": ..., "args": {...}}`)
	}
	if !slices.Contains(allTools, name) {
		return "", nil, fmt.Errorf("unknown tool %s; tools are %s", profile.Repr(name), repr(allTools))
	}
	i := slices.IndexFunc(registry[kind], func(t tool) bool { return t.name == name })
	if i < 0 {
		return "", nil, fmt.Errorf("tool %s is not allowed for a %s role; it may call %s",
			profile.Repr(name), kind, repr(ToolNames(kind)))
	}
	spec := registry[kind][i].args
	var problems []string
	for _, f := range spec {
		if _, has := args[f.name]; !has && !f.optional {
			problems = append(problems, "missing arg "+profile.Repr(f.name))
		}
	}
	for _, k := range sortedKeys(args) {
		if !slices.Contains(names(spec), k) {
			problems = append(problems, "unexpected arg "+profile.Repr(k))
		}
	}
	for _, f := range spec {
		if v, has := args[f.name]; has {
			if p := check(f.name, v, f.shape); p != "" {
				problems = append(problems, p)
			}
		}
	}
	if len(problems) > 0 {
		return "", nil, fmt.Errorf("invalid %s call: %s", profile.Repr(name), strings.Join(problems, "; "))
	}
	return name, args, nil
}

// SchemaFor describes the tools a role of this kind may call, for its context
// window, in registry order.
func SchemaFor(kind string) []map[string]any {
	out := make([]map[string]any, len(registry[kind]))
	for i, t := range registry[kind] {
		args := make(map[string]any, len(t.args))
		for _, f := range t.args {
			args[f.name] = describe(f.shape)
		}
		out[i] = map[string]any{"name": t.name, "args": args}
	}
	return out
}

func describe(s shape) any {
	switch s.kind {
	case kEnum:
		return s.enum
	case kItems, kUnitItems, kUnits, kFeatures, kFormal:
		fields, _ := objectSpec(s)
		inner := make(map[string]any, len(fields))
		for _, f := range fields {
			inner[f.name] = describe(f.shape)
		}
		return map[string]any{descriptions[s.kind]: inner}
	}
	return descriptions[s.kind]
}

func argSchema(s shape) map[string]any {
	switch s.kind {
	case kEnum:
		return map[string]any{"type": "string", "enum": s.enum}
	case kStr:
		return map[string]any{"type": "string", "minLength": 1}
	case kText:
		return map[string]any{"type": "string"}
	case kTestName:
		return map[string]any{"type": "string", "minLength": 1, "pattern": `^[^\s\x00-\x1f\x7f-][^\s\x00-\x1f\x7f]*$`}
	case kInt:
		return map[string]any{"type": "integer"}
	case kBool:
		return map[string]any{"type": "boolean"}
	case kIntList:
		return map[string]any{"type": "array", "items": map[string]any{"type": "integer"}}
	case kFindings, kItems, kUnitItems, kUnits, kFeatures:
		fields, required := objectSpec(s)
		return map[string]any{"type": "array", "items": objectSchema(fields, names(required))}
	case kFormal:
		fields, required := objectSpec(s)
		return objectSchema(fields, names(required))
	}
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
}

func objectSchema(fields []field, required []string) map[string]any {
	props := make(map[string]any, len(fields))
	for _, f := range fields {
		props[f.name] = argSchema(f.shape)
	}
	return map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": props}
}

func requiredArgs(t tool) []string {
	required := []string{}
	for _, f := range t.args {
		if !f.optional {
			required = append(required, f.name)
		}
	}
	return required
}

// JSONSchema is a JSON Schema for one tool call of this kind, for model CLIs
// that enforce a schema while the model writes. Agent CLIs refuse a schema
// whose root is not an object, so `tool` and `args` are not tied to each other
// here; Parse still checks the pairing.
func JSONSchema(kind string) map[string]any {
	anyOf := make([]map[string]any, len(registry[kind]))
	for i, t := range registry[kind] {
		anyOf[i] = objectSchema(t.args, requiredArgs(t))
	}
	return map[string]any{
		"type": "object", "additionalProperties": false, "required": []string{"tool", "args"},
		"properties": map[string]any{
			"tool": map[string]any{"type": "string", "enum": ToolNames(kind)},
			"args": map[string]any{"anyOf": anyOf},
		},
	}
}

// HostTools is one tool definition per tool call of this kind, for agent hosts
// that register the factory's tools as real tools (omp RPC host tools): the
// model then calls `green_ready` itself, with its arguments checked against
// this schema while it writes.
func HostTools(kind string) []map[string]any {
	out := make([]map[string]any, len(registry[kind]))
	for i, t := range registry[kind] {
		out[i] = map[string]any{
			"name": t.name, "label": t.name,
			"description": fmt.Sprintf("Finish your %s step with `%s`. Call it once, last.", kind, t.name),
			"parameters":  objectSchema(t.args, requiredArgs(t)),
		}
	}
	return out
}
