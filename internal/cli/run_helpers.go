package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func withRunLocks(h record.Home, req string, fn func() error) error {
	return h.LockRequest(record.LockRunMerge, req, func() error {
		return h.LockRequest(record.LockRun, req, fn)
	})
}

func blockingOnly(fs []record.Finding) []record.Finding {
	var out []record.Finding
	for _, f := range fs {
		if f.Severity == record.Blocking {
			out = append(out, f)
		}
	}
	return out
}

func conflictFindings(files []string) []record.Finding {
	var fs []record.Finding
	for _, f := range files {
		fs = append(fs, record.Finding{ID: "merge-conflict-" + f, Severity: record.Blocking, Path: f, Message: "text conflict with staging in " + f})
	}
	return fs
}

func loadShots(h record.Home, req, lane string) ([]qc.Shot, error) {
	events, err := h.Events(req)
	if err != nil {
		return nil, err
	}
	for _, ev := range slices.Backward(events) {
		if ev.Type != record.EvStepDone || ev.Lane != lane || ev.Step != orchestrator.QC {
			continue
		}
		return shotsOf(h, req, ev.Detail)
	}
	return nil, fmt.Errorf("lane %s has no QC pass to compare", lane)
}

// shotsOf reads the screen shots a QC outcome's detail points at (none when it has no shots).
func shotsOf(h record.Home, req string, detail map[string]any) ([]qc.Shot, error) {
	path, _ := detail["shots"].(string)
	if path == "" {
		return nil, nil
	}
	sum, _ := detail["shots_sha256"].(string)
	data, err := h.ReadBlob(req, record.Ref{Path: path, SHA256: sum})
	if err != nil {
		return nil, fmt.Errorf("the lane's screen shots: %w", err)
	}
	var shots []qc.Shot
	if err := json.Unmarshal(data, &shots); err != nil {
		return nil, fmt.Errorf("the lane's screen shots %s: %w", path, err)
	}
	return shots, nil
}

func e2eScenarioIDs(plan *analyzer.Plan) []string {
	ids := []string{}
	if plan == nil {
		return ids
	}
	for _, m := range plan.Criteria {
		if m.Tier == "e2e" {
			ids = append(ids, m.ID)
		}
	}
	return ids
}

func planWaiverKey(plan *analyzer.Plan) (string, error) {
	raw, err := store.Canonical(plan)
	if err != nil {
		return "", err
	}
	return store.SHA256(raw), nil
}

func resolveDiffCapGate(h record.Home, req, lane string, configuredCap int, plan *analyzer.Plan, au project.Autonomy) (int, *orchestrator.Outcome, error) {
	if configuredCap <= 0 {
		return 0, nil, nil
	}
	if plan == nil || strings.TrimSpace(plan.SizeWaiver) == "" {
		return configuredCap, nil, nil
	}
	waiver := strings.TrimSpace(plan.SizeWaiver)
	key, err := planWaiverKey(plan)
	if err != nil {
		return 0, nil, err
	}
	ok, err := approvals(h, req, lane, key)
	if err != nil {
		return 0, nil, err
	}
	if ok[mergepolicy.DiffCapWaiver] != "" {
		return 0, nil, nil
	}
	why := fmt.Sprintf("plan asks to waive the %d-line diff cap: %s", configuredCap, waiver)
	wouldWait := !au.Waits(mergepolicy.DiffCapWaiver)
	if _, err := h.Append(req, record.Event{Lane: lane, Step: orchestrator.Engineer, Type: mergepolicy.EvMatch, Detail: map[string]any{
		"rule": mergepolicy.DiffCapWaiver, "why": why, "approver": mergepolicy.ByAcceptor, "patch_id": key, "would_wait": wouldWait,
	}}); err != nil {
		return 0, nil, err
	}
	if wouldWait {
		return 0, nil, nil
	}
	return 0, &orchestrator.Outcome{
		Parked: true,
		Findings: []record.Finding{{
			ID: "policy-" + mergepolicy.DiffCapWaiver, Severity: record.Blocking, Rule: mergepolicy.DiffCapWaiver,
			Message: fmt.Sprintf("%s needs the OK of the %s: %s. Approve with `t12 approve --home %s --request %s --lane %s --rule %s --by NAME`, or send it back with `--send-back WHY`",
				mergepolicy.DiffCapWaiver, mergepolicy.ByAcceptor, why, h.Dir, req, lane, mergepolicy.DiffCapWaiver),
		}},
	}, nil
}

func analyzerCriteria(c spec.Change, t strategist.Task) []analyzer.Criterion {
	scope := taskChange(c, t)
	owned := map[string]bool{}
	for _, id := range t.Criteria {
		owned[id] = true
	}
	var criteria []analyzer.Criterion
	for _, l := range scope.Requirements() {
		cr := analyzer.Criterion{Title: l.Requirement.Title}
		if len(owned) == 0 || owned[l.Requirement.ID] {
			cr.ID = l.Requirement.ID
		}
		for _, s := range l.Requirement.Scenarios {
			cr.Scenarios = append(cr.Scenarios, analyzer.Scenario{ID: s.ID, Name: s.Name})
		}
		if cr.ID != "" || len(cr.Scenarios) > 0 {
			criteria = append(criteria, cr)
		}
	}
	return criteria
}

func taskChange(c spec.Change, t strategist.Task) spec.Change {
	keep := map[string]bool{}
	for _, id := range t.Criteria {
		keep[id] = true
	}
	out := c
	out.Capabilities = nil
	for _, cp := range c.Capabilities {
		var reqs []spec.Requirement
		for _, r := range cp.Requirements {
			r.Scenarios = slices.DeleteFunc(slices.Clone(r.Scenarios), func(s spec.Scenario) bool { return !keep[s.ID] })
			if !keep[r.ID] && len(r.Scenarios) == 0 {
				continue
			}
			reqs = append(reqs, r)
		}
		if len(reqs) > 0 {
			cp.Requirements = reqs
			out.Capabilities = append(out.Capabilities, cp)
		}
	}
	return out
}

func joinBrief(parts ...string) string {
	var nonEmpty []string
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			nonEmpty = append(nonEmpty, s)
		}
	}
	return strings.Join(nonEmpty, "\n\n")
}

func writeFiles(dir string, files map[string]string) error {
	for rel, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return err
		}
	}
	return nil
}
