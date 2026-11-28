// Package limits holds the run budgets: the built-in defaults and the
// calibrated defaults a state home may carry in limits.json.
package limits

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Keys are the budget names, in the order a run records them.
var Keys = []string{"time_limit_s", "op_limit", "repair_cap", "cycle_limit", "attempt_limit"}

// Builtin are the defaults until real runs have been measured.
var Builtin = map[string]int{"time_limit_s": 3600, "op_limit": 300, "repair_cap": 3,
	"cycle_limit": 50, "attempt_limit": 3}

// Calibrated are a state home's defaults: the built-ins with any value limits.json sets.
type Calibrated struct {
	Values   map[string]int
	MaxLanes *int
}

func Path(home string) string { return filepath.Join(home, "limits.json") }

// Load returns the home's calibrated defaults, or nil when it has none. A malformed file fails
// closed: a silently ignored limits file would be a lie about what the defaults are.
func Load(home string) (*Calibrated, error) {
	path := Path(home)
	var data map[string]any
	if err := store.LoadJSON(path, &data); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("limits file %s is unreadable: %v", path, err)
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
			return nil, fmt.Errorf("limits file %s: %q is not an integer", path, key)
		}
		if n <= 0 {
			return nil, fmt.Errorf("limits file %s: %q must be > 0", path, key)
		}
		if key == "max_lanes" {
			c.MaxLanes = &n
		} else {
			c.Values[key] = n
		}
	}
	return c, nil
}

// integer reads a JSON number as Python's int() did: whole numbers and decimal strings.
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
