package deslop

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/manifesto"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	RecurringRunsMin  = 3
	GuardrailPrefix   = "guardrail-"
	ActionPromote     = "promote-blocking"
	ActionDemote      = "demote-advisory"
	ActionAddGuard    = "add-guardrail"
	StatusProposed    = "proposed"
	StatusApproved    = "approved"
	StatusRejected    = "rejected"
)

type GuardrailProposal struct {
	Name       string    `json:"name"`
	Kind       string    `json:"kind"`
	Rule       string    `json:"rule"`
	Action     string    `json:"action"`
	Manifesto  []string  `json:"manifesto,omitempty"`
	Hits       int       `json:"hits"`
	Runs       int       `json:"runs"`
	Propose    string    `json:"propose"`
	Status     string    `json:"status"`
	Written    time.Time `json:"written"`
	Evidence   []string  `json:"evidence,omitempty"`
	ApprovedBy string    `json:"approved_by,omitempty"`
	RejectedBy string    `json:"rejected_by,omitempty"`
	Why        string    `json:"why,omitempty"`
}

func ProposalDir(h record.Home) string { return filepath.Join(h.Dir, "proposals") }

func GuardrailName(action, rule string) string {
	slug := strings.NewReplacer("/", "-", ":", "-", " ", "-", "_", "-").Replace(strings.ToLower(rule))
	return GuardrailPrefix + action + "-" + slug + ".json"
}

func GuardrailProposals(h record.Home) (map[string]GuardrailProposal, []string, error) {
	if h.Dir == "" {
		return map[string]GuardrailProposal{}, nil, nil
	}
	dir := ProposalDir(h)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return map[string]GuardrailProposal{}, nil, nil
	}
	if err != nil {
		return nil, []string{fmt.Sprintf("read guardrail proposals %s: %v", dir, err)}, err
	}
	out := map[string]GuardrailProposal{}
	var parseErrs []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), GuardrailPrefix) || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			parseErrs = append(parseErrs, fmt.Sprintf("%s: %v", e.Name(), err))
			continue
		}
		var p GuardrailProposal
		if err := json.Unmarshal(data, &p); err != nil {
			parseErrs = append(parseErrs, fmt.Sprintf("parse %s: %v", e.Name(), err))
			continue
		}
		if p.Name == "" {
			p.Name = e.Name()
		}
		out[e.Name()] = p
	}
	return out, parseErrs, nil
}

func SaveGuardrailProposal(h record.Home, name string, p GuardrailProposal) error {
	if !slices.Contains([]string{StatusProposed, StatusApproved, StatusRejected}, p.Status) {
		return fmt.Errorf("guardrail proposal status %q", p.Status)
	}
	if !strings.HasPrefix(name, GuardrailPrefix) || !strings.HasSuffix(name, ".json") {
		return fmt.Errorf("guardrail proposal name %q must match guardrail-*.json", name)
	}
	p.Name = name
	dir := ProposalDir(h)
	if err := store.MkdirPrivate(dir); err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return store.AtomicWrite(filepath.Join(dir, name), append(data, '\n'), 0o600)
}

func DecideGuardrail(h record.Home, name string, approve bool, by, why string) (GuardrailProposal, error) {
	if by == "" || why == "" {
		return GuardrailProposal{}, fmt.Errorf("operator and reason are required")
	}
	proposals, parseErrs, err := GuardrailProposals(h)
	if err != nil {
		return GuardrailProposal{}, err
	}
	if len(parseErrs) > 0 {
		return GuardrailProposal{}, fmt.Errorf("guardrail proposals unreadable: %s", strings.Join(parseErrs, "; "))
	}
	p, ok := proposals[name]
	if !ok {
		return GuardrailProposal{}, fmt.Errorf("no guardrail proposal %q", name)
	}
	if p.Status != StatusProposed {
		return GuardrailProposal{}, fmt.Errorf("proposal %s is already %s", name, p.Status)
	}
	if approve {
		p.Status = StatusApproved
		p.ApprovedBy = by
	} else {
		p.Status = StatusRejected
		p.RejectedBy = by
	}
	p.Why = why
	if err := SaveGuardrailProposal(h, name, p); err != nil {
		return GuardrailProposal{}, err
	}
	return p, nil
}

func EffectiveStatuses(h record.Home) (map[string]string, []string) {
	proposals, errs, err := GuardrailProposals(h)
	if err != nil && len(errs) == 0 {
		errs = append(errs, err.Error())
	}
	return effectiveFromProposals(proposals), errs
}

func effectiveFromProposals(proposals map[string]GuardrailProposal) map[string]string {
	out := map[string]string{}
	names := make([]string, 0, len(proposals))
	for n := range proposals {
		names = append(names, n)
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(proposals[a].Written.Compare(proposals[b].Written), cmp.Compare(a, b))
	})
	for _, n := range names {
		p := proposals[n]
		if p.Status != StatusApproved {
			continue
		}
		switch p.Action {
		case ActionPromote, ActionAddGuard:
			out[p.Rule] = "blocking"
		case ActionDemote:
			out[p.Rule] = "advisory"
		}
	}
	return out
}

func guardrailState(h record.Home) (map[string]string, []GuardrailProposal, []string) {
	proposals, errs, err := GuardrailProposals(h)
	if err != nil && len(errs) == 0 {
		errs = append(errs, err.Error())
	}
	effective := effectiveFromProposals(proposals)
	var escaped []GuardrailProposal
	for _, p := range proposals {
		if p.Status == StatusApproved && p.Action == ActionAddGuard && strings.HasPrefix(p.Rule, "escaped:") && effective[p.Rule] == "blocking" {
			escaped = append(escaped, p)
		}
	}
	slices.SortFunc(escaped, func(a, b GuardrailProposal) int {
		return cmp.Compare(a.Rule, b.Rule)
	})
	return effective, escaped, errs
}

func coveredByExisting(existing map[string]GuardrailProposal, effective map[string]string, c GuardrailProposal) bool {
	if prev, ok := existing[c.Name]; ok && prev.Status != StatusProposed {
		return true
	}
	if effective[c.Rule] == "blocking" && (c.Action == ActionPromote || c.Action == ActionAddGuard) {
		return true
	}
	if effective[c.Rule] == "advisory" && c.Action == ActionDemote {
		return true
	}
	for _, prev := range existing {
		if prev.Rule == c.Rule && prev.Action == c.Action && prev.Status != StatusProposed {
			return true
		}
	}
	return false
}

func syncGuardrails(h record.Home, pack Pack, stats map[string]Stats, now time.Time) ([]GuardrailProposal, []string) {
	if len(stats) == 0 || h.Dir == "" {
		return nil, nil
	}
	existing, errs, readErr := GuardrailProposals(h)
	if readErr != nil && len(errs) == 0 {
		errs = append(errs, readErr.Error())
	}
	effective := effectiveFromProposals(existing)
	rules := map[string]Rule{}
	for _, r := range pack.Rules {
		rules[r.ID] = r
	}
	var candidates []GuardrailProposal
	for _, r := range pack.Rules {
		effRule := r
		if st, ok := effective[r.ID]; ok {
			effRule.Status = st
		}
		s := stats[r.ID]
		if text := Proposal(effRule, s); text != "" {
			action := ActionPromote
			if effRule.Status == "blocking" {
				action = ActionDemote
			}
			candidates = append(candidates, GuardrailProposal{
				Name:      GuardrailName(action, r.ID),
				Kind:      "guardrail-slop",
				Rule:      r.ID,
				Action:    action,
				Manifesto: manifesto.NormalizeIDs(append([]string{"#21"}, r.Manifesto...)),
				Hits:      s.Hits,
				Runs:      len(s.Requests),
				Propose:   text,
				Status:    StatusProposed,
				Written:   now,
				Evidence:  slices.Clone(s.Requests),
			})
			continue
		}
		if effRule.Status == "advisory" && len(s.Requests) >= RecurringRunsMin {
			action := ActionAddGuard
			if r.Severity == record.Blocking {
				action = ActionPromote
			}
			candidates = append(candidates, GuardrailProposal{
				Name:      GuardrailName("recurring", r.ID),
				Kind:      "guardrail-slop",
				Rule:      r.ID,
				Action:    action,
				Manifesto: manifesto.NormalizeIDs(append([]string{"#21"}, r.Manifesto...)),
				Hits:      s.Hits,
				Runs:      len(s.Requests),
				Propose:   fmt.Sprintf("Promote or harden %s: recurred %d time(s) across %d runs (%s)", r.ID, s.Hits, len(s.Requests), strings.Join(s.Requests, ", ")),
				Status:    StatusProposed,
				Written:   now,
				Evidence:  slices.Clone(s.Requests),
			})
		}
	}
	var agentRules []string
	for ruleID := range stats {
		if _, isPack := rules[ruleID]; !isPack && strings.HasPrefix(ruleID, "DS-agent-") {
			agentRules = append(agentRules, ruleID)
		}
	}
	slices.Sort(agentRules)
	for _, ruleID := range agentRules {
		if effective[ruleID] == "blocking" {
			continue
		}
		s := stats[ruleID]
		if len(s.Requests) < RecurringRunsMin {
			continue
		}
		pat := strings.TrimPrefix(ruleID, "DS-agent-")
		candidates = append(candidates, GuardrailProposal{
			Name:      GuardrailName("recurring", ruleID),
			Kind:      "guardrail-slop",
			Rule:      ruleID,
			Action:    ActionAddGuard,
			Manifesto: manifesto.NormalizeIDs(append([]string{"#21"}, manifesto.ForDeslopPattern(pat)...)),
			Hits:      s.Hits,
			Runs:      len(s.Requests),
			Propose:   fmt.Sprintf("Add a deterministic script guardrail for %s: found %d time(s) across %d runs (%s)", ruleID, s.Hits, len(s.Requests), strings.Join(s.Requests, ", ")),
			Status:    StatusProposed,
			Written:   now,
			Evidence:  slices.Clone(s.Requests),
		})
	}
	var active []GuardrailProposal
	for _, c := range candidates {
		if coveredByExisting(existing, effective, c) {
			continue
		}
		if err := SaveGuardrailProposal(h, c.Name, c); err != nil {
			errs = append(errs, fmt.Sprintf("save %s: %v", c.Name, err))
			continue
		}
		active = append(active, c)
	}
	return active, errs
}
