package ui_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const workedReq = "r-20261122-100000-abcd"

// worked is a confirmed request on bakery-blog with two lanes: one sent back once and ready to try, one waiting for the OK.
func (a *app) worked(t *testing.T, by string) {
	t.Helper()
	events, _ := a.home.Events(bakeryReq)
	repo, _ := events[1].Detail["repo"].(string)
	title := "# **Bakery** `blog`: " + strings.Repeat("a long title ", 20)
	if _, err := a.home.Create(workedReq, map[string]any{"title": title, "opened_by": "person:" + by}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProductBound, Detail: map[string]any{"repo": repo}},
		{Type: record.EvConfirmed},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment form"}},
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment storage"}},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.QC},
		{Lane: "t1", Type: orchestrator.EvSendBack, Step: orchestrator.Engineer, Detail: map[string]any{"from": "qc", "kind": "retry-token", "hash": "abcdef0123456789", "secret": "hunter2"}},
		{Lane: "t1", Type: record.EvEvidence, Detail: map[string]any{"name": "shot.png"}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t2", Type: orchestrator.EvParked, Detail: map[string]any{"rule": "data", "token": "s3cret"}},
	} {
		if _, err := a.home.Append(workedReq, ev); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	for _, r := range []record.RoleReport{
		{Role: "qc", Lane: "t1", Step: "qc", Verdict: record.Fail, Did: []string{"Ran 12 tests."}, Cost: record.Cost{Tokens: 1000, USD: 0.5, Seconds: 60},
			Findings: []record.Finding{{ID: "f1", Severity: record.Blocking, Message: "the form loses text\nmore"}}, NotDone: []string{"e2e"}},
		{Role: "code-review", Lane: "t2", Step: "code-review", Verdict: record.Pass, Did: []string{"Read it."}, Cost: record.Cost{Tokens: 500, USD: 0.25, Seconds: 30}},
	} {
		secs := time.Duration(r.Cost.Seconds) * time.Second
		r.Request, r.Started, r.Ended, r.Next = workedReq, now, now.Add(secs), "Merge"
		now = r.Ended
		if _, err := a.home.WriteReport(r); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTheProgressAndOverviewPagesCarryTheLaneGridSpendAndFindings(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	a.worked(t, "lan@example.com")

	prog := decode[requestPayload](t, a.get("/api/r/"+workedReq, op))
	if utf8.RuneCountInString(prog.Title) > 120 || strings.ContainsAny(prog.Title, "#*`") || !strings.HasPrefix(prog.Title, "Bakery blog: a long title") ||
		prog.Now == "" || prog.State != "building" || len(prog.Steps) != 11 || len(prog.Lanes) != 2 || len(prog.Lanes[0].Cells) != 11 {
		t.Fatalf("progress header and grid: %+v", prog)
	}
	cells := strings.Join(prog.Lanes[0].Cells, ",")
	if prog.Lanes[0].Lane != "t1" || !strings.HasPrefix(cells, ",,sent-back") || prog.Lanes[0].State != "Ready to try on the test site" {
		t.Errorf("lane t1: %+v", prog.Lanes[0])
	}
	if prog.Spend.Tokens != 1500 || prog.Spend.USD != 0.75 || prog.Spend.Seconds != 90 || prog.ExtraTries != 1 ||
		len(prog.OpenFindings) != 1 || prog.OpenFindings[0].Message != "the form loses text" || prog.OpenFindings[0].Lane != "t1" {
		t.Errorf("progress numbers: %+v", prog)
	}
	for _, e := range prog.Recent {
		if e.Type == record.EvEvidence {
			t.Error("recent activity lists an evidence event")
		}
	}
	if len(prog.Recent) != 12 || prog.Recent[9].Text != "Comment storage: waits for your OK." || prog.Recent[11].Type != "role-report" {
		t.Errorf("recent: %+v", prog.Recent)
	}
	reqMeta := decode[struct {
		Roles []struct {
			Role         string
			Runs, Tokens int
		}
		Models []struct {
			Runs, Tokens int
		}
	}](t, a.get("/api/r/"+workedReq, op))
	if len(reqMeta.Roles) != 2 || reqMeta.Roles[0].Role != "code-review" || reqMeta.Roles[1].Tokens != 1000 {
		t.Errorf("roles: %+v", reqMeta.Roles)
	}
	if len(reqMeta.Models) != 1 || reqMeta.Models[0].Runs != 2 || reqMeta.Models[0].Tokens != 1500 {
		t.Errorf("request models: %+v", reqMeta.Models)
	}

	ov := decode[struct {
		Title        string
		Lanes        []any
		Spend        struct{ Tokens int }
		Models       []struct {
			Runs, Tokens int
		}
		OpenFindings []any
		Recent       []any
		BugBash      *struct{}
		Release      struct {
			State   string
			Reasons []string
		}
		Decisions struct{ Total, Chosen int }
		Quality   struct {
			CatchRate *float64
			Found     int
			Questions int
		}
		Bound bool
	}](t, a.get("/api/r/"+workedReq+"/overview", op))
	if ov.Title != prog.Title || len(ov.Lanes) != 2 || ov.Spend.Tokens != 1500 || len(ov.Models) != 1 || ov.Models[0].Runs != 2 || ov.Models[0].Tokens != 1500 || len(ov.OpenFindings) != 1 || len(ov.Recent) == 0 || ov.BugBash != nil || !ov.Bound ||
		ov.Release.Reasons == nil || (ov.Release.State != "red" && ov.Release.State != "none") || ov.Quality.Found != 1 || ov.Quality.CatchRate == nil || *ov.Quality.CatchRate != 1 {
		t.Errorf("overview: %+v", ov)
	}
	if rec := a.get("/api/r/"+workedReq+"/events", op); rec.Code != http.StatusNotFound {
		t.Errorf("removed /api/r/{id}/events must return 404, got %d", rec.Code)
	}
}

func TestThePlainTraceSummarisesAndTheDetailedTraceHasTheSteps(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	a.worked(t, "lan@example.com")
	type trace struct {
		Lanes []struct {
			Lane  string
			Steps []struct {
				Role, Verdict string
				Findings      []any
				Did           string
				NotDone       []string
			}
			SentBack []struct {
				From, Kind string
				Count      int
			}
			OpenFindings []struct{ Message string }
			Cost         struct{ Tokens int }
		}
		Events []any
	}
	plain := decode[trace](t, a.get("/api/r/"+workedReq+"/trace", op))
	detailed := decode[trace](t, a.get("/api/r/"+workedReq+"/trace?view=detailed", op))
	if len(plain.Lanes) != 2 || plain.Events == nil || len(plain.Events) != 0 || len(plain.Lanes[0].Steps) != 1 || plain.Lanes[0].Steps[0].Verdict != "fail" ||
		len(plain.Lanes[0].Steps[0].Findings) != 0 || plain.Lanes[0].Steps[0].Did != "" || plain.Lanes[0].Steps[0].NotDone == nil ||
		len(plain.Lanes[0].SentBack) != 1 || plain.Lanes[0].SentBack[0].Count != 1 || plain.Lanes[0].Cost.Tokens != 1000 {
		t.Errorf("plain trace: %+v", plain)
	}
	step := detailed.Lanes[0].Steps[0]
	if len(detailed.Events) == 0 || len(step.Findings) != 1 || step.Did != "Ran 12 tests." || len(step.NotDone) != 1 || len(detailed.Lanes[0].OpenFindings) != 1 {
		t.Errorf("detailed trace: %+v", detailed)
	}
	if one := decode[trace](t, a.get("/api/r/"+workedReq+"/trace?view=detailed&lane=t2", op)); len(one.Lanes) != 1 || one.Lanes[0].Lane != "t2" {
		t.Errorf("one lane: %+v", one.Lanes)
	}
}

func TestTheSettingsPageStatesWhatTheViewerMayDo(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "viewer")
	a.worked(t, "lan@example.com")
	type settings struct {
		Opener, Repo                           string
		Created                                int64
		Bound                                  bool
		Testers                                []string
		CanBuild, CanPreview, CanInviteTesters bool
		Title, State                           string
	}
	mine := decode[settings](t, a.get("/api/r/"+workedReq+"/settings", op))
	if mine.Opener != "lan@example.com" || mine.Repo == "" || mine.Created == 0 || !mine.Bound || mine.Testers == nil || !mine.CanBuild || !mine.CanPreview || !mine.CanInviteTesters || mine.State == "" {
		t.Errorf("the acceptor's settings: %+v", mine)
	}
	theirs := decode[settings](t, a.get("/api/r/"+workedReq+"/settings", viewer))
	if theirs.CanBuild || theirs.CanInviteTesters || !theirs.CanPreview {
		t.Errorf("a Viewer's settings: %+v", theirs)
	}
}

func TestTheHomePageCarriesProgressAndProductStats(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "viewer")
	a.worked(t, "lan@example.com")
	type home struct {
		Requests []struct {
			ID, Title, State      string
			TasksDone, TasksTotal int
			Updated               int64
		}
		ProductStats []struct {
			Name             string
			Requests, Active int
			Level            string
		}
	}
	h := decode[home](t, a.get("/api/home", op))
	var row struct {
		ID, Title, State      string
		TasksDone, TasksTotal int
		Updated               int64
	}
	for _, r := range h.Requests {
		if r.ID == workedReq {
			row = r
		}
	}
	if row.TasksTotal != 2 || row.TasksDone != 1 || row.State != "building" || row.Updated == 0 || strings.ContainsAny(row.Title, "#*`") {
		t.Errorf("request row: %+v", row)
	}
	if len(h.ProductStats) != 2 || h.ProductStats[0].Name != "bakery-blog" || h.ProductStats[0].Requests != 2 || h.ProductStats[0].Active != 2 || h.ProductStats[0].Level != "operator" {
		t.Errorf("operator's product stats: %+v", h.ProductStats)
	}
	mine := decode[home](t, a.get("/api/home", viewer))
	if len(mine.ProductStats) != 1 || mine.ProductStats[0].Level != "viewer" || mine.ProductStats[0].Requests != 2 {
		t.Errorf("a Viewer's product stats: %+v", mine.ProductStats)
	}
}

func TestTheProductPageSumsWhatItsRequestsCostForWhoeverMaySeeThem(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "viewer")
	outsider := a.member(op, "florist@example.com", "florist", "editor")
	a.worked(t, "lan@example.com")
	type product struct {
		Product  string
		Requests []struct {
			ID, Title string
			Tokens    int
			Lanes     int
		}
		Elapsed, Waiting float64
		Spend            struct {
			Tokens  int
			USD     float64
			Seconds float64
		}
		Unreadable int
	}
	for who, viewerOf := range map[string]string{"operator": op, "viewer": viewer} {
		p := decode[product](t, a.get("/api/p/bakery-blog", viewerOf))
		if p.Product != "bakery-blog" || len(p.Requests) != 2 || p.Spend.Tokens != 1500 || p.Spend.USD != 0.75 || p.Spend.Seconds != 90 || p.Unreadable != 0 {
			t.Errorf("%s's product page: %+v", who, p)
		}
		if p.Waiting != max(p.Elapsed-p.Spend.Seconds, 0) {
			t.Errorf("%s: waiting %v is not the elapsed %v less the working time %v", who, p.Waiting, p.Elapsed, p.Spend.Seconds)
		}
		for _, r := range p.Requests {
			if r.ID == workedReq && (r.Tokens != 1500 || r.Lanes != 2 || strings.ContainsAny(r.Title, "#*`")) {
				t.Errorf("%s: the worked request's line %+v", who, r)
			}
		}
	}
	if rec := a.get("/api/p/bakery-blog", outsider); rec.Code != http.StatusNotFound {
		t.Errorf("someone with no grant on the product: %d", rec.Code)
	}
}
