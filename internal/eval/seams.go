package eval

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/dag"
	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/served"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	SeamContextToPlan  = "context-to-plan"
	SeamSplit          = "split"
	SeamSendBackWaiver = "sendback-waiver"
	SeamReleaseBisect  = "release-bisect"
)

type SeamIssue struct {
	Seam    string `json:"seam"`
	Rule    string `json:"rule"`
	Lane    string `json:"lane,omitempty"`
	Message string `json:"message"`
}

type SeamReport struct {
	Request string      `json:"request"`
	Passed  bool        `json:"passed"`
	Issues  []SeamIssue `json:"issues,omitempty"`
}

func verifySeamRequest(h record.Home, req, seam string) *SeamIssue {
	if strings.TrimSpace(h.Dir) == "" || strings.TrimSpace(req) == "" {
		return &SeamIssue{Seam: seam, Rule: "request-not-found", Message: fmt.Sprintf("missing home=%q or request=%q", h.Dir, req)}
	}
	if info, err := os.Stat(h.RequestDir(req)); err != nil || !info.IsDir() {
		return &SeamIssue{Seam: seam, Rule: "request-not-found", Message: fmt.Sprintf("request %s does not exist under %s", req, h.Dir)}
	}
	return nil
}

func CheckAllSeams(h record.Home, req string, tokensPerTask int) SeamReport {
	if iss := verifySeamRequest(h, req, "request"); iss != nil {
		return SeamReport{
			Request: req,
			Passed:  false,
			Issues:  []SeamIssue{*iss},
		}
	}
	var issues []SeamIssue
	issues = append(issues, CheckContextToPlanSeam(h, req)...)
	issues = append(issues, CheckSplitSeam(h, req)...)
	issues = append(issues, CheckSendBackAndWaiverSeam(h, req, tokensPerTask)...)
	issues = append(issues, CheckReleaseBisectSeam(h, req)...)
	return SeamReport{
		Request: req,
		Passed:  len(issues) == 0,
		Issues:  issues,
	}
}

func CheckContextToPlanSeam(h record.Home, req string) []SeamIssue {
	if iss := verifySeamRequest(h, req, SeamContextToPlan); iss != nil {
		return []SeamIssue{*iss}
	}
	events, err := h.Events(req)
	if err != nil {
		return []SeamIssue{{Seam: SeamContextToPlan, Rule: "events-read-error", Message: err.Error()}}
	}

	var issues []SeamIssue
	repo, changeID, commit, hasSpec := findSpecCoordinates(events)
	tasks, dups := topLevelPlanTasks(events)
	for _, id := range dups {
		issues = append(issues, SeamIssue{
			Seam:    SeamContextToPlan,
			Rule:    "duplicate-task-id",
			Lane:    id,
			Message: fmt.Sprintf("duplicate top-level task-added event for lane %q", id),
		})
	}
	if hasSpec && len(tasks) == 0 {
		issues = append(issues, SeamIssue{
			Seam:    SeamContextToPlan,
			Rule:    "empty-dag",
			Message: "confirmed spec has no top-level task-added DAG entries",
		})
	}
	if len(tasks) > 0 && !hasSpec {
		issues = append(issues, SeamIssue{
			Seam:    SeamContextToPlan,
			Rule:    "missing-confirmed-spec",
			Message: "task DAG exists without a non-draft spec-written or confirmed event",
		})
	}

	issues = append(issues, checkTaskDAG(SeamContextToPlan, tasks, nil)...)

	if !hasSpec || len(tasks) == 0 {
		return issues
	}
	if repo == "" || changeID == "" {
		issues = append(issues, SeamIssue{
			Seam:    SeamContextToPlan,
			Rule:    "missing-project-binding",
			Message: fmt.Sprintf("cannot load spec change %q: repo=%q change=%q", changeID, repo, changeID),
		})
		return issues
	}
	ch, err := loadChangeAt(repo, commit, changeID)
	if err != nil {
		issues = append(issues, SeamIssue{
			Seam:    SeamContextToPlan,
			Rule:    "spec-load-error",
			Message: fmt.Sprintf("failed to load spec %q (%s): %v", changeID, commit, err),
		})
		return issues
	}
	covered := map[string]bool{}
	for _, t := range tasks {
		for _, c := range t.Criteria {
			covered[strings.TrimSpace(c)] = true
		}
	}
	for _, loc := range ch.Requirements() {
		r := loc.Requirement
		if !covered[r.ID] {
			issues = append(issues, SeamIssue{
				Seam:    SeamContextToPlan,
				Rule:    "missing-criterion-coverage",
				Message: fmt.Sprintf("requirement %s (capability %s) is not covered by any top-level task", r.ID, loc.Capability),
			})
		}
		for _, s := range r.Scenarios {
			if !covered[s.ID] {
				issues = append(issues, SeamIssue{
					Seam:    SeamContextToPlan,
					Rule:    "missing-criterion-coverage",
					Message: fmt.Sprintf("scenario %s of requirement %s is not covered by any top-level task", s.ID, r.ID),
				})
			}
		}
	}
	return issues
}

func CheckSplitSeam(h record.Home, req string) []SeamIssue {
	if iss := verifySeamRequest(h, req, SeamSplit); iss != nil {
		return []SeamIssue{*iss}
	}
	events, err := h.Events(req)
	if err != nil {
		return []SeamIssue{{Seam: SeamSplit, Rule: "events-read-error", Message: err.Error()}}
	}

	var issues []SeamIssue
	repo, changeID, commit, hasSpec := findSpecCoordinates(events)
	var ch *spec.Change
	if hasSpec && repo != "" && changeID != "" {
		if loaded, loadErr := loadChangeAt(repo, commit, changeID); loadErr == nil {
			ch = &loaded
		}
	}

	tasksByID := map[string]strategist.Task{}
	childrenByParent := map[string][]strategist.Task{}
	for _, e := range events {
		if e.Type != orchestrator.EvTaskAdded {
			continue
		}
		if fixes, _ := e.Detail["fixes"].(string); fixes != "" {
			continue
		}
		t := taskFromDetail(e.Lane, e.Detail)
		tasksByID[t.ID] = t
		if t.Parent != "" {
			childrenByParent[t.Parent] = append(childrenByParent[t.Parent], t)
		}
	}

	planByLane := map[string]*analyzer.Plan{}
	for _, e := range events {
		if e.Type != record.EvStepDone || e.Step != orchestrator.Analyze {
			continue
		}
		planPath, _ := e.Detail["plan"].(string)
		planSHA, _ := e.Detail["plan_sha256"].(string)
		if strings.TrimSpace(planPath) == "" {
			issues = append(issues, SeamIssue{
				Seam:    SeamSplit,
				Rule:    "invalid-plan-blob",
				Lane:    e.Lane,
				Message: fmt.Sprintf("lane %s analyze step-done is missing plan blob path", e.Lane),
			})
			continue
		}
		raw, err := h.ReadBlob(req, record.Ref{Path: planPath, SHA256: planSHA})
		if err != nil {
			issues = append(issues, SeamIssue{
				Seam:    SeamSplit,
				Rule:    "invalid-plan-blob",
				Lane:    e.Lane,
				Message: fmt.Sprintf("lane %s plan blob %q invalid: %v", e.Lane, planPath, err),
			})
			continue
		}
		var plan analyzer.Plan
		if err := json.Unmarshal(raw, &plan); err != nil {
			issues = append(issues, SeamIssue{
				Seam:    SeamSplit,
				Rule:    "invalid-plan-blob",
				Lane:    e.Lane,
				Message: fmt.Sprintf("lane %s plan blob %q unmarshal failed: %v", e.Lane, planPath, err),
			})
			continue
		}
		planByLane[e.Lane] = &plan
	}

	for _, e := range events {
		if e.Type != orchestrator.EvLaneSplit {
			continue
		}
		issues = append(issues, checkOneSplit(e, tasksByID, childrenByParent, planByLane, ch)...)
	}
	return issues
}

func checkOneSplit(
	e record.Event,
	tasksByID map[string]strategist.Task,
	childrenByParent map[string][]strategist.Task,
	planByLane map[string]*analyzer.Plan,
	ch *spec.Change,
) []SeamIssue {
	var issues []SeamIssue
	parent := e.Lane
	into := detailStrings(e.Detail["into"])
	parentTask, ok := tasksByID[parent]
	if !ok {
		issues = append(issues, SeamIssue{
			Seam:    SeamSplit,
			Rule:    "split-unknown-parent",
			Lane:    parent,
			Message: fmt.Sprintf("lane-split on unknown parent lane %q", parent),
		})
		return issues
	}
	if len(into) < 2 {
		issues = append(issues, SeamIssue{
			Seam:    SeamSplit,
			Rule:    "split-too-few-children",
			Lane:    parent,
			Message: fmt.Sprintf("lane %s split has %d child(ren); need >= 2", parent, len(into)),
		})
	}

	intoSet := map[string]int{}
	children := make([]strategist.Task, 0, len(into))
	for _, cid := range into {
		intoSet[cid]++
		if intoSet[cid] > 1 {
			issues = append(issues, SeamIssue{
				Seam:    SeamSplit,
				Rule:    "split-child-mismatch",
				Lane:    parent,
				Message: fmt.Sprintf("lane %s lane-split repeats child %q", parent, cid),
			})
			continue
		}
		child, exists := tasksByID[cid]
		if !exists {
			issues = append(issues, SeamIssue{
				Seam:    SeamSplit,
				Rule:    "split-child-mismatch",
				Lane:    parent,
				Message: fmt.Sprintf("lane %s split references missing child task %q", parent, cid),
			})
			continue
		}
		if child.Parent != parent {
			issues = append(issues, SeamIssue{
				Seam:    SeamSplit,
				Rule:    "split-child-mismatch",
				Lane:    cid,
				Message: fmt.Sprintf("child task %q has parent %q, want %q", cid, child.Parent, parent),
			})
		}
		children = append(children, child)
	}
	for _, declaredChild := range childrenByParent[parent] {
		if intoSet[declaredChild.ID] == 0 {
			issues = append(issues, SeamIssue{
				Seam:    SeamSplit,
				Rule:    "split-child-mismatch",
				Lane:    declaredChild.ID,
				Message: fmt.Sprintf("child task %q has parent %q but is absent from lane-split into=%v", declaredChild.ID, parent, into),
			})
		}
	}
	if len(children) == 0 {
		return issues
	}

	allowedExternal := map[string]bool{}
	for id := range tasksByID {
		if id != parent && intoSet[id] == 0 {
			allowedExternal[id] = true
		}
	}
	issues = append(issues, checkTaskDAG(SeamSplit, children, allowedExternal)...)

	plan := planByLane[parent]
	reqScenarios, scenarioOwner := scenarioRelations(ch)
	parentKnown := map[string]bool{}
	parentReqs := map[string]bool{}
	expectedScenarios := map[string]bool{}
	for _, pid := range parentTask.Criteria {
		pid = strings.TrimSpace(pid)
		if pid == "" {
			continue
		}
		parentKnown[pid] = true
		if owner, isScen := scenarioOwner[pid]; isScen {
			expectedScenarios[pid] = true
			parentReqs[owner] = true
		} else {
			parentReqs[pid] = true
			for _, sid := range reqScenarios[pid] {
				parentKnown[sid] = true
				expectedScenarios[sid] = true
			}
		}
	}

	childSeen := map[string]int{}
	anyHoldsAll := false
	for _, child := range children {
		if len(child.Criteria) == 0 {
			issues = append(issues, SeamIssue{
				Seam:    SeamSplit,
				Rule:    "split-empty-child-criteria",
				Lane:    child.ID,
				Message: fmt.Sprintf("split child %q has empty criteria", child.ID),
			})
		}
		childUnique := map[string]bool{}
		for _, cid := range child.Criteria {
			cid = strings.TrimSpace(cid)
			if len(parentKnown) > 0 && !parentKnown[cid] {
				issues = append(issues, SeamIssue{
					Seam:    SeamSplit,
					Rule:    "split-unknown-criterion",
					Lane:    child.ID,
					Message: fmt.Sprintf("split child %q adds unknown criterion %q not in parent %q", child.ID, cid, parent),
				})
			}
			if !childUnique[cid] {
				childUnique[cid] = true
				childSeen[cid]++
			}
		}
		if len(parentTask.Criteria) > 0 && len(childUnique) >= len(parentTask.Criteria) {
			holdsAll := true
			for _, pid := range parentTask.Criteria {
				if !childUnique[strings.TrimSpace(pid)] {
					holdsAll = false
					break
				}
			}
			if holdsAll {
				anyHoldsAll = true
			}
		}
	}

	for _, pid := range parentTask.Criteria {
		pid = strings.TrimSpace(pid)
		if pid == "" {
			continue
		}
		if _, isScen := scenarioOwner[pid]; isScen {
			if childSeen[pid] == 0 {
				issues = append(issues, SeamIssue{
					Seam:    SeamSplit,
					Rule:    "split-scenario-dropped",
					Lane:    parent,
					Message: fmt.Sprintf("split of %q dropped scenario %q from all children", parent, pid),
				})
			}
			continue
		}
		scens := reqScenarios[pid]
		coveredDirectly := childSeen[pid] > 0
		coveredAllScens := len(scens) > 0
		coveredSomeScens := false
		for _, sid := range scens {
			if childSeen[sid] > 0 {
				coveredSomeScens = true
			} else {
				coveredAllScens = false
			}
		}
		if !coveredDirectly && !coveredAllScens {
			if coveredSomeScens {
				issues = append(issues, SeamIssue{
					Seam:    SeamSplit,
					Rule:    "split-scenario-dropped",
					Lane:    parent,
					Message: fmt.Sprintf("split of %q assigned some scenarios of %q but dropped others", parent, pid),
				})
			} else {
				issues = append(issues, SeamIssue{
					Seam:    SeamSplit,
					Rule:    "split-criterion-conservation",
					Lane:    parent,
					Message: fmt.Sprintf("split of %q dropped parent criterion %q", parent, pid),
				})
			}
		}
	}
	for sid := range expectedScenarios {
		if childSeen[sid] == 0 {
			issues = append(issues, SeamIssue{
				Seam:    SeamSplit,
				Rule:    "split-scenario-dropped",
				Lane:    parent,
				Message: fmt.Sprintf("split of %q dropped scenario %q", parent, sid),
			})
		}
	}

	hasOverlap := false
	for _, count := range childSeen {
		if count > 1 {
			hasOverlap = true
			break
		}
	}
	distinctReqs := len(parentReqs)
	if distinctReqs == 0 {
		distinctReqs = len(parentTask.Criteria)
	}
	cleanPartition := distinctReqs >= 2 && !anyHoldsAll && !hasOverlap
	if !cleanPartition {
		for idx, child := range children {
			if childNotes(child, plan, idx) == "" {
				issues = append(issues, SeamIssue{
					Seam:    SeamSplit,
					Rule:    "split-missing-notes",
					Lane:    child.ID,
					Message: fmt.Sprintf("seam-split child %q lacks non-empty notes describing its implementation slice", child.ID),
				})
			}
		}
	}
	return issues
}

func CheckSendBackAndWaiverSeam(h record.Home, req string, tokensPerTask int) []SeamIssue {
	if iss := verifySeamRequest(h, req, SeamSendBackWaiver); iss != nil {
		return []SeamIssue{*iss}
	}
	events, err := h.Events(req)
	if err != nil {
		return []SeamIssue{{Seam: SeamSendBackWaiver, Rule: "events-read-error", Message: err.Error()}}
	}
	if tokensPerTask <= 0 {
		tokensPerTask = project.DefaultRetryTokens
	}

	var issues []SeamIssue
	topLevel := 0
	acceptor := ""
	spent := 0
	seenAnalyzeHashes := map[[2]string]int{}

	type waiverState struct {
		planKey        string
		hasMatch       bool
		matchKey       string
		matchWouldWait bool
		hasApproval    bool
	}
	waivers := map[string]*waiverState{}
	stateOf := func(lane string) *waiverState {
		st := waivers[lane]
		if st == nil {
			st = &waiverState{}
			waivers[lane] = st
		}
		return st
	}

	for _, e := range events {
		switch e.Type {
		case record.EvConfirmed:
			acceptor, _ = e.Detail["by"].(string)

		case orchestrator.EvTaskAdded:
			parent, _ := e.Detail["parent"].(string)
			fixes, _ := e.Detail["fixes"].(string)
			if parent == "" && fixes == "" {
				topLevel++
			}

		case record.EvStepDone:
			if e.Step == orchestrator.Analyze {
				path, _ := e.Detail["plan"].(string)
				sum, _ := e.Detail["plan_sha256"].(string)
				if path != "" {
					if raw, err := h.ReadBlob(req, record.Ref{Path: path, SHA256: sum}); err == nil {
						var plan analyzer.Plan
						if json.Unmarshal(raw, &plan) == nil && strings.TrimSpace(plan.SizeWaiver) != "" {
							key, _ := waiverHash(plan)
							st := stateOf(e.Lane)
							st.planKey = key
							st.hasMatch = false
							st.hasApproval = false
						}
					}
				}
			}
			if e.Step == orchestrator.Engineer {
				st := waivers[e.Lane]
				if st != nil && st.hasMatch && !st.matchWouldWait && !st.hasApproval {
					issues = append(issues, SeamIssue{
						Seam:    SeamSendBackWaiver,
						Rule:    "diffcap-waiver-unapproved-completion",
						Lane:    e.Lane,
						Message: fmt.Sprintf("lane %s completed engineer step after diff-cap-waiver match without approval", e.Lane),
					})
				}
			}

		case mergepolicy.EvMatch:
			rule, _ := e.Detail["rule"].(string)
			if rule != mergepolicy.DiffCapWaiver {
				continue
			}
			patchID, _ := e.Detail["patch_id"].(string)
			wouldWait, _ := e.Detail["would_wait"].(bool)
			st := stateOf(e.Lane)
			st.hasMatch = true
			st.matchKey = patchID
			st.matchWouldWait = wouldWait
			st.hasApproval = false
			if st.planKey != "" && patchID != st.planKey {
				issues = append(issues, SeamIssue{
					Seam:    SeamSendBackWaiver,
					Rule:    "diffcap-waiver-patch-mismatch",
					Lane:    e.Lane,
					Message: fmt.Sprintf("lane %s diff-cap-waiver policy-match patch_id %q does not match plan hash %q", e.Lane, patchID, st.planKey),
				})
			}

		case orchestrator.EvParked:
			waiting, _ := e.Detail["waiting_for"].(string)
			if e.Step != orchestrator.Engineer && !strings.Contains(waiting, mergepolicy.DiffCapWaiver) {
				continue
			}
			st := waivers[e.Lane]
			if st == nil || !st.hasMatch {
				issues = append(issues, SeamIssue{
					Seam:    SeamSendBackWaiver,
					Rule:    "diffcap-waiver-parked-without-match",
					Lane:    e.Lane,
					Message: fmt.Sprintf("lane %s parked for diff-cap-waiver without a policy-match event", e.Lane),
				})
				continue
			}
			if st.matchWouldWait {
				issues = append(issues, SeamIssue{
					Seam:    SeamSendBackWaiver,
					Rule:    "diffcap-waiver-turbo-parked",
					Lane:    e.Lane,
					Message: fmt.Sprintf("lane %s parked for diff-cap-waiver even though policy-match set would_wait=true", e.Lane),
				})
			}

		case mergepolicy.EvApproval:
			rule, _ := e.Detail["rule"].(string)
			if rule != mergepolicy.DiffCapWaiver {
				continue
			}
			patchID, _ := e.Detail["patch_id"].(string)
			by, _ := e.Detail["by"].(string)
			st := stateOf(e.Lane)
			st.hasApproval = true
			if !st.hasMatch {
				issues = append(issues, SeamIssue{
					Seam:    SeamSendBackWaiver,
					Rule:    "diffcap-waiver-approval-without-match",
					Lane:    e.Lane,
					Message: fmt.Sprintf("lane %s recorded diff-cap-waiver approval without a policy-match", e.Lane),
				})
			} else if st.matchKey != "" && patchID != st.matchKey {
				issues = append(issues, SeamIssue{
					Seam:    SeamSendBackWaiver,
					Rule:    "diffcap-waiver-patch-mismatch",
					Lane:    e.Lane,
					Message: fmt.Sprintf("lane %s approval patch_id %q differs from policy-match %q", e.Lane, patchID, st.matchKey),
				})
			}
			if st.planKey != "" && patchID != st.planKey {
				issues = append(issues, SeamIssue{
					Seam:    SeamSendBackWaiver,
					Rule:    "diffcap-waiver-patch-mismatch",
					Lane:    e.Lane,
					Message: fmt.Sprintf("lane %s approval patch_id %q differs from plan hash %q", e.Lane, patchID, st.planKey),
				})
			}
			if acceptor != "" && by != "" && by != acceptor {
				issues = append(issues, SeamIssue{
					Seam:    SeamSendBackWaiver,
					Rule:    "diffcap-waiver-wrong-approver",
					Lane:    e.Lane,
					Message: fmt.Sprintf("lane %s diff-cap-waiver approved by %q instead of acceptor %q", e.Lane, by, acceptor),
				})
			}

		case orchestrator.EvSendBack:
			from, _ := e.Detail["from"].(string)
			to, _ := e.Detail["to"].(string)
			kind, _ := e.Detail["kind"].(string)
			hash, _ := e.Detail["hash"].(string)
			free, _ := e.Detail["free"].(bool)
			sizeCap, _ := e.Detail["size_cap"].(bool)

			validRoute := (to == orchestrator.Engineer && kind == "fix-attempt") ||
				(to == orchestrator.Analyze && kind == "retry-token")
			if !validRoute {
				issues = append(issues, SeamIssue{
					Seam:    SeamSendBackWaiver,
					Rule:    "invalid-sendback-route",
					Lane:    e.Lane,
					Message: fmt.Sprintf("lane %s send-back pairs to=%q with kind=%q", e.Lane, to, kind),
				})
			}

			expectedDCHash := diffCapHash(from)
			if sizeCap {
				if to != orchestrator.Analyze {
					issues = append(issues, SeamIssue{
						Seam:    SeamSendBackWaiver,
						Rule:    "diffcap-route-mismatch",
						Lane:    e.Lane,
						Message: fmt.Sprintf("lane %s diff-cap send-back routed to %q instead of analyze", e.Lane, to),
					})
				}
				if from != "" && hash != expectedDCHash {
					issues = append(issues, SeamIssue{
						Seam:    SeamSendBackWaiver,
						Rule:    "diffcap-not-normalized",
						Lane:    e.Lane,
						Message: fmt.Sprintf("lane %s size_cap send-back has hash %q, want normalized diff-cap hash %q", e.Lane, hash, expectedDCHash),
					})
				}
				if !free {
					issues = append(issues, SeamIssue{
						Seam:    SeamSendBackWaiver,
						Rule:    "diffcap-not-free",
						Lane:    e.Lane,
						Message: fmt.Sprintf("lane %s size_cap send-back must have free=true", e.Lane),
					})
				}
			} else if from != "" && hash == expectedDCHash {
				issues = append(issues, SeamIssue{
					Seam:    SeamSendBackWaiver,
					Rule:    "diffcap-missing-flag",
					Lane:    e.Lane,
					Message: fmt.Sprintf("lane %s normalized diff-cap send-back is missing size_cap=true", e.Lane),
				})
			}

			if to == orchestrator.Analyze {
				if st := waivers[e.Lane]; st != nil && st.hasMatch && !st.hasApproval {
					st.hasMatch = false
				}
				key := [2]string{e.Lane, hash}
				seenAnalyzeHashes[key]++
				switch seenAnalyzeHashes[key] {
				case 2:
					if !free {
						issues = append(issues, SeamIssue{
							Seam:    SeamSendBackWaiver,
							Rule:    "repeat-hash-not-free",
							Lane:    e.Lane,
							Message: fmt.Sprintf("lane %s second send-back for hash %q must set free=true", e.Lane, hash),
						})
					}
				default:
					if seenAnalyzeHashes[key] >= 3 {
						issues = append(issues, SeamIssue{
							Seam:    SeamSendBackWaiver,
							Rule:    "repeat-hash-third-sendback",
							Lane:    e.Lane,
							Message: fmt.Sprintf("lane %s sent back a %dth time for hash %q (max 2 before pause)", e.Lane, seenAnalyzeHashes[key], hash),
						})
					}
				}
			}
			if kind == "retry-token" && !free {
				spent++
			}
		}
	}

	if topLevel > 0 && spent > topLevel*tokensPerTask {
		issues = append(issues, SeamIssue{
			Seam:    SeamSendBackWaiver,
			Rule:    "retry-tokens-exceeded",
			Message: fmt.Sprintf("spent %d retry tokens across %d top-level task(s) (budget %d)", spent, topLevel, topLevel*tokensPerTask),
		})
	}
	return issues
}

func CheckReleaseBisectSeam(h record.Home, req string) []SeamIssue {
	if iss := verifySeamRequest(h, req, SeamReleaseBisect); iss != nil {
		return []SeamIssue{*iss}
	}
	events, err := h.Events(req)
	if err != nil {
		return []SeamIssue{{Seam: SeamReleaseBisect, Rule: "events-read-error", Message: err.Error()}}
	}
	reports, err := h.Reports(req)
	if err != nil {
		return []SeamIssue{{Seam: SeamReleaseBisect, Rule: "reports-read-error", Message: err.Error()}}
	}

	var issues []SeamIssue
	knownProofs := map[string]served.Proof{}
	for _, rep := range reports {
		if rep.Lane != orchestrator.ReleaseLane || rep.Verdict != record.Fail {
			continue
		}
		if rep.Role != "qc-explorer" && rep.Role != "red-team" {
			continue
		}
		needProof := rep.Role == "qc-explorer"
		var visitorFindingIDs []string
		for _, f := range rep.Findings {
			if f.Severity != record.Blocking {
				continue
			}
			if rep.Role == "qc-explorer" || strings.HasPrefix(f.Rule, "visitor-") {
				needProof = true
				if f.ID != "" {
					visitorFindingIDs = append(visitorFindingIDs, f.ID)
				}
			}
		}
		if !needProof {
			continue
		}
		proofs, perr := served.ProofsOf(h, rep)
		if perr != nil {
			issues = append(issues, SeamIssue{
				Seam:    SeamReleaseBisect,
				Rule:    "release-invalid-proofs",
				Lane:    rep.Lane,
				Message: fmt.Sprintf("failing %s release report proofs blob unreadable: %v", rep.Role, perr),
			})
			continue
		}
		if len(proofs) == 0 {
			issues = append(issues, SeamIssue{
				Seam:    SeamReleaseBisect,
				Rule:    "release-missing-proofs",
				Lane:    rep.Lane,
				Message: fmt.Sprintf("failing %s release report has no %s attachment", rep.Role, served.ProofsSuffix),
			})
			continue
		}
		byID := map[string]served.Proof{}
		for _, p := range proofs {
			if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Recipe) == "" || strings.TrimSpace(p.Expect) == "" {
				issues = append(issues, SeamIssue{
					Seam:    SeamReleaseBisect,
					Rule:    "release-invalid-proofs",
					Lane:    rep.Lane,
					Message: fmt.Sprintf("failing %s release report proof %q is missing id/recipe/expect", rep.Role, p.ID),
				})
				continue
			}
			byID[p.ID] = p
			knownProofs[p.ID] = p
		}
		for _, fid := range visitorFindingIDs {
			if _, ok := byID[fid]; !ok {
				issues = append(issues, SeamIssue{
					Seam:    SeamReleaseBisect,
					Rule:    "release-missing-proofs",
					Lane:    rep.Lane,
					Message: fmt.Sprintf("failing %s blocking finding %q has no matching proof in %s", rep.Role, fid, served.ProofsSuffix),
				})
			}
		}
	}

	tasksByID := map[string]strategist.Task{}
	merged := map[string]bool{}
	type fixInfo struct {
		lane    string
		parent  string
		fixes   string
		task    strategist.Task
		addedAt int
	}
	var fixLanes []fixInfo

	for idx, e := range events {
		switch e.Type {
		case record.EvMerged:
			merged[e.Lane] = true
		case record.EvStepDone:
			if e.Step == orchestrator.Merge {
				merged[e.Lane] = true
			}
		case orchestrator.EvTaskAdded:
			t := taskFromDetail(e.Lane, e.Detail)
			tasksByID[t.ID] = t
			fixes, _ := e.Detail["fixes"].(string)
			if fixes != "" || isReleaseFixName(t.ID) {
				fixLanes = append(fixLanes, fixInfo{
					lane:    t.ID,
					parent:  t.Parent,
					fixes:   fixes,
					task:    t,
					addedAt: idx,
				})
			}
		}
	}

	openFixes := map[[2]string]string{}
	for _, fl := range fixLanes {
		if fl.parent == "" || fl.fixes == "" || !strings.HasPrefix(fl.lane, fl.parent+"-rf") {
			issues = append(issues, SeamIssue{
				Seam:    SeamReleaseBisect,
				Rule:    "release-malformed-fix-lane",
				Lane:    fl.lane,
				Message: fmt.Sprintf("release fix lane %q must set parent, fixes proof id, and use <parent>-rf<N> naming", fl.lane),
			})
			continue
		}
		parentTask, ok := tasksByID[fl.parent]
		if !ok {
			issues = append(issues, SeamIssue{
				Seam:    SeamReleaseBisect,
				Rule:    "release-orphan-fix-lane",
				Lane:    fl.lane,
				Message: fmt.Sprintf("release fix lane %q references unknown culprit parent %q", fl.lane, fl.parent),
			})
		} else {
			for _, pc := range parentTask.Criteria {
				if !slices.Contains(fl.task.Criteria, pc) {
					issues = append(issues, SeamIssue{
						Seam:    SeamReleaseBisect,
						Rule:    "release-fix-missing-criteria",
						Lane:    fl.lane,
						Message: fmt.Sprintf("release fix lane %q dropped parent %q criterion %q", fl.lane, fl.parent, pc),
					})
				}
			}
			if len(fl.task.Criteria) == 0 && len(parentTask.Criteria) > 0 {
				issues = append(issues, SeamIssue{
					Seam:    SeamReleaseBisect,
					Rule:    "release-fix-missing-criteria",
					Lane:    fl.lane,
					Message: fmt.Sprintf("release fix lane %q has empty criteria", fl.lane),
				})
			}
		}
		if _, ok := knownProofs[fl.fixes]; !ok {
			issues = append(issues, SeamIssue{
				Seam:    SeamReleaseBisect,
				Rule:    "release-unlinked-fix-proof",
				Lane:    fl.lane,
				Message: fmt.Sprintf("release fix lane %q fixes unknown proof %q not present on failing release reports", fl.lane, fl.fixes),
			})
		}
		pair := [2]string{fl.parent, fl.fixes}
		if prev, exists := openFixes[pair]; exists {
			issues = append(issues, SeamIssue{
				Seam:    SeamReleaseBisect,
				Rule:    "release-duplicate-fix-lane",
				Lane:    fl.lane,
				Message: fmt.Sprintf("release fix lane %q duplicates unmerged fix lane %q for (%s, %s)", fl.lane, prev, fl.parent, fl.fixes),
			})
		}
		if !merged[fl.lane] {
			openFixes[pair] = fl.lane
		}

		hasSendBack, hasProblem := false, false
		for _, e := range events[fl.addedAt+1:] {
			if e.Lane != fl.lane {
				continue
			}
			switch e.Type {
			case orchestrator.EvSendBack:
				from, _ := e.Detail["from"].(string)
				to, _ := e.Detail["to"].(string)
				free, _ := e.Detail["free"].(bool)
				hash, _ := e.Detail["hash"].(string)
				kind, _ := e.Detail["kind"].(string)
				if from == orchestrator.ReleaseLane && to == orchestrator.Analyze && kind == "retry-token" && !free && hash == fl.fixes {
					hasSendBack = true
				}
			case record.EvProblem:
				if e.Step == orchestrator.Analyze {
					hasProblem = true
				}
			}
		}
		if !hasSendBack && !hasProblem {
			issues = append(issues, SeamIssue{
				Seam:    SeamReleaseBisect,
				Rule:    "release-fix-missing-followup",
				Lane:    fl.lane,
				Message: fmt.Sprintf("release fix lane %q lacks release->analyze retry-token send-back or analyze problem pause", fl.lane),
			})
		}
		if hasSendBack && hasProblem {
			for _, e := range events[fl.addedAt+1:] {
				if e.Lane == fl.lane && e.Type == record.EvProblem && e.Step == orchestrator.Analyze {
					issues = append(issues, SeamIssue{
						Seam:    SeamReleaseBisect,
						Rule:    "release-fix-conflicting-followup",
						Lane:    fl.lane,
						Message: fmt.Sprintf("release fix lane %q recorded both release->analyze send-back and immediate analyze problem", fl.lane),
					})
					break
				}
			}
		}
	}
	return issues
}

func findSpecCoordinates(events []record.Event) (repo, changeID, commit string, hasSpec bool) {
	var draftChange, draftCommit string
	var hasDraft bool
	for _, e := range events {
		switch e.Type {
		case record.EvProjectBound:
			if r, _ := e.Detail["repo"].(string); r != "" {
				repo = r
			}
		case record.EvSpecWritten:
			ch, _ := e.Detail["change"].(string)
			cm, _ := e.Detail["commit"].(string)
			draft, _ := e.Detail["draft"].(bool)
			if draft {
				if ch != "" {
					draftChange = ch
					draftCommit = cm
					hasDraft = true
				}
				continue
			}
			hasSpec = true
			if ch != "" {
				changeID = ch
			}
			if cm != "" {
				commit = cm
			}
		case record.EvConfirmed:
			hasSpec = true
			if ch, _ := e.Detail["change"].(string); ch != "" {
				changeID = ch
			}
			if cm, _ := e.Detail["commit"].(string); cm != "" {
				commit = cm
			}
		}
	}
	if !hasSpec && hasDraft && changeID == "" {
		changeID = draftChange
		commit = draftCommit
	}
	return repo, changeID, commit, hasSpec
}

func loadChangeAt(repo, commit, changeID string) (spec.Change, error) {
	if strings.TrimSpace(commit) != "" {
		return spec.LoadAt(repo, commit, changeID)
	}
	return spec.Load(repo, changeID)
}

func topLevelPlanTasks(events []record.Event) (tasks []strategist.Task, duplicateIDs []string) {
	seen := map[string]bool{}
	for _, e := range events {
		if e.Type != orchestrator.EvTaskAdded {
			continue
		}
		parent, _ := e.Detail["parent"].(string)
		fixes, _ := e.Detail["fixes"].(string)
		if parent != "" || fixes != "" {
			continue
		}
		t := taskFromDetail(e.Lane, e.Detail)
		if seen[t.ID] {
			duplicateIDs = append(duplicateIDs, t.ID)
			continue
		}
		seen[t.ID] = true
		tasks = append(tasks, t)
	}
	return tasks, duplicateIDs
}

func checkTaskDAG(seam string, tasks []strategist.Task, allowedExternal map[string]bool) []SeamIssue {
	var issues []SeamIssue
	byID := make(map[string]int, len(tasks))
	for i, t := range tasks {
		if _, dup := byID[t.ID]; dup {
			issues = append(issues, SeamIssue{
				Seam:    seam,
				Rule:    "duplicate-task-id",
				Lane:    t.ID,
				Message: fmt.Sprintf("duplicate task id %q in DAG", t.ID),
			})
			continue
		}
		byID[t.ID] = i
	}
	deps := make([][]int, len(tasks))
	for i, t := range tasks {
		for _, dep := range t.DependsOn {
			dep = strings.TrimSpace(dep)
			if dep == "" {
				continue
			}
			if dep == t.ID {
				issues = append(issues, SeamIssue{
					Seam:    seam,
					Rule:    "self-dependency",
					Lane:    t.ID,
					Message: fmt.Sprintf("task %q depends on itself", t.ID),
				})
				continue
			}
			j, ok := byID[dep]
			if !ok {
				if allowedExternal != nil && allowedExternal[dep] {
					continue
				}
				issues = append(issues, SeamIssue{
					Seam:    seam,
					Rule:    "unknown-task-dependency",
					Lane:    t.ID,
					Message: fmt.Sprintf("task %q depends on unknown task %q", t.ID, dep),
				})
				continue
			}
			if !slices.Contains(deps[i], j) {
				deps[i] = append(deps[i], j)
			}
		}
	}
	if _, cyclic := dag.Order(deps); len(cyclic) > 0 {
		var names []string
		for _, idx := range cyclic {
			names = append(names, tasks[idx].ID)
		}
		issues = append(issues, SeamIssue{
			Seam:    seam,
			Rule:    "dag-cycle",
			Message: fmt.Sprintf("task DAG contains a cycle among %v", names),
		})
	}
	return issues
}

func scenarioRelations(ch *spec.Change) (reqScenarios map[string][]string, scenarioOwner map[string]string) {
	reqScenarios = map[string][]string{}
	scenarioOwner = map[string]string{}
	if ch == nil {
		return reqScenarios, scenarioOwner
	}
	for _, loc := range ch.Requirements() {
		r := loc.Requirement
		for _, s := range r.Scenarios {
			reqScenarios[r.ID] = append(reqScenarios[r.ID], s.ID)
			scenarioOwner[s.ID] = r.ID
		}
	}
	return reqScenarios, scenarioOwner
}

func childNotes(child strategist.Task, plan *analyzer.Plan, idx int) string {
	if s := strings.TrimSpace(child.Notes); s != "" {
		return s
	}
	if plan != nil && idx < len(plan.Split) {
		if s := strings.TrimSpace(plan.Split[idx].Notes); s != "" {
			return s
		}
	}
	return ""
}

func taskFromDetail(lane string, d map[string]any) strategist.Task {
	t := strategist.Task{
		ID:           lane,
		Capabilities: detailStrings(d["capabilities"]),
		Criteria:     detailStrings(d["criteria"]),
		DependsOn:    detailStrings(d["depends_on"]),
	}
	if id, _ := d["id"].(string); id != "" {
		t.ID = id
	}
	t.Type, _ = d["type"].(string)
	t.Severity, _ = d["severity"].(string)
	t.Title, _ = d["title"].(string)
	t.Parent, _ = d["parent"].(string)
	t.Notes, _ = d["notes"].(string)
	return t
}

func detailStrings(v any) []string {
	var out []string
	switch xs := v.(type) {
	case []string:
		return slices.Clone(xs)
	case []any:
		for _, item := range xs {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

func diffCapHash(step string) string {
	sum := sha256.Sum256([]byte(step + "\ndiff-cap"))
	return hex.EncodeToString(sum[:8])
}

func waiverHash(plan analyzer.Plan) (string, error) {
	raw, err := store.Canonical(plan)
	if err != nil {
		return "", err
	}
	return store.SHA256(raw), nil
}

func isReleaseFixName(id string) bool {
	_, suffix, ok := strings.Cut(id, "-rf")
	if !ok || suffix == "" {
		return false
	}
	for _, ch := range suffix {
		if ch < '0' || ch > '9' {
			return false
		}
	}
	return true
}
