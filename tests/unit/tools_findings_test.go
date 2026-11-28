package unit

import (
	"maps"
	"reflect"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/tools"
)

func toolsValidFinding() toolsObj {
	return toolsObj{
		"id":       "F1",
		"class":    "contract",
		"severity": "major",
		"where":    "app.go:10",
		"finding":  "drops error",
		"owner":    "green",
	}
}

func TestToolsFindingsStrictValidationAndSchema(t *testing.T) {
	t.Parallel()

	reviewCall := func(findings any) string {
		return toolsCall("review", toolsObj{
			"verdict":      "blocked",
			"findings":     findings,
			"verification": "ran unit tests",
		})
	}

	toolsMustParse(t, reviewCall([]any{toolsValidFinding()}), "review")
	toolsMustParse(t, reviewCall([]any{toolsObj{
		"id": "", "class": "", "severity": "", "where": "", "finding": "", "owner": "",
	}}), "review")

	emptyMsg := toolsParseError(t, reviewCall([]any{toolsObj{}}), "review")
	toolsWant(t, emptyMsg,
		"findings[0] is missing 'id'",
		"findings[0] is missing 'class'",
		"findings[0] is missing 'severity'",
		"findings[0] is missing 'where'",
		"findings[0] is missing 'finding'",
		"findings[0] is missing 'owner'",
	)

	for _, field := range []string{"id", "class", "severity", "where", "finding", "owner"} {
		f := toolsValidFinding()
		delete(f, field)
		msg := toolsParseError(t, reviewCall([]any{f}), "review")
		toolsWant(t, msg, "findings[0] is missing '"+field+"'")
	}

	extra := toolsValidFinding()
	extra["extra"] = "unexpected"
	toolsWant(t, toolsParseError(t, reviewCall([]any{extra}), "review"), "findings[0] has unexpected 'extra'")

	for _, bad := range []struct {
		field string
		val   any
	}{
		{"id", 123},
		{"severity", true},
		{"where", nil},
	} {
		f := toolsValidFinding()
		maps.Copy(f, toolsObj{bad.field: bad.val})
		msg := toolsParseError(t, reviewCall([]any{f}), "review")
		toolsWant(t, msg, "findings[0]."+bad.field+" must be a string")
	}

	toolsWant(t, toolsParseError(t, reviewCall([]any{"not-an-object"}), "review"), "findings[0] must be an object")
	toolsWant(t, toolsParseError(t, reviewCall("not-a-list"), "review"), "findings must be a list of findings")

	root := tools.JSONSchema("review")
	branches := root["properties"].(toolsObj)["args"].(toolsObj)["anyOf"].([]toolsObj)
	var schema toolsObj
	for _, b := range branches {
		if f, ok := b["properties"].(toolsObj)["findings"].(toolsObj); ok {
			schema = f
			break
		}
	}
	want := toolsObj{
		"type": "array",
		"items": toolsObj{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"id", "class", "severity", "where", "finding", "owner"},
			"properties": toolsObj{
				"id":       toolsObj{"type": "string"},
				"class":    toolsObj{"type": "string"},
				"severity": toolsObj{"type": "string"},
				"where":    toolsObj{"type": "string"},
				"finding":  toolsObj{"type": "string"},
				"owner":    toolsObj{"type": "string"},
			},
		},
	}
	if !reflect.DeepEqual(schema, want) {
		t.Fatalf("findings JSON schema = %#v, want %#v", schema, want)
	}
}
