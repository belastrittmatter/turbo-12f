package ghissue_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
)

func TestParseRefAcceptsIssuesAndRejectsPullRequestsAndMalformedInputs(t *testing.T) {
	t.Parallel()
	valid := map[string]struct{ ref, url string }{
		"acme/shop#42":                                               {"acme/shop#42", "https://github.com/acme/shop/issues/42"},
		"  org-1/my.repo_v2#7  ":                                     {"org-1/my.repo_v2#7", "https://github.com/org-1/my.repo_v2/issues/7"},
		"https://github.com/acme/shop/issues/123":                    {"acme/shop#123", "https://github.com/acme/shop/issues/123"},
		"https://www.github.com/acme/shop/issues/123/":               {"acme/shop#123", "https://github.com/acme/shop/issues/123"},
		"https://github.com/acme/shop/issues/123#issuecomment-99999": {"acme/shop#123", "https://github.com/acme/shop/issues/123"},
	}
	for raw, want := range valid {
		got, err := ghissue.ParseRef(raw)
		if err != nil {
			t.Fatalf("%q: unexpected error: %v", raw, err)
		}
		if got.String() != want.ref || got.HTMLURL() != want.url {
			t.Errorf("%q: got (%q, %q), want (%q, %q)", raw, got.String(), got.HTMLURL(), want.ref, want.url)
		}
	}

	invalid := []struct {
		raw  string
		kind ghissue.ErrorKind
	}{
		{"", ghissue.KindInvalid},
		{"#123", ghissue.KindInvalid},
		{"acme/shop", ghissue.KindInvalid},
		{"acme/shop#0", ghissue.KindInvalid},
		{"acme/shop#-1", ghissue.KindInvalid},
		{"acme#1", ghissue.KindInvalid},
		{"gitlab.com/a/b/c#1", ghissue.KindInvalid},
		{"http://github.com/acme/shop/issues/1", ghissue.KindInvalid},
		{"https://gitlab.com/acme/shop/-/issues/1", ghissue.KindInvalid},
		{"https://github.com/acme/shop/issues/new", ghissue.KindInvalid},
		{"https://github.com/acme/shop/issues/0", ghissue.KindInvalid},
		{"https://github.com/acme/shop/issues/12/edit", ghissue.KindInvalid},
		{"https://user@github.com/acme/shop/issues/12", ghissue.KindInvalid},
		{"https://github.com/acme/shop/pull/45", ghissue.KindPullRequest},
		{"https://github.com/acme/shop/pull/45/files", ghissue.KindPullRequest},
	}
	for _, tc := range invalid {
		_, err := ghissue.ParseRef(tc.raw)
		if err == nil {
			t.Errorf("%q: expected error (%s), got nil", tc.raw, tc.kind)
			continue
		}
		var gerr *ghissue.Error
		if !errors.As(err, &gerr) || gerr.Kind != tc.kind {
			t.Errorf("%q: got error %v, want kind %s", tc.raw, err, tc.kind)
		}
	}
}

func TestReadWithFetchesMetadataMarkdownAndPaginatedCommentsBounded(t *testing.T) {
	t.Parallel()
	var calls []string
	fixedNow := func() time.Time { return time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC) }

	makeBatch := func(start, count int) string {
		items := make([]map[string]any, 0, count)
		for i := range count {
			n := start + i
			items = append(items, map[string]any{
				"id":         n,
				"user":       map[string]any{"login": fmt.Sprintf("user%d", n)},
				"body":       fmt.Sprintf("Comment number %d", n),
				"created_at": "2026-11-25T10:00:00Z",
			})
		}
		raw, _ := json.Marshal(items)
		return string(raw)
	}

	body := "## Details\n\n| Col A | Col B |\n| --- | --- |\n| 1 | 2 |\n\n- [x] Done\n- [ ] Todo\n\n```go\nfmt.Println(\"hi\")\n```\n\n![diagram](https://example.com/diagram.png)"
	run := func(_ context.Context, args ...string) (string, string, error) {
		path := args[len(args)-1]
		calls = append(calls, path)
		switch path {
		case "repos/acme/shop/issues/12":
			payload, _ := json.Marshal(map[string]any{
				"number":   12,
				"html_url": "https://github.com/acme/shop/issues/12",
				"title":    "Add wishlist page",
				"body":     body,
				"state":    "open",
				"user":     map[string]any{"login": "alice"},
				"labels":   []map[string]any{{"name": "enhancement"}, {"name": "ui"}},
				"comments": 105,
			})
			return string(payload), "", nil
		case "repos/acme/shop/issues/12/comments?per_page=100&page=1":
			return makeBatch(1, 100), "", nil
		case "repos/acme/shop/issues/12/comments?per_page=100&page=2":
			return makeBatch(101, 5), "", nil
		default:
			return "", "unexpected path " + path, errors.New("unexpected call")
		}
	}

	issue, err := ghissue.ReadWith(context.Background(), run, fixedNow, "https://github.com/acme/shop/issues/12")
	if err != nil {
		t.Fatal(err)
	}
	if issue.Ref != "acme/shop#12" || issue.Author != "alice" || issue.State != "open" || len(issue.Labels) != 2 {
		t.Fatalf("unexpected issue metadata: %+v", issue)
	}
	if !issue.Truncated || issue.TotalComments != 105 || len(issue.Comments) != ghissue.MaxComments {
		t.Fatalf("comments truncation mismatch: truncated=%v total=%d kept=%d", issue.Truncated, issue.TotalComments, len(issue.Comments))
	}
	if issue.Comments[0].ID != 76 || issue.Comments[29].ID != 105 {
		t.Errorf("kept comment range = %d..%d, want 76..105", issue.Comments[0].ID, issue.Comments[29].ID)
	}
	if len(calls) != 3 {
		t.Errorf("calls = %v, want 3 api calls", calls)
	}

	formatted := issue.FormatInput("Focus on mobile first.")
	for _, want := range []string{
		"[acme/shop#12](https://github.com/acme/shop/issues/12)",
		"Add wishlist page",
		"@alice",
		"enhancement, ui",
		"| Col A | Col B |",
		"- [ ] Todo",
		"```go",
		"![diagram](https://example.com/diagram.png)",
		"older comments omitted",
		"Comment number 76",
		"Comment number 105",
		"### Additional notes",
		"Focus on mobile first.",
	} {
		if !strings.Contains(formatted, want) {
			t.Errorf("formatted prompt missing %q", want)
		}
	}
	if strings.Contains(formatted, "Comment number 1\n") {
		t.Errorf("formatted prompt unexpectedly kept oldest comment 1")
	}
}

func TestReadWithHandlesClosedIssuesEmptyBodiesAndByteLimit(t *testing.T) {
	t.Parallel()
	t.Run("closed empty issue with zero comments", func(t *testing.T) {
		t.Parallel()
		calls := 0
		run := func(_ context.Context, args ...string) (string, string, error) {
			calls++
			return `{"number":9,"html_url":"https://github.com/acme/shop/issues/9","title":"Fix checkout total","body":"","state":"closed","state_reason":"completed","user":{"login":"bob"},"labels":[],"comments":0}`, "", nil
		}
		issue, err := ghissue.ReadWith(context.Background(), run, time.Now, "acme/shop#9")
		if err != nil {
			t.Fatal(err)
		}
		if calls != 1 {
			t.Errorf("calls = %d, want 1 (skip comments API when count=0)", calls)
		}
		text := issue.FormatInput("")
		if !strings.Contains(text, "closed (completed)") || !strings.Contains(text, "already closed") || !strings.Contains(text, "(No issue description provided.)") {
			t.Errorf("closed empty issue formatting unexpected:\n%s", text)
		}
	})

	t.Run("huge body inside code fence stays under 64 KiB with closed fence", func(t *testing.T) {
		t.Parallel()
		hugeBody := "Intro\n\n```txt\n" + strings.Repeat("a", 80*1024) + "\n```"
		run := func(_ context.Context, args ...string) (string, string, error) {
			raw, _ := json.Marshal(map[string]any{
				"number":   15,
				"html_url": "https://github.com/acme/shop/issues/15",
				"title":    "Large spec",
				"body":     hugeBody,
				"state":    "open",
				"user":     map[string]any{"login": "carol"},
				"comments": 0,
			})
			return string(raw), "", nil
		}
		issue, err := ghissue.ReadWith(context.Background(), run, time.Now, "acme/shop#15")
		if err != nil {
			t.Fatal(err)
		}
		if !issue.Truncated || !strings.Contains(issue.TruncationReason, "64 KiB") {
			t.Fatalf("expected 64 KiB truncation note, got truncated=%v reason=%q", issue.Truncated, issue.TruncationReason)
		}
		rendered := issue.FormatInput("")
		if len(rendered) > ghissue.MaxTotalBytes {
			t.Errorf("rendered length %d exceeds MaxTotalBytes %d", len(rendered), ghissue.MaxTotalBytes)
		}
		if strings.Count(rendered, "```")%2 != 0 {
			t.Errorf("truncated markdown left unclosed code fence")
		}
	})

	t.Run("large comments hit 64 KiB cap and keep newest comments within budget", func(t *testing.T) {
		t.Parallel()
		comments := make([]map[string]any, 0, 20)
		for i := range 20 {
			comments = append(comments, map[string]any{
				"id":   i + 1,
				"user": map[string]any{"login": "dev"},
				"body": fmt.Sprintf("Marker-%02d: %s", i+1, strings.Repeat("x", 5000)),
			})
		}
		run := func(_ context.Context, args ...string) (string, string, error) {
			path := args[len(args)-1]
			if strings.HasSuffix(path, "/issues/20") {
				return `{"number":20,"html_url":"https://github.com/acme/shop/issues/20","title":"Many big comments","body":"Main issue","state":"open","user":{"login":"dev"},"comments":20}`, "", nil
			}
			raw, _ := json.Marshal(comments)
			return string(raw), "", nil
		}
		issue, err := ghissue.ReadWith(context.Background(), run, time.Now, "acme/shop#20")
		if err != nil {
			t.Fatal(err)
		}
		if !issue.Truncated || len(issue.Comments) == 0 || len(issue.Comments) >= 20 {
			t.Fatalf("expected partial comments due to 64 KiB limit, got truncated=%v len=%d", issue.Truncated, len(issue.Comments))
		}
		rendered := issue.FormatInput("")
		if len(rendered) > ghissue.MaxTotalBytes {
			t.Errorf("rendered length %d exceeds MaxTotalBytes %d", len(rendered), ghissue.MaxTotalBytes)
		}
		if !strings.Contains(rendered, "Marker-20:") || strings.Contains(rendered, "Marker-01:") {
			t.Errorf("expected newest comment kept and oldest dropped")
		}
	})
}

func TestReadWithRejectsPullRequestObjectsAndClassifiesErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		stdout, stderr string
		err            error
		wantKind       ghissue.ErrorKind
		wantSubstr     string
	}{
		"pull request object": {
			stdout:     `{"number":5,"html_url":"https://github.com/acme/shop/pull/5","title":"PR","pull_request":{"url":"https://api.github.com/repos/acme/shop/pulls/5"}}`,
			wantKind:   ghissue.KindPullRequest,
			wantSubstr: "pull request",
		},
		"gh missing": {
			err:        exec.ErrNotFound,
			wantKind:   ghissue.KindAuth,
			wantSubstr: "gh auth login",
		},
		"auth expired": {
			stdout:     `{"message":"Bad credentials","status":"401"}`,
			stderr:     "gh: Bad credentials (HTTP 401)",
			err:        errors.New("exit status 1"),
			wantKind:   ghissue.KindAuth,
			wantSubstr: "gh auth login",
		},
		"not logged in": {
			stderr:     "To get started with GitHub CLI, please run:  gh auth login",
			err:        errors.New("exit status 1"),
			wantKind:   ghissue.KindAuth,
			wantSubstr: "gh auth login",
		},
		"rate limited": {
			stdout:     `{"message":"API rate limit exceeded for user","status":"403"}`,
			stderr:     "gh: API rate limit exceeded (HTTP 403)",
			err:        errors.New("exit status 1"),
			wantKind:   ghissue.KindRateLimit,
			wantSubstr: "rate limit",
		},
		"not found or private": {
			stdout:     `{"message":"Not Found","status":"404"}`,
			stderr:     "gh: Not Found (HTTP 404)",
			err:        errors.New("exit status 1"),
			wantKind:   ghissue.KindNotFound,
			wantSubstr: "not found",
		},
		"forbidden saml": {
			stdout:     `{"message":"Resource protected by organization SAML enforcement","status":"403"}`,
			stderr:     "gh: Resource protected by organization SAML enforcement (HTTP 403)",
			err:        errors.New("exit status 1"),
			wantKind:   ghissue.KindForbidden,
			wantSubstr: "denied access",
		},
		"timeout": {
			err:        context.DeadlineExceeded,
			wantKind:   ghissue.KindUnavailable,
			wantSubstr: "timed out",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			run := func(_ context.Context, _ ...string) (string, string, error) {
				return tc.stdout, tc.stderr, tc.err
			}
			_, err := ghissue.ReadWith(context.Background(), run, time.Now, "acme/shop#5")
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			var gerr *ghissue.Error
			if !errors.As(err, &gerr) || gerr.Kind != tc.wantKind || !strings.Contains(strings.ToLower(err.Error()), tc.wantSubstr) {
				t.Errorf("got (%v, kind=%v), want kind=%s containing %q", err, gerr, tc.wantKind, tc.wantSubstr)
			}
		})
	}
}

func TestReadWithAcceptsRepoOrOwnerNamedPullAndRejectsPullURLPath(t *testing.T) {
	t.Parallel()
	t.Run("accepts owner or repo named pull", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			raw     string
			wantRef string
			wantURL string
		}{
			{"https://github.com/acme/pull/issues/1", "acme/pull#1", "https://github.com/acme/pull/issues/1"},
			{"https://github.com/pull/app/issues/7", "pull/app#7", "https://github.com/pull/app/issues/7"},
		} {
			run := func(_ context.Context, _ ...string) (string, string, error) {
				raw, _ := json.Marshal(map[string]any{
					"number":   1,
					"html_url": tc.wantURL,
					"title":    "Valid issue in pull repo",
					"body":     "Issue body",
					"state":    "open",
					"user":     map[string]any{"login": "alice"},
					"comments": 0,
				})
				return string(raw), "", nil
			}
			got, err := ghissue.ReadWith(context.Background(), run, time.Now, tc.raw)
			if err != nil {
				t.Fatalf("%s: unexpected error: %v", tc.raw, err)
			}
			if got.Ref != tc.wantRef || got.URL != tc.wantURL {
				t.Errorf("%s: got (%q, %q), want (%q, %q)", tc.raw, got.Ref, got.URL, tc.wantRef, tc.wantURL)
			}
		}
	})

	t.Run("rejects pull or pulls HTML URL paths even without pull_request key", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			ref     string
			htmlURL string
		}{
			{"acme/shop#5", "https://github.com/acme/shop/pull/5"},
			{"acme/shop#6", "https://github.com/acme/shop/pulls/6"},
			{"acme/pull#8", "https://github.com/acme/pull/pull/8"},
		} {
			run := func(_ context.Context, _ ...string) (string, string, error) {
				raw, _ := json.Marshal(map[string]any{
					"number":   5,
					"html_url": tc.htmlURL,
					"title":    "Pull request",
					"body":     "",
					"state":    "open",
					"user":     map[string]any{"login": "bob"},
					"comments": 0,
				})
				return string(raw), "", nil
			}
			_, err := ghissue.ReadWith(context.Background(), run, time.Now, tc.ref)
			var gerr *ghissue.Error
			if !errors.As(err, &gerr) || gerr.Kind != ghissue.KindPullRequest {
				t.Errorf("%s (%s): got error %v, want KindPullRequest", tc.ref, tc.htmlURL, err)
			}
		}
	})
}

func TestMultiIssueHelpersAndListIssuesWithPRFilter(t *testing.T) {
	if got := ghissue.MaxIssues(0); got != ghissue.DefaultMaxIssues {
		t.Fatalf("default MaxIssues = %d, want %d", got, ghissue.DefaultMaxIssues)
	}
	t.Setenv(ghissue.MaxIssuesEnv, "9")
	if got := ghissue.MaxIssues(0); got != 9 {
		t.Fatalf("env MaxIssues = %d, want 9", got)
	}
	if got := ghissue.MaxIssues(12); got != 12 {
		t.Fatalf("override MaxIssues = %d, want 12", got)
	}
	if got := ghissue.MaxIssues(99); got != ghissue.MaxIssuesCap {
		t.Fatalf("clamped MaxIssues = %d, want %d", got, ghissue.MaxIssuesCap)
	}

	t.Setenv(ghissue.MaxIssuesEnv, "")
	ref, err := ghissue.ParseRefInRepo("#42", "acme/shop")
	if err != nil || ref.String() != "acme/shop#42" {
		t.Fatalf("ParseRefInRepo #42: %+v err=%v", ref, err)
	}
	if _, err := ghissue.ParseRefInRepo("other/repo#42", "acme/shop"); err == nil || !strings.Contains(err.Error(), "not selected repository") {
		t.Fatalf("expected cross-repo error, got %v", err)
	}
	if err := ghissue.ValidateCount(6, 5); err == nil || !strings.Contains(err.Error(), "maximum allowed is 5") {
		t.Fatalf("expected count cap error, got %v", err)
	}

	var gotPath string
	run := func(_ context.Context, args ...string) (string, string, error) {
		gotPath = args[len(args)-1]
		raw, _ := json.Marshal([]map[string]any{
			{"number": 10, "title": "Fix header", "state": "open", "html_url": "https://github.com/acme/shop/issues/10", "user": map[string]any{"login": "alice"}, "labels": []map[string]any{{"name": "bug"}}, "updated_at": "2026-11-26T00:00:00Z"},
			{"number": 11, "title": "Ignore PR", "state": "open", "html_url": "https://github.com/acme/shop/pull/11", "pull_request": map[string]any{"url": "https://api.github.com/..."}, "user": map[string]any{"login": "bob"}},
			{"number": 12, "title": "Dark mode toggle", "state": "open", "html_url": "https://github.com/acme/shop/issues/12", "user": map[string]any{"login": "carol"}, "labels": []map[string]any{{"name": "enhancement"}}},
		})
		return string(raw), "", nil
	}
	items, err := ghissue.ListIssuesWith(context.Background(), run, "acme/shop", "open", "header", 10)
	if err != nil {
		t.Fatalf("ListIssuesWith: %v", err)
	}
	if !strings.Contains(gotPath, "repos/acme/shop/issues?state=open") || len(items) != 1 || items[0].Number != 10 {
		t.Fatalf("unexpected ListIssuesWith path=%q items=%+v", gotPath, items)
	}
	allOpen, err := ghissue.ListIssuesWith(context.Background(), run, "acme/shop", "open", "", 10)
	if err != nil || len(allOpen) != 2 {
		t.Fatalf("expected PR filtered leaving 2 issues, err=%v got=%+v", err, allOpen)
	}

	single := ghissue.Issue{Ref: "acme/shop#10", URL: "https://github.com/acme/shop/issues/10", Title: "Fix header", State: "open"}
	if ghissue.FormatInputs([]ghissue.Issue{single}, "extra") != single.FormatInput("extra") {
		t.Fatal("single issue FormatInputs diverged from FormatInput")
	}
	multi := ghissue.FormatInputs([]ghissue.Issue{single, {Ref: "acme/shop#12", URL: "https://github.com/acme/shop/issues/12", Title: "Dark mode", State: "open"}}, "extra")
	if !strings.Contains(multi, "Attached 2 GitHub issues") || !strings.Contains(multi, "Issue 2 of 2: acme/shop#12") || !strings.Contains(multi, "extra") {
		t.Fatalf("unexpected multi FormatInputs:\n%s", multi)
	}

	rateRun := func(_ context.Context, _ ...string) (string, string, error) {
		return `{"message":"API rate limit exceeded"}`, "gh: HTTP 429", errors.New("exit status 1")
	}
	_, rateErr := ghissue.ListIssuesWith(context.Background(), rateRun, "acme/shop", "open", "", 10)
	if rateErr == nil || strings.Contains(rateErr.Error(), "#0") || !strings.Contains(rateErr.Error(), "GitHub repository acme/shop") {
		t.Fatalf("unexpected rate-limit repo error message: %v", rateErr)
	}

	pageCalls := 0
	pagedRun := func(_ context.Context, args ...string) (string, string, error) {
		pageCalls++
		path := args[len(args)-1]
		if strings.Contains(path, "&page=1") {
			prs := make([]map[string]any, 100)
			for i := range prs {
				prs[i] = map[string]any{
					"number":       1000 + i,
					"title":        "PR",
					"html_url":     "https://github.com/acme/shop/pull/1000",
					"pull_request": map[string]any{"url": "https://api.github.com/..."},
				}
			}
			raw, _ := json.Marshal(prs)
			return string(raw), "", nil
		}
		raw, _ := json.Marshal([]map[string]any{
			{"number": 77, "title": "Page two issue", "state": "open", "html_url": "https://github.com/acme/shop/issues/77"},
		})
		return string(raw), "", nil
	}
	paged, err := ghissue.ListIssuesWith(context.Background(), pagedRun, "acme/shop", "open", "", 10)
	if err != nil || pageCalls != 2 || len(paged) != 1 || paged[0].Number != 77 {
		t.Fatalf("expected page 2 fallback to find issue #77 (calls=%d): err=%v got=%+v", pageCalls, err, paged)
	}
}

func TestParseRefsNormalizeIssuesAndSharedByteBudget(t *testing.T) {
	t.Parallel()
	refs, err := ghissue.ParseRefs([]string{" ", "#1", "https://github.com/acme/shop/issues/2", "ACME/SHOP#1", "#3"}, "acme/shop", 5)
	if err != nil {
		t.Fatalf("ParseRefs: %v", err)
	}
	if len(refs) != 3 || refs[0].String() != "acme/shop#1" || refs[1].String() != "acme/shop#2" || refs[2].String() != "acme/shop#3" {
		t.Fatalf("unexpected ParseRefs output: %+v", refs)
	}
	if _, err := ghissue.ParseRefs([]string{"#1", "other/repo#2"}, "acme/shop", 5); err == nil {
		t.Fatal("expected cross-repo ref error from ParseRefs")
	}
	_, capErr := ghissue.ParseRefs([]string{"#1", "#2", "#3"}, "acme/shop", 2)
	if capErr == nil || !errors.Is(capErr, ghissue.ErrTooManyIssues) {
		t.Fatalf("expected ErrTooManyIssues, got %v", capErr)
	}

	if _, err := ghissue.NormalizeIssues([]ghissue.Issue{{Title: "missing"}}, "acme/shop", 5); err == nil {
		t.Fatal("expected missing ref error from NormalizeIssues")
	}
	norm, err := ghissue.NormalizeIssues([]ghissue.Issue{
		{Ref: "#1", Title: "First"},
		{Ref: "acme/shop#1", Title: "Duplicate"},
		{URL: "https://github.com/acme/shop/issues/4", Title: "By URL"},
	}, "acme/shop", 5)
	if err != nil || len(norm) != 2 || norm[0].Title != "First" || norm[1].Ref != "acme/shop#4" || norm[1].State != "open" {
		t.Fatalf("unexpected NormalizeIssues output: err=%v norm=%+v", err, norm)
	}

	origBody := strings.Repeat("b", 60*1024)
	origComment := strings.Repeat("c", 4*1024)
	twenty := make([]ghissue.Issue, 20)
	for i := range twenty {
		twenty[i] = ghissue.Issue{
			Ref:           fmt.Sprintf("acme/shop#%d", i+1),
			URL:           fmt.Sprintf("https://github.com/acme/shop/issues/%d", i+1),
			Repo:          "acme/shop",
			Number:        i + 1,
			Title:         fmt.Sprintf("Issue %d", i+1),
			Body:          origBody,
			State:         "open",
			TotalComments: 1,
			Comments: []ghissue.Comment{
				{ID: int64(i + 1), Author: "alice", Body: origComment},
			},
		}
	}
	out := ghissue.FormatInputs(twenty, "")
	if len(out) > ghissue.MaxTotalBytes {
		t.Fatalf("20-issue FormatInputs len=%d exceeds MaxTotalBytes=%d", len(out), ghissue.MaxTotalBytes)
	}
	if !strings.Contains(out, "shared 64 KiB") {
		t.Fatalf("expected shared 64 KiB notice in multi-issue truncation output")
	}
	for i := range twenty {
		want := fmt.Sprintf("acme/shop#%d", i+1)
		if !strings.Contains(out, want) {
			t.Fatalf("multi-issue output missing %s", want)
		}
		if len(twenty[i].Body) != 60*1024 || len(twenty[i].Comments) != 1 || len(twenty[i].Comments[0].Body) != 4*1024 {
			t.Fatalf("FormatInputs mutated caller issue %d", i)
		}
	}

	singleOut := ghissue.FormatInputsWithBudget([]ghissue.Issue{twenty[0]}, "", ghissue.MaxTotalBytes/10)
	if len(singleOut) > ghissue.MaxTotalBytes/10 {
		t.Fatalf("single-issue tight budget len=%d exceeds budget %d", len(singleOut), ghissue.MaxTotalBytes/10)
	}
}
