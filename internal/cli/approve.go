package cli

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"os/user"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func init() {
	commands["approve"] = command{"[--home DIR] --conversation ID --lane LANE --by NAME [--rule RULE] [--send-back TEXT [--observer]]", cmdApprove}
}

func approvals(h record.Home, req, lane, patchID string) (map[string]string, error) {
	events, err := h.Events(req)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, e := range events {
		if e.Type == mergepolicy.EvApproval && e.Lane == lane && e.Detail["patch_id"] == patchID {
			rule, _ := e.Detail["rule"].(string)
			out[rule], _ = e.Detail["by"].(string)
		}
	}
	return out, nil
}

type parkedState struct {
	step    string
	waiting string
}

func parkedLaneStates(h record.Home, req string) (map[string]parkedState, error) {
	events, err := h.Events(req)
	if err != nil {
		return nil, err
	}
	out := map[string]parkedState{}
	for _, e := range events {
		switch {
		case e.Type == orchestrator.EvParked:
			out[e.Lane] = parkedState{step: cmp.Or(e.Step, orchestrator.Policy), waiting: str(e.Detail["waiting_for"])}
		case e.Type == record.EvStepDone:
			if p, ok := out[e.Lane]; ok && e.Step == p.step {
				delete(out, e.Lane)
			}
		case e.Type == orchestrator.EvSendBack:
			if p, ok := out[e.Lane]; ok && str(e.Detail["from"]) == p.step {
				delete(out, e.Lane)
			}
		}
	}
	return out, nil
}

func parkedLanes(h record.Home, req string) (map[string]string, error) {
	states, err := parkedLaneStates(h, req)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(states))
	for lane, p := range states {
		out[lane] = p.waiting
	}
	return out, nil
}

func acceptorOf(h record.Home, req string) (string, error) {
	events, err := h.Events(req)
	if err != nil {
		return "", err
	}
	acceptor := ""
	for _, e := range events {
		if e.Type == record.EvConfirmed {
			acceptor, _ = e.Detail["by"].(string)
		}
	}
	return acceptor, nil
}

type waitingMatch struct{ rule, why, approver, patch string }

func waitingMatches(h record.Home, req, lane string) ([]waitingMatch, error) {
	events, err := h.Events(req)
	if err != nil {
		return nil, err
	}
	var pending, parked []waitingMatch
	for _, e := range events {
		if e.Lane != lane {
			continue
		}
		switch {
		case e.Type == mergepolicy.EvMatch && e.Detail["would_wait"] != true:
			m := waitingMatch{rule: str(e.Detail["rule"]), why: str(e.Detail["why"]), approver: str(e.Detail["approver"]), patch: str(e.Detail["patch_id"])}
			pending = append(slices.DeleteFunc(pending, func(p waitingMatch) bool { return p.rule == m.rule }), m)
		case e.Type == orchestrator.EvParked:
			parked, pending = pending, nil
		}
	}
	return parked, nil
}

func cmdApprove(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "conversation id")
	lane := set.String("lane", "", "the parked lane")
	by := set.String("by", "", "who approves")
	rule := set.String("rule", "", "the merge_policy rule to approve (default: every rule the lane waits on)")
	sendBack := set.String("send-back", "", "send the change back instead, saying why (costs one retry token)")
	byObserver := set.Bool("observer", false, "the Observer sends back for --by (t12 ui passes it)")
	if err := parse(set, args, "conversation", "lane", "by"); err != nil {
		return err
	}
	h, unlock, err := e.openActiveHome(*home)
	if err != nil {
		return err
	}
	defer unlock()
	parked, err := parkedLaneStates(h, *req)
	if err != nil {
		return err
	}
	p, ok := parked[*lane]
	if !ok {
		return fmt.Errorf("lane %s of %s is not waiting for an approval", *lane, *req)
	}
	if *sendBack != "" {
		detail := map[string]any{
			"from": p.step, "to": orchestrator.Analyze, "kind": "retry-token", "free": false,
			"hash": "approval-" + *lane, "resume": fmt.Sprintf("%s sent the change back instead of approving it: %s", *by, *sendBack),
		}
		if *byObserver {
			detail["by"] = "observer"
		}
		_, err := h.Append(*req, record.Event{Lane: *lane, Step: orchestrator.Analyze, Type: orchestrator.EvSendBack, Detail: detail})
		if err == nil {
			fmt.Fprintf(e.stdout, "sent %s back to the Analyzer (one retry token); run the request again\n", *lane)
		}
		return err
	}
	acceptor, err := acceptorOf(h, *req)
	if err != nil {
		return err
	}
	matches, err := waitingMatches(h, *req, *lane)
	if err != nil {
		return err
	}
	b, err := boundProject(h, *req)
	if err != nil {
		return err
	}
	_, prefs, err := project.LoadRepo(b.repo)
	if err != nil {
		return err
	}
	operator := ""
	if u, err := user.Current(); err == nil {
		operator = u.Username
	}
	var approved, refused []string
	patch := ""
	for _, m := range matches {
		if *rule != "" && m.rule != *rule {
			continue
		}
		allowed := *by == acceptor
		if m.approver == mergepolicy.ByOperator {
			allowed = *by == operator || slices.Contains(prefs.MergePolicy.Approvers, *by)
		}
		if !allowed {
			refused = append(refused, fmt.Sprintf("%s needs the %s", m.rule, m.approver))
			continue
		}
		if _, err := h.Append(*req, record.Event{Lane: *lane, Type: mergepolicy.EvApproval, Detail: map[string]any{
			"rule": m.rule, "patch_id": m.patch, "by": *by, "why": m.why,
		}}); err != nil {
			return err
		}
		approved, patch = append(approved, m.rule), m.patch
	}
	if len(approved) == 0 {
		if len(refused) > 0 {
			return fmt.Errorf("%s may not approve these: %s", *by, strings.Join(refused, "; "))
		}
		return errors.New("no waiting rule matched: check --rule")
	}
	fmt.Fprintf(e.stdout, "approved %s for lane %s (patch %.12s); run the request again\n", strings.Join(approved, ", "), *lane, patch)
	if len(refused) > 0 {
		fmt.Fprintf(e.stdout, "still waiting: %s\n", strings.Join(refused, "; "))
	}
	return nil
}
