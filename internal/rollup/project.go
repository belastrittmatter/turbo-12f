package rollup

import (
	"cmp"
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type RequestSpend struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	State         string `json:"state"`
	Started       int64  `json:"started"`
	Updated       int64  `json:"updated"`
	Lanes         int    `json:"lanes"`
	LanesDone     int    `json:"lanesDone"`
	CriteriaMet   int    `json:"criteriaMet"`
	CriteriaTotal int    `json:"criteriaTotal"`
	AdvisorySlop  int    `json:"advisorySlop"`
	Spend
}

// ProjectRollup is what building one project cost over all its requests. Spend.Seconds is working time: the time at
// least one step of any request was running. Elapsed runs from the first request's opening to the last event of any
// request, and Waiting is what Elapsed has beyond working time: the person's turn, parked and paused lanes, gaps
// between requests. Unreadable lists the requests whose record could not be read; they count for nothing here.
type ProjectRollup struct {
	Requests      []RequestSpend    `json:"requests"`
	Started       int64             `json:"started"`
	Updated       int64             `json:"updated"`
	Elapsed       float64           `json:"elapsed"`
	Waiting       float64           `json:"waiting"`
	Models        []ModelUse        `json:"models"`
	Unreadable    []string          `json:"unreadable"`
	Released      int               `json:"released"`
	TasksReady    int               `json:"tasksReady"`
	TasksTotal    int               `json:"tasksTotal"`
	CriteriaMet   int               `json:"criteriaMet"`
	CriteriaTotal int               `json:"criteriaTotal"`
	Found         int               `json:"found"`
	Escaped       int               `json:"escaped"`
	CatchRate     *float64          `json:"catchRate"`
	Questions     int               `json:"questions"`
	AdvisorySlop  int               `json:"advisorySlop"`
	TeamRoles     []TeamRoleStat    `json:"teamRoles"`
	Contributors  []ContributorStat `json:"contributors"`
	Milestones    []MilestoneStat   `json:"milestones"`
	Spend
}

func OfProject(h record.Home, ids []string) ProjectRollup {
	out := ProjectRollup{
		Requests:     []RequestSpend{},
		Unreadable:   []string{},
		TeamRoles:    []TeamRoleStat{},
		Contributors: []ContributorStat{},
		Milestones:   []MilestoneStat{},
	}
	var reports []record.RoleReport
	var busy []interval
	models := map[modelKey]*ModelUse{}
	var first, last float64
	pricing := PricingOf(h, ids)
	for _, id := range ids {
		d, err := loadWith(h, id, pricing)
		if err != nil || len(d.events) == 0 {
			out.Unreadable = append(out.Unreadable, id)
			continue
		}
		began, ended := d.events[0].TS, d.events[len(d.events)-1].TS
		if len(out.Requests) == 0 || began < first {
			first = began
		}
		last = max(last, ended)
		spend := d.totalSpend()
		tasks := d.tasks()
		row := RequestSpend{ID: id, Title: d.status.Title, State: d.status.State, Started: int64(began), Updated: int64(ended),
			Spend: spend}
		for _, t := range tasks {
			row.Lanes++
			out.TasksTotal++
			if t.State == StateOnTest || t.State == StateLive {
				row.LanesDone++
				out.TasksReady++
			}
		}
		cMet, cTotal := taskCriteriaCounts(d.events, tasks)
		if cTotal == 0 {
			cMet, cTotal = row.LanesDone, row.Lanes
		}
		row.CriteriaMet, row.CriteriaTotal = cMet, cTotal
		out.CriteriaMet += cMet
		out.CriteriaTotal += cTotal
		for _, e := range d.events {
			if e.Type == record.EvStepDone && e.Step == orchestrator.Release {
				out.Released++
				break
			}
		}
		var reqQ Quality
		if err := reqQ.addEvents(h, id, d.events); err == nil {
			out.Found += reqQ.Found
			out.Escaped += len(reqQ.Escaped)
		}
		out.Questions += blockingQuestions(d.events)
		brief := buildBrief(h, d, Quality{})
		row.AdvisorySlop = brief.Focus.SlopTotal
		out.AdvisorySlop += brief.Focus.SlopTotal
		out.Requests = append(out.Requests, row)
		out.USD += spend.USD
		out.EstimatedUSD += spend.EstimatedUSD
		out.Tokens += spend.Tokens
		reports = append(reports, d.reports...)
		busy = append(busy, reportIntervals(d.reports)...)
		busy = append(busy, d.sessionIntervals()...)
		_, used := d.roleCosts()
		addModelUses(models, used)
	}
	if n := out.Found + out.Escaped; n > 0 {
		rate := float64(out.Found) / float64(n)
		out.CatchRate = &rate
	}
	slices.SortFunc(out.Requests, func(a, b RequestSpend) int { return cmp.Or(cmp.Compare(b.Started, a.Started), cmp.Compare(b.ID, a.ID)) })
	out.Models = sortedModelUse(models)
	out.TeamRoles = AggregateTeamRoles(reports)
	out.Contributors = AggregateContributors(h, ids)
	out.Milestones = AggregateMilestones(h, ids)
	out.Seconds = busyTime(busy)
	if len(out.Requests) > 0 {
		out.Started, out.Updated = int64(first), int64(last)
		out.Elapsed = max(last-first, 0)
		out.Waiting = max(out.Elapsed-out.Seconds, 0)
	}
	return out
}
