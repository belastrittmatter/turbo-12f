// Package delivery records what happened outside the factory (Phase 7 of the Python core).
//
// The core never talks to a forge or Asana and holds no credentials. An adapter, a separate
// program the host runs, does the remote work and writes a JSON report; `t12 deliver` records
// that report as evidence. The core's job is to make the record honest:
//
//   - Delivery happens only for a local-verified run whose QC passed on the candidate commit,
//     with the event chain intact and HEAD on the candidate.
//   - The delivery is pinned to the reviewed head: the report's head must equal the candidate
//     commit. A delivery for any other commit is refused.
//   - Outcomes are exactly four. confirmed: the remote state was read back and matches.
//     rejected: the remote definitively said no, or definitively does not match. denied: a
//     mutation was refused for permission or policy reasons. uncertain: the adapter could not
//     establish what happened (timeout, 5xx, a failed read); nothing may be assumed.
//   - An uncertain outcome blocks further delivery for that adapter until an explicit
//     `--resolves` delivery whose report describes a read-back, because a blind retry after an
//     uncertain mutation can duplicate the effect or miss that the first one landed.
//   - A 401/403 on a read is uncertain, never denied; a 5xx during confirmation is uncertain,
//     never rejected. The adapters enforce this; the core records the outcome the report claims,
//     so the report is where the distinction is made and audited.
package delivery

import (
	"fmt"
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

var (
	Adapters = []string{"github", "gitlab", "bitbucket", "asana"}
	Outcomes = []string{"confirmed", "rejected", "denied", "uncertain"}
)

// Last is the latest delivery attempt through the adapter, nil when there is none.
func Last(run model.Run, adapter string) map[string]any {
	deliveries := model.List(run["deliveries"])
	for _, deliverie := range slices.Backward(deliveries) {
		if d := model.Obj(deliverie); d["adapter"] == adapter {
			return d
		}
	}
	return nil
}

// CheckAllowed: delivery needs a certified run, QC passed on the candidate, and a clear lane. An
// open uncertain outcome blocks a new delivery attempt for that adapter until a resolving report arrives.
func CheckAllowed(run model.Run, adapter string, resolves bool) error {
	if phase := model.Str(run["phase"]); phase != "local-verified" {
		return fmt.Errorf("deliver requires phase 'local-verified', run is %s", profile.Repr(phase))
	}
	if !model.QCPassed(run) {
		return fmt.Errorf("deliver requires QC passed on the candidate commit %.12s", model.Str(model.Obj(run["candidate"])["commit"]))
	}
	if last := Last(run, adapter); last != nil && last["outcome"] == "uncertain" && !resolves {
		return fmt.Errorf("delivery via %s is blocked: the last outcome was uncertain (%v). Re-run the adapter as a read-back and "+
			"record it with --resolves; never retry the action blind.", adapter, last["detail"])
	}
	return nil
}

// CheckHead pins the delivery to the reviewed head.
func CheckHead(run model.Run, head any) error {
	candidate := model.Str(model.Obj(run["candidate"])["commit"])
	if candidate == "" {
		return fmt.Errorf("deliver requires a pinned candidate")
	}
	if head != candidate {
		claim := "None"
		if head != nil {
			claim = fmt.Sprint(head)
			claim = claim[:min(12, len(claim))]
		}
		return fmt.Errorf("deliver is pinned to the reviewed head %.12s; the report claims %s", candidate, claim)
	}
	return nil
}

// Record appends a delivery attempt. The report is the adapter's claim; the core checks its
// shape and its head pinning, then records it with the evidence ref of the stored report.
func Record(run model.Run, adapter string, report map[string]any, reportRef map[string]any) (map[string]any, error) {
	outcome, _ := report["outcome"].(string)
	if !slices.Contains(Outcomes, outcome) {
		return nil, fmt.Errorf("delivery report has an unknown outcome: %s", profile.Repr(report["outcome"]))
	}
	if err := CheckHead(run, report["head"]); err != nil {
		return nil, err
	}
	n := 1
	for _, d := range model.List(run["deliveries"]) {
		if model.Obj(d)["adapter"] == adapter {
			n++
		}
	}
	var detail any = ""
	if d, ok := report["detail"]; ok {
		detail = d
	}
	entry := map[string]any{"adapter": adapter, "outcome": outcome, "head": report["head"], "ref": report["ref"],
		"detail": detail, "report": reportRef, "at": model.NowS(), "n": n}
	run["deliveries"] = append(model.List(run["deliveries"]), entry)
	return entry, nil
}
