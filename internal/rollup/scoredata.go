package rollup

import (
	"cmp"
	"slices"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type RoleStats struct {
	Role     string  `json:"role"`
	Runs     int     `json:"runs"`
	Passed   int     `json:"passed"`
	Failed   int     `json:"failed"`
	Blocked  int     `json:"blocked"`
	Findings int     `json:"findings"`
	Tokens   int     `json:"tokens"`
	Seconds  float64 `json:"seconds"`
}

type Escalation struct {
	Cause string `json:"cause"`
	Count int    `json:"count"`
}

type OutcomeRow struct {
	Request  string `json:"request"`
	Lane     string `json:"lane"`
	Decision string `json:"decision"`
	Kind     string `json:"kind"`
	Value    string `json:"value"`
	Why      string `json:"why"`
}

type ProposalRow struct {
	Kind      string   `json:"kind"`
	Window    string   `json:"window"`
	Count     int      `json:"count"`
	Bad       int      `json:"bad"`
	Ratio     float64  `json:"ratio"`
	Propose   string   `json:"propose"`
	Status    string   `json:"status"`
	Name      string   `json:"name,omitempty"`
	Rule      string   `json:"rule,omitempty"`
	Manifesto []string `json:"manifesto,omitempty"`
	Preview   bool     `json:"preview,omitempty"`
}

type DayRow struct {
	Date     string  `json:"date"`
	Requests int     `json:"requests"`
	Tokens   int     `json:"tokens"`
	USD      float64 `json:"usd"`
}

type ProjectUsageRow struct {
	Project  string  `json:"project"`
	Requests int     `json:"requests"`
	Released int     `json:"released"`
	Tokens   int     `json:"tokens"`
	USD      float64 `json:"usd"`
	Seconds  float64 `json:"seconds"`
}

type ScoreData struct {
	From             int64                 `json:"from"`
	To               int64                 `json:"to"`
	Requests         int                   `json:"requests"`
	Released         int                   `json:"released"`
	Merged           int                   `json:"merged"`
	Questions        int                   `json:"questions"`
	CriteriaMet      int                   `json:"criteriaMet"`
	CriteriaTotal    int                   `json:"criteriaTotal"`
	FoundDefects     int                   `json:"foundDefects"`
	EscapedDefects   int                   `json:"escapedDefects"`
	CatchRate        *float64              `json:"catchRate"`
	AdvisorySlop     int                   `json:"advisorySlop"`
	CheckCoverage    *CheckCoverageSummary `json:"checkCoverage,omitempty"`
	CoverageWarnings []string              `json:"coverageWarnings,omitempty"`
	Tokens           int                   `json:"tokens"`
	USD              float64               `json:"usd"`
	Seconds          float64               `json:"seconds"`
	ActiveDays       int                   `json:"activeDays,omitempty"`
	TotalRuns        int                   `json:"totalRuns,omitempty"`
	AvgTokensPerReq  int                   `json:"avgTokensPerReq,omitempty"`
	AvgUSDPerReq     float64               `json:"avgUsdPerReq,omitempty"`
	Projects         []ProjectUsageRow     `json:"projects,omitempty"`
	Models           []ModelUse            `json:"models,omitempty"`
	Roles            []RoleStats           `json:"roles"`
	TeamRoles        []TeamRoleStat        `json:"teamRoles"`
	Contributors     []ContributorStat     `json:"contributors"`
	Escalated        []Escalation          `json:"escalated"`
	Outcomes         []OutcomeRow          `json:"outcomes"`
	Proposals        []ProposalRow         `json:"proposals"`
	ProposalErrors   []string              `json:"proposalErrors"`
	ByDay            []DayRow              `json:"byDay"`
}

func ScoreDataOf(h record.Home, window time.Duration, now time.Time) (ScoreData, error) {
	return ScoreDataFor(h, window, now, nil)
}

func ProposalsFor(h record.Home, window time.Duration, now time.Time, only map[string]bool) ([]ProposalRow, []string) {
	sc, err := ScoreDataFor(h, window, now, only)
	if err != nil {
		return []ProposalRow{}, []string{err.Error()}
	}
	return sc.Proposals, sc.ProposalErrors
}

func ScoreDataFor(h record.Home, window time.Duration, now time.Time, only map[string]bool) (ScoreData, error) {
	sc, err := ScoreViewFor(h, window, now, only)
	if err != nil {
		return ScoreData{}, err
	}
	out := ScoreData{From: sc.From.Unix(), To: sc.To.Unix(), Requests: len(sc.Requests), Released: sc.Released, Merged: sc.Merged, Questions: sc.Questions,
		CriteriaMet: sc.CriteriaMet, CriteriaTotal: sc.CriteriaTotal, FoundDefects: sc.FoundDefects, EscapedDefects: sc.EscapedDefects, CatchRate: sc.CatchRate, AdvisorySlop: sc.AdvisorySlop,
		CheckCoverage: sc.CheckCoverage, CoverageWarnings: sc.CoverageWarnings,
		Tokens: sc.Tokens, USD: sc.USD, Seconds: sc.Seconds, ActiveDays: sc.ActiveDays, TotalRuns: sc.TotalRuns,
		AvgTokensPerReq: sc.AvgTokensPerReq, AvgUSDPerReq: sc.AvgUSDPerReq, Projects: sc.Projects, Models: sc.Models,
		Roles: []RoleStats{}, TeamRoles: nonNilTeamRoles(sc.TeamRoles), Contributors: nonNilContributors(sc.Contributors),
		Escalated: []Escalation{}, Outcomes: []OutcomeRow{},
		Proposals: []ProposalRow{}, ProposalErrors: nonNilStrings(sc.ProposalErrors), ByDay: []DayRow{}}
	for role, s := range sc.Roles {
		out.Roles = append(out.Roles, RoleStats{Role: role, Runs: s.Runs, Passed: s.Passed, Failed: s.Failed, Blocked: s.Blocked, Findings: s.Findings, Tokens: s.Tokens, Seconds: s.Seconds})
	}
	slices.SortFunc(out.Roles, func(a, b RoleStats) int { return cmp.Compare(a.Role, b.Role) })
	for c, n := range sc.Escalated {
		out.Escalated = append(out.Escalated, Escalation{Cause: c, Count: n})
	}
	slices.SortFunc(out.Escalated, func(a, b Escalation) int { return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Cause, b.Cause)) })
	for _, o := range sc.Outcomes {
		out.Outcomes = append(out.Outcomes, OutcomeRow(o))
	}
	for _, p := range sc.Proposals {
		out.Proposals = append(out.Proposals, ProposalRow{Kind: p.Kind, Window: p.Window, Count: p.Count, Bad: p.Bad, Ratio: p.Ratio, Propose: p.Propose, Status: p.Status, Name: p.Name, Rule: p.Rule, Manifesto: p.Manifesto, Preview: p.Preview})
	}
	for _, d := range sc.ByDay {
		out.ByDay = append(out.ByDay, DayRow(d))
	}
	return out, nil
}

func nonNilTeamRoles(in []TeamRoleStat) []TeamRoleStat {
	if in == nil {
		return []TeamRoleStat{}
	}
	return in
}

func nonNilContributors(in []ContributorStat) []ContributorStat {
	if in == nil {
		return []ContributorStat{}
	}
	return in
}
