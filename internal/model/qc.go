package model

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

var repairEntry = map[string][2]string{
	RepairFromStatic:       {"green", "repair"},
	RepairFromStaticTest:   {"analyzer", "tier-fix"},
	RepairFromVerification: {"green", "repair"},
	RepairFromReview:       {"analyzer", "review-fix"},
	RepairFromTierOverflow: {"analyzer", "tier-fix"},
	RepairFromMutation:     {"red", "mutant"},
}

var deepRepairEntry = map[string][2]string{
	RepairFromStatic:       {"engineer", "repair"},
	RepairFromStaticTest:   {"engineer", "repair"},
	RepairFromVerification: {"engineer", "repair"},
	RepairFromReview:       {"engineer", "review-fix"},
	RepairFromTierOverflow: {"engineer", "repair"},
	RepairFromMutation:     {"engineer", "mutant"},
}

func RepairOrPause(run Run, source string, findingsRef map[string]any) (string, error) {
	entry, ok := repairEntry[source]
	if ok && IsDeep(run) {
		entry = deepRepairEntry[source]
	}
	if !ok {
		sources := make([]string, 0, len(repairEntry))
		for s := range repairEntry {
			sources = append(sources, "'"+s+"'")
		}
		slices.Sort(sources)
		return "", fmt.Errorf("repair source must be one of [%s], got '%s'", strings.Join(sources, ", "), source)
	}
	b := budgets(run)
	b["repairs_used"] = Int(b["repairs_used"]) + 1
	tdd := Obj(run["tdd"])
	tdd["step"], tdd["mode"] = entry[0], entry[1]
	tdd["findings"] = map[string]any{"source": source, "report": findingsRef}
	attempts := map[string]any{}
	for _, step := range AttemptSteps {
		attempts[step] = 0
	}
	tdd["attempts"] = attempts
	if Int(b["repairs_used"]) <= Int(b["repair_cap"]) {
		return "tdd", Transition(run, "tdd")
	}
	run["prior_phase"] = "tdd"
	run["escalations"] = append(List(run["escalations"]), map[string]any{
		"question": fmt.Sprintf("repair cap exceeded: %d repairs used, %d allowed; the %s findings are in %s. Answer with guidance to continue.",
			Int(b["repairs_used"]), Int(b["repair_cap"]), source, Str(findingsRef["name"])),
		"kind": "repair-cap", "asked_at": nowS(), "answer": nil, "answered_at": nil,
	})
	return "paused", Transition(run, "paused")
}

const (
	QCStatic       = "static"
	QCVerification = "verification"
	QCVerifier     = "verifier"
	QCReview       = "review"
	QCPassedStep   = "passed"
)

func NewQC(run Run, commit string) map[string]any {
	static := make([]any, 0, len(List(run["static"])))
	for _, e := range List(run["static"]) {
		entry := Obj(e)
		static = append(static, map[string]any{"name": entry["name"], "command": entry["command"],
			"status": "pending", "commit": nil, "observation": nil})
	}
	qc := map[string]any{"commit": commit, "step": QCStatic, "static": static, "verification": nil, "at": nowS()}
	if len(static) == 0 {
		qc["step"] = QCVerification
	}
	return qc
}

func QCStepOf(run Run) string { return Str(Obj(run["qc"])["step"]) }

func NextStatic(run Run) map[string]any {
	for _, e := range List(Obj(run["qc"])["static"]) {
		if entry := Obj(e); entry["status"] != "passed" {
			return entry
		}
	}
	return nil
}

func CheckReviews(run Run) error {
	candidate := Str(Obj(run["candidate"])["commit"])
	if candidate == "" {
		return fmt.Errorf("check requires a pinned candidate")
	}
	for _, role := range StringList(run["required_reviews"]) {
		review := LatestReview(run, role, candidate)
		if review == nil {
			return fmt.Errorf("check requires an approving %s review on %.12s; none recorded", role, candidate)
		}
		if review["verdict"] != "approve" {
			return fmt.Errorf("check blocked: the latest %s review on %.12s is '%v'", role, candidate, review["verdict"])
		}
	}
	return nil
}

func QCPassed(run Run) bool {
	qc := Obj(run["qc"])
	candidate := Str(Obj(run["candidate"])["commit"])
	return candidate != "" && qc["commit"] == candidate && qc["step"] == QCPassedStep
}

func RecordMeasurements(run Run) map[string]any {
	b := budgets(run)
	tdd := Obj(run["tdd"])
	lintRuns := 0
	for _, h := range List(tdd["history"]) {
		entry := Obj(h)
		for _, key := range []string{"green_lint", "refactor_lint"} {
			if entry[key] != nil {
				lintRuns++
			}
		}
	}
	if Obj(tdd["final"])["lint"] != nil {
		lintRuns++
	}
	run["measurements"] = map[string]any{
		"wall_used_s":          math.Round(WallUsedS(run)*10) / 10,
		"ops_used":             Int(b["ops_used"]),
		"repairs_used":         Int(b["repairs_used"]),
		"cycles":               Int(tdd["cycle"]),
		"tdd_attempts":         Int(tdd["attempts_peak"]),
		"lint_runs":            lintRuns,
		"static":               len(List(run["static"])),
		"integrations":         Int(tdd["integrations"]),
		"integration_failures": len(List(tdd["integration_failures"])),
		"finished_at":          nowS(),
	}
	return Obj(run["measurements"])
}
