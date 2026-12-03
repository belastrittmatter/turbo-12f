package rollup

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type TeamRoleStat struct {
	Role              string  `json:"role"`
	Title             string  `json:"title"`
	Responsibility    string  `json:"responsibility"`
	Runs              int     `json:"runs"`
	Passed            int     `json:"passed"`
	Failed            int     `json:"failed"`
	Blocked           int     `json:"blocked"`
	Findings          int     `json:"findings"`
	Tokens            int     `json:"tokens"`
	USD               float64 `json:"usd"`
	EstimatedUSD      float64 `json:"estimatedUsd,omitempty"`
	Seconds           float64 `json:"seconds"`
	PassRate          float64 `json:"passRate"`
	Effectiveness     int     `json:"effectiveness"`
	ContributionShare float64 `json:"contributionShare"`
}

type ContributorStat struct {
	Actor             string   `json:"actor"`
	RequestsOpened    int      `json:"requestsOpened"`
	PlansConfirmed    int      `json:"plansConfirmed"`
	TasksDelivered    int      `json:"tasksDelivered"`
	CriteriaShipped   int      `json:"criteriaShipped"`
	Released          int      `json:"released"`
	DecisionsAnswered int      `json:"decisionsAnswered"`
	Actions           int      `json:"actions"`
	Tokens            int      `json:"tokens"`
	USD               float64  `json:"usd"`
	EstimatedUSD      float64  `json:"estimatedUsd,omitempty"`
	ShipRate          float64  `json:"shipRate"`
	Score             int      `json:"score"`
	Tags              []string `json:"tags"`
}

type MilestoneStat struct {
	Name         string   `json:"name"`
	Sprint       int      `json:"sprint"`
	TasksTotal   int      `json:"tasksTotal"`
	TasksDone    int      `json:"tasksDone"`
	TasksActive  int      `json:"tasksActive"`
	TasksBlocked int      `json:"tasksBlocked"`
	Requests     []string `json:"requests"`
}

type roleMeta struct {
	title          string
	responsibility string
}

var roleCatalog = map[string]roleMeta{
	"context-creator": {
		title:          "Product Analyst",
		responsibility: "Turns goals into testable requirements, specs, and early mockups",
	},
	"context": {
		title:          "Product Analyst",
		responsibility: "Turns goals into testable requirements, specs, and early mockups",
	},
	"strategist": {
		title:          "Tech Lead",
		responsibility: "Breaks work into sprints, tasks, and parallel lanes",
	},
	"analyzer": {
		title:          "Software Architect",
		responsibility: "Designs technical approach, data model, and file boundaries",
	},
	"engineer": {
		title:          "Software Engineer",
		responsibility: "Implements code changes and unit tests on feature lanes",
	},
	"qc": {
		title:          "QA Engineer",
		responsibility: "Verifies acceptance criteria, tests, and quality gates",
	},
	"ui-check": {
		title:          "UI QA Engineer",
		responsibility: "Captures visual snapshots and checks layout & UX polish",
	},
	"deslop": {
		title:          "Quality Polisher",
		responsibility: "Removes dead code, duplication, and style slop",
	},
	"red-team": {
		title:          "Security Engineer",
		responsibility: "Probes for vulnerabilities, auth bugs, and edge cases",
	},
	"code-review": {
		title:          "Code Reviewer",
		responsibility: "Reviews diffs for maintainability, clarity, and regressions",
	},
	"merge-policy": {
		title:          "Policy Gatekeeper",
		responsibility: "Enforces branch, approval, and compliance rules",
	},
	"devops": {
		title:          "DevOps Engineer",
		responsibility: "Configures repositories, CI pipelines, and environments",
	},
	"sre": {
		title:          "Site Reliability Engineer",
		responsibility: "Checks runtime health, logs, and operational readiness",
	},
	"release": {
		title:          "Release Manager",
		responsibility: "Verifies staging gates and promotes releases to production",
	},
}

func RoleProfile(role string) (title, responsibility string) {
	key := strings.ToLower(strings.TrimSpace(role))
	if m, ok := roleCatalog[key]; ok {
		return m.title, m.responsibility
	}
	words := strings.Fields(strings.NewReplacer("-", " ", "_", " ").Replace(key))
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return cmp.Or(strings.Join(words, " "), "Specialist"), "Factory specialist role"
}

func effectiveReportCostUSD(r record.RoleReport) float64 {
	if r.Cost.USD > 0 || r.Priced {
		return r.Cost.USD
	}
	if r.Cost.Tokens > 0 && r.Cost.Model != "" {
		return omprpc.EstimateCostUSD(omprpc.ModelUsage{
			Model: r.Cost.Model,
			Input: r.Cost.Tokens,
		})
	}
	return 0
}

func AggregateTeamRoles(reports []record.RoleReport) []TeamRoleStat {
	if len(reports) == 0 {
		return []TeamRoleStat{}
	}
	byRole := map[string]*TeamRoleStat{}
	totalRuns := 0
	for _, r := range reports {
		roleKey := strings.TrimSpace(r.Role)
		if roleKey == "" {
			continue
		}
		totalRuns++
		st := byRole[roleKey]
		if st == nil {
			title, resp := RoleProfile(roleKey)
			st = &TeamRoleStat{
				Role:           roleKey,
				Title:          title,
				Responsibility: resp,
			}
			byRole[roleKey] = st
		}
		st.Runs++
		switch r.Verdict {
		case record.Pass:
			st.Passed++
		case record.Fail:
			st.Failed++
		default:
			st.Blocked++
		}
		st.Findings += len(r.Findings)
		st.Tokens += r.Cost.Tokens
		st.USD += r.Cost.USD
		st.EstimatedUSD += effectiveReportCostUSD(r)
		st.Seconds += r.Cost.Seconds
	}
	out := make([]TeamRoleStat, 0, len(byRole))
	for _, st := range byRole {
		if st.Runs > 0 {
			st.PassRate = float64(st.Passed) / float64(st.Runs)
			if totalRuns > 0 {
				st.ContributionShare = float64(st.Runs) / float64(totalRuns)
			}
			nonBlockedRate := 1.0 - float64(st.Blocked)/float64(st.Runs)
			impactRatio := min(1.0, float64(st.Passed+st.Findings)/float64(max(st.Runs, 1)))
			score := 70.0*st.PassRate + 15.0*nonBlockedRate + 15.0*impactRatio
			st.Effectiveness = max(0, min(100, int(math.Round(score))))
		}
		out = append(out, *st)
	}
	slices.SortFunc(out, func(a, b TeamRoleStat) int {
		return cmp.Or(
			cmp.Compare(b.Effectiveness, a.Effectiveness),
			cmp.Compare(b.Runs, a.Runs),
			cmp.Compare(a.Role, b.Role),
		)
	})
	return out
}

func NormalizeActor(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	for {
		switch {
		case strings.HasPrefix(s, "person:"):
			s = strings.TrimSpace(strings.TrimPrefix(s, "person:"))
		case strings.HasPrefix(s, "github:"):
			s = strings.TrimSpace(strings.TrimPrefix(s, "github:"))
		default:
			goto done
		}
	}
done:
	if s == "" || s == "observer" || s == "orchestrator" || s == "system" || strings.HasPrefix(s, "factory:") {
		return ""
	}
	return s
}

func actorAliases(h record.Home, actors []string) map[string]string {
	if h.DB == nil || len(actors) == 0 {
		return nil
	}
	res, err := h.DB.Query(context.Background(), `SELECT email, handle, github_login FROM users
WHERE lower(email) = ANY($1)
   OR lower(handle) = ANY($1)
   OR lower(github_login) = ANY($1)
   OR split_part(lower(email), '@', 1) = ANY($1)`, db.TextArray(actors))
	if err != nil {
		return nil
	}
	type userIdent struct {
		email, handle, ghLogin string
	}
	rows, err := db.Collect(res, func(r db.Row) (userIdent, error) {
		var u userIdent
		return u, r.Scan(&u.email, &u.handle, &u.ghLogin)
	})
	if err != nil {
		return nil
	}
	owners := map[string]map[string]bool{}
	claim := func(alias, canonical string) {
		alias = NormalizeActor(alias)
		if alias == "" {
			return
		}
		if owners[alias] == nil {
			owners[alias] = map[string]bool{}
		}
		owners[alias][canonical] = true
	}
	for _, u := range rows {
		canonical := NormalizeActor(u.email)
		if canonical == "" {
			continue
		}
		local, _, _ := strings.Cut(canonical, "@")
		for _, alias := range []string{u.email, u.handle, u.ghLogin, local} {
			claim(alias, canonical)
		}
	}
	aliases := make(map[string]string, len(owners))
	for alias, set := range owners {
		if len(set) != 1 {
			continue
		}
		for canonical := range set {
			aliases[alias] = canonical
		}
	}
	return aliases
}

func detailInt(detail map[string]any, key string) int {
	if detail == nil {
		return 0
	}
	switch v := detail[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	default:
		return 0
	}
}

func AggregateContributors(h record.Home, reqIDs []string) []ContributorStat {
	pricing := PricingOf(h, reqIDs)
	loaded := make([]data, 0, len(reqIDs))
	seenActors := map[string]struct{}{}
	recordActor := func(raw string) {
		if actor := NormalizeActor(raw); actor != "" {
			seenActors[actor] = struct{}{}
		}
	}
	for _, id := range reqIDs {
		d, err := loadWith(h, id, pricing)
		if err != nil || len(d.events) == 0 {
			continue
		}
		loaded = append(loaded, d)
		for _, e := range d.events {
			switch e.Type {
			case record.EvRequestOpened:
				recordActor(cmp.Or(detailString(e.Detail, "opened_by"), detailString(e.Detail, "by")))
			case record.EvInput, record.EvConfirmed, record.EvAnswer, "decision-issue-resolved", "mock-ui-approved", mergepolicy.EvApproval, record.EvUATResult, record.EvDelivered:
				recordActor(detailString(e.Detail, "by"))
			}
		}
	}
	actorList := make([]string, 0, len(seenActors))
	for a := range seenActors {
		actorList = append(actorList, a)
	}
	aliases := actorAliases(h, actorList)
	resolve := func(raw string) string {
		actor := NormalizeActor(raw)
		if actor == "" {
			return ""
		}
		if canonical, ok := aliases[actor]; ok {
			return canonical
		}
		return actor
	}
	byActor := map[string]*ContributorStat{}
	ensure := func(raw string) *ContributorStat {
		actor := resolve(raw)
		if actor == "" {
			return nil
		}
		st := byActor[actor]
		if st == nil {
			st = &ContributorStat{Actor: actor, Tags: []string{}}
			byActor[actor] = st
		}
		return st
	}

	for _, d := range loaded {
		openerRaw := ""
		firstInputRaw := ""
		released := false
		for _, e := range d.events {
			switch e.Type {
			case record.EvRequestOpened:
				if openerRaw == "" {
					openerRaw = cmp.Or(detailString(e.Detail, "opened_by"), detailString(e.Detail, "by"))
				}
				if st := ensure(cmp.Or(detailString(e.Detail, "opened_by"), detailString(e.Detail, "by"))); st != nil {
					st.Actions++
				}
			case record.EvInput:
				by := detailString(e.Detail, "by")
				if firstInputRaw == "" && NormalizeActor(by) != "" {
					firstInputRaw = by
				}
				if st := ensure(by); st != nil {
					st.Actions++
				}
			case record.EvConfirmed:
				if st := ensure(detailString(e.Detail, "by")); st != nil {
					st.PlansConfirmed++
					st.Actions++
				}
			case record.EvAnswer, "decision-issue-resolved", "mock-ui-approved", mergepolicy.EvApproval:
				if st := ensure(detailString(e.Detail, "by")); st != nil {
					st.DecisionsAnswered++
					st.Actions++
				}
			case record.EvUATResult:
				if st := ensure(detailString(e.Detail, "by")); st != nil {
					st.Actions++
				}
			case record.EvDelivered:
				released = true
				if st := ensure(detailString(e.Detail, "by")); st != nil {
					st.Actions++
				}
			case record.EvStepDone:
				if e.Step == orchestrator.Release {
					released = true
				}
			}
		}
		opener := cmp.Or(resolve(openerRaw), resolve(firstInputRaw))
		if opener != "" {
			st := ensure(opener)
			st.RequestsOpened++
			usd, tokens, _ := d.totals()
			st.Tokens += tokens
			st.USD += usd
			st.EstimatedUSD += d.estimatedSpend(d.reports, "")
			tasks := d.tasks()
			for _, t := range tasks {
				if t.State == StateOnTest || t.State == StateLive {
					st.TasksDelivered++
				}
			}
			cMet, cTotal := taskCriteriaCounts(d.events, tasks)
			if cTotal == 0 {
				for _, t := range tasks {
					if t.State == StateOnTest || t.State == StateLive {
						cMet++
					}
				}
			}
			st.CriteriaShipped += cMet
			if released {
				st.Released++
			}
		}
	}

	if len(byActor) == 0 {
		return []ContributorStat{}
	}

	maxOutput := 0
	maxActions := 0
	maxScore := 0
	maxShipped := 0
	workWeight := func(st *ContributorStat) int {
		return st.Released*4 + st.TasksDelivered*2 + st.CriteriaShipped + st.PlansConfirmed + st.DecisionsAnswered
	}
	for _, st := range byActor {
		if w := workWeight(st); w > maxOutput {
			maxOutput = w
		}
		if st.Actions > maxActions {
			maxActions = st.Actions
		}
	}

	out := make([]ContributorStat, 0, len(byActor))
	for _, st := range byActor {
		if st.RequestsOpened > 0 {
			st.ShipRate = min(1.0, float64(st.Released)/float64(st.RequestsOpened))
		}
		var outPts float64
		if maxOutput > 0 {
			outPts = 45.0 * (float64(workWeight(st)) / float64(maxOutput))
		}
		var relPts float64
		if st.RequestsOpened > 0 {
			relPts = 35.0 * st.ShipRate
		} else if st.DecisionsAnswered > 0 {
			relPts = 25.0
		}
		var actPts float64
		if maxActions > 0 {
			actPts = 20.0 * (float64(st.Actions) / float64(maxActions))
		}
		st.Score = max(0, min(100, int(math.Round(outPts+relPts+actPts))))
		if st.Score > maxScore {
			maxScore = st.Score
		}
		shippedVal := st.Released
		if shippedVal == 0 {
			shippedVal = st.TasksDelivered
		}
		if shippedVal > maxShipped {
			maxShipped = shippedVal
		}
		out = append(out, *st)
	}

	anyReleased := false
	for i := range out {
		if out[i].Released > 0 {
			anyReleased = true
			break
		}
	}
	for i := range out {
		if out[i].Score > 0 && out[i].Score == maxScore {
			out[i].Tags = append(out[i].Tags, "Most Effective")
		}
		if out[i].Actions > 0 && out[i].Actions == maxActions {
			out[i].Tags = append(out[i].Tags, "Most Active")
		}
		shippedVal := out[i].TasksDelivered
		if anyReleased {
			shippedVal = out[i].Released
		}
		if maxShipped > 0 && shippedVal == maxShipped {
			out[i].Tags = append(out[i].Tags, "Top Shipper")
		}
	}

	slices.SortFunc(out, func(a, b ContributorStat) int {
		return cmp.Or(
			cmp.Compare(b.Score, a.Score),
			cmp.Compare(b.Released, a.Released),
			cmp.Compare(b.Actions, a.Actions),
			cmp.Compare(a.Actor, b.Actor),
		)
	})
	return out
}

func AggregateMilestones(h record.Home, reqIDs []string) []MilestoneStat {
	type bucket struct {
		stat    MilestoneStat
		seenReq map[string]bool
	}
	bySprint := map[int]*bucket{}
	for _, id := range reqIDs {
		d, err := loadWith(h, id, noPricing)
		if err != nil || len(d.events) == 0 {
			continue
		}
		laneSprint := map[string]int{}
		for _, e := range d.events {
			if e.Type == orchestrator.EvTaskAdded && e.Lane != "" {
				if sp := detailInt(e.Detail, "sprint"); sp > 0 {
					laneSprint[e.Lane] = sp
				}
			}
		}
		for _, t := range d.tasks() {
			sp := laneSprint[t.Lane]
			b := bySprint[sp]
			if b == nil {
				name := "Backlog / General"
				if sp > 0 {
					name = fmt.Sprintf("Sprint %d", sp)
				}
				b = &bucket{
					stat:    MilestoneStat{Name: name, Sprint: sp, Requests: []string{}},
					seenReq: map[string]bool{},
				}
				bySprint[sp] = b
			}
			b.stat.TasksTotal++
			switch t.State {
			case StateOnTest, StateLive:
				b.stat.TasksDone++
			case StateStuck, StateHeldBack, StateUndone:
				b.stat.TasksBlocked++
			default:
				b.stat.TasksActive++
			}
			if !b.seenReq[id] {
				b.seenReq[id] = true
				b.stat.Requests = append(b.stat.Requests, id)
			}
		}
	}
	if len(bySprint) == 0 {
		return []MilestoneStat{}
	}
	out := make([]MilestoneStat, 0, len(bySprint))
	for _, b := range bySprint {
		slices.Sort(b.stat.Requests)
		out = append(out, b.stat)
	}
	slices.SortFunc(out, func(a, b MilestoneStat) int {
		if a.Sprint == b.Sprint {
			return cmp.Compare(a.Name, b.Name)
		}
		if a.Sprint == 0 {
			return 1
		}
		if b.Sprint == 0 {
			return -1
		}
		return cmp.Compare(a.Sprint, b.Sprint)
	})
	return out
}
