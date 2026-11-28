// Package schema implements a small JSON Schema subset for host tool parameters and validation.
package schema

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// S is a schema (or any JSON value in one).
type S = map[string]any

var patternCache sync.Map

func compilePattern(expr string) (*regexp.Regexp, error) {
	if cached, ok := patternCache.Load(expr); ok {
		return cached.(*regexp.Regexp), nil
	}
	rx, err := regexp.Compile(expr)
	if err != nil {
		return nil, err
	}
	actual, _ := patternCache.LoadOrStore(expr, rx)
	return actual.(*regexp.Regexp), nil
}

// Object is an object with the given properties; the properties named in required must be present, and any
// other property is refused (additionalProperties: false).
func Object(props map[string]any, required ...string) S {
	s := S{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		list := make([]any, len(required))
		for i, r := range required {
			list[i] = r
		}
		s["required"] = list
	}
	return s
}

// String is any string; Text is a string with at least one character.
func String() S { return S{"type": "string"} }

// Text is a string with at least one character.
func Text() S { return S{"type": "string", "minLength": 1} }

// Pattern is a string that matches the regular expression.
func Pattern(re string) S {
	if _, err := compilePattern(re); err != nil {
		panic("schema: pattern: " + err.Error())
	}
	return S{"type": "string", "pattern": re}
}

// Bool is true or false.
func Bool() S { return S{"type": "boolean"} }

// Int is an integer of at least minVal.
func Int(minVal int) S { return S{"type": "integer", "minimum": minVal} }

// Enum is one of the values.
func Enum(values ...string) S {
	list := make([]any, len(values))
	for i, v := range values {
		list[i] = v
	}
	return S{"type": "string", "enum": list}
}

// Array is a list of items with at most maxItems entries (maxItems 0: no limit).
func Array(items S, maxItems int) S {
	s := S{"type": "array", "items": items}
	if maxItems > 0 {
		s["maxItems"] = maxItems
	}
	return s
}

// NonEmptyArray is a list with at least one item.
func NonEmptyArray(items S) S {
	s := Array(items, 0)
	s["minItems"] = 1
	return s
}

// Described adds a description to a schema.
func Described(s S, text string) S {
	out := S{}
	maps.Copy(out, s)
	out["description"] = text
	return out
}

// Unmarshal decodes validated tool arguments into T.
func Unmarshal[T any](args map[string]any) (T, error) {
	var out T
	raw, err := json.Marshal(args)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("wrong field type: %v", err)
	}
	return out, nil
}

// Decode validates args against s and unmarshals them into T.
func Decode[T any](tool string, s S, args map[string]any) (T, error) {
	var zero T
	if vs := Validate(s, args); len(vs) > 0 {
		return zero, fmt.Errorf("the call does not match the schema of %s:\n%s", tool, Message(vs))
	}
	return Unmarshal[T](args)
}

// Violation is one way a value breaks its schema.
type Violation struct {
	// Path is where, as the model wrote it: `map_delta.add[1].quote`; "" is the call itself.
	Path    string
	Message string
}

func (v Violation) String() string {
	if v.Path == "" {
		return v.Message
	}
	return v.Path + ": " + v.Message
}

// Validate returns every violation of s by v, in a stable order; none means v is valid.
func Validate(s S, v any) []Violation {
	var out []Violation
	validate(s, v, "", &out)
	return out
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func describe(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "a string"
	case bool:
		return "a boolean"
	case json.Number, float64, int, int64:
		return "a number"
	case []any:
		return "an array"
	case map[string]any:
		return "an object"
	}
	return fmt.Sprintf("%T", v)
}

func integer(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		if n == float64(int(n)) {
			return int(n), true
		}
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i), true
		}
	}
	return 0, false
}

func validate(s S, v any, path string, out *[]Violation) {
	add := func(format string, args ...any) { *out = append(*out, Violation{path, fmt.Sprintf(format, args...)}) }
	typ, _ := s["type"].(string)
	switch typ {
	case "object":
		obj, ok := v.(map[string]any)
		if !ok {
			add("must be an object, not %s", describe(v))
			return
		}
		props, _ := s["properties"].(map[string]any)
		var keys []string
		for k := range obj {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if required, ok := s["required"].([]any); ok {
			for _, r := range required {
				name, ok := r.(string)
				if !ok {
					add("invalid schema: required entry %T is not a string", r)
					continue
				}
				if val, present := obj[name]; !present || val == nil {
					*out = append(*out, Violation{join(path, name), "is required"})
				}
			}
		}
		for _, k := range keys {
			sub, known := props[k].(map[string]any)
			if !known {
				if s["additionalProperties"] == false {
					*out = append(*out, Violation{join(path, k), "is not a property of this call"})
				}
				continue
			}
			if obj[k] == nil {
				continue // a null is as good as absent; "is required" above names a missing required one
			}
			validate(sub, obj[k], join(path, k), out)
		}
	case "array":
		list, ok := v.([]any)
		if !ok {
			add("must be an array, not %s", describe(v))
			return
		}
		if minItems, ok := integer(s["minItems"]); ok && len(list) < minItems {
			add("must have at least %d item(s)", minItems)
		}
		if maxItems, ok := integer(s["maxItems"]); ok && len(list) > maxItems {
			add("must have at most %d item(s), not %d", maxItems, len(list))
		}
		if items, ok := s["items"].(map[string]any); ok {
			for i, item := range list {
				validate(items, item, fmt.Sprintf("%s[%d]", path, i), out)
			}
		}
	case "string":
		str, ok := v.(string)
		if !ok {
			add("must be a string, not %s", describe(v))
			return
		}
		if minLen, ok := integer(s["minLength"]); ok && len([]rune(str)) < minLen {
			if minLen == 1 {
				add("must not be empty")
			} else {
				add("must be at least %d character(s)", minLen)
			}
		}
		if enum, ok := s["enum"].([]any); ok {
			found := false
			var names []string
			for _, e := range enum {
				name, ok := e.(string)
				if !ok {
					continue
				}
				names = append(names, name)
				found = found || name == str
			}
			if !found {
				add("%q is not one of: %s", str, strings.Join(names, ", "))
			}
		}
		if re, ok := s["pattern"].(string); ok {
			rx, err := compilePattern(re)
			if err != nil {
				add("invalid pattern %q: %v", re, err)
			} else if !rx.MatchString(str) {
				add("%q does not match %s", str, re)
			}
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			add("must be true or false, not %s", describe(v))
		}
	case "integer":
		n, ok := integer(v)
		if !ok {
			add("must be an integer, not %s", describe(v))
			return
		}
		if minVal, ok := integer(s["minimum"]); ok && n < minVal {
			add("must be at least %d", minVal)
		}
	default:
		add("unsupported schema type %q", typ)
	}
}

// Message joins violations into the text a refused call answers with, one per line.
func Message(vs []Violation) string {
	lines := make([]string, len(vs))
	for i, v := range vs {
		lines[i] = "- " + v.String()
	}
	return strings.Join(lines, "\n")
}
