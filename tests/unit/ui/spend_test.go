package ui_test

import (
	"context"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type spendView struct {
	Spend struct {
		Tokens int64   `json:"tokens"`
		USD    float64 `json:"usd"`
	} `json:"spend"`
	CostSource string `json:"costSource"`
}

type projectSpendView struct {
	Spend struct {
		USD float64 `json:"usd"`
	} `json:"spend"`
	CostNotReported int `json:"costNotReported"`
	Requests        []struct {
		ID  string  `json:"id"`
		USD float64 `json:"usd"`
	} `json:"requests"`
}

type overviewSpendView struct {
	Roles []struct {
		USD float64 `json:"usd"`
	} `json:"roles"`
	Models []struct {
		USD float64 `json:"usd"`
	} `json:"models"`
}

type scorecardSpendView struct {
	USD      float64 `json:"usd"`
	Projects []struct {
		Project string  `json:"project"`
		USD     float64 `json:"usd"`
	} `json:"projects"`
	Models []struct {
		Model string  `json:"model"`
		USD   float64 `json:"usd"`
	} `json:"models"`
}

type teamSpendView struct {
	Spend struct {
		USD float64 `json:"usd"`
	} `json:"spend"`
	Projects []struct {
		Name  string `json:"name"`
		Spend struct {
			USD float64 `json:"usd"`
		} `json:"spend"`
	} `json:"projects"`
}

// Every cost figure is the priced total of the recorded agent spans, the same number as the agent timeline.
// Role reports carry no cost for harnesses that do not report it, so they must not be what the pages show. The
// timeline, the overview, the project page and its row, the scorecard and the team page all show one figure.
func TestOverviewAndProjectShowThePricedSpanTotal(t *testing.T) { // not parallel: it owns the default recorder
	a := newApp(t)
	rec := metrics.New(a.home.DB, metrics.Options{Warn: func(msg string, n int64) { t.Logf("%s (%d)", msg, n) }})
	metrics.SetDefault(rec)
	t.Cleanup(func() {
		metrics.SetDefault(nil)
		rec.Close(10 * time.Second)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	t0 := time.Now().Add(-30 * time.Minute).Truncate(time.Second)
	outcome := omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 3,
		Usage: []omprpc.ModelUsage{{Model: "anthropic/claude-sonnet-5-5", Input: 1_000_000, Output: 100_000}}}
	for i, id := range []string{"engineer-1", "engineer-2"} {
		from := t0.Add(time.Duration(i) * 10 * time.Minute)
		if err := a.home.SessionDone(bakeryReq, "t1", "engineer", "engineer", omprpc.SessionOf(id, "omp", "anthropic/claude-sonnet-5-5", from, from.Add(5*time.Minute), outcome)); err != nil {
			t.Fatal(err)
		}
	}
	if err := rec.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	op := a.operator()
	rr := a.get("/api/c/"+bakeryReq+"/timeline", op)
	if rr.Code != http.StatusOK {
		t.Fatalf("timeline = %d %s", rr.Code, rr.Body)
	}
	priced := decodeJSON[metrics.TimelinePage](t, rr.Body.Bytes()).Totals.CostUSD
	if priced <= 0 {
		t.Fatalf("the spans were not priced: %v", priced)
	}

	rr = a.get("/api/c/"+bakeryReq+"/overview", op)
	if rr.Code != http.StatusOK {
		t.Fatalf("overview = %d %s", rr.Code, rr.Body)
	}
	ov := decodeJSON[spendView](t, rr.Body.Bytes())
	if ov.CostSource != "priced" || math.Abs(ov.Spend.USD-priced) > 1e-9 {
		t.Fatalf("overview shows %+v, the timeline prices %v", ov, priced)
	}

	rr = a.get("/api/c/"+floristReq+"/overview", op)
	if rr.Code != http.StatusOK {
		t.Fatalf("florist overview = %d %s", rr.Code, rr.Body)
	}
	if other := decodeJSON[spendView](t, rr.Body.Bytes()); other.CostSource == "priced" {
		t.Fatalf("a conversation with no spans claims a priced cost: %+v", other)
	}

	rr = a.get("/api/p/bakery-blog", op)
	if rr.Code != http.StatusOK {
		t.Fatalf("project = %d %s", rr.Code, rr.Body)
	}
	pr := decodeJSON[projectSpendView](t, rr.Body.Bytes())
	var row float64
	for _, r := range pr.Requests {
		if r.ID == bakeryReq {
			row = r.USD
		}
	}
	if math.Abs(row-priced) > 1e-9 {
		t.Fatalf("the project row for %s shows %v, the timeline prices %v", bakeryReq, row, priced)
	}
	if pr.Spend.USD < priced-1e-9 {
		t.Fatalf("the project total %v is below that conversation's priced %v", pr.Spend.USD, priced)
	}

	same := func(where string, got float64) {
		t.Helper()
		if math.Abs(got-priced) > 1e-9 {
			t.Fatalf("%s shows %v, the timeline prices %v", where, got, priced)
		}
	}

	ovr := decodeJSON[overviewSpendView](t, a.get("/api/c/"+bakeryReq+"/overview", op).Body.Bytes())
	var roles, models float64
	for _, r := range ovr.Roles {
		roles += r.USD
	}
	for _, m := range ovr.Models {
		models += m.USD
	}
	same("the overview's role rows", roles)
	same("the overview's model rows", models)

	events, err := a.home.Events(bakeryReq)
	if err != nil {
		t.Fatal(err)
	}
	repoDir, _ := events[1].Detail["repo"].(string)
	if err := a.home.RegisterProject(record.ConnectedProject{Name: "bakery-blog", RepoDir: repoDir, Repository: "acme/bakery", DefaultBranch: "main", StagingBranch: "staging"}); err != nil {
		t.Fatal(err)
	}
	accounts := access.Open(a.home.DB)
	st, err := accounts.Read()
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range st.Users {
		if u.Operator {
			if _, err := accounts.CreateTeam(u, "core-team", "Core Team", "Main web apps"); err != nil {
				t.Fatal(err)
			}
			if err := accounts.AssignProjectToTeam(u, "bakery-blog", "core-team"); err != nil {
				t.Fatal(err)
			}
			break
		}
	}

	rr = a.get("/api/scorecard", op)
	if rr.Code != http.StatusOK {
		t.Fatalf("scorecard = %d %s", rr.Code, rr.Body)
	}
	sc := decodeJSON[scorecardSpendView](t, rr.Body.Bytes())
	found := false
	for _, p := range sc.Projects {
		if p.Project == "bakery-blog" {
			found = true
			same("the scorecard's project row", p.USD)
		}
	}
	if !found {
		t.Fatalf("the scorecard has no bakery-blog row: %+v", sc.Projects)
	}
	var modelUSD float64
	for _, m := range sc.Models {
		modelUSD += m.USD
	}
	if math.Abs(modelUSD-sc.USD) > 1e-9 {
		t.Fatalf("the scorecard's model rows add up to %v, its total is %v", modelUSD, sc.USD)
	}

	rr = a.get("/api/p/bakery-blog/usage", op)
	if rr.Code != http.StatusOK {
		t.Fatalf("usage = %d %s", rr.Code, rr.Body)
	}
	same("the project usage page", decodeJSON[scorecardSpendView](t, rr.Body.Bytes()).USD)

	rr = a.get("/api/t/core-team", op)
	if rr.Code != http.StatusOK {
		t.Fatalf("team = %d %s", rr.Code, rr.Body)
	}
	tm := decodeJSON[teamSpendView](t, rr.Body.Bytes())
	same("the team's total", tm.Spend.USD)
	if len(tm.Projects) != 1 {
		t.Fatalf("team projects %+v", tm.Projects)
	}
	same("the team's project row", tm.Projects[0].Spend.USD)
}
