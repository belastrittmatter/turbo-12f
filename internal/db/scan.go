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

const oidBytea = 17

type Result struct {
	Command  string
	Affected int64
	Columns  []string
	types    []uint32
	rows     [][]*string
}

func (r *Result) Len() int { return len(r.rows) }

func (r *Result) Row(i int) Row { return Row{res: r, vals: r.rows[i]} }

func (r *Result) Each(fn func(Row) error) error {
	for i := range r.rows {
		if err := fn(r.Row(i)); err != nil {
			return err
		}
	}
	return nil
}

func Collect[T any](r *Result, fn func(Row) (T, error)) ([]T, error) {
	out := make([]T, 0, r.Len())
	for i := range r.rows {
		v, err := fn(r.Row(i))
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func One[T any](r *Result, fn func(Row) (T, error)) (T, error) {
	if r.Len() == 0 {
		var zero T
		return zero, ErrNotFound
	}
	return fn(r.Row(0))
}

type Row struct {
	res  *Result
	vals []*string
}

func (r Row) Null(i int) bool { return r.vals[i] == nil }

func (r Row) Text(i int) (string, bool) {
	if r.vals[i] == nil {
		return "", false
	}
	return *r.vals[i], true
}

func (r Row) Scan(dest ...any) error {
	if len(dest) != len(r.vals) {
		return fmt.Errorf("db: scan wants %d columns, the row has %d", len(dest), len(r.vals))
	}
	for i, d := range dest {
		if err := r.scanOne(i, d); err != nil {
			return fmt.Errorf("db: column %q: %w", r.res.Columns[i], err)
		}
	}
	return nil
}

func (r Row) scanOne(i int, dest any) error {
	oid := uint32(0)
	if i < len(r.res.types) {
		oid = r.res.types[i]
	}
	return scanValue(r.vals[i], oid, dest)
}

func scanValue(text *string, oid uint32, dest any) error {
	rv := reflect.ValueOf(dest)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return fmt.Errorf("cannot scan into %T", dest)
	}
	elem := rv.Elem()
	if text == nil {
		switch elem.Kind() {
		case reflect.Pointer, reflect.Interface, reflect.Slice:
			elem.SetZero()
			return nil
		}
		return fmt.Errorf("NULL into %T", dest)
	}
	s := *text
	switch d := dest.(type) {
	case *string:
		*d = s
	case *[]byte:
		if oid != oidBytea {
			*d = []byte(s)
			return nil
		}
		b, err := decodeBytea(s)
		if err != nil {
			return err
		}
		*d = b
	case *json.RawMessage:
		*d = json.RawMessage(s)
	case *any:
		*d = s
	case *bool:
		switch s {
		case "t", "true":
			*d = true
		case "f", "false":
			*d = false
		default:
			return fmt.Errorf("%q is not a boolean", s)
		}
	case *int:
		n, err := strconv.ParseInt(s, 10, strconv.IntSize)
		if err != nil {
			return err
		}
		*d = int(n)
	case *int32:
		n, err := strconv.ParseInt(s, 10, 32)
		if err != nil {
			return err
		}
		*d = int32(n)
	case *int64:
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return err
		}
		*d = n
	case *uint64:
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return err
		}
		*d = n
	case *float64:
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return err
		}
		*d = f
	case *time.Time:
		t, err := parseTime(s)
		if err != nil {
			return err
		}
		*d = t
	default:
		if elem.Kind() == reflect.Pointer {
			inner := reflect.New(elem.Type().Elem())
			if err := scanValue(text, oid, inner.Interface()); err != nil {
				return err
			}
			elem.Set(inner)
			return nil
		}
		return json.Unmarshal([]byte(s), dest)
	}
	return nil
}

func decodeBytea(s string) ([]byte, error) {
	rest, ok := strings.CutPrefix(s, `\x`)
	if !ok {
		return nil, fmt.Errorf("bytea is not in hex form")
	}
	return hex.DecodeString(rest)
}

var timeLayouts = []string{
	"2006-01-02 15:04:05.999999999Z07:00:00",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999Z07",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02",
	time.RFC3339Nano,
}

func parseTime(s string) (time.Time, error) {
	for _, l := range timeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a timestamp", s)
}
