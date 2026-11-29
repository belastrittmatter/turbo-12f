package db

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// JSONValue marshals V as JSON text, for a json or jsonb parameter that is not already a struct, map or slice.
type JSONValue struct{ V any }

// TextArray is a text[] parameter.
type TextArray []string

// Arg encodes one parameter as the text the HTTP API takes; nil is SQL NULL.
//
//	nil, nil pointer, nil []byte, nil json.RawMessage  NULL
//	string                                             itself
//	[]byte                                             bytea, "\x" + hex
//	bool, ints, floats                                 decimal text
//	time.Time                                          RFC 3339, UTC
//	json.RawMessage                                    itself
//	TextArray                                          Postgres array literal
//	JSONValue, maps, slices, structs                   JSON text
func Arg(v any) (*string, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case string:
		return &x, nil
	case []byte:
		if x == nil {
			return nil, nil
		}
		s := `\x` + hex.EncodeToString(x)
		return &s, nil
	case json.RawMessage:
		if x == nil {
			return nil, nil
		}
		s := string(x)
		return &s, nil
	case bool:
		s := strconv.FormatBool(x)
		return &s, nil
	case int:
		s := strconv.FormatInt(int64(x), 10)
		return &s, nil
	case int32:
		s := strconv.FormatInt(int64(x), 10)
		return &s, nil
	case int64:
		s := strconv.FormatInt(x, 10)
		return &s, nil
	case uint64:
		s := strconv.FormatUint(x, 10)
		return &s, nil
	case float64:
		s := strconv.FormatFloat(x, 'g', -1, 64)
		return &s, nil
	case time.Time:
		s := x.UTC().Format(time.RFC3339Nano)
		return &s, nil
	case TextArray:
		if x == nil {
			return nil, nil
		}
		var b strings.Builder
		b.WriteByte('{')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteByte('"')
			b.WriteString(strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(e))
			b.WriteByte('"')
		}
		b.WriteByte('}')
		s := b.String()
		return &s, nil
	case JSONValue:
		raw, err := json.Marshal(x.V)
		if err != nil {
			return nil, err
		}
		s := string(raw)
		return &s, nil
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface:
		if rv.IsNil() {
			return nil, nil
		}
		return Arg(rv.Elem().Interface())
	case reflect.String:
		s := rv.String()
		return &s, nil
	case reflect.Bool:
		return Arg(rv.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return Arg(rv.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return Arg(rv.Uint())
	case reflect.Float32, reflect.Float64:
		return Arg(rv.Float())
	case reflect.Map, reflect.Slice, reflect.Struct, reflect.Array:
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		s := string(raw)
		return &s, nil
	}
	return nil, fmt.Errorf("db: cannot encode a %T parameter", v)
}
