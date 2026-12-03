package rollup

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
)

type Threshold struct {
	Kind    string
	Bad     []string
	Ratio   float64
	Min     int
	Propose string
}

var Thresholds = []Threshold{
	{Kind: "route", Bad: []string{Bad}, Ratio: 0.30, Min: 10, Propose: "Review the Strategist's routing rules: too many requests needed an extra try."},
	{Kind: "strategist-route", Bad: []string{Bad}, Ratio: 0.30, Min: 5, Propose: "Review the Strategist's routing prompt and rules: too many routed lanes needed another route."},
	{Kind: "analyzer-approach", Bad: []string{Overturned}, Ratio: 0.20, Min: 10, Propose: "Review the Analyzer's prompt and skills: too many approaches were replaced."},
	{Kind: "decided-for-you", Bad: []string{Changed}, Ratio: 0.30, Min: 5, Propose: "Review the catalogue defaults: people change too many of them."},
}

const (
	MergePolicyApproved = 0.95
	MergePolicyMin      = 20
	EscapedGuardrailMin = 2
)

type Proposal struct {
	Kind        string    `json:"kind"`
	Window      string    `json:"window"`
	Count       int       `json:"count"`
	Bad         int       `json:"bad"`
	Ratio       float64   `json:"ratio"`
	Propose     string    `json:"propose"`
	Status      string    `json:"status"`
	Written     time.Time `json:"written"`
	EvidenceIDs []string  `json:"evidence,omitempty"`
	Name        string    `json:"name,omitempty"`
	Rule        string    `json:"rule,omitempty"`
	Manifesto   []string  `json:"manifesto,omitempty"`
	Preview     bool      `json:"preview,omitempty"`
}

type Scorecard struct {
	From, To         time.Time
	Requests         []string
	Released         int
	Merged           int
	Tokens           int
	USD              float64
	Seconds          float64
	ActiveDays       int
	TotalRuns        int
	AvgTokensPerReq  int
	AvgUSDPerReq     float64
	Projects         []ProjectUsageRow
	Models           []ModelUse
	Questions        int
	CriteriaMet      int
	CriteriaTotal    int
	FoundDefects     int
	EscapedDefects   int
	CatchRate        *float64
	AdvisorySlop     int
	CheckCoverage    *CheckCoverageSummary
	CoverageWarnings []string
	Roles            map[string]*RoleScore
	TeamRoles        []TeamRoleStat
	Contributors     []ContributorStat
	Escalated        map[string]int
	Outcomes         []Outcome
	Proposals        []Proposal
	ProposalErrors   []string
	ByDay            []DayScore
}

type DayScore struct {
	Date     string
	Requests int
	Tokens   int
	USD      float64
}

type RoleScore struct {
	Runs, Passed, Failed, Blocked, Findings, Tokens int
	Seconds                                         float64
}

func Score(h record.Home, window time.Duration, now time.Time) (Scorecard, error) {
	if _, err := RecordOutcomes(h); err != nil {
		return Scorecard{}, err
	}
	sc, err := ScoreView(h, window, now)
	if err != nil {
		return sc, err
	}
	for i, p := range sc.Proposals {
		switch {
		case p.Kind == "guardrail-escaped-defect":
			if err := saveEscapedGuardrailIfMissing(h, p); err != nil {
				sc.ProposalErrors = append(sc.ProposalErrors, fmt.Sprintf("save %s: %v", p.Name, err))
				continue
			}
			sc.Proposals[i].Preview = false
			continue
		case strings.HasPrefix(p.Name, deslop.GuardrailPrefix):
			continue
		}
		stored, err := writeProposal(h, p)
		if err != nil {
			sc.ProposalErrors = append(sc.ProposalErrors, fmt.Sprintf("save %s: %v", p.Kind, err))
			return sc, err
		}
		sc.Proposals[i] = stored
	}
	return sc, nil
}

func ScoreView(h record.Home, window time.Duration, now time.Time) (Scorecard, error) {
	return ScoreViewFor(h, window, now, nil)
}

func ScoreViewFor(h record.Home, window time.Duration, now time.Time, only map[string]bool) (Scorecard, error) {
	sc := Scorecard{From: now.Add(-window), To: now, Roles: map[string]*RoleScore{}, Escalated: map[string]int{}}
	ids, err := h.Requests()
	if err != nil {
		return sc, err
	}
	days := map[string]*DayScore{}
	for t := sc.From.UTC().Truncate(24 * time.Hour); !t.After(sc.To); t = t.AddDate(0, 0, 1) {
		date := t.Format("2006-01-02")
		days[date] = &DayScore{Date: date}
	}
	dayOf := func(ts time.Time) *DayScore { return days[ts.UTC().Format("2006-01-02")] }
	latestOutcome := map[string]Outcome{}
	approved, sentBack := map[string]int{}, map[string]int{}
	escapedCauses := map[string][]Escaped{}
	seenEscaped := map[string]bool{}
	models := map[modelKey]*ModelUse{}
	byProject := map[string]*ProjectUsageRow{}
	var allCoverageReports []record.RoleReport
	var allWindowReports []record.RoleReport
	if only != nil {
		filtered := make([]string, 0, len(ids))
		for _, id := range ids {
			if only[id] {
				filtered = append(filtered, id)
			}
		}
		ids = filtered
	}
	pricing := PricingOf(h, ids)
	for _, id := range ids {
		events, err := h.Events(id)
		if err != nil {
			return sc, err
		}
		if len(events) == 0 || time.Unix(int64(events[0].TS), 0).Before(sc.From) {
			continue
		}
		sc.Requests = append(sc.Requests, id)
		began := time.Unix(int64(events[0].TS), 0)
		if ds := dayOf(began); ds != nil {
			ds.Requests++
		}
		d, err := loadWith(h, id, pricing)
		if err == nil {
			tasks := d.tasks()
			cMet, cTotal := taskCriteriaCounts(d.events, tasks)
			if cTotal == 0 && len(tasks) > 0 {
				for _, t := range tasks {
					cTotal++
					if t.State == StateOnTest || t.State == StateLive {
						cMet++
					}
				}
			}
			sc.CriteriaMet += cMet
			sc.CriteriaTotal += cTotal
			latest := d.latestActiveStepReports()
			allCoverageReports = append(allCoverageReports, latest...)
			collectReportNotDone(latest, nil, &sc.ProposalErrors)
			focus := collectFocus(d, tasks, latest)
			sc.AdvisorySlop += focus.SlopTotal
		}
		var reqQ Quality
		if err := reqQ.addEvents(h, id, events); err == nil {
			sc.FoundDefects += reqQ.Found
			sc.EscapedDefects += len(reqQ.Escaped)
			for _, esc := range reqQ.Escaped {
				key := esc.Request + "|" + esc.Task + "|" + esc.Title
				if !seenEscaped[key] {
					seenEscaped[key] = true
					causeKey := cmp.Or(strings.TrimSpace(esc.CauseClass), "escaped-defect")
					escapedCauses[causeKey] = append(escapedCauses[causeKey], esc)
				}
			}
		}
		rules := map[[2]string][]string{}
		confirmed := false
		asked := map[string]bool{}
		reqProd := ""
		reqReleased := false
		for _, e := range events {
			switch {
			case e.Type == record.EvRequestOpened && reqProd == "":
				if p, _ := e.Detail["project"].(string); strings.TrimSpace(p) != "" {
					reqProd = strings.TrimSpace(p)
				}
			case e.Type == record.EvProjectBound:
				if p, _ := e.Detail["project"].(string); strings.TrimSpace(p) != "" {
					reqProd = strings.TrimSpace(p)
				} else if repo, _ := e.Detail["repo"].(string); strings.TrimSpace(repo) != "" {
					reqProd = filepath.Base(repo)
				}
			case e.Type == record.EvStepDone && e.Step == orchestrator.Release:
				sc.Released++
				reqReleased = true
			case e.Type == record.EvStepDone && e.Step == orchestrator.Merge && e.Detail["by"] == "orchestrator":
				sc.Merged++
			case e.Type == record.EvProblem || e.Type == record.EvRequestBlocked:
				reason, _ := e.Detail["reason"].(string)
				sc.Escalated[cause(reason)]++
			case e.Type == record.EvConfirmed:
				confirmed = true
			case e.Type == record.EvQuestion && confirmed:
				q, _ := e.Detail["question"].(string)
				asked[q] = true
			case e.Type == mergepolicy.EvMatch:
				rule, _ := e.Detail["rule"].(string)
				key := [2]string{e.Lane, cmp.Or(e.Step, orchestrator.Policy)}
				rules[key] = append(rules[key], rule)
			case e.Type == mergepolicy.EvApproval:
				rule, _ := e.Detail["rule"].(string)
				approved[rule]++
			case e.Type == orchestrator.EvSendBack:
				from, _ := e.Detail["from"].(string)
				hash, _ := e.Detail["hash"].(string)
				if from == orchestrator.Policy || (from == orchestrator.Engineer && strings.HasPrefix(hash, "approval-")) {
					for _, rule := range rules[[2]string{e.Lane, from}] {
						sentBack[rule]++
					}
				}
			case e.Type == EvOutcome:
				dec, _ := e.Detail["decision"].(string)
				o := Outcome{Request: id, Lane: e.Lane, Decision: dec}
				o.Kind, _ = e.Detail["kind"].(string)
				o.Value, _ = e.Detail["value"].(string)
				o.Why, _ = e.Detail["why"].(string)
				latestOutcome[id+"/"+dec] = o
			}
		}
		sc.Questions += len(asked)
		reports, err := h.Reports(id)
		if err != nil {
			return sc, err
		}
		reports, extra, _ := pricing.apply(id, reports)
		allWindowReports = append(allWindowReports, reports...)
		reqTokens := 0
		reqUSD := 0.0
		for _, r := range reports {
			rs := sc.Roles[r.Role]
			if rs == nil {
				rs = &RoleScore{}
				sc.Roles[r.Role] = rs
			}
			rs.Runs++
			sc.TotalRuns++
			addModelUse(models, r.Cost)
			switch r.Verdict {
			case record.Pass:
				rs.Passed++
			case record.Fail:
				rs.Failed++
			default:
				rs.Blocked++
			}
			at := r.Ended
			if at.IsZero() {
				at = began
			}
			if ds := dayOf(at); ds != nil {
				ds.Tokens += r.Cost.Tokens
				ds.USD += r.Cost.USD
			}
			rs.Findings += len(r.Findings)
			rs.Tokens += r.Cost.Tokens
			rs.Seconds += r.Cost.Seconds
			sc.Tokens += r.Cost.Tokens
			sc.USD += r.Cost.USD
			reqTokens += r.Cost.Tokens
			reqUSD += r.Cost.USD
		}
		if spans := unattachedUSD(extra); spans > 0 {
			if ds := dayOf(began); ds != nil {
				ds.USD += spans
			}
			sc.USD += spans
			reqUSD += spans
			addExtraModels(models, extra)
		}
		reqSeconds := busySeconds(reports)
		sc.Seconds += reqSeconds
		prodName := cmp.Or(reqProd, "Unassigned")
		pu := byProject[prodName]
		if pu == nil {
			pu = &ProjectUsageRow{Project: prodName}
			byProject[prodName] = pu
		}
		pu.Requests++
		if reqReleased {
			pu.Released++
		}
		pu.Tokens += reqTokens
		pu.USD += reqUSD
		pu.Seconds += reqSeconds
	}
	for t := sc.From.UTC().Truncate(24 * time.Hour); !t.After(sc.To); t = t.AddDate(0, 0, 1) {
		ds := *days[t.Format("2006-01-02")]
		if ds.Requests > 0 || ds.Tokens > 0 {
			sc.ActiveDays++
		}
		sc.ByDay = append(sc.ByDay, ds)
	}
	sc.Models = sortedModelUse(models)
	for _, pu := range byProject {
		sc.Projects = append(sc.Projects, *pu)
	}
	slices.SortFunc(sc.Projects, func(a, b ProjectUsageRow) int {
		return cmp.Or(cmp.Compare(b.Tokens, a.Tokens), cmp.Compare(b.Requests, a.Requests), cmp.Compare(a.Project, b.Project))
	})
	if n := len(sc.Requests); n > 0 {
		sc.AvgTokensPerReq = sc.Tokens / n
		sc.AvgUSDPerReq = sc.USD / float64(n)
	}
	if n := sc.FoundDefects + sc.EscapedDefects; n > 0 {
		rate := float64(sc.FoundDefects) / float64(n)
		sc.CatchRate = &rate
	}
	gProps, gErrs, gReadErr := deslop.GuardrailProposals(h)
	if gReadErr != nil && len(gErrs) == 0 {
		gErrs = append(gErrs, gReadErr.Error())
	}
	proposals, outcomes, propErrs := buildProposals(proposalInputs{
		day:                 sc.From.UTC().Format("2006-01-02"),
		now:                 now,
		requestCount:        len(sc.Requests),
		latestOutcome:       latestOutcome,
		approved:            approved,
		sentBack:            sentBack,
		escapedCauses:       escapedCauses,
		gProps:              gProps,
		gErrs:               gErrs,
		only:                only,
		includeGlobalErrors: only == nil,
	})
	sc.Outcomes = outcomes
	sc.Proposals = proposals
	for _, pe := range propErrs {
		if !slices.Contains(sc.ProposalErrors, pe) {
			sc.ProposalErrors = append(sc.ProposalErrors, pe)
		}
	}
	sc.CheckCoverage, sc.CoverageWarnings = summarizeCheckCoverage(allCoverageReports)
	sc.TeamRoles = AggregateTeamRoles(allWindowReports)
	sc.Contributors = AggregateContributors(h, sc.Requests)
	return sc, nil
}

type proposalInputs struct {
	day                 string
	now                 time.Time
	requestCount        int
	latestOutcome       map[string]Outcome
	approved            map[string]int
	sentBack            map[string]int
	escapedCauses       map[string][]Escaped
	gProps              map[string]deslop.GuardrailProposal
	gErrs               []string
	only                map[string]bool
	includeGlobalErrors bool
}

func buildProposals(in proposalInputs) ([]Proposal, []Outcome, []string) {
	keys := make([]string, 0, len(in.latestOutcome))
	for k := range in.latestOutcome {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	counts, bads := map[string]int{}, map[string][]string{}
	var outcomes []Outcome
	for _, k := range keys {
		o := in.latestOutcome[k]
		counts[o.Kind]++
		for _, t := range Thresholds {
			if t.Kind == o.Kind && slices.Contains(t.Bad, o.Value) {
				bads[o.Kind] = append(bads[o.Kind], o.Request+"/"+o.Decision)
				outcomes = append(outcomes, o)
			}
		}
	}
	var proposals []Proposal
	for _, t := range Thresholds {
		n, bad := counts[t.Kind], len(bads[t.Kind])
		if n >= t.Min && float64(bad)/float64(n) > t.Ratio {
			proposals = append(proposals, Proposal{Kind: t.Kind, Window: in.day, Count: n, Bad: bad, Ratio: float64(bad) / float64(n),
				Propose: t.Propose, Status: "proposed", Written: in.now, EvidenceIDs: bads[t.Kind]})
		}
	}
	rulesSeen := make([]string, 0, len(in.approved))
	for r := range in.approved {
		rulesSeen = append(rulesSeen, r)
	}
	slices.Sort(rulesSeen)
	for _, rule := range rulesSeen {
		n := in.approved[rule] + in.sentBack[rule]
		if n >= MergePolicyMin && float64(in.approved[rule])/float64(n) > MergePolicyApproved {
			proposals = append(proposals, Proposal{Kind: "merge-policy-" + rule, Window: in.day, Count: n, Bad: in.approved[rule],
				Ratio: float64(in.approved[rule]) / float64(n), Status: "proposed", Written: in.now,
				Propose: fmt.Sprintf("Let the %s rule merge without waiting: people approved it unchanged %d of %d times.", rule, in.approved[rule], n)})
		}
	}
	var propErrs []string
	if in.includeGlobalErrors {
		for _, ge := range in.gErrs {
			if !slices.Contains(propErrs, ge) {
				propErrs = append(propErrs, ge)
			}
		}
	}
	gNames := make([]string, 0, len(in.gProps))
	for name := range in.gProps {
		gNames = append(gNames, name)
	}
	slices.Sort(gNames)
	seenGuardrail := map[string]bool{}
	for _, name := range gNames {
		gp := in.gProps[name]
		seenGuardrail[gp.Name] = true
		scopedEvidence := filterEvidenceScope(gp.Evidence, in.only)
		if in.only != nil && len(scopedEvidence) == 0 {
			continue
		}
		propose := gp.Propose
		count := gp.Runs
		if in.only != nil {
			propose = redactForeignRequests(propose, in.only)
			if len(scopedEvidence) < len(gp.Evidence) && count > len(scopedEvidence) {
				count = len(scopedEvidence)
			}
		}
		ratio := 0.0
		if count > 0 {
			ratio = 1.0
		}
		proposals = append(proposals, Proposal{
			Kind:        gp.Kind,
			Window:      gp.Written.UTC().Format("2006-01-02"),
			Count:       count,
			Bad:         gp.Hits,
			Ratio:       ratio,
			Propose:     propose,
			Status:      gp.Status,
			Written:     gp.Written,
			EvidenceIDs: scopedEvidence,
			Name:        gp.Name,
			Rule:        gp.Rule,
			Manifesto:   gp.Manifesto,
		})
	}
	escKeys := make([]string, 0, len(in.escapedCauses))
	for k := range in.escapedCauses {
		escKeys = append(escKeys, k)
	}
	slices.Sort(escKeys)
	for _, causeKey := range escKeys {
		list := in.escapedCauses[causeKey]
		reqSet := map[string]bool{}
		var reqIDs []string
		for _, esc := range list {
			if !reqSet[esc.Request] {
				reqSet[esc.Request] = true
				reqIDs = append(reqIDs, esc.Request)
			}
		}
		slices.Sort(reqIDs)
		if len(list) < EscapedGuardrailMin {
			continue
		}
		name := deslop.GuardrailName("escaped", causeKey)
		if seenGuardrail[name] {
			continue
		}
		proposals = append(proposals, Proposal{
			Kind:        "guardrail-escaped-defect",
			Window:      in.day,
			Count:       max(in.requestCount, len(reqIDs)),
			Bad:         len(list),
			Ratio:       float64(len(reqIDs)) / float64(max(in.requestCount, 1)),
			Propose:     fmt.Sprintf("Add a pre-merge guardrail for escaped defect class %q (%d bug(s) across %s)", causeKey, len(list), strings.Join(reqIDs, ", ")),
			Status:      deslop.StatusProposed,
			Written:     in.now,
			EvidenceIDs: reqIDs,
			Name:        name,
			Rule:        "escaped:" + causeKey,
			Manifesto:   []string{"#21", "#6"},
			Preview:     true,
		})
	}
	return proposals, outcomes, propErrs
}

// ProjectProposals returns rule proposals scoped to a project's request IDs
// without running the full scorecard (pricing, reports, contributors, coverage).
func ProjectProposals(h record.Home, window time.Duration, now time.Time, ids []string, includeGlobalErrors bool) ([]ProposalRow, []string) {
	if len(ids) == 0 {
		return []ProposalRow{}, nil
	}
	from := now.Add(-window)
	only := make(map[string]bool, len(ids))
	for _, id := range ids {
		only[id] = true
	}
	latestOutcome := map[string]Outcome{}
	approved, sentBack := map[string]int{}, map[string]int{}
	escapedCauses := map[string][]Escaped{}
	seenEscaped := map[string]bool{}
	inWindow := 0
	for _, id := range ids {
		events, err := h.Events(id)
		if err != nil {
			return []ProposalRow{}, []string{err.Error()}
		}
		if len(events) == 0 || time.Unix(int64(events[0].TS), 0).Before(from) {
			continue
		}
		inWindow++
		var reqQ Quality
		if err := reqQ.addEvents(h, id, events); err == nil {
			for _, esc := range reqQ.Escaped {
				key := esc.Request + "|" + esc.Task + "|" + esc.Title
				if !seenEscaped[key] {
					seenEscaped[key] = true
					causeKey := cmp.Or(strings.TrimSpace(esc.CauseClass), "escaped-defect")
					escapedCauses[causeKey] = append(escapedCauses[causeKey], esc)
				}
			}
		}
		rules := map[[2]string][]string{}
		for _, e := range events {
			switch {
			case e.Type == mergepolicy.EvMatch:
				rule, _ := e.Detail["rule"].(string)
				key := [2]string{e.Lane, cmp.Or(e.Step, orchestrator.Policy)}
				rules[key] = append(rules[key], rule)
			case e.Type == mergepolicy.EvApproval:
				rule, _ := e.Detail["rule"].(string)
				approved[rule]++
			case e.Type == orchestrator.EvSendBack:
				fromStep, _ := e.Detail["from"].(string)
				hash, _ := e.Detail["hash"].(string)
				if fromStep == orchestrator.Policy || (fromStep == orchestrator.Engineer && strings.HasPrefix(hash, "approval-")) {
					for _, rule := range rules[[2]string{e.Lane, fromStep}] {
						sentBack[rule]++
					}
				}
			case e.Type == EvOutcome:
				dec, _ := e.Detail["decision"].(string)
				o := Outcome{Request: id, Lane: e.Lane, Decision: dec}
				o.Kind, _ = e.Detail["kind"].(string)
				o.Value, _ = e.Detail["value"].(string)
				o.Why, _ = e.Detail["why"].(string)
				latestOutcome[id+"/"+dec] = o
			}
		}
	}
	gProps, gErrs, gReadErr := deslop.GuardrailProposals(h)
	if gReadErr != nil && len(gErrs) == 0 {
		gErrs = append(gErrs, gReadErr.Error())
	}
	proposals, _, propErrs := buildProposals(proposalInputs{
		day:                 from.UTC().Format("2006-01-02"),
		now:                 now,
		requestCount:        inWindow,
		latestOutcome:       latestOutcome,
		approved:            approved,
		sentBack:            sentBack,
		escapedCauses:       escapedCauses,
		gProps:              gProps,
		gErrs:               gErrs,
		only:                only,
		includeGlobalErrors: includeGlobalErrors,
	})
	rows := make([]ProposalRow, 0, len(proposals))
	for _, p := range proposals {
		rows = append(rows, ProposalRow{
			Kind:      p.Kind,
			Window:    p.Window,
			Count:     p.Count,
			Bad:       p.Bad,
			Ratio:     p.Ratio,
			Propose:   p.Propose,
			Status:    p.Status,
			Name:      p.Name,
			Rule:      p.Rule,
			Manifesto: p.Manifesto,
			Preview:   p.Preview,
		})
	}
	return rows, propErrs
}

func filterEvidenceScope(evidence []string, only map[string]bool) []string {
	if only == nil {
		return evidence
	}
	var out []string
	for _, ev := range evidence {
		reqID, _, _ := strings.Cut(ev, "/")
		if only[ev] || only[reqID] {
			out = append(out, ev)
		}
	}
	return out
}

var requestTokenRe = regexp.MustCompile(`\br-[A-Za-z0-9][A-Za-z0-9-]*(?:/[A-Za-z0-9._-]+)?\b`)

func redactForeignRequests(text string, only map[string]bool) string {
	if only == nil || text == "" {
		return text
	}
	const sentinel = "\x00FOREIGN_REQ\x00"
	replaced := requestTokenRe.ReplaceAllStringFunc(text, func(tok string) string {
		reqID, _, _ := strings.Cut(tok, "/")
		if only[tok] || only[reqID] {
			return tok
		}
		return sentinel
	})
	if !strings.Contains(replaced, sentinel) {
		return text
	}
	for strings.Contains(replaced, ", "+sentinel) {
		replaced = strings.ReplaceAll(replaced, ", "+sentinel, "")
	}
	for strings.Contains(replaced, sentinel+", ") {
		replaced = strings.ReplaceAll(replaced, sentinel+", ", "")
	}
	return strings.ReplaceAll(replaced, sentinel, "another project")
}

func saveEscapedGuardrailIfMissing(h record.Home, p Proposal) error {
	existing, _, err := deslop.GuardrailProposals(h)
	if err == nil {
		if _, ok := existing[p.Name]; ok {
			return nil
		}
	}
	return deslop.SaveGuardrailProposal(h, p.Name, deslop.GuardrailProposal{
		Name:      p.Name,
		Kind:      p.Kind,
		Rule:      p.Rule,
		Action:    deslop.ActionAddGuard,
		Manifesto: p.Manifesto,
		Hits:      p.Bad,
		Runs:      len(p.EvidenceIDs),
		Propose:   p.Propose,
		Status:    p.Status,
		Written:   p.Written,
		Evidence:  p.EvidenceIDs,
	})
}

func writeProposal(h record.Home, p Proposal) (Proposal, error) {
	name := p.Kind + "-" + p.Window + ".json"
	_, err := h.DB.PutDoc(context.Background(), project.ProposalKind, name, p, db.Absent)
	if !errors.Is(err, db.ErrRevMismatch) {
		return p, err
	}
	doc, err := h.DB.GetDoc(context.Background(), project.ProposalKind, name)
	if err != nil {
		return p, err
	}
	var stored Proposal
	if err := doc.Decode(&stored); err != nil {
		return p, fmt.Errorf("proposal %s: %w", name, err)
	}
	return stored, nil
}

func cause(reason string) string {
	reason = strings.TrimSpace(reason)
	if head, _, ok := strings.Cut(reason, ":"); ok && len(head) > 3 {
		return head
	}
	if r := []rune(reason); len(r) > 60 {
		return string(r[:60]) + "…"
	}
	return reason
}

func (sc Scorecard) Render() string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Factory scorecard, %s to %s\n\n", sc.From.Format("2 Jan 2006"), sc.To.Format("2 Jan 2006"))
	catchText := "none found or escaped yet"
	if sc.CatchRate != nil {
		catchText = fmt.Sprintf("%.0f%% (%d caught, %d escaped)", *sc.CatchRate*100, sc.FoundDefects, sc.EscapedDefects)
	}
	fmt.Fprintf(&b, "Outcomes (Manifesto #19): %d of %d criteria shipped, catch rate %s, advisory slop %d.\n", sc.CriteriaMet, sc.CriteriaTotal, catchText, sc.AdvisorySlop)
	fmt.Fprintf(&b, "Requests: %d, released: %d, lanes merged: %d. Questions after confirm: %d.\n", len(sc.Requests), sc.Released, sc.Merged, sc.Questions)
	if sc.CheckCoverage != nil {
		fmt.Fprintf(&b, "%s.\n", formatCheckCoverageLine(sc.CheckCoverage))
	}
	fmt.Fprintf(&b, "Model use (volume): %d tokens, $%.2f. Work time: %s.\n\n", sc.Tokens, sc.USD, plainDuration(sc.Seconds))
	b.WriteString("### Per role\n\n| Role | Runs | Passed | Failed | Blocked | Findings | Tokens | Time |\n|---|---|---|---|---|---|---|---|\n")
	roles := make([]string, 0, len(sc.Roles))
	for r := range sc.Roles {
		roles = append(roles, r)
	}
	slices.Sort(roles)
	for _, r := range roles {
		s := sc.Roles[r]
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d | %d | %s |\n", r, s.Runs, s.Passed, s.Failed, s.Blocked, s.Findings, s.Tokens, plainDuration(s.Seconds))
	}
	b.WriteString("\n### Escalations by cause\n\n")
	if len(sc.Escalated) == 0 {
		b.WriteString("None.\n")
	}
	causes := make([]string, 0, len(sc.Escalated))
	for c := range sc.Escalated {
		causes = append(causes, c)
	}
	slices.SortFunc(causes, func(a, b string) int {
		return cmp.Or(cmp.Compare(sc.Escalated[b], sc.Escalated[a]), cmp.Compare(a, b))
	})
	for _, c := range causes {
		fmt.Fprintf(&b, "- %d× %s\n", sc.Escalated[c], c)
	}
	b.WriteString("\n### Overturned decisions\n\n")
	if len(sc.Outcomes) == 0 {
		b.WriteString("None.\n")
	}
	for _, o := range sc.Outcomes {
		fmt.Fprintf(&b, "- %s %s (%s): %s, %s\n", o.Request, o.Decision, o.Kind, o.Value, o.Why)
	}
	b.WriteString("\n### Proposals\n\n")
	if len(sc.Proposals) == 0 {
		b.WriteString("None: no decision kind crossed its threshold.\n")
	}
	for _, p := range sc.Proposals {
		fmt.Fprintf(&b, "- [%s] %s (%d of %d, %.0f%%)\n", p.Status, p.Propose, p.Bad, p.Count, p.Ratio*100)
	}
	if len(sc.CoverageWarnings) > 0 {
		b.WriteString("\n### Check coverage warnings\n\n")
		for _, cw := range sc.CoverageWarnings {
			fmt.Fprintf(&b, "- %s\n", cw)
		}
	}
	if len(sc.ProposalErrors) > 0 {
		b.WriteString("\n### Guardrail proposal warnings\n\n")
		for _, pe := range sc.ProposalErrors {
			fmt.Fprintf(&b, "- %s\n", pe)
		}
	}
	return b.String()
}
