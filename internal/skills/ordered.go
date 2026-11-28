package skills

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Object is a decoded JSON object that keeps the order of its keys. The profile file is
// written back with the keys where they were, so a pin update changes no other line.
type Object struct {
	keys []string
	vals map[string]any
}

// Keys are the object's keys in the order the file gave them.
func (o *Object) Keys() []string { return o.keys }

// Get is the value of key and whether the object has it.
func (o *Object) Get(key string) (any, bool) {
	v, ok := o.vals[key]
	return v, ok
}

// Set replaces the value of an existing key in place, or appends a new key.
func (o *Object) Set(key string, v any) {
	if o.vals == nil {
		o.vals = map[string]any{}
	}
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = v
}

// DecodeJSON is the JSON text as data: *Object (key order kept, the last of a repeated key
// wins in the place of the first, as Python's json.load), []any, string, json.Number
// (the number as written), bool and nil.
func DecodeJSON(raw []byte) (any, error) {
	if !utf8.Valid(raw) {
		return nil, fmt.Errorf("invalid UTF-8")
	}
	if !json.Valid(raw) {
		var ignored any
		return nil, json.Unmarshal(raw, &ignored)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return readValue(dec)
}

func readValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	if delim == '{' {
		obj := &Object{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			v, err := readValue(dec)
			if err != nil {
				return nil, err
			}
			obj.Set(key.(string), v)
		}
		_, err := dec.Token()
		return obj, err
	}
	list := []any{}
	for dec.More() {
		v, err := readValue(dec)
		if err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	_, err = dec.Token()
	return list, err
}

// Dump is the profile as the Python adapter wrote it: one line when the value fits in 88
// columns, else one member per line, indented two spaces per level, recursively.
func Dump(v any) string { return dump(v, 0) }

func dump(v any, indent int) string {
	one := flat(v, false)
	if !container(v) || utf8.RuneCountInString(one)+2*indent <= 88 {
		return one
	}
	pad := strings.Repeat("  ", indent+1)
	closer := strings.Repeat("  ", indent)
	var items []string
	if obj, ok := v.(*Object); ok {
		for _, k := range obj.keys {
			items = append(items, pad+quote(k, true)+": "+dump(obj.vals[k], indent+1))
		}
		return "{\n" + strings.Join(items, ",\n") + "\n" + closer + "}"
	}
	for _, item := range v.([]any) {
		items = append(items, pad+dump(item, indent+1))
	}
	return "[\n" + strings.Join(items, ",\n") + "\n" + closer + "]"
}

// container is a non-empty object or array: the only values `Dump` splits over lines.
func container(v any) bool {
	switch v := v.(type) {
	case *Object:
		return len(v.keys) > 0
	case []any:
		return len(v) > 0
	}
	return false
}

// flat is Python's json.dumps(v, ensure_ascii=false): ", " and ": " separators.
func flat(v any, ascii bool) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(v)
	case string:
		return quote(v, ascii)
	case json.Number:
		return number(string(v))
	case *Object:
		parts := make([]string, 0, len(v.keys))
		for _, k := range v.keys {
			parts = append(parts, quote(k, ascii)+": "+flat(v.vals[k], ascii))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case []any:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			parts = append(parts, flat(item, ascii))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	panic(fmt.Sprintf("skills: cannot dump %T", v))
}

// quote is Python's json.dumps of a string; ascii is its ensure_ascii.
func quote(s string, ascii bool) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r < 0x20:
			fmt.Fprintf(&b, `\u%04x`, r)
		case r <= 0x7f || !ascii:
			b.WriteRune(r)
		case r < 0x10000:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			r -= 0x10000
			fmt.Fprintf(&b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		}
	}
	b.WriteByte('"')
	return b.String()
}

// number is Python's repr of the int or float a JSON number decodes to.
func number(text string) string {
	if !strings.ContainsAny(text, ".eE") {
		if text == "-0" {
			return "0"
		}
		return text
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil && !math.IsInf(f, 0) {
		return text
	}
	switch {
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	sci := strconv.FormatFloat(f, 'e', -1, 64)
	at := strings.IndexByte(sci, 'e')
	exp, _ := strconv.Atoi(sci[at+1:])
	if exp >= -4 && exp < 16 {
		out := strconv.FormatFloat(f, 'f', -1, 64)
		if !strings.Contains(out, ".") {
			out += ".0"
		}
		return out
	}
	sign := "+"
	if exp < 0 {
		sign, exp = "-", -exp
	}
	return fmt.Sprintf("%se%s%02d", sci[:at], sign, exp)
}
