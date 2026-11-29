package approvals_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func ask(t *testing.T, h record.Home, command string) string {
	t.Helper()
	id, err := approvals.Ask(h, approvals.Approval{Request: "r-20261124-100000-aaaa", Lane: "api", Role: "engineer", Harness: "omp", Command: command, Cwd: "/w"})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// insertAsk puts an ask in the table as an older process would have left it; decision "" leaves it open.
func insertAsk(t *testing.T, h record.Home, id string, asked time.Time, doc, decision string) {
	t.Helper()
	var err error
	if decision == "" {
		_, err = h.DB.Exec(context.Background(), `INSERT INTO approvals (id, doc, asked_at) VALUES ($1, $2::jsonb, $3)`, id, doc, asked.UTC())
	} else {
		_, err = h.DB.Exec(context.Background(), `INSERT INTO approvals (id, state, doc, decision, asked_at, decided_at) VALUES ($1, 'deny', $2::jsonb, $3::jsonb, $4, $4)`,
			id, doc, decision, asked.UTC())
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheModeIsDefaultUntilTheOperatorChoosesOne(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	m, err := approvals.ReadMode(h)
	if err != nil || m.Mode != approvals.Default || m.Chosen() {
		t.Fatalf("no mode setting: %+v (%v), want default and not chosen", m, err)
	}
	if err := approvals.WriteMode(h, approvals.Review, "op@example.com"); err != nil {
		t.Fatal(err)
	}
	m, err = approvals.ReadMode(h)
	if err != nil || m.Mode != approvals.Review || m.By != "op@example.com" || !m.Chosen() {
		t.Fatalf("after choosing review: %+v (%v)", m, err)
	}
	if err := approvals.WriteMode(h, "yolo", "op@example.com"); err == nil {
		t.Fatal("an unknown mode was written")
	}
	if _, err := h.DB.PutDoc(context.Background(), approvals.ModeKind, "", map[string]any{"mode": "yolo"}, db.Any); err != nil {
		t.Fatal(err)
	}
	if _, err := approvals.ReadMode(h); err == nil || !strings.Contains(err.Error(), "choose the mode again") {
		t.Fatalf("a mode setting naming no mode: %v, want a refusal", err)
	}
}

func TestEveryModeHasTheLabelAndDescriptionThePersonChose(t *testing.T) {
	t.Parallel()
	want := map[approvals.Mode][2]string{
		approvals.Review:  {"Request Review", "Every command requires approval"},
		approvals.Default: {"Default", "Ask before sensitive operations"},
		approvals.Auto:    {"Auto", "Automatically decide if commands run"},
		approvals.Turbo:   {"Turbo", "Run all commands without restrictions (the data-loss stop stays)"},
	}
	if len(approvals.Modes) != len(want) {
		t.Fatalf("%d modes, want %d", len(approvals.Modes), len(want))
	}
	for _, m := range approvals.Modes {
		if w := want[m.ID]; m.Label != w[0] || m.Description != w[1] {
			t.Errorf("%s: %q / %q, want %q / %q", m.ID, m.Label, m.Description, w[0], w[1])
		}
		if got, ok := approvals.ParseMode(string(m.ID)); !ok || got != m.ID {
			t.Errorf("ParseMode(%q) = %q, %v", m.ID, got, ok)
		}
	}
}

func TestAnAskIsARowWithItsTimeInTheIdUntilItIsDecided(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	id := ask(t, h, "npm run build")
	if prefix, suffix, ok := strings.Cut(id, "-"); !ok || len(suffix) != 6 || prefix == "" {
		t.Fatalf("id %q, want <unix-nanos>-<6 hex>", id)
	} else if n, err := strconv.ParseInt(prefix, 10, 64); err != nil || time.Since(time.Unix(0, n)) > time.Minute {
		t.Fatalf("id %q does not start with the time it was asked", id)
	}
	a, err := approvals.Get(h, id)
	if err != nil || a.Command != "npm run build" || a.Request != "r-20261124-100000-aaaa" || a.AskedAt == "" || a.Decision != nil {
		t.Fatalf("Get: %+v (%v)", a, err)
	}
	row, err := h.DB.QueryRow(context.Background(), `SELECT request_id, lane, role, state FROM approvals WHERE id = $1`, id)
	if err != nil {
		t.Fatal(err)
	}
	var req, lane, role, state string
	if err := row.Scan(&req, &lane, &role, &state); err != nil || req != "r-20261124-100000-aaaa" || lane != "api" || role != "engineer" || state != "asked" {
		t.Fatalf("row %q %q %q %q (%v)", req, lane, role, state, err)
	}
	if _, err := approvals.Get(h, "../../access/mode"); !errors.Is(err, approvals.ErrUnknown) {
		t.Errorf("a path as id: %v, want ErrUnknown", err)
	}
}

func TestPendingExcludesDecidedAsksAndADecisionIsFinal(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	first, second := ask(t, h, "make"), ask(t, h, "make install")
	pending, err := approvals.Pending(h)
	if err != nil || len(pending) != 2 || pending[0].ID != first || pending[1].ID != second {
		t.Fatalf("pending %+v (%v), want both, oldest first", pending, err)
	}
	if err := approvals.Decide(h, first, approvals.Decision{Decision: approvals.Allow, By: "op@example.com"}); err != nil {
		t.Fatal(err)
	}
	pending, err = approvals.Pending(h)
	if err != nil || len(pending) != 1 || pending[0].ID != second {
		t.Fatalf("after deciding the first: %+v (%v)", pending, err)
	}
	err = approvals.Decide(h, first, approvals.Decision{Decision: approvals.Deny, By: "observer", Observer: true})
	if !errors.Is(err, approvals.ErrDecided) || !strings.Contains(err.Error(), "allowed by op@example.com") {
		t.Fatalf("a second decision: %v, want ErrDecided naming the first", err)
	}
	a, err := approvals.Get(h, first)
	if err != nil || a.Decision == nil || a.Decision.Decision != approvals.Allow || a.Decision.Observer || a.Decision.At == "" {
		t.Fatalf("the first decision changed: %+v (%v)", a.Decision, err)
	}
	if err := approvals.Decide(h, second, approvals.Decision{Decision: "maybe"}); err == nil {
		t.Error("a decision that is neither allow nor deny was recorded")
	}
	if err := approvals.Decide(h, "1-abcdef", approvals.Decision{Decision: approvals.Allow}); !errors.Is(err, approvals.ErrUnknown) {
		t.Errorf("deciding an unknown ask: %v, want ErrUnknown", err)
	}
}

func TestTwoDecisionsAtOnceLeaveExactlyOne(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	id := ask(t, h, "make")
	results := make(chan error, 2)
	for _, v := range []approvals.Verdict{approvals.Allow, approvals.Deny} {
		go func() { results <- approvals.Decide(h, id, approvals.Decision{Decision: v, By: "someone"}) }()
	}
	var won, lost int
	for range 2 {
		switch err := <-results; {
		case err == nil:
			won++
		case errors.Is(err, approvals.ErrDecided):
			lost++
		default:
			t.Fatal(err)
		}
	}
	if won != 1 || lost != 1 {
		t.Fatalf("%d decisions won and %d were refused, want exactly one of each", won, lost)
	}
}

func TestRecentListsDecisionsNewestFirst(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	older, newer, open := ask(t, h, "a"), ask(t, h, "b"), ask(t, h, "c")
	for id, at := range map[string]string{older: "2026-11-24T10:00:00Z", newer: "2026-11-24T11:00:00Z"} {
		if err := approvals.Decide(h, id, approvals.Decision{Decision: approvals.Deny, By: "op@example.com", Reason: "no", At: at}); err != nil {
			t.Fatal(err)
		}
	}
	recent, err := approvals.Recent(h, 20, nil)
	if err != nil || len(recent) != 2 || recent[0].ID != newer || recent[1].ID != older || recent[0].Decision.Reason != "no" {
		t.Fatalf("recent %+v (%v), want the two decided, newest first", recent, err)
	}
	if one, err := approvals.Recent(h, 1, nil); err != nil || len(one) != 1 || one[0].ID != newer {
		t.Fatalf("Recent(1) = %+v (%v)", one, err)
	}
	if pending, err := approvals.Pending(h); err != nil || len(pending) != 1 || pending[0].ID != open {
		t.Fatalf("pending %+v (%v)", pending, err)
	}
	if mine, err := approvals.Recent(h, 20, func(a approvals.Approval) (bool, error) { return a.ID == older, nil }); err != nil ||
		len(mine) != 1 || mine[0].ID != older {
		t.Fatalf("Recent kept only the older: %+v (%v)", mine, err)
	}
}

func TestAnAskOlderThanTheWaitIsNoLongerPending(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	asked := time.Now().Add(-approvals.WaitTimeout - time.Minute)
	stale := strconv.FormatInt(asked.UnixNano(), 10) + "-abcdef"
	insertAsk(t, h, stale, asked, `{"id":"`+stale+`","command":"ls"}`, "")
	fresh := ask(t, h, "make")
	if pending, err := approvals.Pending(h); err != nil || len(pending) != 1 || pending[0].ID != fresh {
		t.Fatalf("pending %+v (%v), want only the fresh ask", pending, err)
	}
}

func TestWaitReturnsTheDecisionOrGivesUp(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	id := ask(t, h, "make")
	if _, err := approvals.Wait(h, id, 0); !errors.Is(err, approvals.ErrTimeout) {
		t.Fatalf("Wait with nothing decided: %v, want ErrTimeout", err)
	}
	if err := approvals.Decide(h, id, approvals.Decision{Decision: approvals.Deny, By: "op@example.com", Reason: "later"}); err != nil {
		t.Fatal(err)
	}
	d, err := approvals.Wait(h, id, time.Second)
	if err != nil || d.Decision != approvals.Deny || d.Reason != "later" {
		t.Fatalf("Wait: %+v (%v)", d, err)
	}
}

func TestTheGuardPolicyPointsTheHooksAtTheSpoolAndEndsWithTheSession(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	ends := time.Now().Add(10 * time.Minute)
	g, err := approvals.GuardFor(h, "r-20261124-100000-aaaa", "api", "engineer", ends)
	if err != nil {
		t.Fatal(err)
	}
	defer approvals.EndSession(h, g)
	if g.Dir != approvals.Dir(h) || g.Dir != filepath.Join(h.Dir, "approvals") || g.ModeFile != filepath.Join(g.Dir, "mode.json") ||
		g.TimeoutS < 590 || g.TimeoutS > 600 || g.ExpiresAt != ends.UTC().Format(time.RFC3339) || g.Session == "" {
		t.Fatalf("guard %+v, want the wait capped at the session's 10 minutes", g)
	}
	var mode approvals.ModeSetting
	if data, err := os.ReadFile(g.ModeFile); err != nil || json.Unmarshal(data, &mode) != nil || mode.Mode != approvals.Default {
		t.Fatalf("mode file %s: %q (%v), want the mode the hook reads, mirrored from the database", g.ModeFile, data, err)
	}
	other, err := approvals.GuardFor(h, "r-20261124-100000-aaaa", "api", "engineer", ends)
	if err != nil {
		t.Fatal(err)
	}
	defer approvals.EndSession(h, other)
	if other.Session == g.Session {
		t.Fatalf("two sessions share the session %q", g.Session)
	}
	long, err := approvals.GuardFor(h, "", "api", "engineer", time.Now().Add(3*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer approvals.EndSession(h, long)
	if long.TimeoutS != int(approvals.WaitTimeout/time.Second) {
		t.Fatalf("a long session waits %ds, want the full wait", long.TimeoutS)
	}
	if approvals.HookTimeout <= approvals.WaitTimeout {
		t.Fatalf("hook timeout %v must outlast the wait %v so the hook answers before its harness gives up", approvals.HookTimeout, approvals.WaitTimeout)
	}
}

// hookAsk writes an ask into the spool the way the guard hook does: <dir>/<hour>/<id>.json, via a temp file.
func hookAsk(t *testing.T, g approvals.Guard, session, command string) (id, hourDir string) {
	t.Helper()
	now := time.Now()
	id = strconv.FormatInt(now.UnixNano(), 10) + "-" + fmt.Sprintf("%06x", now.UnixNano()%0xffffff)
	hourDir = filepath.Join(g.Dir, now.UTC().Format("2006-01-02T15"))
	if err := os.MkdirAll(hourDir, 0o700); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"id": id, "request": g.Request, "lane": g.Lane, "role": g.Role, "session": session,
		"harness": "omp", "command": command, "cwd": "/w", "asked_at": now.UTC().Format(time.RFC3339), "expires_at": g.ExpiresAt})
	tmp := filepath.Join(hourDir, ".ask-"+id)
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(hourDir, id+".json")); err != nil {
		t.Fatal(err)
	}
	return id, hourDir
}

func eventually(t *testing.T, what string, within time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("after %v: %s", within, what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestTheBridgeCarriesASandboxedAskToTheDatabaseAndTheDecisionBack(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if _, err := h.Create("r-20261124-100000-aaaa", nil); err != nil {
		t.Fatal(err)
	}
	g, err := approvals.GuardFor(h, "r-20261124-100000-aaaa", "api", "engineer", time.Now().Add(10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	id, hourDir := hookAsk(t, g, g.Session, "npm run build")
	eventually(t, "the ask the hook spooled never reached the database", 10*time.Second, func() bool {
		a, err := approvals.Get(h, id)
		return err == nil && a.Command == "npm run build" && a.Session == g.Session
	})
	if err := approvals.Decide(h, id, approvals.Decision{Decision: approvals.Allow, By: "op@example.com"}); err != nil {
		t.Fatal(err)
	}
	decisionFile := filepath.Join(hourDir, id+".decision.json")
	eventually(t, "the decision made in the database never reached the spool the hook polls", 10*time.Second, func() bool {
		data, err := os.ReadFile(decisionFile)
		var d approvals.Decision
		return err == nil && json.Unmarshal(data, &d) == nil && d.Decision == approvals.Allow && d.By == "op@example.com"
	})
	if err := approvals.EndSession(h, g); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(hourDir, id+".json"), decisionFile} {
		if _, err := os.Stat(f); err == nil {
			t.Errorf("%s is still in the spool after the session ended", f)
		}
	}
	events, err := h.Events(g.Request)
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, e := range events {
		types = append(types, e.Type)
	}
	if got := strings.Join(types, " "); !strings.HasSuffix(got, "approval-asked approval-decided") {
		t.Errorf("the request's log ends %q, want the ask and its decision appended when the session ended", got)
	}
}

func TestTheBridgeRecordsTheHooksOwnTimeoutAndIgnoresOtherSessions(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	g, err := approvals.GuardFor(h, "", "api", "engineer", time.Now().Add(10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer approvals.EndSession(h, g)
	mine, hourDir := hookAsk(t, g, g.Session, "make")
	time.Sleep(time.Millisecond)
	foreign, _ := hookAsk(t, g, "another-session", "ls")
	eventually(t, "the session's own ask never reached the database", 10*time.Second, func() bool {
		_, err := approvals.Get(h, mine)
		return err == nil
	})
	timedOut, _ := json.Marshal(approvals.Decision{Decision: approvals.Deny, Reason: approvals.TimedOut, At: time.Now().UTC().Format(time.RFC3339)})
	if err := os.WriteFile(filepath.Join(hourDir, mine+".decision.json"), timedOut, 0o600); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the hook's timeout decision never reached the database", 10*time.Second, func() bool {
		a, err := approvals.Get(h, mine)
		return err == nil && a.Decision != nil && a.Decision.Reason == approvals.TimedOut
	})
	if _, err := approvals.Get(h, foreign); !errors.Is(err, approvals.ErrUnknown) {
		t.Errorf("an ask of another session was taken over: %v", err)
	}
}

func TestTheBridgeMirrorsAChangedModeForTheHook(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	g, err := approvals.GuardFor(h, "", "api", "engineer", time.Now().Add(10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	defer approvals.EndSession(h, g)
	if err := approvals.WriteMode(h, approvals.Review, "op@example.com"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the mode file the hook reads never followed the database", 15*time.Second, func() bool {
		data, err := os.ReadFile(g.ModeFile)
		var m approvals.ModeSetting
		return err == nil && json.Unmarshal(data, &m) == nil && m.Mode == approvals.Review
	})
}

func TestAnAskWhoseSessionEndedIsNotPendingAndCannotBeDecided(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	asked := time.Now().Add(-5 * time.Minute)
	dead := strconv.FormatInt(asked.UnixNano(), 10) + "-abcdef"
	expired := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	insertAsk(t, h, dead, asked, `{"id":"`+dead+`","command":"make","expires_at":"`+expired+`"}`, "")
	live := ask(t, h, "make install")
	if pending, err := approvals.Pending(h); err != nil || len(pending) != 1 || pending[0].ID != live {
		t.Fatalf("pending %+v (%v), want only the live ask", pending, err)
	}
	err := approvals.Decide(h, dead, approvals.Decision{Decision: approvals.Allow, By: "op@example.com"})
	if err == nil || err.Error() != "the session that asked has ended" {
		t.Fatalf("deciding an ask whose session ended: %v, want a refusal saying the session ended", err)
	}
	if a, err := approvals.Get(h, dead); err != nil || a.Decision != nil {
		t.Fatalf("the ended ask got a decision: %+v (%v)", a.Decision, err)
	}
}

func TestASessionThatReturnsDeniesItsUndecidedAsks(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if _, err := h.Create("r-20261124-100000-aaaa", nil); err != nil {
		t.Fatal(err)
	}
	g, err := approvals.GuardFor(h, "r-20261124-100000-aaaa", "api", "engineer", time.Now().Add(10*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	sessionAsk := func(session, command string) string {
		id, err := approvals.Ask(h, approvals.Approval{Request: g.Request, Lane: g.Lane, Role: g.Role, Session: session, Command: command, ExpiresAt: g.ExpiresAt})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	left, allowed, other, unmarked := sessionAsk(g.Session, "make"), sessionAsk(g.Session, "make install"), sessionAsk("another", "ls"), sessionAsk("", "pwd")
	if err := approvals.Decide(h, allowed, approvals.Decision{Decision: approvals.Allow, By: "op@example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := approvals.EndSession(h, g); err != nil {
		t.Fatal(err)
	}
	if a, err := approvals.Get(h, left); err != nil || a.Decision == nil || a.Decision.Decision != approvals.Deny || a.Decision.Reason != approvals.SessionEnded {
		t.Fatalf("the session's open ask: %+v (%v), want denied because the session ended", a.Decision, err)
	}
	if a, err := approvals.Get(h, allowed); err != nil || a.Decision.Decision != approvals.Allow || a.Decision.By != "op@example.com" {
		t.Fatalf("the allowed ask changed: %+v (%v)", a.Decision, err)
	}
	pending, err := approvals.Pending(h)
	if err != nil || len(pending) != 2 || pending[0].ID != other || pending[1].ID != unmarked {
		t.Fatalf("pending %+v (%v), want only the other session's asks", pending, err)
	}
	events, err := h.Events(g.Request)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range events[1:] {
		got = append(got, fmt.Sprintf("%s %s %s %v %v %v %v", e.Type, e.Lane, e.Role, e.Detail["ask"], e.Detail["command"], e.Detail["outcome"], e.Detail["by"]))
	}
	want := []string{
		"approval-asked api engineer " + left + " make <nil> <nil>",
		"approval-decided api engineer " + left + " <nil> session-ended <nil>",
		"approval-asked api engineer " + allowed + " make install <nil> <nil>",
		"approval-decided api engineer " + allowed + " <nil> allowed op@example.com",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("events:\n%s\nwant the session's asks and decisions only:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestPendingAndRecentStayFastWithManyOldDecisions(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	day := time.Now().Add(-24 * time.Hour)
	if _, err := h.DB.Exec(context.Background(), `
INSERT INTO approvals (id, state, doc, decision, asked_at, decided_at)
SELECT (extract(epoch from $1::timestamptz - (i || ' seconds')::interval) * 1000000000)::bigint::text || '-abcdef', 'deny', '{"command":"ls"}'::jsonb,
       json_build_object('decision','deny','at', to_char($1::timestamptz - (i || ' seconds')::interval, 'YYYY-MM-DD"T"HH24:MI:SS"Z"'))::jsonb,
       $1::timestamptz - (i || ' seconds')::interval, $1::timestamptz - (i || ' seconds')::interval
FROM generate_series(0, 4999) AS i`, day.UTC()); err != nil {
		t.Fatal(err)
	}
	open := ask(t, h, "make")
	if _, err := approvals.Pending(h); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	pending, err := approvals.Pending(h)
	if err != nil {
		t.Fatal(err)
	}
	recent, err := approvals.Recent(h, 20, nil)
	took := time.Since(start)
	if err != nil || len(pending) != 1 || pending[0].ID != open || len(recent) != 20 {
		t.Fatalf("pending %d, recent %d (%v)", len(pending), len(recent), err)
	}
	t.Logf("Pending+Recent over 5000 old decisions took %v", took)
	if took > 3*time.Second {
		t.Fatalf("Pending+Recent over 5000 old decisions took %v, want a bounded read of the newest rows", took)
	}
	hidden, err := approvals.Recent(h, 20, func(approvals.Approval) (bool, error) { return false, nil })
	if err != nil || len(hidden) != 0 {
		t.Fatalf("recent for a viewer who may see nothing: %d (%v)", len(hidden), err)
	}
}

func TestPendingPrunesAsksOlderThanTheRetention(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	exists := func(id string) bool {
		_, err := approvals.Get(h, id)
		return err == nil
	}
	oldAt, keptAt := time.Now().Add(-approvals.Retention-2*time.Hour), time.Now().Add(-approvals.Retention+time.Hour)
	old := strconv.FormatInt(oldAt.UnixNano(), 10) + "-aaaaaa"
	kept := strconv.FormatInt(keptAt.UnixNano(), 10) + "-bbbbbb"
	decision := `{"decision":"deny","at":"` + oldAt.UTC().Format(time.RFC3339) + `"}`
	insertAsk(t, h, old, oldAt, `{"command":"ls"}`, decision)
	insertAsk(t, h, kept, keptAt, `{"command":"ls"}`, decision)
	open := ask(t, h, "make")
	if pending, err := approvals.Pending(h); err != nil || len(pending) != 1 || pending[0].ID != open {
		t.Fatalf("pending %+v (%v)", pending, err)
	}
	if exists(old) || !exists(kept) || !exists(open) {
		t.Errorf("after the prune: old %v, kept %v, open %v; want false, true, true", exists(old), exists(kept), exists(open))
	}
}
