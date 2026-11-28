package backend

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/llm"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

func TestBackendRunAskConnectAndDispatch(t *testing.T) {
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
				"id":      "bakery-blog",
				"title":   "Bakery blog",
				"why":     "Share bakery stories",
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

	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b := &Backend{
		Client:       &ghapi.Client{Token: "tok", BaseURL: ghSrv.URL},
		WorkflowRepo: "huyhuyhuy8s/turbo-12f",
		LLMConfig:    llm.Config{Provider: "gemini", Model: "gemini-2.5-pro", APIKey: "k", BaseURL: llmSrv.URL},
	}

	res, err := b.ConnectProduct(home, ghrepo.Repo{FullName: "acme/app", Owner: "acme", Name: "app", DefaultBranch: "main"}, "", "web-app", "op@example.com")
	if err != nil || res.Slug != "app" || dispatchedAction != "connect" {
		t.Fatalf("ConnectProduct = %+v, err=%v, action=%q", res, err, dispatchedAction)
	}

	reqID := "r-20261128-090000-abcd"
	if err := b.RunAsk(home, ui.CloudAskInput{
		RequestID:  reqID,
		Text:       "Build a bakery blog",
		First:      true,
		By:         "op@example.com",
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
