package limits

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	Kind = "limits"
	Key  = ""
)

var Keys = []string{"time_limit_s", "op_limit", "repair_cap", "cycle_limit", "attempt_limit"}

var Builtin = map[string]int{"time_limit_s": 3600, "op_limit": 300, "repair_cap": 3,
	"cycle_limit": 50, "attempt_limit": 3}

type Calibrated struct {
	Values   map[string]int
	MaxLanes *int
}

func Load(h record.Home) (*Calibrated, error) {
	doc, err := h.DB.GetDoc(context.Background(), Kind, Key)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parse(doc.Data)
}

func parse(raw []byte) (*Calibrated, error) {
	var data map[string]any
	if err := store.Decode(raw, &data); err != nil || data == nil {
		return nil, fmt.Errorf("limits are unreadable: not a JSON object")
	}
	c := &Calibrated{Values: map[string]int{}}
	maps.Copy(c.Values, Builtin)
	for _, key := range append(append([]string{}, Keys...), "max_lanes") {
		raw, ok := data[key]
		if !ok {
			continue
		}
		n, ok := integer(raw)
		if !ok {
			return nil, fmt.Errorf("limits: %q is not an integer", key)
		}
		if n <= 0 {
			return nil, fmt.Errorf("limits: %q must be > 0", key)
		}
		if key == "max_lanes" {
			c.MaxLanes = &n
		} else {
			c.Values[key] = n
		}
	}
	return c, nil
}

func integer(v any) (int, bool) {
	var s string
	switch t := v.(type) {
	case interface{ String() string }:
		s = t.String()
	case string:
		s = t
	default:
		return 0, false
	}
	var n int
	if _, err := fmt.Sscanf(s, "%d", &n); err != nil || fmt.Sprint(n) != s {
		return 0, false
	}
	return n, true
}
