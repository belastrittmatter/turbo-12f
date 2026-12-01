package rollup

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type StepCell string

const (
	CellNone     StepCell = ""
	CellDone     StepCell = "done"
	CellRunning  StepCell = "running"
	CellSentBack StepCell = "sent-back"
	CellStopped  StepCell = "stopped"
)

type Spend struct {
	Tokens       int     `json:"tokens"`
	USD          float64 `json:"usd"`
	EstimatedUSD float64 `json:"estimatedUsd,omitempty"`
	Seconds      float64 `json:"seconds"`
}

type RoleCost struct {
	Role   string     `json:"role"`
	Runs   int        `json:"runs"`
	Models []ModelUse `json:"models"`
	Spend
}

type ModelUse struct {
	Harness  string  `json:"harness"`
	Model    string  `json:"model"`
	Thinking string  `json:"thinking"`
	Runs     int     `json:"runs"`
	Tokens   int     `json:"tokens"`
	USD      float64 `json:"usd"`
	Seconds  float64 `json:"seconds"`
}

type modelKey struct{ harness, model, thinking string }

func addModelUse(m map[modelKey]*ModelUse, c record.Cost) {
	rm := project.SplitAgyRoleModel(project.RoleModel{Harness: c.Harness, Model: c.Model, Thinking: c.Thinking})
	k := modelKey{c.Harness, rm.Model, rm.Thinking}
	u := m[k]
	if u == nil {
		u = &ModelUse{Harness: c.Harness, Model: rm.Model, Thinking: rm.Thinking}
		m[k] = u
	}
	u.Runs++
	u.Tokens += c.Tokens
	u.USD += c.USD
	u.Seconds += c.Seconds
}

// addModelUses folds model rows of one conversation into a table over many.
func addModelUses(into map[modelKey]*ModelUse, rows []ModelUse) {
	for _, m := range rows {
		k := modelKey{m.Harness, m.Model, m.Thinking}
		u := into[k]
		if u == nil {
			u = &ModelUse{Harness: m.Harness, Model: m.Model, Thinking: m.Thinking}
			into[k] = u
		}
		u.Runs += m.Runs
		u.Tokens += m.Tokens
		u.USD += m.USD
		u.Seconds += m.Seconds
	}
}

func sortedModelUse(m map[modelKey]*ModelUse) []ModelUse {
	out := make([]ModelUse, 0, len(m))
	for _, u := range m {
		out = append(out, *u)
	}
	slices.SortStableFunc(out, func(a, b ModelUse) int {
		return cmp.Or(cmp.Compare(a.Model, b.Model), cmp.Compare(a.Harness, b.Harness), cmp.Compare(a.Thinking, b.Thinking))
	})
	return out
}

type FindingRow struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
	Rule     string `json:"rule"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Message  string `json:"message"`
}

type OpenFinding struct {
	Lane      string `json:"lane"`
	LaneTitle string `json:"laneTitle"`
	Role      string `json:"role"`
	Step      string `json:"step"`
	Severity  string `json:"severity"`
	Message   string `json:"message"`
}

type EventRow struct {
	Seq       int     `json:"seq"`
	TS        float64 `json:"ts"`
	Type      string  `json:"type"`
	Lane      string  `json:"lane"`
	LaneTitle string  `json:"laneTitle"`
	Role      string  `json:"role"`
	Step      string  `json:"step"`
	Text      string  `json:"text"`
	Detail    string  `json:"detail"`
	// Hash seals this event; Prev is the hash of the event it follows. Together they are the log's hash chain.
	Hash string `json:"hash,omitempty"`
	Prev string `json:"prev,omitempty"`
}

// CellRun is the history behind one cell: how many attempts the step took and how often a later step sent the part back to it.
type CellRun struct {
	Attempts   int      `json:"attempts"`
	SentBack   int      `json:"sentBack,omitempty"`
	SentBackBy []string `json:"sentBackBy,omitempty"`
}

type Lane struct {
	Task
	Cells []StepCell `json:"cells"`
	// Runs is parallel to Cells.
	Runs []CellRun `json:"runs,omitempty"`
}

type StepSummary struct {
	Role     string       `json:"role"`
	Step     string       `json:"step"`
	Verdict  string       `json:"verdict"`
	Stub     bool         `json:"stub"`
	Findings []FindingRow `json:"findings"`
	Did      string       `json:"did"`
	Done     []string     `json:"done"`
	NotDone  []string     `json:"notDone"`
	Next     string       `json:"next"`
	Seconds  float64      `json:"seconds"`
	USD      float64      `json:"usd"`
	Tokens   int          `json:"tokens"`
	Started  int64        `json:"started"`
	Ended    int64        `json:"ended"`
}

type SentBack struct {
	From  string `json:"from"`
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

type LaneDigest struct {
	Lane         string        `json:"lane"`
	Title        string        `json:"title"`
	State        string        `json:"state"`
	Reason       string        `json:"reason"`
	Steps        []StepSummary `json:"steps"`
	SentBack     []SentBack    `json:"sentBack"`
	OpenFindings []OpenFinding `json:"openFindings"`
	Cost         Spend         `json:"cost"`
}

func (d data) spend(rs []record.RoleReport) Spend {
	usd, tokens, secs := totals(rs)
	return Spend{Tokens: tokens, USD: usd + unattachedUSD(d.extra), EstimatedUSD: d.estimatedSpend(rs, ""), Seconds: secs}
}

func (d data) laneSpend(rs []record.RoleReport, lane string) Spend {
	usd, tokens, secs := totals(rs)
	return Spend{Tokens: tokens, USD: usd, EstimatedUSD: d.estimatedSpend(rs, lane), Seconds: secs}
}

// estimatedSpend is what the reports would cost at list prices, for a conversation whose cost no span priced. Once
// spans price it there is one figure and no estimate.
func (d data) estimatedSpend(rs []record.RoleReport, lane string) float64 {
	if d.priced {
		return 0
	}
	total, _, anySession := d.sessionEstimatedUSD(lane)
	if anySession {
		return total
	}
	var sum float64
	for _, r := range rs {
		if lane != "" && r.Lane != lane {
			continue
		}
		if r.Cost.USD > 0 {
			sum += r.Cost.USD
		} else if r.Cost.Tokens > 0 && r.Cost.Model != "" {
			sum += omprpc.EstimateCostUSD(omprpc.ModelUsage{Model: r.Cost.Model, Input: r.Cost.Tokens})
		}
	}
	return sum
}

func (d data) sessionEstimatedUSD(lane string) (estUSD float64, tokens int, found bool) {
	for _, e := range d.events {
		if e.Type != record.EvSession {
			continue
		}
		if lane != "" && e.Lane != lane {
			continue
		}
		found = true
		rawUsage, _ := e.Detail["usage"].([]any)
		sessionModel, _ := e.Detail["model"].(string)
		for _, item := range rawUsage {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			model := cmp.Or(asStr(m["model"]), sessionModel)
			u := omprpc.ModelUsage{
				Model:      model,
				Input:      asInt(m["input"]),
				Output:     asInt(m["output"]),
				CacheRead:  asInt(m["cache_read"]),
				CacheWrite: asInt(m["cache_write"]),
				Reasoning:  asInt(m["reasoning"]),
			}
			if c, ok := m["cost_usd"].(float64); ok && c > 0 {
				u.CostUSD = c
			}
			tokens += u.Input + u.Output + u.CacheRead + u.CacheWrite
			estUSD += omprpc.EffectiveCostUSD(u)
		}
	}
	return estUSD, tokens, found
}

func asStr(v any) string {
	s, _ := v.(string)
	return s
}

func asInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	default:
		return 0
	}
}

func (d data) tries() (used, free int) {
	for _, e := range d.events {
		if e.Type == orchestrator.EvSendBack && e.Detail["kind"] == "retry-token" {
			if e.Detail["free"] == true {
				free++
			} else {
				used++
			}
		}
	}
	return
}

func (d data) titles() map[string]string {
	out := map[string]string{}
	for _, t := range d.tasks() {
		out[t.Lane] = t.Title
	}
	return out
}

func (d data) openFindings() []OpenFinding {
	titles := d.titles()
	latest := map[string]record.RoleReport{}
	for _, r := range d.reports {
		latest[r.Lane+"/"+r.Role] = r
	}
	out := []OpenFinding{}
	for _, r := range latest {
		if r.Verdict == record.Pass {
			continue
		}
		if _, ok := titles[r.Lane]; !ok {
			continue
		}
		for _, f := range r.Findings {
			if f.Severity == record.Blocking {
				out = append(out, OpenFinding{Lane: r.Lane, LaneTitle: titles[r.Lane], Role: r.Role, Step: r.Step, Severity: f.Severity, Message: firstLine(f.Message)})
			}
		}
	}
	slices.SortFunc(out, func(a, b OpenFinding) int {
		return cmp.Or(cmp.Compare(a.Lane, b.Lane), cmp.Compare(a.Role, b.Role), cmp.Compare(a.Message, b.Message))
	})
	return out
}

func (d data) lanes() []Lane {
	lr := reduceLanes(d.events)
	steps := lr.flow.Steps
	out := []Lane{}
	for _, t := range lr.tasks() {
		cells := make([]StepCell, len(steps))
		for i, c := range lr.grid(t.Lane, steps) {
			switch c {
			case "ok":
				cells[i] = CellDone
			case "..":
				cells[i] = CellRunning
			case "x":
				cells[i] = CellSentBack
			case "!":
				cells[i] = CellStopped
			}
		}
		out = append(out, Lane{Task: t, Cells: cells, Runs: lr.runs(t.Lane, steps)})
	}
	return out
}

// totalSpend is the conversation's whole spend. Tokens, dollars and work time count every agent session, including the
// roles that run before the build and the observer, which have no lane, so the figures add up to the per-role rows.
func (d data) totalSpend() Spend {
	roles, _ := d.roleCosts()
	return d.spendOf(roles)
}

func (d data) spendOf(roles []RoleCost) Spend {
	out := d.spend(d.reports)
	out.Tokens, out.USD = 0, 0
	for _, r := range roles {
		out.Tokens += r.Tokens
		out.USD += r.USD
	}
	out.Seconds = busyTime(append(reportIntervals(d.reports), d.sessionIntervals()...))
	return out
}

// sessionIntervals is when each finished session ran.
func (d data) sessionIntervals() []interval {
	var out []interval
	for _, s := range d.sessions {
		if s.Ended.After(s.Started) {
			out = append(out, interval{s.Started, s.Ended})
		}
	}
	return out
}

// sessionCost is what a session cost. A conversation priced from its spans takes every session's priced cost; one
// that is not carries exactly the dollars its harness reported.
func (d data) sessionCost(s session) float64 {
	if d.priced {
		return s.CostUSD
	}
	return s.reportedUSD
}

// roleCosts is the spend per role and per model. Every agent session counts as one run of its role, so the roles
// that run before the build (context, strategy) and the observer are in, whatever lane or report they belong to.
// A role report only adds the runs that used no model (a script), and stands in for the role when it logged no
// session at all.
func (d data) roleCosts() ([]RoleCost, []ModelUse) {
	per := map[string]*RoleCost{}
	perModels := map[string]map[modelKey]*ModelUse{}
	all := map[modelKey]*ModelUse{}
	role := func(name string) *RoleCost {
		c := per[name]
		if c == nil {
			c = &RoleCost{Role: name}
			per[name] = c
			perModels[name] = map[modelKey]*ModelUse{}
		}
		return c
	}
	count := func(name string, cost record.Cost, runs int) {
		c := role(name)
		c.Runs += runs
		c.Tokens += cost.Tokens
		c.USD += cost.USD
		c.Seconds += cost.Seconds
		addModelUse(perModels[name], cost)
		addModelUse(all, cost)
	}
	ran := map[string]bool{}
	for _, s := range d.sessions {
		ran[s.Role] = true
	}
	// A session logs no reasoning level; take it from the role's reports, for the same model if one used it, else
	// for the same harness (a report's model may be normalized differently from the session's).
	thinking := map[[3]string]string{}
	harnessThinking := map[[2]string]string{}
	for _, r := range d.reports {
		if r.Cost.Thinking != "" {
			thinking[[3]string{r.Role, r.Cost.Harness, r.Cost.Model}] = r.Cost.Thinking
			harnessThinking[[2]string{r.Role, r.Cost.Harness}] = r.Cost.Thinking
		}
	}
	for _, s := range d.sessions {
		level, ok := thinking[[3]string{s.Role, s.Harness, s.Model}]
		if !ok {
			level = harnessThinking[[2]string{s.Role, s.Harness}]
		}
		cost := record.Cost{Harness: s.Harness, Model: s.Model, Thinking: level,
			Tokens: int(s.TokensIn + s.TokensOut + s.CacheRead + s.CacheWrite), USD: d.sessionCost(s)}
		if s.Ended.After(s.Started) {
			cost.Seconds = s.Ended.Sub(s.Started).Seconds()
		}
		count(s.Role, cost, 1)
	}
	for _, r := range d.reports {
		if ran[r.Role] {
			if r.Cost.Harness != "" || r.Cost.Model != "" || r.Cost.Tokens > 0 {
				continue
			}
			r.Cost.USD = 0
		}
		count(r.Role, r.Cost, 1)
	}
	for _, u := range d.extra {
		if ran[u.Role] {
			continue
		}
		c := role(u.Role)
		c.Runs += u.Spans
		c.USD += u.USD
		c.Seconds += u.Seconds
		for _, m := range u.Models {
			for _, into := range []map[modelKey]*ModelUse{perModels[u.Role], all} {
				k := modelKey{m.Harness, m.Model, ""}
				if into[k] == nil {
					into[k] = &ModelUse{Harness: m.Harness, Model: m.Model}
				}
				into[k].Runs += m.Runs
				into[k].USD += m.USD
				into[k].Seconds += m.Seconds
			}
		}
	}
	out := make([]RoleCost, 0, len(per))
	for name, c := range per {
		c.Models = sortedModelUse(perModels[name])
		out = append(out, *c)
	}
	slices.SortFunc(out, func(a, b RoleCost) int { return cmp.Compare(a.Role, b.Role) })
	return out, sortedModelUse(all)
}

type Progress struct {
	Steps []string `json:"steps"`
	// Owners names the team member who does each step when the conversation runs as a team.
	Owners       map[string]string `json:"owners,omitempty"`
	Lanes        []Lane            `json:"lanes"`
	Spend        Spend             `json:"spend"`
	Roles        []RoleCost        `json:"roles"`
	Models       []ModelUse        `json:"models"`
	ExtraTries   int               `json:"extraTries"`
	OpenFindings []OpenFinding     `json:"openFindings"`
	Recent       []EventRow        `json:"recent"`
}

const recentEvents = 12

func ProgressOf(h record.Home, req string) (Progress, error) {
	return progressWith(h, req, nil)
}

func progressWith(h record.Home, req string, pr *Pricing) (Progress, error) {
	d, err := loadWith(h, req, pr)
	if err != nil {
		return Progress{}, err
	}
	used, _ := d.tries()
	rows := d.eventRows("", 0)
	roles, models := d.roleCosts()
	flow := orchestrator.FlowOf(d.events)
	return Progress{Steps: slices.Clone(flow.Steps), Owners: flow.Owners, Lanes: d.lanes(), Spend: d.spendOf(roles), Roles: roles, Models: models, ExtraTries: used,
		OpenFindings: d.openFindings(), Recent: rows[max(0, len(rows)-recentEvents):]}, nil
}

func BugBashTally(events []record.Event) (pass, fail, bugs int) {
	latest := map[float64]string{}
	for _, e := range events {
		switch e.Type {
		case record.EvUATResult:
			n, _ := e.Detail["step"].(float64)
			latest[n], _ = e.Detail["result"].(string)
		case record.EvBugReported:
			bugs++
		}
	}
	for _, r := range latest {
		if r == "pass" {
			pass++
		} else {
			fail++
		}
	}
	return
}

var detailKeys = []string{"rule", "by", "kind", "from", "approver", "why", "reason", "result", "severity", "title", "type", "free", "would_wait", "turn", "step", "hash"}

func detailText(detail map[string]any) string {
	var parts []string
	for _, k := range detailKeys {
		v, ok := detail[k]
		if !ok {
			continue
		}
		var s string
		switch x := v.(type) {
		case string:
			s = strings.Join(strings.Fields(x), " ")
		case bool, float64:
			s = strings.TrimSpace(strings.Join(strings.Fields(sprint(x)), " "))
		default:
			continue
		}
		if k == "hash" {
			s = s[:min(8, len(s))]
		}
		if r := []rune(s); len(r) > 160 {
			s = string(r[:160]) + "…"
		}
		if s == "" {
			continue
		}
		parts = append(parts, k+"="+s)
	}
	return strings.Join(parts, " ")
}

func eventLine(title string, e record.Event) string {
	if title == "" {
		title = "The request"
	}
	switch {
	case e.Type == record.EvStepStarted && plainStep[e.Step] != "":
		return title + ": " + plainStep[e.Step] + "."
	case e.Type == orchestrator.EvSendBack:
		return title + ": we found a problem and are fixing it."
	case e.Type == orchestrator.EvParked:
		return title + ": waits for your OK."
	case e.Type == orchestrator.EvRetried:
		return title + ": a step could not run, so we are trying it again."
	case e.Type == record.EvAnswer && e.Detail["by"] == "factory":
		return title + ": we answered a question ourselves, as this project is set to."
	case e.Type == record.EvStepDone && e.Step == orchestrator.Merge && e.Detail["by"] == "orchestrator":
		return title + ": ready to try on the test site."
	case e.Type == record.EvProblem:
		return title + ": stuck, needs you."
	case e.Type == record.EvStepDone && e.Step == orchestrator.Release:
		return "The release is ready for your review."
	}
	return ""
}

func (d data) eventRows(lane string, after int) []EventRow {
	titles := d.titles()
	out := []EventRow{}
	for _, e := range d.events {
		if e.Type == record.EvEvidence || e.Seq <= after || (lane != "" && e.Lane != lane) {
			continue
		}
		out = append(out, EventRow{Seq: e.Seq, TS: e.TS, Type: e.Type, Lane: e.Lane, LaneTitle: titles[e.Lane], Role: e.Role, Step: e.Step,
			Text: eventLine(titles[e.Lane], e), Detail: detailText(e.Detail), Hash: e.Hash, Prev: e.Prev})
	}
	return out
}

func EventRows(h record.Home, req, lane string, after, limit int) ([]EventRow, int, error) {
	d, err := load(h, req)
	if err != nil {
		return nil, after, err
	}
	rows := d.eventRows(lane, after)
	if limit > 0 && len(rows) > limit {
		rows = rows[:limit]
	}
	last := after
	if len(rows) > 0 {
		last = rows[len(rows)-1].Seq
	}
	return rows, last, nil
}

func findingRows(fs []record.Finding) []FindingRow {
	out := make([]FindingRow, 0, len(fs))
	for _, f := range fs {
		out = append(out, FindingRow{ID: f.ID, Severity: f.Severity, Rule: f.Rule, Path: f.Path, Line: f.Line, Message: f.Message})
	}
	return out
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func (d data) laneDigest(t Task) LaneDigest {
	latest := map[string]record.RoleReport{}
	var keys []string
	var rs []record.RoleReport
	for _, r := range d.reports {
		if r.Lane != t.Lane {
			continue
		}
		key := r.Role + "/" + r.Step
		if _, seen := latest[key]; !seen {
			keys = append(keys, key)
		}
		latest[key] = r
		rs = append(rs, r)
	}
	out := LaneDigest{Lane: t.Lane, Title: t.Title, State: t.State, Reason: t.Reason, Steps: []StepSummary{}, SentBack: []SentBack{},
		OpenFindings: []OpenFinding{}, Cost: d.laneSpend(rs, t.Lane)}
	for _, k := range keys {
		r := latest[k]
		did := ""
		if len(r.Did) > 0 {
			did = strings.Join(strings.Fields(r.Did[len(r.Did)-1]), " ")
		}
		out.Steps = append(out.Steps, StepSummary{Role: r.Role, Step: r.Step, Verdict: string(r.Verdict), Stub: r.Stub, Findings: findingRows(r.Findings), Did: did,
			Done: orEmpty(r.Done), NotDone: orEmpty(r.NotDone), Next: r.Next, Seconds: r.Cost.Seconds, USD: r.Cost.USD, Tokens: r.Cost.Tokens,
			Started: unix(r.Started), Ended: unix(r.Ended)})
		if r.Verdict != record.Pass {
			for _, f := range r.Findings {
				if f.Severity == record.Blocking {
					out.OpenFindings = append(out.OpenFindings, OpenFinding{Lane: t.Lane, LaneTitle: t.Title, Role: r.Role, Step: r.Step, Severity: f.Severity, Message: firstLine(f.Message)})
				}
			}
		}
	}
	counts := map[[2]string]int{}
	for _, e := range d.events {
		if e.Lane == t.Lane && e.Type == orchestrator.EvSendBack {
			from, _ := e.Detail["from"].(string)
			kind, _ := e.Detail["kind"].(string)
			counts[[2]string{from, kind}]++
		}
	}
	for k, n := range counts {
		out.SentBack = append(out.SentBack, SentBack{From: k[0], Kind: k[1], Count: n})
	}
	slices.SortFunc(out.SentBack, func(a, b SentBack) int { return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.Kind, b.Kind)) })
	return out
}

func LaneSummaries(h record.Home, req, lane string) ([]LaneDigest, error) {
	d, err := load(h, req)
	if err != nil {
		return nil, err
	}
	return d.laneDigests(lane), nil
}

func (d data) laneDigests(lane string) []LaneDigest {
	out := []LaneDigest{}
	for _, t := range d.tasks() {
		if lane == "" || lane == t.Lane {
			out = append(out, d.laneDigest(t))
		}
	}
	return out
}

func TraceOf(h record.Home, req, lane string, limit int) ([]LaneDigest, []EventRow, error) {
	d, err := load(h, req)
	if err != nil {
		return nil, nil, err
	}
	lanes := d.laneDigests(lane)
	shown := map[string]bool{}
	for _, l := range lanes {
		shown[l.Lane] = true
	}
	events := []EventRow{}
	for _, e := range d.eventRows("", 0) {
		if e.Lane == "" || shown[e.Lane] {
			events = append(events, e)
		}
	}
	if limit > 0 && len(events) > limit {
		events = events[len(events)-limit:]
	}
	return lanes, events, nil
}

type ChosenRow struct {
	Question string `json:"question"`
	Choice   string `json:"choice"`
	Reason   string `json:"reason"`
}

type NotDoneRow struct {
	Title string `json:"title"`
	State string `json:"state"`
	Why   string `json:"why"`
}

type CheckRow struct {
	Role    string `json:"role"`
	Text    string `json:"text"`
	Verdict string `json:"verdict"`
	Result  string `json:"result"`
}

type NeedsOKRow struct {
	Lane string `json:"lane"`
	Rule string `json:"rule"`
	Text string `json:"text"`
}

type RoleResult struct {
	Role     string `json:"role"`
	Step     string `json:"step"`
	Verdict  string `json:"verdict"`
	Findings int    `json:"findings"`
	Stub     bool   `json:"stub"`
}

type RoleNote struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type ReportCost struct {
	Spend
	ExtraTries int `json:"extraTries"`
}

type ReportDetail struct {
	NeedsOK       []NeedsOKRow `json:"needsOk"`
	RoleResults   []RoleResult `json:"roleResults"`
	NotDoneByRole []RoleNote   `json:"notDoneByRole"`
	CostPerRole   []RoleCost   `json:"costPerRole"`
	Lanes         []LaneDigest `json:"lanes"`
}

type Report struct {
	Asked     []string      `json:"asked"`
	Tasks     []Task        `json:"tasks"`
	Ready     int           `json:"ready"`
	Chosen    []ChosenRow   `json:"chosen"`
	NotDone   []NotDoneRow  `json:"notDone"`
	Checks    []CheckRow    `json:"checks"`
	CatchRate *float64      `json:"catchRate"`
	Found     int           `json:"found"`
	Escaped   int           `json:"escaped"`
	Questions int           `json:"questions"`
	BugBash   string        `json:"bugbash"`
	Cost      ReportCost    `json:"cost"`
	Detail    *ReportDetail `json:"detail"`
}

func rate(q Quality) *float64 {
	if q.CatchRate < 0 {
		return nil
	}
	r := q.CatchRate
	return &r
}

func ReportOf(h record.Home, req string, detailed bool) (Report, error) {
	d, err := load(h, req)
	if err != nil {
		return Report{}, err
	}
	q, err := QualityOf(h, req)
	if err != nil {
		return Report{}, err
	}
	used, _ := d.tries()
	tasks := orEmpty(d.tasks())
	r := Report{Asked: []string{}, Tasks: tasks, Chosen: []ChosenRow{}, NotDone: []NotDoneRow{}, Checks: []CheckRow{},
		CatchRate: rate(q), Found: q.Found, Escaped: len(q.Escaped), Questions: q.BlockingQuestions, BugBash: bugBashLine(d.events),
		Cost: ReportCost{Spend: d.totalSpend(), ExtraTries: used}}
	for _, e := range d.events {
		if e.Type == record.EvInput && e.Lane == "" {
			if t, _ := e.Detail["text"].(string); t != "" {
				r.Asked = append(r.Asked, strings.TrimSpace(t))
			}
		}
	}
	for _, t := range tasks {
		switch t.State {
		case StateOnTest, StateLive:
			r.Ready++
			continue
		case StateStuck:
			why := "It is stuck and needs you."
			if t.Reason != "" {
				why += " " + t.Reason
			}
			r.NotDone = append(r.NotDone, NotDoneRow{Title: t.Title, State: t.State, Why: why})
		case StateYourOK:
			r.NotDone = append(r.NotDone, NotDoneRow{Title: t.Title, State: t.State, Why: "It waits for your OK before it goes on the test site."})
		default:
			r.NotDone = append(r.NotDone, NotDoneRow{Title: t.Title, State: t.State, Why: "It is not finished yet."})
		}
	}
	for _, dec := range d.decisions {
		if dec.DecidedForYou {
			r.Chosen = append(r.Chosen, ChosenRow{Question: strings.TrimSpace(dec.Question), Choice: strings.TrimSpace(dec.Choice), Reason: strings.TrimSpace(dec.Reason)})
		}
	}
	latest := latestByRole(d.reports)
	for _, c := range plainChecks {
		rep, ok := latest[c.role]
		if !ok {
			continue
		}
		text := c.text
		if c.role == "qc" && slices.Contains(rep.Done, "e2e passed") {
			text += " Every example you confirmed also ran in a real browser."
		}
		r.Checks = append(r.Checks, CheckRow{Role: c.role, Text: text, Verdict: string(rep.Verdict), Result: plainResult(rep)})
	}
	if !detailed {
		return r, nil
	}
	costPerRole, _ := d.roleCosts()
	det := &ReportDetail{NeedsOK: []NeedsOKRow{}, RoleResults: []RoleResult{}, NotDoneByRole: []RoleNote{}, CostPerRole: costPerRole, Lanes: d.laneDigests("")}
	for _, e := range d.events {
		rule, _ := e.Detail["rule"].(string)
		switch {
		case e.Type == mergepolicy.EvApproval:
			det.NeedsOK = append(det.NeedsOK, NeedsOKRow{Lane: e.Lane, Rule: rule, Text: "approved by " + sprint(e.Detail["by"]) + " (" + sprint(e.Detail["why"]) + ")"})
		case e.Type == mergepolicy.EvMatch && e.Detail["would_wait"] == true:
			det.NeedsOK = append(det.NeedsOK, NeedsOKRow{Lane: e.Lane, Rule: rule, Text: "would have waited for the " + sprint(e.Detail["approver"]) + " (" + sprint(e.Detail["why"]) + ")"})
		}
	}
	roles := make([]string, 0, len(latest))
	for role := range latest {
		roles = append(roles, role)
	}
	slices.Sort(roles)
	for _, role := range roles {
		rep := latest[role]
		det.RoleResults = append(det.RoleResults, RoleResult{Role: role, Step: rep.Step, Verdict: string(rep.Verdict), Findings: len(rep.Findings), Stub: rep.Stub})
		for _, nd := range rep.NotDone {
			det.NotDoneByRole = append(det.NotDoneByRole, RoleNote{Role: role, Text: nd})
		}
	}
	r.Detail = det
	return r, nil
}

type EscapedBug struct {
	Request    string `json:"request"`
	Task       string `json:"task"`
	Title      string `json:"title"`
	Severity   string `json:"severity"`
	CauseClass string `json:"causeClass"`
}

type RoleVerdicts struct {
	Role     string `json:"role"`
	Runs     int    `json:"runs"`
	Passed   int    `json:"passed"`
	Failed   int    `json:"failed"`
	Blocked  int    `json:"blocked"`
	Findings int    `json:"findings"`
}

type SeverityCounts struct {
	Blocking  int `json:"blocking"`
	ShouldFix int `json:"shouldFix"`
	Note      int `json:"note"`
}

type TryCounts struct {
	Used int `json:"used"`
	Free int `json:"free"`
}

type QualityDetail struct {
	CatchRate          *float64       `json:"catchRate"`
	Found              int            `json:"found"`
	Questions          int            `json:"questions"`
	Escaped            []EscapedBug   `json:"escaped"`
	Roles              []RoleVerdicts `json:"roles"`
	FindingsBySeverity SeverityCounts `json:"findingsBySeverity"`
	ReworkByStep       []SentBack     `json:"reworkByStep"`
	ExtraTries         TryCounts      `json:"extraTries"`
	OpenFindings       []OpenFinding  `json:"openFindings"`
}

func QualityDetailOf(h record.Home, req string) (QualityDetail, error) {
	d, err := load(h, req)
	if err != nil {
		return QualityDetail{}, err
	}
	q, err := QualityOf(h, req)
	if err != nil {
		return QualityDetail{}, err
	}
	out := QualityDetail{CatchRate: rate(q), Found: q.Found, Questions: q.BlockingQuestions, Escaped: []EscapedBug{}, Roles: []RoleVerdicts{},
		ReworkByStep: []SentBack{}, OpenFindings: d.openFindings()}
	for _, e := range q.Escaped {
		out.Escaped = append(out.Escaped, EscapedBug(e))
	}
	per := map[string]*RoleVerdicts{}
	for _, r := range d.reports {
		v := per[r.Role]
		if v == nil {
			v = &RoleVerdicts{Role: r.Role}
			per[r.Role] = v
		}
		v.Runs++
		switch r.Verdict {
		case record.Pass:
			v.Passed++
		case record.Fail:
			v.Failed++
		default:
			v.Blocked++
		}
		v.Findings += len(r.Findings)
		for _, f := range r.Findings {
			switch f.Severity {
			case record.Blocking:
				out.FindingsBySeverity.Blocking++
			case record.Note:
				out.FindingsBySeverity.Note++
			default:
				out.FindingsBySeverity.ShouldFix++
			}
		}
	}
	for _, v := range per {
		out.Roles = append(out.Roles, *v)
	}
	slices.SortFunc(out.Roles, func(a, b RoleVerdicts) int { return cmp.Compare(a.Role, b.Role) })
	counts := map[[2]string]int{}
	for _, e := range d.events {
		if e.Type == orchestrator.EvSendBack {
			from, _ := e.Detail["from"].(string)
			kind, _ := e.Detail["kind"].(string)
			counts[[2]string{from, kind}]++
		}
	}
	for k, n := range counts {
		out.ReworkByStep = append(out.ReworkByStep, SentBack{From: k[0], Kind: k[1], Count: n})
	}
	slices.SortFunc(out.ReworkByStep, func(a, b SentBack) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.From, b.From), cmp.Compare(a.Kind, b.Kind))
	})
	out.ExtraTries.Used, out.ExtraTries.Free = d.tries()
	return out, nil
}

func sprint(v any) string { return fmt.Sprint(v) }

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}
