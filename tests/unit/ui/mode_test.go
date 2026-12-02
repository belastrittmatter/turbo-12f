package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

type modePayload struct {
	Mode, By  string
	CanChange bool
	Modes     []struct{ ID, Label, Description string }
}

type approvalItem struct {
	ID, Request, Command string
	CanDecide            bool
	Decision             *struct{ Decision, By, Reason string }
}

type approvalsPayload struct {
	Pending, Recent []approvalItem
}

func ids(items []approvalItem) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func TestOnlyAnOperatorSwitchesTheFactoryModeAndNewJobsRunUnderIt(t *testing.T) {
	t.Setenv("T12_AUTONOMY", "auto")
	a := newApp(t)
	dir := t.TempDir()
	a.calls = filepath.Join(dir, "calls")
	fake := filepath.Join(dir, "t12")
	script := "#!/bin/sh\nenv | grep -c '^T12_AUTONOMY=' >> '" + a.calls + ".count'\nprintf '%s\\n' \"$T12_AUTONOMY\" >> '" + a.calls + ".env'\nfor a in \"$@\"; do printf '%s|' \"$a\"; done >> '" + a.calls + "'\necho >> '" + a.calls + "'\n"
	if err := exefile.Write(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	a.srv = (&ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: fake}).Handler()
	op := a.operator()
	ed := a.member(op, "ed@example.com", "bakery-blog", "developer")

	got := decode[modePayload](t, a.get("/api/mode", ed))
	if got.Mode != "default" || got.CanChange || len(got.Modes) != 4 || got.Modes[0].Label != "Request Review" || got.Modes[0].Description != "Every command requires approval" {
		t.Fatalf("an Editor's view before a choice: %+v", got)
	}
	if !decode[modePayload](t, a.get("/api/mode", op)).CanChange {
		t.Error("the Operator is not offered the switch")
	}
	if rec := a.post("/api/mode", url.Values{"mode": {"review"}}, ed); rec.Code != http.StatusForbidden {
		t.Fatalf("an Editor switched the mode: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/mode", url.Values{"mode": {"yolo"}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("an unknown mode: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/requests", url.Values{"text": {"A to-do app"}, "project": {"bakery-blog"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	a.callsAfter(1, op, "/api/home")
	if rec := a.post("/api/mode", url.Values{"mode": {"review"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("the Operator's switch: %d %s", rec.Code, rec.Body.String())
	}
	if got := decode[modePayload](t, a.get("/api/mode", ed)); got.Mode != "review" || got.By != "lan@example.com" {
		t.Fatalf("after the switch: %+v", got)
	}
	if rec := a.post("/api/requests", url.Values{"text": {"A shop"}, "project": {"bakery-blog"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	a.callsAfter(2, op, "/api/home")
	env, err := os.ReadFile(a.calls + ".env")
	if err != nil || string(env) != "auto\nreview\n" {
		t.Fatalf("jobs ran with T12_AUTONOMY %q (%v), want the inherited auto before a choice and review after", env, err)
	}
	if count, err := os.ReadFile(a.calls + ".count"); err != nil || string(count) != "1\n1\n" {
		t.Errorf("T12_AUTONOMY set %q times per job (%v), want once", count, err)
	}
}

func TestACommandWaitsForItsRequestsAcceptorOrAnOperator(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	ed := a.member(op, "ed@example.com", "bakery-blog", "developer")
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "client")
	florist := a.member(op, "fl@example.com", "florist", "developer")
	const req = "r-20261122-100000-abab"
	a.openedOnBakery(t, req, "ed@example.com")
	askFor := func(request, command string) string {
		id, err := approvals.Ask(a.home, approvals.Approval{Request: request, Lane: "api", Role: "engineer", Harness: "omp", Command: command, Cwd: "/w"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	bakery, other, drive := askFor(req, "npm run build"), askFor(floristReq, "make"), askFor("", "ls")

	page := decode[approvalsPayload](t, a.get("/api/approvals", viewer))
	if strings.Join(ids(page.Pending), ",") != bakery || page.Pending[0].CanDecide || page.Pending[0].Command != "npm run build" {
		t.Fatalf("a Viewer of bakery-blog sees %+v, want only the bakery command, not decidable", page.Pending)
	}
	if page := decode[approvalsPayload](t, a.get("/api/approvals", ed)); len(page.Pending) != 1 || !page.Pending[0].CanDecide {
		t.Fatalf("the acceptor sees %+v, want the bakery command, decidable", page.Pending)
	}
	if page := decode[approvalsPayload](t, a.get("/api/approvals", florist)); strings.Join(ids(page.Pending), ",") != other || !page.Pending[0].CanDecide {
		t.Fatalf("florist Editor sees %+v, want decidable florist command", page.Pending)
	}
	page = decode[approvalsPayload](t, a.get("/api/approvals", op))
	if strings.Join(ids(page.Pending), ",") != strings.Join([]string{bakery, other, drive}, ",") {
		t.Fatalf("the Operator sees %v, want every command, oldest first", ids(page.Pending))
	}
	for _, it := range page.Pending {
		if !it.CanDecide {
			t.Errorf("the Operator cannot decide %s", it.ID)
		}
	}

	for name, c := range map[string]struct {
		session, id, decision string
		want                  int
	}{
		"a Viewer":                     {viewer, bakery, "allow", http.StatusForbidden},
		"an Editor of another project": {florist, bakery, "allow", http.StatusNotFound},
		"no decision":                  {ed, bakery, "maybe", http.StatusBadRequest},
		"an unknown command":           {op, "1-abcdef", "allow", http.StatusNotFound},
	} {
		if rec := a.post("/api/approvals/"+c.id, url.Values{"decision": {c.decision}}, c.session); rec.Code != c.want {
			t.Errorf("%s: %d %s, want %d", name, rec.Code, rec.Body.String(), c.want)
		}
	}
	if rec := a.post("/api/approvals/"+bakery, url.Values{"decision": {"deny"}, "reason": {" use the script "}}, ed); rec.Code != http.StatusOK {
		t.Fatalf("the acceptor's denial: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/approvals/"+bakery, url.Values{"decision": {"allow"}}, op); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "denied by ed@example.com") {
		t.Fatalf("a second decision: %d %s, want a conflict naming the first", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/approvals/"+drive, url.Values{"decision": {"allow"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("the Operator's approval of a command outside any request: %d %s", rec.Code, rec.Body.String())
	}
	page = decode[approvalsPayload](t, a.get("/api/approvals", viewer))
	if len(page.Pending) != 0 || len(page.Recent) != 1 || page.Recent[0].Decision == nil ||
		page.Recent[0].Decision.Decision != "deny" || page.Recent[0].Decision.By != "ed@example.com" || page.Recent[0].Decision.Reason != "use the script" {
		t.Fatalf("after the denial a Viewer sees %+v", page)
	}
}

func TestACommandWhoseSessionEndedIsNotShownAndCannotBeApproved(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	ended := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	id, err := approvals.Ask(a.home, approvals.Approval{Lane: "api", Role: "engineer", Harness: "omp", Command: "make", Cwd: "/w", ExpiresAt: ended})
	if err != nil {
		t.Fatal(err)
	}
	if page := decode[approvalsPayload](t, a.get("/api/approvals", op)); len(page.Pending) != 0 {
		t.Fatalf("the Operator sees %v, want no command from an ended session", ids(page.Pending))
	}
	rec := a.post("/api/approvals/"+id, url.Values{"decision": {"allow"}}, op)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "the session that asked has ended") {
		t.Fatalf("approving a command from an ended session: %d %s, want 409 saying the session ended", rec.Code, rec.Body.String())
	}
}
