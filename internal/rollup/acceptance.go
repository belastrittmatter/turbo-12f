package rollup

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
)

func Plan(h record.Home, req, lane string) (*analyzer.Plan, error) {
	events, err := h.Events(req)
	if err != nil {
		return nil, err
	}
	return PlanFromEvents(h, req, events, lane)
}

func PlanFromEvents(h record.Home, req string, events []record.Event, lane string) (*analyzer.Plan, error) {
	for _, ev := range slices.Backward(events) {
		if ev.Type != record.EvStepDone || ev.Lane != lane || ev.Step != orchestrator.Analyze {
			continue
		}
		path, _ := ev.Detail["plan"].(string)
		sum, _ := ev.Detail["plan_sha256"].(string)
		data, err := h.ReadBlob(req, record.Ref{Path: path, SHA256: sum})
		if err != nil {
			return nil, fmt.Errorf("the lane's plan: %w", err)
		}
		var p analyzer.Plan
		if err := json.Unmarshal(data, &p); err != nil {
			return nil, fmt.Errorf("the lane's plan %s: %w", path, err)
		}
		return &p, nil
	}
	return nil, fmt.Errorf("lane %s has no plan: the Analyze step has not passed", lane)
}

type AcceptanceRow struct {
	Lane, Task string
	ID, Name   string
	Tier, Test string
	Code       []string
	Result     string
}

func Acceptance(h record.Home, req string) ([]AcceptanceRow, error) {
	d, err := load(h, req)
	if err != nil {
		return nil, err
	}
	var rows []AcceptanceRow
	for _, t := range d.tasks() {
		plan, err := Plan(h, req, t.Lane)
		if err != nil {
			continue
		}
		result := "not checked yet"
		for _, r := range d.reports {
			if r.Lane != t.Lane || r.Role != "qc" {
				continue
			}
			result = "tests fail"
			if r.Verdict == record.Pass {
				result = "tests pass"
			}
		}
		switch t.State {
		case StateOnTest:
			result = "on the test site"
		case StateLive:
			result = "live"
		}
		var code []string
		for _, f := range plan.Files {
			code = append(code, f.Path)
		}
		for _, m := range plan.Criteria {
			rows = append(rows, AcceptanceRow{Lane: t.Lane, Task: t.Title, ID: m.ID, Name: m.Name, Tier: m.Tier, Test: m.Test, Code: code, Result: result})
		}
	}
	return rows, nil
}
