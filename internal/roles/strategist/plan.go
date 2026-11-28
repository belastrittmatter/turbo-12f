package strategist

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/dag"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/schema"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	PlanPromptFile = "prompts/strategist-plan.md"
	PlanTool       = "strategist_plan"
	PlanTimeout    = 3 * time.Minute
)

type RouteInput struct {
	Home         record.Home
	Request      string
	Repo         string
	Staging      string
	Change       spec.Change
	DiffCapLines int
	AgentSlots   int
	Harness      string
	Model        string
	Thinking     string
	SkipAgent    bool
}

func Route(in RouteInput) (tasks []Task, planned bool, warn string, err error) {
	defaults, err := Tasks(in.Change)
	if err != nil {
		return nil, false, "", err
	}
	if !in.SkipAgent && ShouldPlan(in.Change) {
		var res []Task
		res, warn = tryPlan(in)
		if res != nil {
			return res, true, warn, nil
		}
	}
	if err := Record(in.Home, in.Request, defaults); err != nil {
		return nil, false, warn, err
	}
	return defaults, false, warn, nil
}

func tryPlan(in RouteInput) ([]Task, string) {
	stagingCommit, err := gitio.Exec.RevParse(in.Repo, in.Staging)
	if err != nil {
		return nil, fmt.Sprintf("strategist planner skipped (%s: %v); using capability routing", in.Staging, err)
	}
	planWT := filepath.Join(in.Home.Dir, "worktrees", in.Request+"@strategist")
	remove, err := gitio.Exec.DetachedCheckout(in.Repo, planWT, stagingCommit)
	if err != nil {
		return nil, fmt.Sprintf("strategist planner skipped (checkout: %v); using capability routing", err)
	}
	defer remove()
	planned, err := Plan(PlanInput{
		Home:         in.Home,
		Request:      in.Request,
		Worktree:     planWT,
		Change:       in.Change,
		DiffCapLines: in.DiffCapLines,
		AgentSlots:   in.AgentSlots,
		Agent:        readonlysession.Options{Harness: in.Harness, Model: in.Model, Thinking: in.Thinking},
	})
	if err != nil {
		return nil, fmt.Sprintf("strategist planner fell back to capability routing: %v", err)
	}
	return planned, ""
}

type PlanInput struct {
	Home         record.Home
	Request      string
	Worktree     string
	Change       spec.Change
	DiffCapLines int
	AgentSlots   int
	Agent        readonlysession.Options
}

type plannedTask struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Type      string   `json:"type"`
	Criteria  []string `json:"criteria"`
	DependsOn []string `json:"depends_on"`
	Notes     string   `json:"notes"`
	Sprint    int      `json:"sprint,omitempty"`
}

type planAnswer struct {
	Tasks  []plannedTask `json:"tasks"`
	Reason string        `json:"reason"`
}

func ShouldPlan(c spec.Change) bool {
	nonQualityCaps, nonQualityReqs := 0, 0
	for _, cp := range c.Capabilities {
		if cp.Name == spec.QualityCapability {
			continue
		}
		nonQualityCaps++
		nonQualityReqs += len(cp.Requirements)
	}
	return nonQualityCaps >= 2 || nonQualityReqs >= 3
}

func Plan(in PlanInput) ([]Task, error) {
	if in.Home.Dir == "" || in.Request == "" || in.Worktree == "" {
		return nil, errors.New("strategist: Home, Request and Worktree are required")
	}
	started := time.Now()
	role, err := fs.ReadFile(factory.Files, PlanPromptFile)
	if err != nil {
		return nil, err
	}
	defaults, err := Tasks(in.Change)
	if err != nil {
		return nil, err
	}
	caps := make([]map[string]any, 0, len(in.Change.Capabilities))
	for _, cp := range in.Change.Capabilities {
		reqs := make([]map[string]any, 0, len(cp.Requirements))
		for _, r := range cp.Requirements {
			scens := make([]map[string]any, 0, len(r.Scenarios))
			for _, s := range r.Scenarios {
				scens = append(scens, map[string]any{"id": s.ID, "name": s.Name})
			}
			reqs = append(reqs, map[string]any{"id": r.ID, "title": r.Title, "scenarios": scens})
		}
		caps = append(caps, map[string]any{
			"name": cp.Name, "type": cp.TaskType(), "severity": cp.Severity, "depends_on": cp.DependsOn, "requirements": reqs,
		})
	}
	ctx, err := store.Canonical(map[string]any{
		"change_id":      in.Change.ID,
		"title":          in.Change.Title,
		"design":         in.Change.Design,
		"diff_cap_lines": in.DiffCapLines,
		"agent_slots":    in.AgentSlots,
		"capabilities":   caps,
		"default_tasks":  defaults,
	})
	if err != nil {
		return nil, err
	}
	o := in.Agent
	if o.Timeout == 0 || o.Timeout > PlanTimeout {
		o.Timeout = PlanTimeout
	}
	o.NoCommands = true
	o = o.WithDefaults()

	taskSchema := schema.Object(map[string]any{
		"id":         schema.Described(schema.Text(), "short lower-case local id for this lane, for example shell, tasks, settings"),
		"title":      schema.Described(schema.Text(), "concise imperative lane title"),
		"type":       schema.Enum(spec.TaskTypes...),
		"criteria":   schema.Described(schema.NonEmptyArray(schema.Text()), "requirement and scenario ids owned by this lane; keep every requirement id together with all of its scenario ids"),
		"depends_on": schema.Described(schema.Array(schema.Text(), 0), "local ids of prerequisite lanes that must merge before this lane starts; empty when this lane runs in parallel"),
		"notes":      schema.Described(schema.String(), "target files or modules this lane owns, upstream seams it builds on, and conflict-avoidance notes for parallel siblings"),
	}, "id", "title", "type", "criteria")
	planSchema := schema.Object(map[string]any{
		"tasks":  schema.NonEmptyArray(taskSchema),
		"reason": schema.Described(schema.Text(), "one or two sentences explaining how this lane DAG maximizes safe parallelism"),
	}, "tasks", "reason")

	var planned []Task
	var planReason string
	outcome, accepted, info, err := readonlysession.Run(readonlysession.Spec{
		Home: in.Home, Request: in.Request, Worktree: in.Worktree, Role: Role, Step: Step, ID: fmt.Sprintf("plan-%d", started.UnixNano()),
		Prompt: string(role) + "\n--- context (JSON) ---\n" + string(ctx) + "\n",
		Tool:   PlanTool, Description: "Plan parallel execution lanes and their dependencies for the change. Call it once.",
		Args: planSchema,
		Check: func(args map[string]any) string {
			raw, err := json.Marshal(args)
			if err != nil {
				return err.Error()
			}
			var ans planAnswer
			if err := json.Unmarshal(raw, &ans); err != nil {
				return "wrong field type: " + err.Error()
			}
			tasks, problem := validatePlannedTasks(in.Change, ans)
			if problem != "" {
				return problem
			}
			planned, planReason = tasks, strings.TrimSpace(ans.Reason)
			return ""
		},
	}, o)
	if err != nil {
		return nil, err
	}
	rep := record.RoleReport{
		Role: Role, Request: in.Request, Step: Step, Started: started.UTC(),
		Cost: readonlysession.Cost(o, outcome, started), Context: info.Context, Cage: cageName(o),
	}
	if !accepted {
		rep.Verdict, rep.Ended = record.Blocked, time.Now().UTC()
		rep.Did = []string{fmt.Sprintf("Asked the Strategist planner to lay out parallel lanes; the session ended %s without an accepted plan.", outcome.Status)}
		rep.Next = "Fall back to capability routing"
		if _, werr := in.Home.WriteReport(rep); werr != nil {
			return nil, werr
		}
		return nil, fmt.Errorf("strategist plan: the agent ended %s: %s", outcome.Status, outcome.Detail)
	}
	lines, next := routeSummary(planned)
	rep.Verdict, rep.Ended = record.Pass, time.Now().UTC()
	rep.Did = []string{"Read the confirmed change and repository layout to plan parallel execution lanes"}
	rep.Done = lines
	rep.NotDone = []string{"Entry steps for security, devops and incident tasks (D15)"}
	rep.Next = next
	if _, err := in.Home.WriteReport(rep); err != nil {
		return nil, err
	}
	if _, _, err := writeRouteDecision(in.Home, in.Request,
		[]string{"strategist planner DAG", "one lane per capability (the rule)", "one lane per task type"},
		planReason, planned,
	); err != nil {
		return nil, err
	}
	return planned, nil
}

func validatePlannedTasks(c spec.Change, ans planAnswer) ([]Task, string) {
	if strings.TrimSpace(ans.Reason) == "" {
		return nil, "reason is required"
	}
	if len(ans.Tasks) == 0 {
		return nil, "tasks must not be empty"
	}
	capByName := map[string]spec.Capability{}
	reqToCap := map[string]string{}
	critToReq := map[string]string{}
	critKnown := map[string]bool{}
	var allCrits []string
	for _, cp := range c.Capabilities {
		capByName[cp.Name] = cp
		for _, r := range cp.Requirements {
			reqToCap[r.ID] = cp.Name
			critToReq[r.ID] = r.ID
			critKnown[r.ID] = true
			allCrits = append(allCrits, r.ID)
			for _, s := range r.Scenarios {
				critToReq[s.ID] = r.ID
				critKnown[s.ID] = true
				allCrits = append(allCrits, s.ID)
			}
		}
	}
	localIdx := map[string]int{}
	for i, pt := range ans.Tasks {
		lid := strings.TrimSpace(pt.ID)
		if lid == "" {
			return nil, fmt.Sprintf("task %d needs a non-empty id", i)
		}
		if _, dup := localIdx[lid]; dup {
			return nil, fmt.Sprintf("duplicate task id %q", lid)
		}
		localIdx[lid] = i
		if strings.TrimSpace(pt.Title) == "" {
			return nil, fmt.Sprintf("task %q needs a non-empty title", lid)
		}
		if !slices.Contains(spec.TaskTypes, strings.TrimSpace(pt.Type)) {
			return nil, fmt.Sprintf("task %q has invalid type %q", lid, pt.Type)
		}
		if len(pt.Criteria) == 0 {
			return nil, fmt.Sprintf("task %q must list at least one criterion", lid)
		}
	}

	seenCrit := map[string]int{}
	taskCaps := make([][]string, len(ans.Tasks))
	taskCrits := make([][]string, len(ans.Tasks))
	isQualityTask := make([]bool, len(ans.Tasks))
	for i, pt := range ans.Tasks {
		lid := strings.TrimSpace(pt.ID)
		for _, rawCID := range pt.Criteria {
			cid := strings.TrimSpace(rawCID)
			if !critKnown[cid] {
				return nil, fmt.Sprintf("task %q names unknown criterion %q", lid, rawCID)
			}
			if prev, dup := seenCrit[cid]; dup {
				if prev == i {
					return nil, fmt.Sprintf("task %q lists criterion %q twice", lid, cid)
				}
				return nil, fmt.Sprintf("criterion %q is in multiple tasks; put every criterion in exactly one task", cid)
			}
			seenCrit[cid] = i
			taskCrits[i] = append(taskCrits[i], cid)
			cpName := reqToCap[critToReq[cid]]
			if !slices.Contains(taskCaps[i], cpName) {
				taskCaps[i] = append(taskCaps[i], cpName)
			}
		}
		if slices.Contains(taskCaps[i], spec.QualityCapability) && len(taskCaps[i]) > 1 {
			return nil, fmt.Sprintf("task %q mixes %s with other capabilities; keep %s in its own task", lid, spec.QualityCapability, spec.QualityCapability)
		}
		isQualityTask[i] = len(taskCaps[i]) == 1 && taskCaps[i][0] == spec.QualityCapability
		hasBug := false
		for _, cpName := range taskCaps[i] {
			if capByName[cpName].TaskType() == "bug" {
				hasBug = true
				if len(taskCaps[i]) > 1 {
					return nil, fmt.Sprintf("task %q mixes bug capability %q with other capabilities; give each bug its own task", lid, cpName)
				}
				if strings.TrimSpace(pt.Type) != "bug" {
					return nil, fmt.Sprintf("task %q covers bug capability %q so its type must be \"bug\"", lid, cpName)
				}
			}
		}
		if !hasBug && strings.TrimSpace(pt.Type) == "bug" {
			return nil, fmt.Sprintf("task %q covers no bug capability so its type cannot be \"bug\"", lid)
		}
	}
	for _, cid := range allCrits {
		if _, ok := seenCrit[cid]; !ok {
			return nil, fmt.Sprintf("criterion %q is missing; every requirement and scenario id must appear in exactly one task", cid)
		}
	}
	for _, cp := range c.Capabilities {
		for _, r := range cp.Requirements {
			reqTask := seenCrit[r.ID]
			for _, s := range r.Scenarios {
				if seenCrit[s.ID] != reqTask {
					return nil, fmt.Sprintf("scenario %s must stay in the same task as requirement %s", s.ID, r.ID)
				}
			}
		}
	}

	deps := make([][]int, len(ans.Tasks))
	for i, pt := range ans.Tasks {
		lid := strings.TrimSpace(pt.ID)
		for _, rawDep := range pt.DependsOn {
			d := strings.TrimSpace(rawDep)
			if d == "" {
				return nil, fmt.Sprintf("task %q has an empty depends_on entry", lid)
			}
			j, ok := localIdx[d]
			if !ok {
				return nil, fmt.Sprintf("task %q depends_on unknown task %q", lid, d)
			}
			if j == i {
				return nil, fmt.Sprintf("task %q cannot depend on itself", lid)
			}
			if isQualityTask[j] {
				return nil, fmt.Sprintf("task %q cannot depend on quality task %q", lid, d)
			}
			if !slices.Contains(deps[i], j) {
				deps[i] = append(deps[i], j)
			}
		}
	}
	hasDependent := make([]bool, len(ans.Tasks))
	for i, list := range deps {
		if isQualityTask[i] {
			continue
		}
		for _, j := range list {
			hasDependent[j] = true
		}
	}
	for q := range ans.Tasks {
		if !isQualityTask[q] {
			continue
		}
		for j := range ans.Tasks {
			if !isQualityTask[j] && !hasDependent[j] && !slices.Contains(deps[q], j) {
				deps[q] = append(deps[q], j)
			}
		}
	}
	order, cyclic := dag.Order(deps)
	if len(cyclic) > 0 {
		return nil, "tasks depend on each other in a cycle"
	}
	idOf := make([]string, len(ans.Tasks))
	for n, i := range order {
		idOf[i] = fmt.Sprintf("t%d", n+1)
	}
	out := make([]Task, len(ans.Tasks))
	for n, i := range order {
		pt := ans.Tasks[i]
		var mappedDeps []string
		for _, j := range deps[i] {
			if !slices.Contains(mappedDeps, idOf[j]) {
				mappedDeps = append(mappedDeps, idOf[j])
			}
		}
		sev := ""
		if len(taskCaps[i]) == 1 {
			sev = capByName[taskCaps[i][0]].Severity
		}
		out[n] = Task{
			ID:           idOf[i],
			Type:         strings.TrimSpace(pt.Type),
			Severity:     sev,
			Title:        strings.TrimSpace(pt.Title),
			Capabilities: taskCaps[i],
			Criteria:     taskCrits[i],
			DependsOn:    mappedDeps,
			Notes:        strings.TrimSpace(pt.Notes),
			Sprint:       pt.Sprint,
		}
	}
	return AssignSprints(out), ""
}
