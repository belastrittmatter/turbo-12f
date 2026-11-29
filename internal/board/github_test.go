package board_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/board"
)

func httpGitHub(t *testing.T, h http.HandlerFunc) *board.HTTPGitHub {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &board.HTTPGitHub{BaseURL: srv.URL, Token: func(context.Context) (string, error) { return "tok", nil }}
}

func TestHTTPListChangedPagesFiltersPullRequestsAndHonoursETag(t *testing.T) {
	var queries []string
	reset := time.Now().Add(time.Hour).Unix()
	gh := httpGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("If-None-Match") == `W/"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `W/"v1"`)
		w.Header().Set("X-RateLimit-Remaining", "4321")
		w.Header().Set("X-RateLimit-Reset", jsonInt(reset))
		w.Header().Set("Link", `<https://api.github.com/x?page=2>; rel="next"`)
		_, _ = io.WriteString(w, `[
			{"number":7,"node_id":"I_7","title":"Crash","body":"It crashes.","state":"open","html_url":"https://github.com/acme/bakery/issues/7","updated_at":"2026-11-28T10:00:00Z","labels":[{"name":"bug"}],"assignees":[{"login":"octocat"}]},
			{"number":8,"title":"A pull request","state":"open","updated_at":"2026-11-28T11:00:00Z","pull_request":{}}
		]`)
	})
	since := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	pg, err := gh.ListChanged(ctx(t), "acme/bakery", board.ListQuery{Since: since})
	if err != nil {
		t.Fatal(err)
	}
	if len(pg.Issues) != 1 || pg.Issues[0].Number != 7 || pg.Issues[0].Labels[0] != "bug" || pg.Issues[0].Assignees[0] != "octocat" || pg.NextPage != 2 || pg.ETag != `W/"v1"` {
		t.Fatalf("page = %+v", pg)
	}
	if !pg.Rate.Known || pg.Rate.Remaining != 4321 || pg.Rate.Reset.Unix() != reset {
		t.Fatalf("rate = %+v", pg.Rate)
	}
	q := queries[0]
	for _, want := range []string{"state=all", "sort=updated", "direction=asc", "per_page=100", "since=2026-11-27T00%3A00%3A00Z"} {
		if !strings.Contains(q, want) {
			t.Fatalf("query %q lacks %s", q, want)
		}
	}
	pg, err = gh.ListChanged(ctx(t), "acme/bakery", board.ListQuery{Since: since, ETag: `W/"v1"`})
	if err != nil || !pg.NotModified {
		t.Fatalf("a matching ETag must come back as not modified: %+v %v", pg, err)
	}
	pg, err = gh.ListChanged(ctx(t), "acme/bakery", board.ListQuery{Since: since, ETag: `W/"v1"`, Page: 2})
	if err != nil || pg.NotModified {
		t.Fatalf("the ETag only applies to the first page: %+v %v", pg, err)
	}
}

func jsonInt(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestHTTPRateLimitBecomesATypedErrorWithTheResetTime(t *testing.T) {
	reset := time.Now().Add(25 * time.Minute).Unix()
	gh := httpGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", jsonInt(reset))
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"API rate limit exceeded"}`)
	})
	_, err := gh.ListChanged(ctx(t), "acme/bakery", board.ListQuery{})
	var rl *board.RateLimitError
	if !errors.As(err, &rl) || rl.RetryAfter.Unix() != reset {
		t.Fatalf("err = %v", err)
	}
	secondary := httpGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	_, err = secondary.CreateIssue(ctx(t), "acme/bakery", board.IssueInput{Title: "x"})
	if !errors.As(err, &rl) || time.Until(rl.RetryAfter) < 60*time.Second {
		t.Fatalf("a Retry-After header must be honoured: %v", err)
	}
	forbidden := httpGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"message":"Resource not accessible by integration"}`)
	})
	_, err = forbidden.CreateIssue(ctx(t), "acme/bakery", board.IssueInput{Title: "x"})
	var se *board.StatusError
	if !errors.As(err, &se) || se.Status != 403 || errors.As(err, &rl) {
		t.Fatalf("a plain 403 is not a rate limit: %v", err)
	}
}

func TestHTTPCreateDropsRefusedAssigneesAndLabels(t *testing.T) {
	var bodies []map[string]any
	gh := httpGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		bodies = append(bodies, b)
		if _, has := b["assignees"]; has {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"message":"Validation Failed"}`)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"number":12,"node_id":"I_12","title":"T","state":"open","html_url":"https://github.com/acme/bakery/issues/12","updated_at":"2026-11-28T10:00:00Z","labels":[{"name":"ux"}]}`)
	})
	iss, err := gh.CreateIssue(ctx(t), "acme/bakery", board.IssueInput{Title: "T", Body: "b", Labels: []string{"ux"}, Assignees: []string{"nobody"}})
	if err != nil || iss.Number != 12 || len(bodies) != 2 {
		t.Fatalf("%+v %v bodies=%v", iss, err, bodies)
	}
	if _, has := bodies[1]["assignees"]; has || bodies[1]["title"] != "T" {
		t.Fatalf("retry body = %v", bodies[1])
	}
	if _, err := gh.CreateIssue(ctx(t), "not-a-repo", board.IssueInput{Title: "T"}); !errors.Is(err, board.ErrInvalid) {
		t.Fatalf("bad repository err = %v", err)
	}
}

func TestHTTPChecksCommentsAndPulls(t *testing.T) {
	gh := httpGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/pulls/5"):
			_, _ = io.WriteString(w, `{"number":5,"html_url":"https://github.com/acme/bakery/pull/5","state":"open","merged":false,"draft":true,"head":{"sha":"abc"}}`)
		case strings.HasSuffix(r.URL.Path, "/check-runs"):
			_, _ = io.WriteString(w, `{"check_runs":[{"name":"build","status":"completed","conclusion":"success"},{"name":"unit","status":"completed","conclusion":"failure","html_url":"https://ci/unit"},{"name":"lint","status":"in_progress"}]}`)
		case strings.HasSuffix(r.URL.Path, "/status"):
			_, _ = io.WriteString(w, `{"statuses":[{"context":"deploy","state":"success"},{"context":"e2e","state":"error","target_url":"https://ci/e2e"}]}`)
		case strings.HasSuffix(r.URL.Path, "/pulls/5/comments"):
			_, _ = io.WriteString(w, `[{"id":1,"body":"Handle empty cart","path":"cart.go","created_at":"2026-11-28T10:00:00Z","html_url":"u1","user":{"login":"rev","type":"User"}},
				{"id":2,"body":"old","created_at":"2026-11-20T10:00:00Z","user":{"login":"rev","type":"User"}},
				{"id":3,"body":"bot noise","created_at":"2026-11-28T10:00:00Z","user":{"login":"ci","type":"Bot"}}]`)
		case strings.HasSuffix(r.URL.Path, "/issues/5/comments"):
			_, _ = io.WriteString(w, `[{"id":4,"body":"LGTM <!-- t12-board:bi_1 -->","created_at":"2026-11-28T11:00:00Z","user":{"login":"x","type":"User"}},{"id":5,"body":"Please rename","created_at":"2026-11-28T12:00:00Z","user":{"login":"rev","type":"User"}}]`)
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	})
	pr, err := gh.PullRequest(ctx(t), "acme/bakery", 5)
	if err != nil || pr.HeadSHA != "abc" || !pr.Draft || pr.Merged {
		t.Fatalf("%+v %v", pr, err)
	}
	checks, err := gh.Checks(ctx(t), "acme/bakery", "abc")
	if err != nil {
		t.Fatal(err)
	}
	passed, total := checks.Counts()
	failed := checks.Failed()
	if passed != 2 || total != 5 || len(failed) != 2 || failed[0].Name != "unit" || failed[1].Name != "e2e" {
		t.Fatalf("checks = %+v", checks)
	}
	comments, err := gh.PullComments(ctx(t), "acme/bakery", 5, time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC))
	if err != nil || len(comments) != 2 || comments[0].Body != "Handle empty cart" || comments[1].Body != "Please rename" {
		t.Fatalf("comments = %+v %v", comments, err)
	}
}
