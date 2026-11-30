package board_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/board"
)

func payload(t *testing.T, v map[string]any) []byte {
	t.Helper()
	if _, ok := v["repository"]; !ok {
		v["repository"] = map[string]any{"full_name": repo}
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func issuePayload(t *testing.T, action string, n int, title, state string, updated time.Time, extra map[string]any) []byte {
	issue := map[string]any{"number": n, "node_id": fmt.Sprintf("I_%d", n), "title": title, "body": "body " + title, "state": state,
		"html_url": fmt.Sprintf("https://github.com/%s/issues/%d", repo, n), "updated_at": updated.UTC().Format(time.RFC3339),
		"labels": []map[string]any{{"name": "bug"}}, "assignees": []map[string]any{{"login": "octocat"}}}
	for k, v := range extra {
		issue[k] = v
	}
	return payload(t, map[string]any{"action": action, "issue": issue})
}

func (r *rig) event(t *testing.T, name string, body []byte) board.EventResult {
	t.Helper()
	res, err := r.svc.ApplyEvent(ctx(t), r.p, r.me, name, body)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res
}

func TestEventIssuesImportEditAndCloseWithoutAPageOpen(t *testing.T) {
	r := newRig(t, repo)
	now := time.Now().UTC().Truncate(time.Second)

	res := r.event(t, "issues", issuePayload(t, "opened", 7, "Reported on GitHub", "open", now.Add(-time.Hour), nil))
	if res.Imported != 1 || res.Ignored != "" {
		t.Fatalf("opened = %+v", res)
	}
	if got := r.column(t, board.Backlog); !slices.Equal(got, []string{"Reported on GitHub"}) {
		t.Fatalf("backlog = %v", got)
	}
	again := r.event(t, "issues", issuePayload(t, "opened", 7, "Reported on GitHub", "open", now.Add(-time.Hour), nil))
	if again.Imported != 0 || again.Updated != 0 {
		t.Fatalf("a redelivered event changed the board: %+v", again)
	}
	if v, _ := r.svc.Board(ctx(t), r.p); len(v.Cards[board.Backlog]) != 1 {
		t.Fatalf("redelivery duplicated the card: %+v", v.Cards)
	}

	res = r.event(t, "issues", issuePayload(t, "edited", 7, "Renamed on GitHub", "open", now, nil))
	if res.Updated != 1 || !slices.Equal(r.column(t, board.Backlog), []string{"Renamed on GitHub"}) {
		t.Fatalf("edited = %+v / %v", res, r.column(t, board.Backlog))
	}
	r.event(t, "issues", issuePayload(t, "closed", 7, "Renamed on GitHub", "closed", now.Add(time.Minute), nil))
	if got := r.column(t, board.Done); !slices.Equal(got, []string{"Renamed on GitHub"}) {
		t.Fatalf("closing the issue must move the card to Done: %v", got)
	}
	r.event(t, "issues", issuePayload(t, "reopened", 7, "Renamed on GitHub", "open", now.Add(2*time.Minute), nil))
	if got := r.column(t, board.Backlog); !slices.Equal(got, []string{"Renamed on GitHub"}) {
		t.Fatalf("reopening must bring it back: %v", got)
	}
	if len(r.gh.lists) != 0 {
		t.Fatalf("an event must not poll GitHub: %v", r.gh.lists)
	}
}

func TestEventIssuesIgnoredWhenNotListeningOrForeignOrAPullRequest(t *testing.T) {
	r := newRig(t, repo)
	now := time.Now().UTC().Truncate(time.Second)
	body := issuePayload(t, "opened", 7, "Reported", "open", now, nil)

	r.set(t, board.AutoListen, false)
	if res := r.event(t, "issues", body); res.Ignored == "" || res.Imported != 0 {
		t.Fatalf("listening off: %+v", res)
	}
	r.set(t, board.AutoListen, true)
	foreign := payload(t, map[string]any{"action": "opened", "repository": map[string]any{"full_name": "other/repo"}, "issue": map[string]any{"number": 1, "title": "x", "state": "open"}})
	if res := r.event(t, "issues", foreign); res.Ignored == "" {
		t.Fatalf("foreign repository: %+v", res)
	}
	pull := issuePayload(t, "opened", 8, "A PR", "open", now, map[string]any{"pull_request": map[string]any{"html_url": "x"}})
	if res := r.event(t, "issues", pull); res.Ignored == "" || res.Imported != 0 {
		t.Fatalf("pull request as issue: %+v", res)
	}
	if res := r.event(t, "issues", issuePayload(t, "deleted", 9, "gone", "open", now, nil)); res.Ignored == "" {
		t.Fatalf("deleted: %+v", res)
	}
	if res := r.event(t, "star", []byte(`{}`)); res.Ignored == "" {
		t.Fatalf("unknown event: %+v", res)
	}
	noRepo := newRig(t, "")
	if res, err := noRepo.svc.ApplyEvent(ctx(t), noRepo.p, noRepo.me, "issues", body); err != nil || res.Ignored == "" {
		t.Fatalf("project without a repository: %+v %v", res, err)
	}
	if _, err := r.svc.ApplyEvent(ctx(t), r.p, r.me, "issues", []byte("nope")); err == nil {
		t.Fatal("a payload that is not JSON must fail so GitHub shows the delivery as failed")
	}
}

func inVerify(t *testing.T, r *rig) (board.Issue, string) {
	t.Helper()
	iss := r.create(t, "Checkout")
	out, err := r.svc.Move(ctx(t), r.p, r.me, iss.ID, board.Implement, "")
	if err != nil {
		t.Fatal(err)
	}
	return out.Issue, out.Issue.RequestID
}

func pullPayload(t *testing.T, action string, number int, body string) []byte {
	return payload(t, map[string]any{"action": action, "pull_request": map[string]any{"number": number, "html_url": fmt.Sprintf("https://github.com/%s/pull/%d", repo, number), "body": body}})
}

func TestEventPullRequestLinksByClosingKeywordMovesToVerifyAndFixesChecksOnce(t *testing.T) {
	r := newRig(t, repo)
	iss, _ := inVerify(t, r)
	r.set(t, board.AutoChecks, true)
	r.gh.pulls[5] = board.GHPull{Number: 5, URL: "https://github.com/acme/bakery/pull/5", State: "open", HeadSHA: "abc"}
	r.gh.checks["abc"] = board.GHChecks{Checks: []board.GHCheck{{Name: "build", State: "passed"}, {Name: "unit", State: "failed"}}}

	body := pullPayload(t, "opened", 5, "Adds checkout.\n\nCloses #101")
	res := r.event(t, "pull_request", body)
	if res.Ignored != "" || res.Moved != 1 {
		t.Fatalf("opened = %+v", res)
	}
	got, _ := r.svc.Issue(ctx(t), r.p, iss.ID)
	if got.PRURL != "https://github.com/acme/bakery/pull/5" || got.Column != board.Verify {
		t.Fatalf("a PR that names the issue must link and move the card: %+v", got)
	}
	if len(r.fac.steered) != 1 || !strings.Contains(r.fac.steered[0], "unit") {
		t.Fatalf("steered = %v", r.fac.steered)
	}
	r.event(t, "pull_request", pullPayload(t, "synchronize", 5, "Adds checkout.\n\nCloses #101"))
	if len(r.fac.steered) != 1 {
		t.Fatalf("a redelivery or a push of the same commit must not ask twice: %v", r.fac.steered)
	}

	r.gh.pulls[5] = board.GHPull{Number: 5, State: "open", HeadSHA: "def"}
	r.gh.checks["def"] = board.GHChecks{Checks: []board.GHCheck{{Name: "unit", State: "failed"}}}
	suite := payload(t, map[string]any{"action": "completed", "check_suite": map[string]any{"pull_requests": []map[string]any{{"number": 5}}}})
	if res := r.event(t, "check_suite", suite); res.Ignored != "" || len(r.fac.steered) != 2 {
		t.Fatalf("a finished check on a new commit must trigger the fix: %+v %v", res, r.fac.steered)
	}
	running := payload(t, map[string]any{"action": "requested", "check_suite": map[string]any{"pull_requests": []map[string]any{{"number": 5}}}})
	if res := r.event(t, "check_suite", running); res.Ignored == "" {
		t.Fatalf("an unfinished check is ignored: %+v", res)
	}
	noPR := payload(t, map[string]any{"action": "completed", "check_run": map[string]any{"pull_requests": []map[string]any{}}})
	if res := r.event(t, "check_run", noPR); res.Ignored == "" {
		t.Fatalf("a check outside a pull request is ignored: %+v", res)
	}
	unknown := payload(t, map[string]any{"action": "completed", "check_run": map[string]any{"pull_requests": []map[string]any{{"number": 99}}}})
	if res := r.event(t, "check_run", unknown); res.Ignored == "" {
		t.Fatalf("a pull request no card follows is ignored: %+v", res)
	}
}

func TestEventCommentsAddressedOnlyForPeopleOnPullRequests(t *testing.T) {
	r := newRig(t, repo)
	iss, _ := inVerify(t, r)
	prURL := "https://github.com/acme/bakery/pull/5"
	if err := r.svc.Store.SetPR(ctx(t), iss.ID, prURL); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Move(ctx(t), r.p, r.me, iss.ID, board.Verify, ""); err != nil {
		t.Fatal(err)
	}
	r.set(t, board.AutoComments, true)
	r.gh.pulls[5] = board.GHPull{Number: 5, URL: prURL, State: "open", HeadSHA: "abc"}
	r.gh.comments = []board.GHComment{{ID: 1, Author: "reviewer", Path: "cart.go", Body: "Handle the empty cart.", At: time.Now().Add(time.Minute)}}

	comment := func(user, typ string, onPR bool) []byte {
		issue := map[string]any{"number": 5}
		if onPR {
			issue["pull_request"] = map[string]any{"html_url": prURL}
		}
		return payload(t, map[string]any{"action": "created", "issue": issue, "comment": map[string]any{"body": "please fix", "user": map[string]any{"login": user, "type": typ}}})
	}
	if res := r.event(t, "issue_comment", comment("ci", "Bot", true)); res.Ignored == "" || len(r.fac.steered) != 0 {
		t.Fatalf("bot comment: %+v %v", res, r.fac.steered)
	}
	if res := r.event(t, "issue_comment", comment("reviewer", "User", false)); res.Ignored == "" || len(r.fac.steered) != 0 {
		t.Fatalf("comment on a plain issue: %+v %v", res, r.fac.steered)
	}
	if res := r.event(t, "issue_comment", comment("reviewer", "User", true)); res.Ignored != "" || len(r.fac.steered) != 1 || !strings.Contains(r.fac.steered[0], "Handle the empty cart.") {
		t.Fatalf("a person's comment on the pull request must reach the factory: %+v %v", res, r.fac.steered)
	}
	r.event(t, "issue_comment", comment("reviewer", "User", true))
	if len(r.fac.steered) != 1 {
		t.Fatalf("a comment is handled once: %v", r.fac.steered)
	}
	review := payload(t, map[string]any{"action": "submitted", "pull_request": map[string]any{"number": 5, "html_url": prURL}, "review": map[string]any{"user": map[string]any{"login": "bot", "type": "Bot"}}})
	if res := r.event(t, "pull_request_review", review); res.Ignored == "" {
		t.Fatalf("a bot's review: %+v", res)
	}
}

func TestEventMergedPullRequestClosesTheTaskAndTheIssue(t *testing.T) {
	r := newRig(t, repo)
	iss, _ := inVerify(t, r)
	prURL := "https://github.com/acme/bakery/pull/5"
	if err := r.svc.Store.SetPR(ctx(t), iss.ID, prURL); err != nil {
		t.Fatal(err)
	}
	r.gh.pulls[5] = board.GHPull{Number: 5, URL: prURL, State: "closed", Merged: true, HeadSHA: "abc"}

	r.set(t, board.AutoClose, false)
	r.event(t, "pull_request", pullPayload(t, "closed", 5, ""))
	if got, _ := r.svc.Issue(ctx(t), r.p, iss.ID); got.Column == board.Done {
		t.Fatal("with the automation off a merge must not close the card")
	}
	r.set(t, board.AutoClose, true)
	res := r.event(t, "pull_request", pullPayload(t, "closed", 5, ""))
	got, _ := r.svc.Issue(ctx(t), r.p, iss.ID)
	if res.Moved != 1 || got.Column != board.Done || r.gh.issues[101].State != "closed" {
		t.Fatalf("a merged pull request closes the task and the GitHub issue: %+v %+v / %s", res, got, r.gh.issues[101].State)
	}
	if again := r.event(t, "pull_request", pullPayload(t, "closed", 5, "")); again.Ignored == "" || again.Moved != 0 {
		t.Fatalf("a finished card needs nothing: %+v", again)
	}
}

func TestEventRateLimitDefersTheCard(t *testing.T) {
	r := newRig(t, repo)
	iss, _ := inVerify(t, r)
	if err := r.svc.Store.SetPR(ctx(t), iss.ID, "https://github.com/acme/bakery/pull/5"); err != nil {
		t.Fatal(err)
	}
	st, _ := r.svc.Store.Sync(ctx(t), r.p.Name)
	st.RetryAfter = time.Now().Add(10 * time.Minute)
	if err := r.svc.Store.SaveSync(ctx(t), st); err != nil {
		t.Fatal(err)
	}
	res := r.event(t, "pull_request", pullPayload(t, "synchronize", 5, ""))
	if len(res.Warnings) != 1 || len(r.fac.steered) != 0 {
		t.Fatalf("while rate limited the event waits for the next sync: %+v", res)
	}
}

func TestWebhookEventsAreTheDocumentedSet(t *testing.T) {
	for _, e := range []string{"issues", "issue_comment", "pull_request", "check_suite", "check_run"} {
		if !board.HandlesEvent(e) {
			t.Errorf("%s must be handled", e)
		}
	}
	if board.HandlesEvent("push") || board.EventRepository([]byte(`{"repository":{"full_name":" acme/bakery "}}`)) != "acme/bakery" || board.EventRepository([]byte("x")) != "" {
		t.Fatal("event helpers")
	}
}

func TestEventLabellingAnIssueReadyHandsItToTheFactory(t *testing.T) {
	r := newRig(t, repo)
	now := time.Now().UTC().Truncate(time.Second)
	r.event(t, "issues", issuePayload(t, "opened", 9, "Gift cards", "open", now.Add(-time.Hour), nil))
	if len(r.fac.started) != 0 {
		t.Fatalf("an unmarked issue waits in Backlog: %v", r.fac.started)
	}
	r.event(t, "issues", issuePayload(t, "labeled", 9, "Gift cards", "open", now, map[string]any{"labels": []map[string]any{{"name": "bug"}, {"name": board.LabelReady}}}))
	if len(r.fac.started) != 1 {
		t.Fatalf("the ready label starts the conversation: %v", r.fac.started)
	}
	iss, _ := r.svc.Store.ByGitHub(ctx(t), repo, 9)
	if iss.RequestID == "" || slices.Contains(iss.Labels, board.LabelReady) {
		t.Fatalf("card = %+v", iss)
	}
	r.event(t, "issues", issuePayload(t, "unlabeled", 9, "Gift cards", "open", now.Add(time.Minute), nil))
	if len(r.fac.started) != 1 {
		t.Fatalf("the label coming off does not start another: %v", r.fac.started)
	}
}
