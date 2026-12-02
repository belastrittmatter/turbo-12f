package mergepolicy

import (
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type Waiting struct {
	Rule, Why, Approver, Patch string
}

func WaitingOn(events []record.Event, lane string) []Waiting {
	var pending, parked []Waiting
	for _, e := range events {
		if e.Lane != lane {
			continue
		}
		switch {
		case e.Type == EvMatch && e.Detail["would_wait"] != true:
			m := Waiting{Rule: text(e.Detail["rule"]), Why: text(e.Detail["why"]), Approver: text(e.Detail["approver"]), Patch: text(e.Detail["patch_id"])}
			pending = append(slices.DeleteFunc(pending, func(p Waiting) bool { return p.Rule == m.Rule }), m)
		case e.Type == orchestrator.EvParked:
			parked, pending = pending, nil
		}
	}
	return parked
}

func text(v any) string {
	s, _ := v.(string)
	return s
}
