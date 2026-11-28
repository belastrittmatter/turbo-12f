package schema_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/schema"
)

func violations(s schema.S, v any) []string {
	var out []string
	for _, x := range schema.Validate(s, v) {
		out = append(out, x.String())
	}
	return out
}

func TestTheSchemaCheckerNamesEveryViolationWithItsPath(t *testing.T) {
	t.Parallel()
	s := schema.Object(map[string]any{
		"move":  schema.Enum("ask", "confirm"),
		"count": schema.Int(1),
		"flag":  schema.Bool(),
		"name":  schema.Text(),
		"id":    schema.Pattern(`^[a-z]+$`),
		"items": schema.Array(schema.Object(map[string]any{"path": schema.Text()}, "path"), 2),
		"inner": schema.Object(map[string]any{"x": schema.String()}, "x"),
	}, "move", "name")
	for name, c := range map[string]struct {
		value string
		want  []string
	}{
		"valid":            {`{"move":"ask","name":"n","count":2,"flag":true,"id":"abc","items":[{"path":"a"}],"inner":{"x":""}}`, nil},
		"nothing":          {`{}`, []string{"move: is required", "name: is required"}},
		"null is absent":   {`{"move":"ask","name":"n","count":null}`, nil},
		"null required":    {`{"move":null,"name":"n"}`, []string{"move: is required"}},
		"not an object":    {`[1]`, []string{"must be an object, not an array"}},
		"bad enum":         {`{"move":"show","name":"n"}`, []string{`move: "show" is not one of: ask, confirm`}},
		"wrong types":      {`{"move":1,"name":true,"flag":"yes","count":"2"}`, []string{"count: must be an integer, not a string", "flag: must be true or false, not a string", "move: must be a string, not a number", "name: must be a string, not a boolean"}},
		"float integer":    {`{"move":"ask","name":"n","count":1.5}`, []string{"count: must be an integer, not a number"}},
		"minimum":          {`{"move":"ask","name":"n","count":0}`, []string{"count: must be at least 1"}},
		"empty text":       {`{"move":"ask","name":""}`, []string{"name: must not be empty"}},
		"pattern":          {`{"move":"ask","name":"n","id":"A1"}`, []string{`id: "A1" does not match ^[a-z]+$`}},
		"unknown property": {`{"move":"ask","name":"n","extra":1,"inner":{"x":"","y":2}}`, []string{"extra: is not a property of this call", "inner.y: is not a property of this call"}},
		"nested array":     {`{"move":"ask","name":"n","items":[{"path":"a"},{},{"path":3}]}`, []string{"items: must have at most 2 item(s), not 3", "items[1].path: is required", "items[2].path: must be a string, not a number"}},
		"not an array":     {`{"move":"ask","name":"n","items":{}}`, []string{"items: must be an array, not an object"}},
	} {
		dec := json.NewDecoder(strings.NewReader(c.value))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
		got := violations(s, v)
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n got %q\nwant %q", name, got, c.want)
		}
	}
	if got := schema.Message(schema.Validate(s, map[string]any{})); got != "- move: is required\n- name: is required" {
		t.Errorf("message %q", got)
	}
	nonEmpty := schema.NonEmptyArray(schema.String())
	if got := violations(nonEmpty, []any{}); len(got) != 1 || got[0] != "must have at least 1 item(s)" {
		t.Errorf("empty array: %q", got)
	}
	desc := schema.Described(schema.Int(2), "count >= 2")
	if desc["description"] != "count >= 2" {
		t.Errorf("described missing description: %+v", desc)
	}
	if got := violations(desc, float64(2)); len(got) != 0 {
		t.Errorf("float64 exact int rejected: %q", got)
	}
	unbounded := schema.Array(schema.String(), 0)
	if _, hasMax := unbounded["maxItems"]; hasMax {
		t.Errorf("unbounded array has maxItems: %+v", unbounded)
	}
	if got := violations(schema.S{"type": "object"}, map[string]any{"any": 1}); len(got) != 0 {
		t.Errorf("permissive object failed: %q", got)
	}
	if got := violations(schema.S{"type": "unknown"}, "x"); len(got) != 1 || !strings.Contains(got[0], `unsupported schema type "unknown"`) {
		t.Errorf("unsupported type: %q", got)
	}
}

func TestSchemaDecodeAndUnmarshal(t *testing.T) {
	t.Parallel()
	type payload struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	s := schema.Object(map[string]any{"name": schema.Text(), "count": schema.Int(1)}, "name", "count")
	got, err := schema.Decode[payload]("demo", s, map[string]any{"name": "ok", "count": json.Number("3")})
	if err != nil || got.Name != "ok" || got.Count != 3 {
		t.Fatalf("Decode valid = (%+v, %v)", got, err)
	}
	if _, err := schema.Decode[payload]("demo", s, map[string]any{"name": "", "count": 0}); err == nil || !strings.Contains(err.Error(), "schema of demo") {
		t.Fatalf("Decode invalid = %v, want schema error", err)
	}
	if _, err := schema.Unmarshal[payload](map[string]any{"name": 123}); err == nil || !strings.Contains(err.Error(), "wrong field type") {
		t.Fatalf("Unmarshal wrong field type = %v", err)
	}
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("invalid Pattern did not panic")
		}
	}()
	schema.Pattern("[unclosed")
}
