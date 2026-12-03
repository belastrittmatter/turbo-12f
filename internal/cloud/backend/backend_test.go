package backend

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/cloudstate"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/kanban"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/llm"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

func TestBackendRunAskConnectAndDispatch(t *testing.T) {
	t.Setenv(connections.SharedEnv, "1")
	var dispatchedAction string
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"login":"huyhuyhuy8s"}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/repos/acme/app/contents/"):
			http.NotFound(w, r)
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/dispatches"):
			var body struct {
				Inputs map[string]string `json:"inputs"`
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			dispatchedAction = body.Inputs["action"]
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghSrv.Close()

	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		args := map[string]any{
			"message": "What kind of blog?",
			"must_haves": map[string]any{
				"goal": map[string]any{"text": "bakery blog", "quote": "bakery blog"},
			},
			"questions": []map[string]any{
				{"must_have": "users", "text": "Who reads it?", "recommended": "Local customers and the owner"},
				{"must_have": "pages", "text": "Which pages?", "recommended": "Home, Post, About"},
				{"must_have": "core_journey", "text": "Main journey?", "recommended": "Browse and read posts"},
				{"must_have": "look", "text": "Visual look?", "recommended": "Warm cream and brown serif"},
				{"must_have": "out_of_scope", "text": "What is out of scope?", "recommended": "No online payments"},
			},
			"defaults_used": []string{},
			"change": map[string]any{
				"id":       "bakery-blog",
				"title":    "Bakery blog",
				"why":      "Share bakery stories",
				"glossary": []map[string]any{{"term": "Post", "meaning": "A baked goods article"}},
				"capabilities": []map[string]any{{
					"name":  "blog-home",
					"story": "As a visitor, I want to read posts, so that I learn about daily bakes.",
					"type":  "feature",
					"requirements": []map[string]any{{
						"id":       "BLOG-REQ-001",
						"title":    "Show posts",
						"text":     "The home page SHALL list recent posts.",
						"priority": "must",
						"source":   "said",
						"turn":     1,
						"scenarios": []map[string]any{
							{
								"id":    "BLOG-SC-001",
								"name":  "Visitor reads post",
								"given": []string{"posts exist"},
								"when":  []string{"visitor opens home"},
								"then":  []string{"posts appear"},
							},
							{
								"id":    "BLOG-SC-002",
								"name":  "Missing post shows error",
								"error": true,
								"given": []string{"post does not exist"},
								"when":  []string{"visitor opens missing slug"},
								"then":  []string{"not found page appears"},
							},
						},
					}},
				}, {
					"name":  "quality",
					"story": "As an owner, I want fast verified pages, so that visitors trust the site.",
					"type":  "feature",
					"requirements": []map[string]any{{
						"id":       "BLOG-REQ-002",
						"title":    "Page load budget",
						"text":     "The home page SHALL render within 500 ms.",
						"priority": "must",
						"source":   "said",
						"turn":     1,
						"scenarios": []map[string]any{
							{
								"id":    "BLOG-SC-003",
								"name":  "Home loads within budget",
								"given": []string{"posts exist"},
								"when":  []string{"visitor opens home"},
								"then":  []string{"response finishes under 500 ms"},
							},
							{
								"id":    "BLOG-SC-004",
								"name":  "Timeout shows error",
								"error": true,
								"given": []string{"backend is unavailable"},
								"when":  []string{"visitor opens home"},
								"then":  []string{"error message appears"},
							},
						},
					}},
				}},
			},
		}
		payload, _ := json.Marshal(map[string]any{
			"candidates": []any{map[string]any{
				"content": map[string]any{
					"role":  "model",
					"parts": []any{map[string]any{"functionCall": map[string]any{"name": "context_turn", "args": args}}},
				},
			}},
		})
		_, _ = w.Write(payload)
	}))
	defer llmSrv.Close()

	home := recordtest.New(t)
	makeOperator(t, home, "op@example.com")
	b := &Backend{
		Client:       &ghapi.Client{Token: "tok", BaseURL: ghSrv.URL},
		WorkflowRepo: "cone-labs/turbo-12f",
		LLMConfig:    llm.Config{Provider: "gemini", Model: "gemini-2.5-pro", APIKey: "k", BaseURL: llmSrv.URL},
	}

	res, err := b.ConnectProject(home, ghrepo.Repo{FullName: "acme/app", Owner: "acme", Name: "app", DefaultBranch: "main"}, "", "web-app", "op@example.com")
	if err != nil || res.Slug != "app" || dispatchedAction != "connect" {
		t.Fatalf("ConnectProject = %+v, err=%v, action=%q", res, err, dispatchedAction)
	}

	reqID := "r-20261128-090000-abcd"
	if err := b.RunAsk(home, ui.CloudAskInput{
		RequestID:  reqID,
		Text:       "Build a bakery blog",
		First:      true,
		Repository: "acme/app",
	}); err != nil {
		t.Fatalf("RunAsk: %v", err)
	}
	evs, err := home.Events(reqID)
	if err != nil || len(evs) < 3 {
		t.Fatalf("Events = %d, %v", len(evs), err)
	}

	if err := b.Dispatch(home, reqID, reqID, "confirm", "app", "acme/app", "op@example.com", nil); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if dispatchedAction != "confirm" {
		t.Fatalf("dispatchedAction = %q", dispatchedAction)
	}
	st, ok := b.JobStatus(home, reqID)
	if !ok || !st.Running || st.Action != "confirm" {
		t.Fatalf("JobStatus = %+v, ok=%v", st, ok)
	}
	if err := b.CancelJob(home, reqID, true, "op@example.com"); err != nil {
		t.Fatalf("CancelJob: %v", err)
	}
	st2, _ := b.JobStatus(home, reqID)
	if st2.Running || st2.Paused == nil {
		t.Fatalf("JobStatus after cancel = %+v", st2)
	}
	_ = context.Background()
}

func TestBackendAgyOAuthWorkerAskFlow(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")

	var dispatchedActions []string
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"login":"huyhuyhuy8s"}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/repos/"):
			_, _ = w.Write([]byte(`{"full_name":"cone-labs/turbo-12f","default_branch":"main","private":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/user/repos":
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/dispatches"):
			var body struct {
				Inputs map[string]string `json:"inputs"`
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			dispatchedActions = append(dispatchedActions, body.Inputs["action"])
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghSrv.Close()

	home := recordtest.New(t)
	b := &Backend{
		Client:       &ghapi.Client{Token: "tok", BaseURL: ghSrv.URL},
		WorkflowRepo: "cone-labs/turbo-12f",
		GitHubOwner:  "huyhuyhuy8s",
		AgyOAuth:     true,
		AskMode:      "worker",
	}

	avail := b.AgentAvailability()
	if !avail["agy"].Connected {
		t.Fatalf("expected agy connected in OAuth mode, got %+v", avail["agy"])
	}
	setupSt := b.SetupStatus(context.Background())
	if setupSt.NeedsSetup || setupSt.Agy.Mode != "oauth" || !setupSt.Agy.OAuthPresent || setupSt.Cloud == nil || !setupSt.Cloud.Enabled || !setupSt.Cloud.WorkerReady || setupSt.Cloud.WorkflowRepo != "cone-labs/turbo-12f" {
		t.Fatalf("SetupStatus = %+v (Agy=%+v Cloud=%+v)", setupSt, setupSt.Agy, setupSt.Cloud)
	}
	testRes, err := b.TestProvider(context.Background(), "agy")
	if err != nil || !testRes.OK {
		t.Fatalf("TestProvider(agy) = %+v, err=%v", testRes, err)
	}

	reqID := "r-20261128-093000-oauth"
	if err := b.RunAsk(home, ui.CloudAskInput{
		RequestID:  reqID,
		Text:       "Build a recipe site",
		First:      true,
		By:         "op@example.com",
		Repository: "acme/recipes",
	}); err != nil {
		t.Fatalf("RunAsk(First=true): %v", err)
	}
	evs, err := home.Events(reqID)
	if err != nil || len(evs) == 0 || evs[0].Type != record.EvRequestOpened {
		t.Fatalf("expected opened event immediately, got %+v, err=%v", evs, err)
	}
	task, ok, err := cloudstate.Open(home).LoadTask(reqID)
	if err != nil || !ok || task.Kind != "start" || task.Text != "Build a recipe site" {
		t.Fatalf("LoadAskTask = %+v, ok=%v, err=%v", task, ok, err)
	}

	if err := cloudstate.Open(home).SaveJob(cloudstate.JobRecord{Key: reqID, RequestID: reqID, Action: "ask", Status: "completed", Conclusion: "success"}); err != nil {
		t.Fatal(err)
	}
	if err := b.RunAsk(home, ui.CloudAskInput{
		RequestID: reqID,
		Text:      "Minimal light theme",
		First:     false,
		By:        "op@example.com",
	}); err != nil {
		t.Fatalf("RunAsk(First=false): %v", err)
	}
	task2, ok, err := cloudstate.Open(home).LoadTask(reqID)
	if err != nil || !ok || task2.Kind != "answer" {
		t.Fatalf("LoadAskTask after answer = %+v, ok=%v, err=%v", task2, ok, err)
	}

	if err := cloudstate.Open(home).SaveJob(cloudstate.JobRecord{Key: reqID, RequestID: reqID, Action: "answer", Status: "completed", Conclusion: "success"}); err != nil {
		t.Fatal(err)
	}
	if err := b.UpdateIssues(home, reqID, []ghissue.Issue{{Ref: "acme/recipes#1", Title: "Add search"}}, "track issue", "op@example.com", "acme/recipes", 5); err != nil {
		t.Fatalf("UpdateIssues: %v", err)
	}
	task3, ok, err := cloudstate.Open(home).LoadTask(reqID)
	if err != nil || !ok || task3.Kind != "issues" || len(task3.Issues) != 1 {
		t.Fatalf("LoadAskTask after issues = %+v, ok=%v, err=%v", task3, ok, err)
	}

	wantActions := []string{"ask", "answer", "issues"}
	if strings.Join(dispatchedActions, ",") != strings.Join(wantActions, ",") {
		t.Fatalf("dispatchedActions = %v, want %v", dispatchedActions, wantActions)
	}
}

func TestSyncPlanIssuesCreatesRepoPlanAndFeatureIssuesIdempotently(t *testing.T) {
	var planLabels []any
	var planBody string
	createdIssues := 0
	repoCreated := false
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"login":"huyhuyhuy8s"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/huyhuyhuy8s/bakery-app":
			http.NotFound(w, r)
		case r.Method == http.MethodPost && r.URL.Path == "/user/repos":
			repoCreated = true
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"full_name":"huyhuyhuy8s/bakery-app","name":"bakery-app","default_branch":"main","html_url":"https://github.com/huyhuyhuy8s/bakery-app","private":true}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/huyhuyhuy8s/bakery-app/issues":
			createdIssues++
			raw, _ := io.ReadAll(r.Body)
			var payload map[string]any
			_ = json.Unmarshal(raw, &payload)
			if createdIssues == 1 {
				planLabels, _ = payload["labels"].([]any)
				planBody, _ = payload["body"].(string)
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":   createdIssues,
				"title":    payload["title"],
				"state":    "open",
				"html_url": "https://github.com/huyhuyhuy8s/bakery-app/issues/" + string(rune('0'+createdIssues)),
				"user":     map[string]any{"login": "huyhuyhuy8s"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghSrv.Close()

	projectenvtest.UseKey(t)
	home := recordtest.New(t)
	connectUser(t, home, "op@example.com", "ghu_op_token")
	makeOperator(t, home, "op@example.com")
	reqID := "r-20261128-160000-ab12"
	if _, err := home.Create(reqID, map[string]any{"title": "Bakery App", "opened_by": "person:op@example.com"}); err != nil {
		t.Fatal(err)
	}
	b := &Backend{
		Client:      &ghapi.Client{Token: "tok", BaseURL: ghSrv.URL},
		GitHubOwner: "huyhuyhuy8s",
	}

	repo, issues, err := b.SyncBoardPlan(context.Background(), home, reqID, "bakery-app", "", "op@example.com")
	if err != nil || !repoCreated || repo != "huyhuyhuy8s/bakery-app" || len(issues) != 1 || issues[0].Kind != "plan" {
		t.Fatalf("first SyncBoardPlan = (%q, %+v, %v)", repo, issues, err)
	}
	if !slices.Contains(planLabels, any(kanban.LabelFactory)) || !strings.Contains(planBody, kanban.RequestMarker(reqID)) {
		t.Fatalf("the plan issue must carry the factory label and its request marker: labels=%v body=%q", planLabels, planBody)
	}
	repo2, issues2, err := b.SyncBoardPlan(context.Background(), home, reqID, "bakery-app", repo, "op@example.com")
	if err != nil || repo2 != repo || len(issues2) != 1 || createdIssues != 1 {
		t.Fatalf("second SyncBoardPlan not idempotent: (%q, %+v, %v) createdIssues=%d", repo2, issues2, err, createdIssues)
	}
}

func TestJobStatusIncludesFailedActionsStepAndURL(t *testing.T) {
	const runURL = "https://github.com/cone-labs/turbo-12f/actions/runs/46132321500"
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/cone-labs/turbo-12f/actions/runs/46132321500":
			_, _ = w.Write([]byte(`{"id":46132321500,"status":"completed","conclusion":"failure","html_url":"` + runURL + `"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/cone-labs/turbo-12f/actions/runs/46132321500/jobs":
			_, _ = w.Write([]byte(`{"jobs":[{"id":1,"name":"run","status":"completed","conclusion":"failure","steps":[{"name":"Checkout factory","status":"completed","conclusion":"success"},{"name":"Build factory binaries","status":"completed","conclusion":"failure"}]}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghSrv.Close()

	home := recordtest.New(t)
	reqID := "r-20261128-095013-f29b"
	rec := cloudstate.JobRecord{
		Key:       reqID,
		RequestID: reqID,
		Action:    "ask",
		RunID:     46132321500,
		Status:    "in_progress",
		StartedAt: time.Now().Unix() - 20,
		UpdatedAt: time.Now().Unix() - 10,
	}
	if err := cloudstate.Open(home).SaveJob(rec); err != nil {
		t.Fatal(err)
	}
	if _, err := home.DB.Exec(context.Background(), `UPDATE cloud_jobs SET doc = jsonb_set(doc, '{updated_at}', to_jsonb(extract(epoch FROM now())::bigint - 10))`); err != nil {
		t.Fatal(err)
	}

	b := &Backend{
		Client:       &ghapi.Client{Token: "tok", BaseURL: ghSrv.URL},
		WorkflowRepo: "cone-labs/turbo-12f",
	}
	st, ok := b.JobStatus(home, reqID)
	if !ok || st.Running {
		t.Fatalf("JobStatus = %+v, ok=%v", st, ok)
	}
	want := `GitHub Actions worker job failed at step "Build factory binaries" (` + runURL + `)`
	if st.Failed != want {
		t.Fatalf("st.Failed = %q, want %q", st.Failed, want)
	}
}

func TestRunChangeSpawnsFollowUpAfterConfirmAndUpdatesDraftBeforeConfirm(t *testing.T) {
	t.Setenv(connections.SharedEnv, "1")
	var dispatched []map[string]string
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/dispatches") {
			var body struct {
				Inputs map[string]string `json:"inputs"`
			}
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			dispatched = append(dispatched, body.Inputs)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		http.NotFound(w, r)
	}))
	defer ghSrv.Close()

	home := recordtest.New(t)
	b := &Backend{
		Client:       &ghapi.Client{Token: "tok", BaseURL: ghSrv.URL},
		WorkflowRepo: "cone-labs/turbo-12f",
		Environment:  "staging",
	}

	// 1. Confirmed conversation: spawns a real follow-up request and dispatches "ask".
	const confirmedID = "r-20261203-100000-aa01"
	const followUpID = "r-20261203-100100-bb02"
	if _, err := home.Create(confirmedID, map[string]any{"title": "Shop"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(confirmedID, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": "/tmp/shop", "github": "acme/shop"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(confirmedID, record.Event{Type: record.EvConfirmed, Detail: map[string]any{"by": "alice@example.com"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.WriteDecision(record.Decision{
		ID: "d-db", Request: confirmedID, Kind: "ask", Question: "Which database?", Choice: "SQLite", Reason: "Simple default", By: "factory:context-creator", DecidedForYou: true, Changeable: true,
	}); err != nil {
		t.Fatal(err)
	}

	gotID, err := b.RunChange(home, confirmedID, "d-db", "alice@example.com", "PostgreSQL", followUpID)
	if err != nil {
		t.Fatalf("RunChange confirmed: %v", err)
	}
	if gotID != followUpID {
		t.Fatalf("RunChange returned %q, want %q", gotID, followUpID)
	}
	if !home.RequestExists(followUpID) {
		t.Fatalf("follow-up request %s was not created", followUpID)
	}
	task, ok, err := cloudstate.Open(home).LoadTask(followUpID)
	if err != nil || !ok || task.Kind != "start" || task.Repository != "acme/shop" || !strings.Contains(task.Text, "PostgreSQL") {
		t.Fatalf("saved follow-up task = %+v, ok=%v, err=%v", task, ok, err)
	}
	if len(dispatched) != 1 || dispatched[0]["action"] != "ask" || dispatched[0]["request_id"] != followUpID || dispatched[0]["repository"] != "acme/shop" {
		t.Fatalf("dispatched = %+v, want ask for %s", dispatched, followUpID)
	}
	ds, err := home.Decisions(confirmedID)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		if strings.HasSuffix(d.ID, "-change") {
			t.Fatalf("unexpected dead -change decision row: %+v", d)
		}
	}

	// 2. Unconfirmed conversation: updates active draft directly via "answer" without creating a new request.
	const draftID = "r-20261203-100200-cc03"
	const unusedID = "r-20261203-100300-dd04"
	if _, err := home.Create(draftID, map[string]any{"title": "Draft shop"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.WriteDecision(record.Decision{
		ID: "d-theme", Request: draftID, Kind: "ask", Question: "Theme?", Choice: "Light", Reason: "Simple default", By: "factory:context-creator", DecidedForYou: true, Changeable: true,
	}); err != nil {
		t.Fatal(err)
	}
	gotDraftID, err := b.RunChange(home, draftID, "d-theme", "alice@example.com", "Dark", unusedID)
	if err != nil {
		t.Fatalf("RunChange unconfirmed: %v", err)
	}
	if gotDraftID != "" {
		t.Fatalf("RunChange on draft returned new_request %q, want empty", gotDraftID)
	}
	if home.RequestExists(unusedID) {
		t.Fatalf("unconfirmed change unexpectedly created follow-up request %s", unusedID)
	}
	if len(dispatched) != 2 || dispatched[1]["action"] != "answer" || dispatched[1]["request_id"] != draftID {
		t.Fatalf("dispatched[1] = %+v, want answer for %s", dispatched, draftID)
	}
	draftTask, ok, err := cloudstate.Open(home).LoadTask(draftID)
	if err != nil || !ok || draftTask.Kind != "answer" || !strings.Contains(draftTask.Text, "Dark") {
		t.Fatalf("saved draft task = %+v, ok=%v, err=%v", draftTask, ok, err)
	}
}
