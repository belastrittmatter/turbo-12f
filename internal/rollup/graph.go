package rollup

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type NodeStatus string

const (
	NodePending  NodeStatus = "pending"
	NodeRunning  NodeStatus = "running"
	NodeDone     NodeStatus = "done"
	NodeSentBack NodeStatus = "sent-back"
	NodeParked   NodeStatus = "parked"
	NodeStopped  NodeStatus = "stopped"
	StateSplit              = "Split"
)

type StageNode struct {
	ID      string     `json:"id"`
	Role    string     `json:"role"`
	Label   string     `json:"label"`
	Status  NodeStatus `json:"status"`
	Detail  string     `json:"detail"`
	Seconds float64    `json:"seconds"`
	USD     float64    `json:"usd"`
	Tokens  int        `json:"tokens"`
	Model   string     `json:"model,omitempty"`
}

type StepNode struct {
	ID           string       `json:"id"`
	Role         string       `json:"role"`
	Status       NodeStatus   `json:"status"`
	Attempts     int          `json:"attempts"`
	Verdict      string       `json:"verdict,omitempty"`
	Did          string       `json:"did,omitempty"`
	Done         []string     `json:"done"`
	NotDone      []string     `json:"notDone"`
	Next         string       `json:"next,omitempty"`
	Findings     []FindingRow `json:"findings"`
	FindingCount int          `json:"findingCount"`
	Seconds      float64      `json:"seconds"`
	USD          float64      `json:"usd"`
	Tokens       int          `json:"tokens"`
	Model        string       `json:"model,omitempty"`
	Started      int64        `json:"started"`
	Ended        int64        `json:"ended"`
}

type ReworkEdge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

type FlowLane struct {
	ID        string       `json:"id"`
	Title     string       `json:"title"`
	Type      string       `json:"type"`
	State     string       `json:"state"`
	Reason    string       `json:"reason"`
	Merged    bool         `json:"merged"`
	DependsOn []string     `json:"dependsOn"`
	Parent    string       `json:"parent,omitempty"`
	SplitInto []string     `json:"splitInto"`
	Steps     []StepNode   `json:"steps"`
	Rework    []ReworkEdge `json:"rework"`
	Cost      Spend        `json:"cost"`
}

// FlowGraph is the conversation's map. Steps are the steps of its flow, in order: the columns of Parts by step,
// and the steps every lane of the map shows. A lane's own steps start with these and may hold others a problem named.
type FlowGraph struct {
	LastSeq int         `json:"lastSeq"`
	Active  bool        `json:"active"`
	Steps   []string    `json:"steps"`
	Pre     []StageNode `json:"pre"`
	Lanes   []FlowLane  `json:"lanes"`
	Post    []StageNode `json:"post"`
}

var roleToStep = map[string]string{
	"analyzer":     orchestrator.Analyze,
	"analyze":      orchestrator.Analyze,
	"engineer":     orchestrator.Engineer,
	"qc":           orchestrator.QC,
	"qc-explorer":  orchestrator.QC,
	"ui-check":     orchestrator.UICheck,
	"deslop":       orchestrator.Deslop,
	"red-team":     orchestrator.RedTeam,
	"code-review":  orchestrator.CodeReview,
	"review":       orchestrator.CodeReview,
	"merge-policy": orchestrator.Policy,
	"merge":        orchestrator.Merge,
	"sre":          orchestrator.SRE,
}

func GraphOf(h record.Home, req string, detailed bool) (FlowGraph, error) {
	return graphWith(h, req, detailed, nil)
}

func graphWith(h record.Home, req string, detailed bool, pr *Pricing) (FlowGraph, error) {
	d, err := loadWith(h, req, pr)
	if err != nil {
		return FlowGraph{}, err
	}
	lastSeq := 0
	if len(d.events) > 0 {
		lastSeq = d.events[len(d.events)-1].Seq
	}
	lanes := d.flowLanes(detailed)
	pre := d.preStages(lanes)
	post := d.postStages()
	active := anyStageRunning(pre) || anyStageRunning(post) || anyLaneStepRunning(lanes)
	return FlowGraph{
		LastSeq: lastSeq,
		Active:  active,
		Steps:   slices.Clone(orchestrator.FlowOf(d.events).Steps),
		Pre:     pre,
		Lanes:   lanes,
		Post:    post,
	}, nil
}

func ApplyLiveJob(g *FlowGraph, working bool, job string) {
	if !working {
		return
	}
	g.Active = true
	switch job {
	case "ask":
		confirmed := false
		for _, s := range g.Pre {
			if s.ID == "human" && strings.Contains(strings.ToLower(s.Detail), "confirmed") {
				confirmed = true
				break
			}
		}
		if confirmed {
			return
		}
		for i := range g.Pre {
			switch g.Pre[i].ID {
			case "human":
				if g.Pre[i].Status == NodeParked {
					g.Pre[i].Status = NodeDone
					g.Pre[i].Detail = "Reply sent"
				}
			case "context":
				wasReady := g.Pre[i].Detail == "Draft ready"
				g.Pre[i].Status = NodeRunning
				if wasReady {
					g.Pre[i].Detail = "Checking the plan"
				} else {
					g.Pre[i].Detail = "Working on reply"
				}
			}
		}
	case "run":
		if len(g.Lanes) == 0 {
			for i := range g.Pre {
				if g.Pre[i].ID == "strategist" {
					g.Pre[i].Status = NodeRunning
					g.Pre[i].Detail = "Planning lanes"
				}
			}
		}
	}
}

func ApplyLiveAction(g *FlowGraph, action string) {
	switch action {
	case "ask", "run":
		ApplyLiveJob(g, true, action)
	case "confirm":
		g.Active = true
		bootIdx := -1
		stratIdx := -1
		for i := range g.Pre {
			switch g.Pre[i].ID {
			case "human":
				prevStatus := g.Pre[i].Status
				g.Pre[i].Status = NodeDone
				if g.Pre[i].Detail == "" || prevStatus == NodeParked || g.Pre[i].Detail == "Opened" || g.Pre[i].Detail == "Ready to confirm" || g.Pre[i].Detail == "Waiting for your reply" {
					g.Pre[i].Detail = "Confirmed"
				}
			case "context":
				g.Pre[i].Status = NodeDone
				g.Pre[i].Detail = "Spec confirmed"
			case "bootstrap":
				bootIdx = i
			case "strategist":
				stratIdx = i
				if g.Pre[i].Status == NodePending {
					g.Pre[i].Detail = "Waiting for setup"
				}
			}
		}
		if bootIdx < 0 {
			boot := StageNode{ID: "bootstrap", Role: "devops", Label: "Setup", Status: NodeRunning, Detail: "Running project checks"}
			if stratIdx >= 0 {
				g.Pre = slices.Insert(g.Pre, stratIdx, boot)
			} else {
				g.Pre = append(g.Pre, boot)
			}
		} else {
			g.Pre[bootIdx].Status = NodeRunning
			if g.Pre[bootIdx].Detail == "" || g.Pre[bootIdx].Detail == "Project ready" || g.Pre[bootIdx].Detail == "Gate failed" || g.Pre[bootIdx].Detail == "Setup failed" {
				g.Pre[bootIdx].Detail = "Running project checks"
			}
		}
	case "release":
		g.Active = true
		for i := range g.Post {
			if g.Post[i].ID == "release" && g.Post[i].Status != NodeDone {
				g.Post[i].Status = NodeRunning
				g.Post[i].Detail = "Running release action"
			}
		}
	}
}

func anyStageRunning(stages []StageNode) bool {
	for _, s := range stages {
		if s.Status == NodeRunning {
			return true
		}
	}
	return false
}

func anyLaneStepRunning(lanes []FlowLane) bool {
	for _, l := range lanes {
		for _, s := range l.Steps {
			if s.Status == NodeRunning {
				return true
			}
		}
	}
	return false
}

func (d data) preStages(lanes []FlowLane) []StageNode {
	var inputs int
	var lastInputSeq, lastQuestionSeq, lastDraftTurn int
	var confirmed, specWritten, specGateOpen, preBlocked bool
	var hasBootstrap bool
	var bootActiveStep string
	for _, e := range d.events {
		if e.Lane == "" && (e.Step == "bootstrap" || e.Step == "project-gate") {
			hasBootstrap = true
			if e.Type == record.EvStepStarted {
				bootActiveStep = e.Step
			}
			if e.Type == record.EvStepDone && bootActiveStep == e.Step {
				bootActiveStep = ""
			}
		}
		if e.Lane != "" {
			continue
		}
		switch e.Type {
		case record.EvInput:
			inputs++
			lastInputSeq = e.Seq
		case record.EvQuestion:
			lastQuestionSeq = e.Seq
		case record.EvSpecWritten:
			specWritten = true
			specGateOpen, _ = e.Detail["gate_open"].(bool)
			switch t := e.Detail["turn"].(type) {
			case float64:
				lastDraftTurn = int(t)
			case int:
				lastDraftTurn = t
			}
		case record.EvConfirmed:
			confirmed = true
		case record.EvRequestBlocked:
			if !confirmed {
				preBlocked = true
			}
		}
	}
	var specGateVerdict record.Verdict
	if lastDraftTurn > 0 {
		stepName := fmt.Sprintf("spec-gate-%d", lastDraftTurn)
		for _, r := range d.reports {
			if r.Role == "context-creator" && r.Step == stepName {
				specGateVerdict = r.Verdict
			}
		}
	}
	specGateFailed := !confirmed && specWritten && specGateVerdict == record.Fail
	specGateBlocked := !confirmed && specWritten && specGateVerdict == record.Blocked
	if specGateFailed || specGateBlocked {
		specGateOpen = true
	}
	openQuestion := lastQuestionSeq > lastInputSeq

	human := StageNode{ID: "human", Role: "human", Label: "Request", Status: NodePending, Detail: "Opened"}
	switch {
	case confirmed:
		human.Status = NodeDone
		human.Detail = "Confirmed"
		if inputs > 1 {
			human.Detail = fmt.Sprintf("%d turns, confirmed", inputs)
		}
	case openQuestion || specGateFailed || specGateBlocked:
		human.Status = NodeParked
		human.Detail = "Waiting for your reply"
	case specWritten && !specGateOpen:
		human.Status = NodeParked
		human.Detail = "Ready to confirm"
	case inputs > 0:
		human.Status = NodeDone
		if inputs == 1 {
			human.Detail = "1 turn"
		} else {
			human.Detail = fmt.Sprintf("%d turns", inputs)
		}
	}

	ctxNode := StageNode{ID: "context", Role: "context-creator", Label: "Context", Status: NodePending, Detail: "Drafting spec"}
	for _, r := range d.reports {
		if r.Role == "context-creator" {
			addStageCost(&ctxNode, r)
		}
	}
	switch {
	case confirmed:
		ctxNode.Status = NodeDone
		ctxNode.Detail = "Spec confirmed"
	case openQuestion:
		ctxNode.Status = NodeParked
		ctxNode.Detail = "Asked questions"
	case specGateBlocked:
		ctxNode.Status = NodeStopped
		ctxNode.Detail = "Spec check blocked"
	case specGateFailed:
		ctxNode.Status = NodeParked
		ctxNode.Detail = "Plan needs clarification"
	case specWritten && !specGateOpen:
		ctxNode.Status = NodeDone
		ctxNode.Detail = "Draft ready"
	case specWritten:
		ctxNode.Status = NodeParked
		ctxNode.Detail = "Asked questions"
	case preBlocked:
		ctxNode.Status = NodeStopped
		ctxNode.Detail = "Blocked"
	}

	var bootNode *StageNode
	var bootVerdict, gateVerdict record.Verdict
	for _, r := range d.reports {
		if r.Role == "devops" && r.Lane == "" && (r.Step == "bootstrap" || r.Step == "project-gate") {
			hasBootstrap = true
			if bootNode == nil {
				bootNode = &StageNode{ID: "bootstrap", Role: "devops", Label: "Setup"}
			}
			addStageCost(bootNode, r)
			if r.Step == "bootstrap" {
				bootVerdict = r.Verdict
			} else {
				gateVerdict = r.Verdict
			}
		}
	}
	if hasBootstrap {
		if bootNode == nil {
			bootNode = &StageNode{ID: "bootstrap", Role: "devops", Label: "Setup"}
		}
		switch {
		case bootActiveStep != "":
			bootNode.Status = NodeRunning
			if bootActiveStep == "bootstrap" {
				bootNode.Detail = "Setting up repository"
			} else {
				bootNode.Detail = "Running project checks"
			}
		case gateVerdict != "" && gateVerdict != record.Pass:
			bootNode.Status = NodeStopped
			bootNode.Detail = "Gate failed"
		case bootVerdict != "" && bootVerdict != record.Pass:
			bootNode.Status = NodeStopped
			bootNode.Detail = "Setup failed"
		default:
			bootNode.Status = NodeDone
			bootNode.Detail = "Project ready"
		}
	}

	stratNode := StageNode{ID: "strategist", Role: "strategist", Label: "Strategy", Status: NodePending, Detail: "Waiting for confirm"}
	for _, r := range d.reports {
		if r.Role == "strategist" && r.Lane == "" {
			addStageCost(&stratNode, r)
		}
	}
	activeLanes := 0
	for _, l := range lanes {
		if len(l.SplitInto) == 0 {
			activeLanes++
		}
	}
	switch {
	case len(lanes) > 0:
		stratNode.Status = NodeDone
		if activeLanes == 1 {
			stratNode.Detail = "1 lane"
		} else {
			stratNode.Detail = fmt.Sprintf("%d lanes", activeLanes)
		}
	case confirmed:
		stratNode.Status = NodePending
		stratNode.Detail = "Ready to plan lanes"
	}

	out := []StageNode{human, ctxNode}
	if bootNode != nil {
		out = append(out, *bootNode)
	}
	out = append(out, stratNode)
	return out
}

func (d data) postStages() []StageNode {
	relNode := StageNode{ID: "release", Role: "release", Label: "Release", Status: NodePending, Detail: "Waiting for lanes"}
	for _, r := range d.reports {
		if r.Lane == orchestrator.ReleaseLane || r.Step == orchestrator.Release {
			addStageCost(&relNode, r)
		}
	}
	var releaseDoneSeq, lastMergeSeq int
	var delivered, releasePR bool
	for _, e := range d.events {
		switch {
		case e.Type == record.EvStepStarted && (e.Lane == orchestrator.ReleaseLane || e.Step == orchestrator.Release):
			relNode.Status = NodeRunning
			relNode.Detail = "Running release checks"
		case e.Type == record.EvStepDone && e.Step == orchestrator.Release && e.Detail["by"] == "orchestrator":
			relNode.Status = NodeDone
			relNode.Detail = "Ready for review"
			releaseDoneSeq = e.Seq
		case e.Type == record.EvReleasePR:
			relNode.Status = NodeDone
			relNode.Detail = "Release PR open"
			releasePR = true
		case (e.Type == record.EvProblem || e.Type == record.EvRequestBlocked) && e.Lane == orchestrator.ReleaseLane:
			relNode.Status = NodeStopped
			relNode.Detail = cmp.Or(detailString(e.Detail, "reason"), "Blocked")
		case e.Type == record.EvStepDone && e.Step == orchestrator.Merge && e.Detail["by"] == "orchestrator":
			lastMergeSeq = e.Seq
		case e.Type == record.EvDelivered:
			delivered = true
		}
	}
	if releaseDoneSeq > 0 && lastMergeSeq > releaseDoneSeq && relNode.Status == NodeDone && !releasePR {
		relNode.Status = NodePending
		relNode.Detail = "Needs re-check"
	}

	pass, fail, bugs := BugBashTally(d.events)
	bbNode := StageNode{ID: "bugbash", Role: "bugbash", Label: "Bug bash"}
	switch {
	case pass+fail == 0 && bugs == 0:
		switch {
		case delivered:
			bbNode.Status = NodeDone
			bbNode.Detail = "Skipped"
		case relNode.Status == NodeDone:
			bbNode.Status = NodeParked
			bbNode.Detail = "Ready to test"
		default:
			bbNode.Status = NodePending
			bbNode.Detail = "After release"
		}
	case fail > 0 || bugs > 0:
		bbNode.Status = NodeSentBack
		bbNode.Detail = fmt.Sprintf("%d pass, %d fail, %d bugs", pass, fail, bugs)
	default:
		bbNode.Status = NodeDone
		bbNode.Detail = fmt.Sprintf("%d passed", pass)
	}

	liveNode := StageNode{ID: "live", Role: "live", Label: "Live"}
	switch {
	case delivered:
		liveNode.Status = NodeDone
		liveNode.Detail = "Released"
	case relNode.Status == NodeDone:
		liveNode.Status = NodeParked
		liveNode.Detail = "Ready to release"
	default:
		liveNode.Status = NodePending
		liveNode.Detail = "Not released yet"
	}

	return []StageNode{relNode, bbNode, liveNode}
}

func addStageCost(node *StageNode, r record.RoleReport) {
	node.Seconds += r.Cost.Seconds
	node.USD += r.Cost.USD
	node.Tokens += r.Cost.Tokens
	if rm := project.SplitAgyRoleModel(project.RoleModel{Harness: r.Cost.Harness, Model: r.Cost.Model, Thinking: r.Cost.Thinking}); rm.Model != "" {
		node.Model = rm.Model
	}
}

func (d data) flowLanes(detailed bool) []FlowLane {
	lr := reduceLanes(d.events)
	type laneState struct {
		lane      FlowLane
		stepIndex map[string]int
		reports   []record.RoleReport
	}
	byID := make(map[string]*laneState, len(lr.order))
	for i, id := range lr.order {
		rl := lr.byID[id]
		title := rl.title
		if title == "" {
			title = fmt.Sprintf("Part %d of the request", i+1)
		}
		steps := make([]StepNode, len(rl.steps))
		for j, st := range rl.steps {
			steps[j] = StepNode{
				ID:       st.id,
				Role:     st.id,
				Status:   st.status,
				Attempts: st.attempts,
				Done:     []string{},
				NotDone:  []string{},
				Findings: []FindingRow{},
				Started:  st.started,
				Ended:    st.ended,
			}
		}
		rework := make([]ReworkEdge, 0, len(rl.rework))
		for k, count := range rl.rework {
			rework = append(rework, ReworkEdge{From: k.from, To: k.to, Kind: k.kind, Count: count})
		}
		slices.SortFunc(rework, func(a, b ReworkEdge) int {
			return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To), cmp.Compare(a.Kind, b.Kind))
		})
		byID[id] = &laneState{
			lane: FlowLane{
				ID:        rl.id,
				Title:     title,
				Type:      rl.kind,
				State:     rl.state,
				Reason:    rl.reason,
				Merged:    rl.merged,
				DependsOn: rl.dependsOn,
				Parent:    rl.parent,
				SplitInto: rl.splitInto,
				Steps:     steps,
				Rework:    rework,
			},
			stepIndex: rl.stepIndex,
		}
	}

	for _, r := range d.reports {
		ls := byID[r.Lane]
		if ls == nil {
			continue
		}
		ls.reports = append(ls.reports, r)
		stepID := reportStepID(r, ls.stepIndex)
		if stepID == "" {
			continue
		}
		idx := ls.stepIndex[stepID]
		st := &ls.lane.Steps[idx]
		st.Role = r.Role
		st.Seconds += r.Cost.Seconds
		st.USD += r.Cost.USD
		st.Tokens += r.Cost.Tokens
		if rm := project.SplitAgyRoleModel(project.RoleModel{Harness: r.Cost.Harness, Model: r.Cost.Model, Thinking: r.Cost.Thinking}); rm.Model != "" {
			st.Model = rm.Model
		}
		st.Verdict = string(r.Verdict)
		if !r.Started.IsZero() {
			st.Started = unix(r.Started)
		}
		if !r.Ended.IsZero() {
			st.Ended = unix(r.Ended)
		}
		st.FindingCount = len(r.Findings)
		if detailed {
			if len(r.Did) > 0 {
				st.Did = strings.Join(strings.Fields(r.Did[len(r.Did)-1]), " ")
			} else {
				st.Did = ""
			}
			st.Done = orEmpty(slices.Clone(r.Done))
			st.NotDone = orEmpty(slices.Clone(r.NotDone))
			st.Next = r.Next
			st.Findings = findingRows(r.Findings)
		}
	}

	out := make([]FlowLane, 0, len(lr.order))
	for _, id := range lr.order {
		ls := byID[id]
		if len(ls.lane.SplitInto) > 0 {
			lastActive := 0
			for i, s := range ls.lane.Steps {
				if s.Status != NodePending || s.Attempts > 0 || s.Tokens > 0 || s.Seconds > 0 || s.Verdict != "" {
					lastActive = i
				}
			}
			ls.lane.Steps = ls.lane.Steps[:lastActive+1]
		}
		ls.lane.Cost = d.spend(ls.reports)
		out = append(out, ls.lane)
	}
	return out
}

// qaChecks are the checks the team's QA step runs; their reports belong to that step.
var qaChecks = []string{orchestrator.QC, orchestrator.UICheck, orchestrator.CodeReview}

func reportStepID(r record.RoleReport, stepIndex map[string]int) string {
	if _, ok := stepIndex[r.Step]; ok {
		return r.Step
	}
	for _, key := range []string{r.Role, r.Step} {
		mapped, ok := roleToStep[key]
		if !ok {
			continue
		}
		if _, exists := stepIndex[mapped]; exists {
			return mapped
		}
		if _, team := stepIndex[orchestrator.QA]; team && slices.Contains(qaChecks, mapped) {
			return orchestrator.QA
		}
	}
	return ""
}

func detailString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func detailStrings(v any) []string {
	out := []string{}
	switch xs := v.(type) {
	case []string:
		for _, s := range xs {
			if s != "" {
				out = append(out, s)
			}
		}
	case []any:
		for _, item := range xs {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}
