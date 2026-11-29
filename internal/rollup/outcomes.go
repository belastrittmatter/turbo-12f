package rollup

import (
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const EvOutcome = "decision-outcome"

const (
	Good       = "good"
	Bad        = "bad"
	Overturned = "overturned"
	Kept       = "kept"
	Changed    = "changed"
)

type Outcome struct {
	Request, Lane, Decision, Kind, Value, Why string
}

type outcomeReq struct {
	id, repo              string
	released              bool
	delivered             bool
	rolledBack            bool
	anyProblem            bool
	requestBlocked        bool
	extraTry              bool
	merged                map[string]bool
	laneProblem           map[string]bool
	humanApprovalSendBack map[string]bool
	events                []record.Event
	decisions             []record.Decision
}

func loadOutcomeReq(h record.Home, id string) (outcomeReq, error) {
	r := outcomeReq{
		id:                    id,
		merged:                map[string]bool{},
		laneProblem:           map[string]bool{},
		humanApprovalSendBack: map[string]bool{},
	}
	var err error
	if r.events, err = h.Events(id); err != nil {
		return outcomeReq{}, err
	}
	if r.decisions, err = h.Decisions(id); err != nil {
		return outcomeReq{}, err
	}
	for _, e := range r.events {
		switch {
		case e.Type == record.EvProjectBound:
			r.repo, _ = e.Detail["repo"].(string)
		case e.Type == record.EvStepDone && e.Step == orchestrator.Release:
			r.released = true
		case e.Type == record.EvDelivered:
			r.delivered = true
			if e.Detail["rolled_back"] == true {
				r.rolledBack = true
			}
		case e.Type == record.EvRequestBlocked:
			r.requestBlocked = true
		case e.Type == record.EvProblem:
			r.anyProblem = true
			if e.Lane != "" {
				r.laneProblem[e.Lane] = true
			}
		case e.Type == record.EvStepDone && e.Step == orchestrator.Merge && e.Detail["by"] == "orchestrator":
			r.merged[e.Lane] = true
		case e.Type == orchestrator.EvSendBack:
			if e.Detail["kind"] == "retry-token" {
				r.extraTry = true
			}
			if e.Lane != "" && e.Detail["by"] != "observer" && e.Detail["hash"] == "approval-"+e.Lane {
				r.humanApprovalSendBack[e.Lane] = true
			}
		}
	}
	return r, nil
}

func evalOutcomes(r outcomeReq, later []outcomeReq) []Outcome {
	var out []Outcome
	for j, d := range r.decisions {
		o := Outcome{Request: r.id, Lane: d.Lane, Decision: d.ID, Kind: d.Kind}
		switch d.Kind {
		case "route":
			switch {
			case !r.released:
				continue
			case r.extraTry:
				o.Value, o.Why = Bad, "a lane of the request needed an extra try"
			default:
				o.Value, o.Why = Good, "every lane merged without an extra try"
			}
		case "analyzer-approach":
			replaced := slices.ContainsFunc(r.decisions[j+1:], func(x record.Decision) bool { return x.Kind == d.Kind && x.Lane == d.Lane })
			switch {
			case replaced:
				o.Value, o.Why = Overturned, "the Analyzer planned the lane again"
			case r.merged[d.Lane]:
				o.Value, o.Why = Good, "the lane merged with this approach"
			default:
				continue
			}
		case "decided-for-you":
			changedIn := ""
			for _, next := range later {
				if next.repo != r.repo || r.repo == "" {
					continue
				}
				for _, x := range next.decisions {
					if strings.EqualFold(strings.TrimSpace(x.Question), strings.TrimSpace(d.Question)) && !strings.EqualFold(strings.TrimSpace(x.Choice), strings.TrimSpace(d.Choice)) {
						changedIn = next.id
					}
				}
			}
			switch {
			case changedIn != "":
				o.Value, o.Why = Changed, "request "+changedIn+" chose differently"
			case r.released:
				o.Value, o.Why = Kept, "it shipped and no later request changed it"
			default:
				continue
			}
		case "strategist-route":
			rerouted := slices.ContainsFunc(r.decisions[j+1:], func(x record.Decision) bool {
				return x.Kind == d.Kind && x.Lane == d.Lane
			})
			switch {
			case rerouted:
				o.Value, o.Why = Bad, "the lane needed another strategist route"
			case d.Lane != "" && r.merged[d.Lane]:
				o.Value, o.Why = Good, "the lane merged after this route"
			case d.Lane == "" && r.released:
				o.Value, o.Why = Good, "the request reached release after this route"
			case (d.Lane != "" && r.laneProblem[d.Lane]) || r.requestBlocked:
				o.Value, o.Why = Bad, "the lane blocked after this route"
			default:
				continue
			}
		case "sre-triage":
			overturned := slices.ContainsFunc(r.decisions[j+1:], func(x record.Decision) bool {
				return x.Kind == d.Kind && !strings.EqualFold(strings.TrimSpace(x.Choice), strings.TrimSpace(d.Choice))
			})
			switch {
			case overturned:
				o.Value, o.Why = Overturned, "a later triage classified the alert differently"
			case strings.EqualFold(strings.TrimSpace(d.Choice), "noise") && (r.rolledBack || r.anyProblem || r.requestBlocked):
				o.Value, o.Why = Bad, "classified as noise but the request hit a problem or rollback"
			case r.delivered && !r.rolledBack:
				o.Value, o.Why = Good, "the triage stood through delivery"
			case r.released && !r.anyProblem && !r.requestBlocked:
				o.Value, o.Why = Good, "the triage stood through release"
			default:
				continue
			}
		default:
			if !strings.HasPrefix(d.Kind, "observer-") {
				continue
			}
			switch {
			case d.Lane != "" && r.humanApprovalSendBack[d.Lane]:
				o.Value, o.Why = Overturned, "a person sent the lane back after the Observer acted"
			case r.rolledBack:
				o.Value, o.Why = Bad, "the release rolled back after the Observer acted"
			case (d.Lane != "" && r.merged[d.Lane]) || r.delivered || r.released:
				o.Value, o.Why = Good, "the work proceeded cleanly after the Observer acted"
			case (d.Lane != "" && r.laneProblem[d.Lane]) || r.requestBlocked:
				o.Value, o.Why = Bad, "the work blocked after the Observer acted"
			default:
				continue
			}
		}
		out = append(out, o)
	}
	return out
}

func loadAllOutcomes(h record.Home) ([]outcomeReq, []Outcome, error) {
	ids, err := h.Requests()
	if err != nil {
		return nil, nil, err
	}
	all := make([]outcomeReq, 0, len(ids))
	for _, id := range ids {
		r, err := loadOutcomeReq(h, id)
		if err != nil {
			return nil, nil, err
		}
		all = append(all, r)
	}
	var out []Outcome
	for i, r := range all {
		out = append(out, evalOutcomes(r, all[i+1:])...)
	}
	return all, out, nil
}

func Outcomes(h record.Home) ([]Outcome, error) {
	_, out, err := loadAllOutcomes(h)
	return out, err
}

func recordOutcomesLocked(h record.Home, reqs []outcomeReq, outcomes []Outcome) (int, error) {
	last := map[string]string{}
	for _, r := range reqs {
		for _, e := range r.events {
			if e.Type == EvOutcome {
				id, _ := e.Detail["decision"].(string)
				last[r.id+"/"+id], _ = e.Detail["value"].(string)
			}
		}
	}
	n := 0
	for _, o := range outcomes {
		if last[o.Request+"/"+o.Decision] == o.Value {
			continue
		}
		if _, err := h.Append(o.Request, record.Event{Lane: o.Lane, Role: "outcomes", Type: EvOutcome, Detail: map[string]any{
			"decision": o.Decision, "kind": o.Kind, "value": o.Value, "why": o.Why}}); err != nil {
			return n, err
		}
		last[o.Request+"/"+o.Decision] = o.Value
		n++
	}
	return n, nil
}

func RecordOutcomes(h record.Home) (int, error) {
	var n int
	err := h.LockWait("outcomes", func() error {
		reqs, outcomes, err := loadAllOutcomes(h)
		if err != nil {
			return err
		}
		n, err = recordOutcomesLocked(h, reqs, outcomes)
		return err
	})
	return n, err
}

func RecordOutcomesFor(h record.Home, reqIDs ...string) (int, error) {
	var unique []string
	for _, id := range reqIDs {
		if id != "" && !slices.Contains(unique, id) {
			unique = append(unique, id)
		}
	}
	if len(unique) == 0 {
		return 0, nil
	}
	slices.Sort(unique)
	var n int
	err := h.LockWait("outcomes", func() error {
		reqs := make([]outcomeReq, 0, len(unique))
		needsLaterFrom := ""
		for _, id := range unique {
			r, err := loadOutcomeReq(h, id)
			if err != nil {
				return err
			}
			reqs = append(reqs, r)
			if needsLaterFrom == "" && r.repo != "" && slices.ContainsFunc(r.decisions, func(d record.Decision) bool { return d.Kind == "decided-for-you" }) {
				needsLaterFrom = r.id
			}
		}
		byID := make(map[string]outcomeReq, len(reqs))
		for _, r := range reqs {
			byID[r.id] = r
		}
		var laterAll []outcomeReq
		if needsLaterFrom != "" {
			ids, err := h.Requests()
			if err != nil {
				return err
			}
			for _, id := range ids {
				if id <= needsLaterFrom {
					continue
				}
				r, ok := byID[id]
				if !ok {
					if r, err = loadOutcomeReq(h, id); err != nil {
						return err
					}
					byID[id] = r
				}
				laterAll = append(laterAll, r)
			}
		}
		var outcomes []Outcome
		for _, r := range reqs {
			var later []outcomeReq
			if len(laterAll) > 0 {
				idx, _ := slices.BinarySearchFunc(laterAll, r.id, func(x outcomeReq, target string) int {
					return strings.Compare(x.id, target)
				})
				if idx < len(laterAll) && laterAll[idx].id == r.id {
					idx++
				}
				later = laterAll[idx:]
			}
			outcomes = append(outcomes, evalOutcomes(r, later)...)
		}
		var err error
		n, err = recordOutcomesLocked(h, reqs, outcomes)
		return err
	})
	return n, err
}
