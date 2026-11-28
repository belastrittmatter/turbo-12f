package model

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// repairEntry is where a repair puts the tdd loop: the step and the mode.
var repairEntry = map[string][2]string{
	RepairFromStatic:       {"green", "repair"},
	RepairFromStaticTest:   {"analyzer", "tier-fix"},
	RepairFromVerification: {"green", "repair"},
	RepairFromReview:       {"analyzer", "review-fix"},
	RepairFromTierOverflow: {"analyzer", "tier-fix"},
	RepairFromMutation:     {"red", "mutant"},
}

// deepRepairEntry is where a repair puts a deep run: every source goes to the engineer.
var deepRepairEntry = map[string][2]string{
	RepairFromStatic:       {"engineer", "repair"},
	RepairFromStaticTest:   {"engineer", "repair"},
	RepairFromVerification: {"engineer", "repair"},
	RepairFromReview:       {"engineer", "review-fix"},
	RepairFromTierOverflow: {"engineer", "repair"},
	RepairFromMutation:     {"engineer", "mutant"},
}

// RepairOrPause is the one place a failed QC step, a changes-requested review or a surviving
// mutant sends the run back into the tdd loop: green in repair mode, the analyzer in review-fix
// or tier-fix mode, or red in mutant mode, with findingsRef as its findings. That is one repair. Past the repair cap the run
// pauses with an escalation of kind "repair-cap" instead, and resumes into the same tdd
// step. It returns the run's new phase, "tdd" or "paused".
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

// The steps of QC, in order. A candidate leaves QC when every step has passed.
const (
	QCStatic       = "static"
	QCVerification = "verification"
	// QCVerifier is the live-check part of verification: the verifier worker runs after the e2e
	// tier has passed or been skipped.
	QCVerifier   = "verifier"
	QCReview     = "review"
	QCPassedStep = "passed"
)

// NewQC is the QC record of a freshly pinned candidate: every static check pending, the first
// step next. It replaces the whole record, so nothing of an earlier candidate survives.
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

// QCStepOf is the QC step the run is at, "" when it has no QC record.
func QCStepOf(run Run) string { return Str(Obj(run["qc"])["step"]) }

// NextStatic is the first static check that has not passed, nil when none is left.
func NextStatic(run Run) map[string]any {
	for _, e := range List(Obj(run["qc"])["static"]) {
		if entry := Obj(e); entry["status"] != "passed" {
			return entry
		}
	}
	return nil
}

// CheckReviews: certification needs an approving review for every required role, on the
// current candidate. A changes-requested review newer than the latest approval blocks; a
// missing review blocks.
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

// QCPassed says every QC step cleared the candidate commit: static, verification (or its recorded
// skip) and every required review.
func QCPassed(run Run) bool {
	qc := Obj(run["qc"])
	candidate := Str(Obj(run["candidate"])["commit"])
	return candidate != "" && qc["commit"] == candidate && qc["step"] == QCPassedStep
}

// RecordMeasurements snapshots what a run actually used, at a terminal transition.
// Calibration reads these; a run without measurements calibrates nothing.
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
