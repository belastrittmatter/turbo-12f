package ui_test

import (
	"net/http"
	"net/url"
	"os/exec"
	"path"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
)

type releasePayload struct {
	Access    struct{ Editor, Acceptor bool }
	Busy      bool
	Failed    string
	Delivered string
	NotYet    string
	GateInfo  *struct {
		Green      bool
		Tree       string
		Reasons    []string
		Requests   []struct{ Request, Standing string }
		Checks     []struct{ Name, Verdict string }
		Production string
	}
	NeedsOk []taskPayload
	Pairs   []struct {
		What, Before, After string
		Predicted           bool
		Screen              string
		Width, Height       int
	}
	Standing                        string
	InRelease                       bool
	CanSignOff, CanHold, CanRelease bool
}

func TestTheAcceptorSignsOffApprovesAndReleasesFromTheReleaseTab(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "client")

	events, _ := a.home.Events(bakeryReq)
	var repo string
	for _, e := range events {
		if e.Type == record.EvProjectBound {
			repo, _ = e.Detail["repo"].(string)
		}
	}
	const req = "r-20261122-100000-cccc"
	if _, err := a.home.Create(req, map[string]any{"title": "Comments", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	if page := decode[releasePayload](t, a.get("/api/r/"+req+"/release", op)); page.NotYet == "" || page.GateInfo != nil || page.NeedsOk == nil || page.Pairs == nil {
		t.Fatalf("a request with nothing to release: %+v", page)
	}
	for _, ev := range []record.Event{
		{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment form"}},
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Comment storage"}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
		{Lane: "t2", Type: orchestrator.EvParked, Detail: map[string]any{"rule": "data"}},
	} {
		if _, err := a.home.Append(req, ev); err != nil {
			t.Fatal(err)
		}
	}
	before, err := a.home.Evidence(req, "t1", "ui-check", "home-before.png", []byte("\x89PNG before"))
	if err != nil {
		t.Fatal(err)
	}
	after, _ := a.home.Evidence(req, "t1", "ui-check", "home-after.png", []byte("\x89PNG after"))
	if _, err := a.home.WriteReport(record.RoleReport{Request: req, Lane: "t1", Role: "ui-check", Step: "ui-check", Verdict: record.Pass,
		Did: []string{"compared"}, Next: "merge", Findings: []record.Finding{{ID: "ui-1", Severity: record.Note, Rule: "ui-predicted",
			Message: "home at 375x812 changed, as the plan predicted: before " + before.Path + ", after " + after.Path}}}); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "rev-parse", "staging^{tree}")
	cmd.Dir = repo
	tree, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	ledger := release.LedgerOf(a.home, "bakery-blog")
	if err := ledger.SaveChecks(release.Checks{Tree: strings.TrimSpace(string(tree)), Checks: []release.Check{{Name: "full E2E and the build", Verdict: "pass"}}}); err != nil {
		t.Fatal(err)
	}

	page := decode[releasePayload](t, a.get("/api/r/"+req+"/release", op))
	if page.NotYet != "" || page.GateInfo == nil || len(page.GateInfo.Requests) != 0 || len(page.GateInfo.Checks) != 1 || page.GateInfo.Checks[0].Name != "full E2E and the build" ||
		page.Pairs[0].Screen != "home" || page.Pairs[0].Width != 375 || page.Pairs[0].Height != 812 ||
		len(page.NeedsOk) != 1 || page.NeedsOk[0].Title != "Comment storage" || page.NeedsOk[0].Lane != "t2" ||
		len(page.Pairs) != 1 || page.Pairs[0].Before != path.Base(before.Path) || page.Pairs[0].After != path.Base(after.Path) || !page.Pairs[0].Predicted ||
		page.InRelease || page.CanSignOff || page.CanHold || page.CanRelease {
		t.Fatalf("the acceptor's Release tab (a part still waits for its OK, so nothing is signed off yet): %+v", page)
	}
	home := decode[homePayload](t, a.get("/api/home", op))
	var whats []string
	for _, it := range home.Inbox {
		whats = append(whats, it.What)
	}
	if !strings.Contains(strings.Join(whats, "\n"), "Comment storage") || strings.Contains(strings.Join(whats, "\n"), "try it, then sign off") {
		t.Fatalf("the acceptor's inbox: %+v", home.Inbox)
	}
	if home := decode[homePayload](t, a.get("/api/home", viewer)); home.Inbox == nil || len(home.Inbox) != 0 {
		t.Errorf("a Viewer's inbox lists another person's approvals: %+v", home.Inbox)
	}
	if rec := a.get("/api/r/"+req+"/evidence/"+path.Base(after.Path), viewer); rec.Code != http.StatusOK || rec.Body.String() != "\x89PNG after" {
		t.Fatalf("a team member's screen shot: %d", rec.Code)
	}
	for _, bad := range []string{"..%2Fevents.jsonl", "events.jsonl", path.Base(after.Path) + ".txt"} {
		if rec := a.get("/api/r/"+req+"/evidence/"+bad, op); rec.Code != http.StatusNotFound {
			t.Errorf("evidence %q: %d", bad, rec.Code)
		}
	}
	if vp := decode[releasePayload](t, a.get("/api/r/"+req+"/release", viewer)); vp.CanSignOff || vp.CanHold || vp.CanRelease || vp.Access.Acceptor {
		t.Errorf("a Viewer is offered the release steps: %+v", vp)
	}
	if rec := a.post("/api/r/"+req+"/signoff", nil, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("a Viewer signed off: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/hold", url.Values{"why": {" "}}, op); rec.Code != http.StatusConflict {
		t.Errorf("a hold without a reason: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/merge", nil, op); rec.Code != http.StatusConflict {
		t.Errorf("Release on a red gate: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/approve", url.Values{"lane": {"../x"}}, op); rec.Code != http.StatusBadRequest {
		t.Errorf("an OK for a lane that does not exist: %d", rec.Code)
	}

	a.post("/api/r/"+req+"/approve", url.Values{"lane": {"t2"}}, op)
	a.callsAfter(1, op, "/api/r/"+req+"/release")
	if _, err := a.home.Append(req, record.Event{Lane: "t2", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}}); err != nil {
		t.Fatal(err)
	}
	if page := decode[releasePayload](t, a.get("/api/r/"+req+"/release", op)); !page.InRelease || !page.CanSignOff || !page.CanHold || page.CanRelease || page.GateInfo == nil || page.GateInfo.Green ||
		!strings.Contains(strings.Join(page.GateInfo.Reasons, "\n"), "is not signed off") || len(page.GateInfo.Requests) != 1 || page.GateInfo.Requests[0].Request != req {
		t.Fatalf("once every part is merged the acceptor may sign off: %+v", page)
	}
	if !strings.Contains(inboxWhats(t, a, op), "try it, then sign off") {
		t.Fatal("the acceptor's inbox does not ask for the sign-off once every part is merged")
	}
	a.post("/api/r/"+req+"/signoff", nil, op)
	a.callsAfter(2, op, "/api/r/"+req+"/release")
	if err := ledger.SignOff(release.SignOff{Request: req, Tree: strings.TrimSpace(string(tree)), By: "lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	if page := decode[releasePayload](t, a.get("/api/r/"+req+"/release", op)); page.GateInfo == nil || !page.GateInfo.Green || !page.CanRelease || page.CanSignOff {
		t.Fatalf("after the sign-off: %+v", page)
	}
	for _, it := range decode[homePayload](t, a.get("/api/home", op)).Inbox {
		if strings.Contains(it.What, "try it, then sign off") {
			t.Error("the inbox still asks for a sign-off that was given")
		}
	}
	a.post("/api/r/"+req+"/merge", nil, op)
	calls := a.callsAfter(3, op, "/api/r/"+req+"/release")
	at := "|--home|" + a.home.Dir + "|--request|" + req + "|"
	want := []string{"approve" + at + "--lane|t2|--by|lan@example.com|", "release|signoff" + at + "--by|lan@example.com|", "release|merge" + at + "--by|lan@example.com|"}
	if strings.Join(calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("actions handed to t12:\n%s\nwant:\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
}

func inboxWhats(t *testing.T, a *app, session string) string {
	t.Helper()
	var whats []string
	for _, it := range decode[homePayload](t, a.get("/api/home", session)).Inbox {
		whats = append(whats, it.What)
	}
	return strings.Join(whats, "\n")
}
