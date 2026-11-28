package ghapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckAuthListReposAndGetRepo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/user":
			_, _ = w.Write([]byte(`{"login":"huyhuyhuy8s","name":"Huy"}`))
		case "/user/repos":
			_, _ = w.Write([]byte(`[
				{"full_name":"huyhuyhuy8s/bakery","name":"bakery","owner":{"login":"huyhuyhuy8s"},"default_branch":"main","description":"Cake shop","language":"TypeScript","private":true,"permissions":{"push":true}},
				{"full_name":"huyhuyhuy8s/notes","name":"notes","owner":{"login":"huyhuyhuy8s"},"default_branch":"main","description":"Notes app","language":"Go"}
			]`))
		case "/repos/huyhuyhuy8s/bakery":
			_, _ = w.Write([]byte(`{"full_name":"huyhuyhuy8s/bakery","name":"bakery","owner":{"login":"huyhuyhuy8s"},"default_branch":"main","private":true,"permissions":{"push":true}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{Token: "tok", BaseURL: srv.URL}
	st, err := c.CheckAuth(context.Background())
	if err != nil || !st.Authenticated || st.Login != "huyhuyhuy8s" {
		t.Fatalf("CheckAuth = %+v, %v", st, err)
	}
	repos, err := c.ListRepos(context.Background(), "cake", 10)
	if err != nil || len(repos) != 1 || repos[0].FullName != "huyhuyhuy8s/bakery" {
		t.Fatalf("ListRepos = %+v, %v", repos, err)
	}
	repo, err := c.GetRepo(context.Background(), "huyhuyhuy8s/bakery")
	if err != nil || !repo.Private || !repo.CanPush {
		t.Fatalf("GetRepo = %+v, %v", repo, err)
	}
}

func TestListIssuesFiltersPullRequestsAndReadsIssue(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/app/issues":
			_, _ = w.Write([]byte(`[
				{"number":1,"title":"Real issue","state":"open","html_url":"https://github.com/acme/app/issues/1","user":{"login":"alice"},"labels":[{"name":"bug"}]},
				{"number":2,"title":"PR item","state":"open","html_url":"https://github.com/acme/app/pull/2","user":{"login":"bob"},"pull_request":{"url":"https://api.github.com/repos/acme/app/pulls/2"}}
			]`))
		case "/repos/acme/app/issues/1":
			_, _ = w.Write([]byte(`{"number":1,"title":"Real issue","body":"Details","state":"open","html_url":"https://github.com/acme/app/issues/1","user":{"login":"alice"},"comments":1}`))
		case "/repos/acme/app/issues/1/comments":
			_, _ = w.Write([]byte(`[{"id":10,"user":{"login":"carol"},"body":"Confirmed","created_at":"2026-11-28T00:00:00Z"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{Token: "tok", BaseURL: srv.URL}
	list, err := c.ListIssues(context.Background(), "acme/app", "open", "", 10)
	if err != nil || len(list) != 1 || list[0].Number != 1 {
		t.Fatalf("ListIssues = %+v, %v", list, err)
	}
	iss, err := c.ReadIssue(context.Background(), "acme/app#1")
	if err != nil || iss.Title != "Real issue" || len(iss.Comments) != 1 || iss.Comments[0].Author != "carol" {
		t.Fatalf("ReadIssue = %+v, %v", iss, err)
	}
}

func TestCreateIssueRetriesWithoutLabelsOn422(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/repos/acme/app/issues" {
			http.NotFound(w, r)
			return
		}
		calls++
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		if _, hasLabels := body["labels"]; hasLabels {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"message":"Validation Failed"}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"number":7,"title":"[Plan] Shop","state":"open","html_url":"https://github.com/acme/app/issues/7","user":{"login":"huy"}}`))
	}))
	defer srv.Close()

	c := &Client{Token: "tok", BaseURL: srv.URL}
	iss, err := c.CreateIssue(context.Background(), "acme/app", "[Plan] Shop", "Plan body", []string{"turbo-12f", "plan"})
	if err != nil {
		t.Fatalf("CreateIssue: %v", err)
	}
	if calls != 2 || iss.Number != 7 || iss.Ref != "acme/app#7" || iss.URL != "https://github.com/acme/app/issues/7" {
		t.Fatalf("CreateIssue = %+v (calls=%d)", iss, calls)
	}
}

func TestCreateIssueWithOptionsCommentAndClose(t *testing.T) {
	var sawAssignees, sawComment, sawClose bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/issues":
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			if _, ok := body["assignees"]; ok {
				sawAssignees = true
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"message":"Validation Failed"}`))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"number":12,"title":"[Need Decision] Auth","state":"open","html_url":"https://github.com/acme/app/issues/12","labels":[{"name":"need-decision"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/issues/12/comments":
			sawComment = strings.Contains(string(raw), "Recorded decision")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":1}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/acme/app/issues/12":
			sawClose = strings.Contains(string(raw), `"closed"`)
			_, _ = w.Write([]byte(`{"number":12,"state":"closed"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{Token: "tok", BaseURL: srv.URL}
	iss, err := c.CreateIssueWithOptions(context.Background(), "acme/app", IssueCreateOptions{
		Title:     "[Need Decision] Auth",
		Body:      "Choose auth",
		Labels:    []string{"need-decision"},
		Assignees: []string{"unknown-user"},
	})
	if err != nil {
		t.Fatalf("CreateIssueWithOptions: %v", err)
	}
	if !sawAssignees || iss.Number != 12 || len(iss.Labels) != 1 || iss.Labels[0] != "need-decision" {
		t.Fatalf("unexpected issue result: %+v (sawAssignees=%v)", iss, sawAssignees)
	}
	if err := c.CreateIssueComment(context.Background(), "acme/app", 12, "Recorded decision"); err != nil {
		t.Fatalf("CreateIssueComment: %v", err)
	}
	if err := c.CloseIssue(context.Background(), "acme/app", 12); err != nil {
		t.Fatalf("CloseIssue: %v", err)
	}
	if !sawComment || !sawClose {
		t.Fatalf("expected comment (%v) and close (%v)", sawComment, sawClose)
	}
}

func TestGetFileContentAndWorkflowDispatch(t *testing.T) {
	var dispatched map[string]any
	var cancelled bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/contents/.t12/product.json":
			_, _ = w.Write([]byte(`{"encoding":"base64","content":"eyJuYW1lIjoiYXBwIn0="}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/factory/actions/workflows/t12-worker.yml/dispatches":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &dispatched)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/factory/actions/runs/42":
			_, _ = w.Write([]byte(`{"id":42,"status":"in_progress"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/factory/actions/runs/42/cancel":
			cancelled = true
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{Token: "tok", BaseURL: srv.URL}
	data, ok, err := c.GetFileContent(context.Background(), "acme/app", ".t12/product.json", "staging")
	if err != nil || !ok || string(data) != `{"name":"app"}` {
		t.Fatalf("GetFileContent = %q, %v, %v", string(data), ok, err)
	}
	if err := c.DispatchWorkflow(context.Background(), "acme/factory", "t12-worker.yml", "main", map[string]string{"action": "run"}); err != nil {
		t.Fatalf("DispatchWorkflow: %v", err)
	}
	if dispatched["ref"] != "main" {
		t.Fatalf("dispatched = %+v", dispatched)
	}
	run, err := c.GetWorkflowRun(context.Background(), "acme/factory", 42)
	if err != nil || run.Status != "in_progress" {
		t.Fatalf("GetWorkflowRun = %+v, %v", run, err)
	}
	if err := c.CancelWorkflowRun(context.Background(), "acme/factory", 42); err != nil || !cancelled {
		t.Fatalf("CancelWorkflowRun: %v, cancelled=%v", err, cancelled)
	}
}

func TestMilestonesBoardIssuesUpdatesAndPullRequests(t *testing.T) {
	var createdMilestone, updatedIssue, createdPR, updatedPR bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/milestones":
			_, _ = w.Write([]byte(`[{"number":3,"title":"Sprint 1","state":"open"}]`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/milestones":
			createdMilestone = true
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"number":4,"title":"` + body["title"].(string) + `","state":"open"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/issues":
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			if _, ok := body["milestone"]; ok {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"message":"Validation Failed"}`))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"number":21,"title":"[t1] Base","state":"open","html_url":"https://github.com/acme/app/issues/21"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/acme/app/issues/21":
			updatedIssue = strings.Contains(string(raw), `"status:done"`) && strings.Contains(string(raw), `"closed"`)
			_, _ = w.Write([]byte(`{"number":21,"state":"closed"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			_, _ = w.Write([]byte(`[
				{"number":21,"title":"[t1] Base","state":"open","html_url":"https://github.com/acme/app/issues/21","labels":[{"name":"status:in-qc"}],"assignees":[{"login":"ba-lead"}],"milestone":{"number":3,"title":"Sprint 1"}},
				{"number":22,"title":"PR item","state":"open","pull_request":{"url":"https://api.github.com/repos/acme/app/pulls/22"}}
			]`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/pulls":
			createdPR = strings.Contains(string(raw), `"t12/req-1/t1"`) && strings.Contains(string(raw), `"staging"`)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"number":30,"title":"[t1] Base","state":"open","html_url":"https://github.com/acme/app/pull/30","head":{"ref":"t12/req-1/t1"},"base":{"ref":"staging"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls":
			_, _ = w.Write([]byte(`[{"number":30,"title":"[t1] Base","state":"closed","merged_at":"2026-11-28T10:00:00Z","html_url":"https://github.com/acme/app/pull/30","head":{"ref":"t12/req-1/t1"},"base":{"ref":"staging"}}]`))
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/acme/app/pulls/30":
			updatedPR = strings.Contains(string(raw), "QC passed")
			_, _ = w.Write([]byte(`{"number":30,"state":"open"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{Token: "tok", BaseURL: srv.URL}
	ctx := context.Background()

	ms1, err := c.EnsureMilestone(ctx, "acme/app", "sprint 1", "")
	if err != nil || ms1.Number != 3 || createdMilestone {
		t.Fatalf("EnsureMilestone existing = %+v, err=%v, created=%v", ms1, err, createdMilestone)
	}
	ms2, err := c.EnsureMilestone(ctx, "acme/app", "Sprint 2", "Second checkpoint")
	if err != nil || ms2.Number != 4 || !createdMilestone {
		t.Fatalf("EnsureMilestone create = %+v, err=%v, created=%v", ms2, err, createdMilestone)
	}
	iss, err := c.CreateIssueWithOptions(ctx, "acme/app", IssueCreateOptions{
		Title:     "[t1] Base",
		Body:      "Details",
		Milestone: 99,
	})
	if err != nil || iss.Number != 21 {
		t.Fatalf("CreateIssueWithOptions fallback = %+v, err=%v", iss, err)
	}
	if err := c.UpdateIssue(ctx, "acme/app", 21, IssueUpdateOptions{State: "closed", Labels: []string{"feature", "status:done"}}); err != nil || !updatedIssue {
		t.Fatalf("UpdateIssue err=%v updated=%v", err, updatedIssue)
	}
	board, err := c.ListBoardIssues(ctx, "acme/app", "all")
	if err != nil || len(board) != 1 || board[0].Milestone != "Sprint 1" || len(board[0].Assignees) != 1 || board[0].Assignees[0] != "ba-lead" {
		t.Fatalf("ListBoardIssues = %+v, err=%v", board, err)
	}
	pr, err := c.CreatePullRequest(ctx, "acme/app", PullRequestCreateOptions{
		Title: "[t1] Base", Body: "Closes #21", Head: "t12/req-1/t1", Base: "staging",
	})
	if err != nil || pr.Number != 30 || !createdPR {
		t.Fatalf("CreatePullRequest = %+v, err=%v, createdPR=%v", pr, err, createdPR)
	}
	prs, err := c.ListPullRequests(ctx, "acme/app", "all", "t12/req-1/t1", "staging")
	if err != nil || len(prs) != 1 || !prs[0].Merged {
		t.Fatalf("ListPullRequests = %+v, err=%v", prs, err)
	}
	if err := c.UpdatePullRequest(ctx, "acme/app", 30, "", "QC passed", ""); err != nil || !updatedPR {
		t.Fatalf("UpdatePullRequest err=%v updatedPR=%v", err, updatedPR)
	}
}
