package approvals_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func ask(t *testing.T, home, command string) string {
	t.Helper()
	id, err := approvals.Ask(home, approvals.Approval{Request: "r-20261124-100000-aaaa", Lane: "api", Role: "engineer", Harness: "omp", Command: command, Cwd: "/w"})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTheModeIsDefaultUntilTheOperatorChoosesOne(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	m, err := approvals.ReadMode(home)
	if err != nil || m.Mode != approvals.Default || m.Chosen() {
		t.Fatalf("no mode file: %+v (%v), want default and not chosen", m, err)
	}
	if err := approvals.WriteMode(home, approvals.Review, "op@example.com"); err != nil {
		t.Fatal(err)
	}
	m, err = approvals.ReadMode(home)
	if err != nil || m.Mode != approvals.Review || m.By != "op@example.com" || !m.Chosen() {
		t.Fatalf("after choosing review: %+v (%v)", m, err)
	}
	if err := approvals.WriteMode(home, "yolo", "op@example.com"); err == nil {
		t.Fatal("an unknown mode was written")
	}
	if err := os.WriteFile(approvals.ModePath(home), []byte(`{"mode":"yolo"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := approvals.ReadMode(home); err == nil || !strings.Contains(err.Error(), "choose the mode again") {
		t.Fatalf("a mode file naming no mode: %v, want a refusal", err)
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

func TestAnAskIsAPrivateFileUntilItIsDecided(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	id := ask(t, home, "npm run build")
	if prefix, suffix, ok := strings.Cut(id, "-"); !ok || len(suffix) != 6 || prefix == "" {
		t.Fatalf("id %q, want <unix-nanos>-<6 hex>", id)
	} else if n, err := strconv.ParseInt(prefix, 10, 64); err != nil || time.Since(time.Unix(0, n)) > time.Minute {
		t.Fatalf("id %q does not start with the time it was asked", id)
	}
	for path, mode := range map[string]os.FileMode{approvals.Dir(home): 0o700, hourDir(home, id): 0o700, filepath.Join(hourDir(home, id), id+".json"): 0o600} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: %v (%v), want %v", path, info.Mode().Perm(), err, mode)
		}
	}
	a, err := approvals.Get(home, id)
	if err != nil || a.Command != "npm run build" || a.Request != "r-20261124-100000-aaaa" || a.AskedAt == "" || a.Decision != nil {
		t.Fatalf("Get: %+v (%v)", a, err)
	}
	if _, err := approvals.Get(home, "../../access/mode"); !errors.Is(err, approvals.ErrUnknown) {
		t.Errorf("a path as id: %v, want ErrUnknown", err)
	}
}

func TestPendingExcludesDecidedAsksAndADecisionIsFinal(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	first, second := ask(t, home, "make"), ask(t, home, "make install")
	pending, err := approvals.Pending(home)
	if err != nil || len(pending) != 2 || pending[0].ID != first || pending[1].ID != second {
		t.Fatalf("pending %+v (%v), want both, oldest first", pending, err)
	}
	if err := approvals.Decide(home, first, approvals.Decision{Decision: approvals.Allow, By: "op@example.com"}); err != nil {
		t.Fatal(err)
	}
	pending, err = approvals.Pending(home)
	if err != nil || len(pending) != 1 || pending[0].ID != second {
		t.Fatalf("after deciding the first: %+v (%v)", pending, err)
	}
	err = approvals.Decide(home, first, approvals.Decision{Decision: approvals.Deny, By: "observer", Observer: true})
	if !errors.Is(err, approvals.ErrDecided) || !strings.Contains(err.Error(), "allowed by op@example.com") {
		t.Fatalf("a second decision: %v, want ErrDecided naming the first", err)
	}
	a, err := approvals.Get(home, first)
	if err != nil || a.Decision == nil || a.Decision.Decision != approvals.Allow || a.Decision.Observer || a.Decision.At == "" {
		t.Fatalf("the first decision changed: %+v (%v)", a.Decision, err)
	}
	if err := approvals.Decide(home, second, approvals.Decision{Decision: "maybe"}); err == nil {
		t.Error("a decision that is neither allow nor deny was recorded")
	}
	if err := approvals.Decide(home, "1-abcdef", approvals.Decision{Decision: approvals.Allow}); !errors.Is(err, approvals.ErrUnknown) {
		t.Errorf("deciding an unknown ask: %v, want ErrUnknown", err)
	}
}

func TestRecentListsDecisionsNewestFirst(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	older, newer, open := ask(t, home, "a"), ask(t, home, "b"), ask(t, home, "c")
	for id, at := range map[string]string{older: "2026-11-24T10:00:00Z", newer: "2026-11-24T11:00:00Z"} {
		if err := approvals.Decide(home, id, approvals.Decision{Decision: approvals.Deny, By: "op@example.com", Reason: "no", At: at}); err != nil {
			t.Fatal(err)
		}
	}
	recent, err := approvals.Recent(home, 20, nil)
	if err != nil || len(recent) != 2 || recent[0].ID != newer || recent[1].ID != older || recent[0].Decision.Reason != "no" {
		t.Fatalf("recent %+v (%v), want the two decided, newest first", recent, err)
	}
	if one, err := approvals.Recent(home, 1, nil); err != nil || len(one) != 1 || one[0].ID != newer {
		t.Fatalf("Recent(1) = %+v (%v)", one, err)
	}
	if pending, err := approvals.Pending(home); err != nil || len(pending) != 1 || pending[0].ID != open {
		t.Fatalf("pending %+v (%v)", pending, err)
	}
	if mine, err := approvals.Recent(home, 20, func(a approvals.Approval) (bool, error) { return a.ID == older, nil }); err != nil ||
		len(mine) != 1 || mine[0].ID != older {
		t.Fatalf("Recent kept only the older: %+v (%v)", mine, err)
	}
}

func TestAnAskOlderThanTheWaitIsNoLongerPending(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	stale := strconv.FormatInt(time.Now().Add(-approvals.WaitTimeout-time.Minute).UnixNano(), 10) + "-abcdef"
	writeAsk(t, home, stale, `{"id":"`+stale+`","command":"ls"}`)
	fresh := ask(t, home, "make")
	if pending, err := approvals.Pending(home); err != nil || len(pending) != 1 || pending[0].ID != fresh {
		t.Fatalf("pending %+v (%v), want only the fresh ask", pending, err)
	}
}

func TestWaitReturnsTheDecisionOrGivesUp(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	id := ask(t, home, "make")
	if _, err := approvals.Wait(home, id, 0); !errors.Is(err, approvals.ErrTimeout) {
		t.Fatalf("Wait with nothing decided: %v, want ErrTimeout", err)
	}
	if err := approvals.Decide(home, id, approvals.Decision{Decision: approvals.Deny, By: "op@example.com", Reason: "later"}); err != nil {
		t.Fatal(err)
	}
	d, err := approvals.Wait(home, id, time.Second)
	if err != nil || d.Decision != approvals.Deny || d.Reason != "later" {
		t.Fatalf("Wait: %+v (%v)", d, err)
	}
}

func TestTheGuardPolicyPointsTheHooksAtTheFactorysFilesAndEndsWithTheSession(t *testing.T) {
	t.Parallel()
	ends := time.Now().Add(10 * time.Minute)
	g := approvals.GuardFor("/home/t12", "r-20261124-100000-aaaa", "api", "engineer", ends)
	if g.Dir != "/home/t12/approvals" || g.ModeFile != "/home/t12/access/mode.json" || g.TimeoutS < 590 || g.TimeoutS > 600 ||
		g.ExpiresAt != ends.UTC().Format(time.RFC3339) || g.Session == "" {
		t.Fatalf("guard %+v, want the wait capped at the session's 10 minutes", g)
	}
	if other := approvals.GuardFor("/home/t12", "r-20261124-100000-aaaa", "api", "engineer", ends); other.Session == g.Session {
		t.Fatalf("two sessions share the session %q", g.Session)
	}
	if long := approvals.GuardFor("/home/t12", "", "api", "engineer", time.Now().Add(3*time.Hour)); long.TimeoutS != int(approvals.WaitTimeout/time.Second) {
		t.Fatalf("a long session waits %ds, want the full wait", long.TimeoutS)
	}
	if approvals.HookTimeout <= approvals.WaitTimeout {
		t.Fatalf("hook timeout %v must outlast the wait %v so the hook answers before its harness gives up", approvals.HookTimeout, approvals.WaitTimeout)
	}
}

func hourDir(home, id string) string {
	nanos, _, _ := strings.Cut(id, "-")
	n, err := strconv.ParseInt(nanos, 10, 64)
	if err != nil {
		panic(err)
	}
	return filepath.Join(approvals.Dir(home), time.Unix(0, n).UTC().Format("2006-01-02T15"))
}

func writeAsk(t *testing.T, home, id, body string) {
	t.Helper()
	if err := os.MkdirAll(hourDir(home, id), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hourDir(home, id), id+".json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAnAskWhoseSessionEndedIsNotPendingAndCannotBeDecided(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	dead := strconv.FormatInt(time.Now().Add(-5*time.Minute).UnixNano(), 10) + "-abcdef"
	expired := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	writeAsk(t, home, dead, `{"id":"`+dead+`","command":"make","expires_at":"`+expired+`"}`)
	live := ask(t, home, "make install")
	if pending, err := approvals.Pending(home); err != nil || len(pending) != 1 || pending[0].ID != live {
		t.Fatalf("pending %+v (%v), want only the live ask", pending, err)
	}
	err := approvals.Decide(home, dead, approvals.Decision{Decision: approvals.Allow, By: "op@example.com"})
	if err == nil || err.Error() != "the session that asked has ended" {
		t.Fatalf("deciding an ask whose session ended: %v, want a refusal saying the session ended", err)
	}
	if a, err := approvals.Get(home, dead); err != nil || a.Decision != nil {
		t.Fatalf("the ended ask got a decision: %+v (%v)", a.Decision, err)
	}
}

func TestASessionThatReturnsDeniesItsUndecidedAsks(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	h := record.Home{Dir: home}
	if _, err := h.Create("r-20261124-100000-aaaa", nil); err != nil {
		t.Fatal(err)
	}
	g := approvals.GuardFor(home, "r-20261124-100000-aaaa", "api", "engineer", time.Now().Add(10*time.Minute))
	sessionAsk := func(session, command string) string {
		id, err := approvals.Ask(home, approvals.Approval{Request: g.Request, Lane: g.Lane, Role: g.Role, Session: session, Command: command, ExpiresAt: g.ExpiresAt})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	left, allowed, other, unmarked := sessionAsk(g.Session, "make"), sessionAsk(g.Session, "make install"), sessionAsk("another", "ls"), sessionAsk("", "pwd")
	if err := approvals.Decide(home, allowed, approvals.Decision{Decision: approvals.Allow, By: "op@example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := approvals.EndSession(home, g); err != nil {
		t.Fatal(err)
	}
	if a, err := approvals.Get(home, left); err != nil || a.Decision == nil || a.Decision.Decision != approvals.Deny || a.Decision.Reason != approvals.SessionEnded {
		t.Fatalf("the session's open ask: %+v (%v), want denied because the session ended", a.Decision, err)
	}
	if a, err := approvals.Get(home, allowed); err != nil || a.Decision.Decision != approvals.Allow || a.Decision.By != "op@example.com" {
		t.Fatalf("the allowed ask changed: %+v (%v)", a.Decision, err)
	}
	pending, err := approvals.Pending(home)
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

func writePair(t *testing.T, home string, asked time.Time, suffix string) string {
	t.Helper()
	id := strconv.FormatInt(asked.UnixNano(), 10) + "-" + suffix
	writeAsk(t, home, id, `{"id":"`+id+`","command":"ls"}`)
	at := asked.UTC().Format(time.RFC3339)
	if err := os.WriteFile(filepath.Join(hourDir(home, id), id+".decision.json"), []byte(`{"decision":"deny","at":"`+at+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPendingAndRecentStayFastWithManyOldDecisions(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	day := time.Now().Add(-24 * time.Hour)
	for i := range 5000 {
		writePair(t, home, day.Add(-time.Duration(i)*time.Second), "abcdef")
	}
	open := ask(t, home, "make")
	if _, err := approvals.Pending(home); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	pending, err := approvals.Pending(home)
	if err != nil {
		t.Fatal(err)
	}
	recent, err := approvals.Recent(home, 20, nil)
	took := time.Since(start)
	if err != nil || len(pending) != 1 || pending[0].ID != open || len(recent) != 20 {
		t.Fatalf("pending %d, recent %d (%v)", len(pending), len(recent), err)
	}
	t.Logf("Pending+Recent over 5000 old pairs took %v", took)
	if took > 500*time.Millisecond {
		t.Fatalf("Pending+Recent over 5000 old pairs took %v, want under 500ms (reading every file took 2.6s)", took)
	}
	start = time.Now()
	hidden, err := approvals.Recent(home, 20, func(approvals.Approval) (bool, error) { return false, nil })
	took = time.Since(start)
	if err != nil || len(hidden) != 0 {
		t.Fatalf("recent for a viewer who may see nothing: %d (%v)", len(hidden), err)
	}
	t.Logf("Recent for a viewer who may see nothing took %v", took)
	if took > 500*time.Millisecond {
		t.Fatalf("Recent for a viewer who may see nothing took %v, want under 500ms: it must not read every stored ask", took)
	}
}

func TestPendingPrunesPairsOlderThanTheRetention(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	old := writePair(t, home, time.Now().Add(-approvals.Retention-2*time.Hour), "aaaaaa")
	kept := writePair(t, home, time.Now().Add(-approvals.Retention+time.Hour), "bbbbbb")
	open := ask(t, home, "make")
	flatOld := strconv.FormatInt(time.Now().Add(-approvals.Retention-time.Minute).UnixNano(), 10) + "-cccccc"
	flatKept := strconv.FormatInt(time.Now().Add(-time.Hour).UnixNano(), 10) + "-dddddd"
	for _, id := range []string{flatOld, flatKept} {
		if err := os.WriteFile(filepath.Join(approvals.Dir(home), id+".json"), []byte(`{"id":"`+id+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if pending, err := approvals.Pending(home); err != nil || len(pending) != 1 || pending[0].ID != open {
		t.Fatalf("pending %+v (%v)", pending, err)
	}
	want := map[string]bool{
		filepath.Join(hourDir(home, old), old+".json"):          false,
		filepath.Join(hourDir(home, old), old+".decision.json"): false,
		hourDir(home, old): false,
		filepath.Join(hourDir(home, kept), kept+".json"):          true,
		filepath.Join(hourDir(home, kept), kept+".decision.json"): true,
		filepath.Join(hourDir(home, open), open+".json"):          true,
		filepath.Join(approvals.Dir(home), flatOld+".json"):       false,
		filepath.Join(approvals.Dir(home), flatKept+".json"):      true,
	}
	for path, exists := range want {
		if _, err := os.Stat(path); (err == nil) != exists {
			t.Errorf("%s exists %v, want %v", path, err == nil, exists)
		}
	}
}
