package mutate_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
)

func gapModelBRoles(kinds map[string]string) map[string]any {
	out := map[string]any{}
	for name, kind := range kinds {
		out[name] = map[string]any{"kind": kind, "skills": []any{}}
	}
	return out
}

func gapModelBReview(role, commit, verdict string) map[string]any {
	return map[string]any{"role": role, "commit": commit, "verdict": verdict, "session": "s-" + role}
}

func TestBumpAttemptLeavesThePeakAloneWhenTheCountOnlyEqualsIt(t *testing.T) {
	t.Parallel()
	// A record loaded from disk holds numbers as json.Number; a peak that is not beaten is not rewritten.
	tdd := map[string]any{"attempts": map[string]any{"green": json.Number("0")}, "attempts_peak": json.Number("1")}
	if got := model.BumpAttempt(tdd, "green"); got != 1 {
		t.Fatalf("got %d, want 1", got)
	}
	if tdd["attempts_peak"] != json.Number("1") {
		t.Errorf("attempts_peak was rewritten as %#v", tdd["attempts_peak"])
	}
}

func TestBumpAttemptRaisesThePeakOnlyAboveIt(t *testing.T) {
	t.Parallel()
	tdd := map[string]any{"attempts": map[string]any{}, "attempts_peak": 0}
	model.BumpAttempt(tdd, "red")
	if tdd["attempts_peak"] != 1 {
		t.Fatalf("a first attempt left attempts_peak at %v, want 1", tdd["attempts_peak"])
	}
	tdd["attempts_peak"] = 5
	if got := model.BumpAttempt(tdd, "red"); got != 2 {
		t.Fatalf("got %d, want 2", got)
	}
	if tdd["attempts_peak"] != 5 {
		t.Errorf("attempts_peak is %v, want the larger 5 kept", tdd["attempts_peak"])
	}
}

func TestOpenEscalationIsTheLastQuestionWhenItHasNoAnswer(t *testing.T) {
	t.Parallel()
	if got := model.OpenEscalation(model.Run{}); got != nil {
		t.Errorf("no escalations: got %v", got)
	}
	first := map[string]any{"question": "one", "answer": "yes"}
	second := map[string]any{"question": "two", "answer": nil}
	if got := model.OpenEscalation(model.Run{"escalations": []any{first, second}}); got["question"] != "two" {
		t.Errorf("got %v, want the open second question", got)
	}
	if got := model.OpenEscalation(model.Run{"escalations": []any{second, first}}); got != nil {
		t.Errorf("an answered last question: got %v, want none", got)
	}
}

func TestPauseRefusesAPhaseThatCannotPauseAndRecordsNothing(t *testing.T) {
	t.Parallel()
	run := model.Run{"task_id": "t", "phase": "stopped", "prior_phase": nil}
	err := model.Pause(run, "why?", "")
	want := "cannot move t from stopped to paused; allowed: ['none']"
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
	if run["phase"] != "stopped" || run["prior_phase"] != nil || run["escalations"] != nil {
		t.Errorf("a refused pause changed the run: %v", run)
	}
}

func TestPauseRecordsTheQuestionAndThePriorPhase(t *testing.T) {
	t.Parallel()
	run := model.Run{"task_id": "t", "phase": "tdd"}
	if err := model.Pause(run, "which table?", "policy"); err != nil {
		t.Fatal(err)
	}
	open := model.OpenEscalation(run)
	if run["phase"] != "paused" || run["prior_phase"] != "tdd" || open["question"] != "which table?" || open["kind"] != "policy" {
		t.Errorf("got %v", run)
	}
	plain := model.Run{"task_id": "t", "phase": "ready"}
	if err := model.Pause(plain, "q", ""); err != nil {
		t.Fatal(err)
	}
	if _, has := model.OpenEscalation(plain)["kind"]; has {
		t.Error("an empty kind must leave the question without a kind")
	}
}

func TestRoleMapRefusesARunWhoseRoleMapIsMissingOrNull(t *testing.T) {
	t.Parallel()
	const want = "this run was prepared before named roles; stop it and prepare it again with --supersede"
	for name, run := range map[string]model.Run{"absent": {}, "null": {"role_map": nil}} {
		roles, err := model.RoleMap(run)
		if err == nil || err.Error() != want || roles != nil {
			t.Errorf("%s: got %v, %v; want %q", name, roles, err, want)
		}
	}
}

func TestRoleMapReportsARoleMapThatCannotBeEncoded(t *testing.T) {
	t.Parallel()
	roles, err := model.RoleMap(model.Run{"role_map": map[string]any{"c": make(chan int)}})
	if err == nil || roles != nil {
		t.Errorf("got %v, %v, want the encoding error", roles, err)
	}
}

func TestRoleKindReturnsTheKindOfANamedRole(t *testing.T) {
	t.Parallel()
	run := model.Run{"role_map": gapModelBRoles(map[string]string{"tester": "test", "ux": "review"})}
	for role, want := range map[string]string{"tester": "test", "ux": "review"} {
		if got, err := model.RoleKind(run, role); err != nil || got != want {
			t.Errorf("%s: got %q, %v; want %q", role, got, err, want)
		}
	}
}

func TestRoleKindRefusesARunWithoutARoleMap(t *testing.T) {
	t.Parallel()
	kind, err := model.RoleKind(model.Run{}, "tester")
	if err == nil || kind != "" || !strings.Contains(err.Error(), "prepared before named roles") {
		t.Errorf("got %q, %v", kind, err)
	}
}

func TestRoleKindNamesTheRolesOfARunInAlphabeticalOrder(t *testing.T) {
	t.Parallel()
	run := model.Run{"role_map": gapModelBRoles(map[string]string{"zeta": "review", "alpha": "test", "mid": "review", "beta": "impl"})}
	const want = "role 'ghost' is not in this run; roles are ['alpha', 'beta', 'mid', 'zeta']"
	for range 40 {
		kind, err := model.RoleKind(run, "ghost")
		if err == nil || err.Error() != want || kind != "" {
			t.Fatalf("got %q, %v; want %q", kind, err, want)
		}
	}
}

func gapModelBSessionRun() model.Run {
	return model.Run{
		"role_map": gapModelBRoles(map[string]string{"tester": "test", "reviewer": "review", "other": "review"}),
		"roles":    map[string]any{"tester": map[string]any{"session": "s-test", "at": 1.0}},
		"reviews":  []any{gapModelBReview("reviewer", "c1", "approve")},
		"bindings": []any{map[string]any{"role": "other", "session": "s-other"}},
	}
}

func TestCheckSessionRefusesARoleTheRunDoesNotHave(t *testing.T) {
	t.Parallel()
	err := model.CheckSession(gapModelBSessionRun(), "ghost", "s-new")
	if err == nil || !strings.HasPrefix(err.Error(), "role 'ghost' is not in this run") {
		t.Errorf("got %v", err)
	}
}

func TestCheckSessionRequiresASessionForTheRole(t *testing.T) {
	t.Parallel()
	for _, session := range []string{"", "   ", "\t\n"} {
		err := model.CheckSession(gapModelBSessionRun(), "tester", session)
		if err == nil || err.Error() != "--session is required for the tester role" {
			t.Errorf("session %q: got %v", session, err)
		}
	}
	if err := model.CheckSession(gapModelBSessionRun(), "tester", "s-fresh"); err != nil {
		t.Errorf("a fresh session: %v", err)
	}
}

func TestCheckSessionRefusesASessionBoundToAnotherRoleWhereverItWasBound(t *testing.T) {
	t.Parallel()
	for session, owner := range map[string]string{"s-test": "tester", "s-reviewer": "reviewer", "s-other": "other"} {
		err := model.CheckSession(gapModelBSessionRun(), "reviewer", session)
		if owner == "reviewer" {
			if err != nil {
				t.Errorf("a role's own session %s: %v", session, err)
			}
			continue
		}
		want := fmt.Sprintf("session '%s' is already bound to the %s role; a separate worker session is required for reviewer", session, owner)
		if err == nil || err.Error() != want {
			t.Errorf("session %s: got %v, want %q", session, err, want)
		}
	}
}

func TestBindSessionRecordsTheSessionAndKeepsTheRolesAlreadyBound(t *testing.T) {
	t.Parallel()
	run := gapModelBSessionRun()
	if err := model.BindSession(run, "other", "s-new"); err != nil {
		t.Fatal(err)
	}
	roles := run["roles"].(map[string]any)
	if got := model.Str(model.Obj(roles["tester"])["session"]); got != "s-test" {
		t.Errorf("the tester binding was lost: %v", roles)
	}
	if got := model.Str(model.Obj(roles["other"])["session"]); got != "s-new" {
		t.Errorf("the other binding is %q, want s-new", got)
	}
	bindings := model.List(run["bindings"])
	last := model.Obj(bindings[len(bindings)-1])
	if len(bindings) != 2 || last["role"] != "other" || last["session"] != "s-new" {
		t.Errorf("bindings: %v", bindings)
	}
}

func TestBindSessionCreatesTheRolesTableOfARunThatHasNone(t *testing.T) {
	t.Parallel()
	run := model.Run{"role_map": gapModelBRoles(map[string]string{"tester": "test"})}
	if err := model.BindSession(run, "tester", "s1"); err != nil {
		t.Fatal(err)
	}
	roles, ok := run["roles"].(map[string]any)
	if !ok || model.Str(model.Obj(roles["tester"])["session"]) != "s1" {
		t.Errorf("roles: %v", run["roles"])
	}
}

func TestBindSessionBindsNothingWhenTheSessionIsRefused(t *testing.T) {
	t.Parallel()
	run := gapModelBSessionRun()
	err := model.BindSession(run, "other", "s-test")
	if err == nil || !strings.Contains(err.Error(), "already bound to the tester role") {
		t.Fatalf("got %v", err)
	}
	if _, bound := run["roles"].(map[string]any)["other"]; bound {
		t.Error("a refused session was bound anyway")
	}
	if n := len(model.List(run["bindings"])); n != 1 {
		t.Errorf("a refused session was appended to the bindings: %d", n)
	}
}

func TestLatestReviewSkipsOtherRolesAndVoidedReviewsAndIsNewestFirst(t *testing.T) {
	t.Parallel()
	oldest := gapModelBReview("reviewer", "c1", "approve")
	voided := gapModelBReview("reviewer", "c3", "approve")
	voided["voided"] = true
	run := model.Run{"reviews": []any{oldest, gapModelBReview("other", "c2", "approve"), voided}}
	if got := model.LatestReview(run, "reviewer", ""); got == nil || got["commit"] != "c1" {
		t.Errorf("got %v, want the only live reviewer review (index 0)", got)
	}
	newer := gapModelBReview("reviewer", "c4", "changes-requested")
	run["reviews"] = []any{oldest, gapModelBReview("other", "c2", "approve"), newer, voided}
	if got := model.LatestReview(run, "reviewer", ""); got == nil || got["commit"] != "c4" {
		t.Errorf("got %v, want the newest live reviewer review", got)
	}
	if got := model.LatestReview(run, "ghost", ""); got != nil {
		t.Errorf("a role without reviews: got %v", got)
	}
	if got := model.LatestReview(model.Run{}, "reviewer", ""); got != nil {
		t.Errorf("no reviews at all: got %v", got)
	}
}

func TestLatestReviewOnACommitIgnoresReviewsOfOtherCommits(t *testing.T) {
	t.Parallel()
	run := model.Run{"reviews": []any{gapModelBReview("reviewer", "c1", "approve"), gapModelBReview("reviewer", "c2", "changes-requested")}}
	if got := model.LatestReview(run, "reviewer", "c1"); got == nil || got["verdict"] != "approve" {
		t.Errorf("c1: got %v", got)
	}
	if got := model.LatestReview(run, "reviewer", "c2"); got == nil || got["verdict"] != "changes-requested" {
		t.Errorf("c2: got %v", got)
	}
	if got := model.LatestReview(run, "reviewer", "c3"); got != nil {
		t.Errorf("c3: got %v, want none", got)
	}
	if got := model.LatestReview(run, "reviewer", ""); got == nil || got["commit"] != "c2" {
		t.Errorf("any commit: got %v, want the newest", got)
	}
}

func TestChangesRequestedNeedsACandidateToStandOn(t *testing.T) {
	t.Parallel()
	run := model.Run{
		"required_reviews": []any{"reviewer"},
		"reviews":          []any{gapModelBReview("reviewer", "c1", "changes-requested")},
	}
	if got := model.ChangesRequested(run); got != nil {
		t.Errorf("no candidate: got %v", got)
	}
	run["candidate"] = map[string]any{"commit": "c1"}
	if got := model.ChangesRequested(run); got == nil || got["verdict"] != "changes-requested" {
		t.Errorf("candidate c1: got %v", got)
	}
}

func TestChangesRequestedIgnoresApprovalsStaleCommitsAndVoidedReviews(t *testing.T) {
	t.Parallel()
	voided := gapModelBReview("reviewer", "c2", "changes-requested")
	voided["voided"] = true
	run := model.Run{
		"candidate":        map[string]any{"commit": "c2"},
		"required_reviews": []any{"reviewer"},
		"reviews":          []any{gapModelBReview("reviewer", "c1", "changes-requested"), voided},
	}
	if got := model.ChangesRequested(run); got != nil {
		t.Errorf("stale and voided: got %v", got)
	}
	run["reviews"] = []any{gapModelBReview("reviewer", "c2", "approve")}
	if got := model.ChangesRequested(run); got != nil {
		t.Errorf("an approval: got %v", got)
	}
}

func TestChangesRequestedFindsTheRequestAmongSeveralRequiredRoles(t *testing.T) {
	t.Parallel()
	run := model.Run{
		"candidate":        map[string]any{"commit": "c1"},
		"required_reviews": []any{"reviewer", "ux", "security"},
		"reviews": []any{
			gapModelBReview("reviewer", "c1", "approve"),
			gapModelBReview("ux", "c1", "changes-requested"),
			gapModelBReview("other", "c1", "changes-requested"),
		},
	}
	if got := model.ChangesRequested(run); got == nil || got["role"] != "ux" {
		t.Errorf("got %v, want the ux request (the other role is not required)", got)
	}
}

func TestVoidReviewsMarksLiveReviewsAndKeepsTheReasonOfEarlierVoids(t *testing.T) {
	t.Parallel()
	early := gapModelBReview("reviewer", "c1", "approve")
	early["voided"], early["voided_reason"] = true, "first"
	live := gapModelBReview("ux", "c1", "approve")
	run := model.Run{"reviews": []any{early, live}}
	model.VoidReviews(run, "second")
	if early["voided_reason"] != "first" {
		t.Errorf("an earlier void's reason became %v", early["voided_reason"])
	}
	if live["voided"] != true || live["voided_reason"] != "second" {
		t.Errorf("a live review was left as %v", live)
	}
	if n := len(model.List(run["reviews"])); n != 2 {
		t.Errorf("reviews were removed: %d left", n)
	}
}

func TestTDDSummaryCountsOnlyDoneItems(t *testing.T) {
	t.Parallel()
	run := model.Run{"tdd": map[string]any{
		"step": "green", "mode": "initial", "cycle": 2,
		"items": []any{
			map[string]any{"id": "T1", "status": "done"},
			map[string]any{"id": "T2", "status": "pending"},
			map[string]any{"id": "T3", "status": "done"},
			map[string]any{"id": "T4", "status": "pending"},
			map[string]any{"id": "T5"},
		},
		"final": map[string]any{"tests": "ref:t", "commit": "abc", "lint": "ok"},
	}}
	got := model.TDDSummary(run)
	want := map[string]any{
		"step": "green", "mode": "initial", "cycles": 2, "items_done": 2, "items_total": 5,
		"final": "ref:t", "final_commit": "abc", "final_lint": "ok",
	}
	if len(got) != len(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %v, want %v", k, got[k], v)
		}
	}
	if none := model.TDDSummary(model.Run{"tdd": map[string]any{}}); none["items_done"] != 0 || none["items_total"] != 0 {
		t.Errorf("no items: got %v", none)
	}
}
