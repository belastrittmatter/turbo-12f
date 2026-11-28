package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/backend"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/decisions"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestRollingTailAndResolveFromBound(t *testing.T) {
	var tail rollingTail
	_, _ = tail.Write([]byte("line 1\n\nline 2\r\n"))
	got := tail.snapshot()
	if len(got) != 2 || got[0] != "line 1" || got[1] != "line 2" {
		t.Fatalf("tail = %+v", got)
	}

	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reqID := "r-20261128-090000-1234"
	if _, err := home.Create(reqID, map[string]any{"title": "Test"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{
		Type:   record.EvProductBound,
		Detail: map[string]any{"repo": "/tmp/t12/bakery-blog", "github": "acme/bakery-blog"},
	}); err != nil {
		t.Fatal(err)
	}
	dir, prod, gh := resolveFromBound(home, reqID, "", "")
	if prod != "bakery-blog" || gh != "acme/bakery-blog" || dir == "" {
		t.Fatalf("resolveFromBound = %q, %q, %q", dir, prod, gh)
	}
}

func TestFilterWorkerEnvStripsSSHAndEmptyKeys(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"SSH_CONNECTION=1.2.3.4 22 5.6.7.8 22",
		"SSH_CLIENT=1.2.3.4",
		"SSH_TTY=/dev/pts/0",
		"GEMINI_API_KEY=",
		"ANTHROPIC_API_KEY=  ",
		"T12_HARNESS=claude",
	}
	rm := &product.RoleModel{Harness: "agy", Model: "gemini-4-neon", Thinking: "medium"}
	env := filterWorkerEnv(base, "/tmp/h", "", "", rm, "full")
	for _, kv := range env {
		if strings.HasPrefix(kv, "SSH_") || strings.HasPrefix(kv, "GEMINI_API_KEY=") || strings.HasPrefix(kv, "ANTHROPIC_API_KEY=") {
			t.Fatalf("unexpected env var %q in %v", kv, env)
		}
	}
	if !slices.Contains(env, "T12_HARNESS=agy") || !slices.Contains(env, "T12_MODEL=gemini-4-neon") {
		t.Fatalf("missing overridden role model in %v", env)
	}
	if slices.Contains(env, "T12_HARNESS=claude") {
		t.Fatalf("duplicate T12_HARNESS in %v", env)
	}
}

func TestStageAndClearAskTask(t *testing.T) {
	homeDir := t.TempDir()
	srcDir := t.TempDir()
	imgSrc := filepath.Join(srcDir, "shot.png")
	if err := os.WriteFile(imgSrc, []byte("pngdata"), 0o600); err != nil {
		t.Fatal(err)
	}
	rels, err := backend.StageTaskImages(homeDir, "r-1", []string{imgSrc})
	if err != nil || len(rels) != 1 {
		t.Fatalf("StageTaskImages = %v, %v", rels, err)
	}
	if err := backend.SaveAskTask(homeDir, "r-1", backend.AskTask{Kind: "start", RequestID: "r-1", Images: rels}); err != nil {
		t.Fatal(err)
	}
	loaded, ok, err := backend.LoadAskTask(homeDir, "r-1")
	if err != nil || !ok || len(loaded.Images) != 1 {
		t.Fatalf("LoadAskTask = %+v, ok=%v, err=%v", loaded, ok, err)
	}
	if err := backend.ClearAskTask(homeDir, "r-1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := backend.LoadAskTask(homeDir, "r-1"); ok {
		t.Fatalf("expected task cleared")
	}
	if _, err := os.Stat(backend.TaskImagesDir(homeDir, "r-1")); !os.IsNotExist(err) {
		t.Fatalf("expected images dir removed, err=%v", err)
	}
}

func TestSyncNeedDecisionIssuesOpensAndDeduplicates(t *testing.T) {
	t.Setenv("T12_DECISION_ASSIGNEES", "@ba-lead, pm-owner")
	var createCalls int
	var gotLabels, gotAssignees []string
	var gotBody string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/repos/acme/app/issues" {
			http.NotFound(w, r)
			return
		}
		createCalls++
		raw, _ := io.ReadAll(r.Body)
		var payload struct {
			Title     string   `json:"title"`
			Body      string   `json:"body"`
			Labels    []string `json:"labels"`
			Assignees []string `json:"assignees"`
		}
		_ = json.Unmarshal(raw, &payload)
		gotBody = payload.Body
		gotLabels = payload.Labels
		gotAssignees = payload.Assignees
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"number":99,"title":"[Need Decision] Checkout","state":"open","html_url":"https://github.com/acme/app/issues/99","labels":[{"name":"need-decision"}]}`))
	}))
	defer srv.Close()

	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const reqID = "r-20261128-201000-aa11"
	if _, err := home.Create(reqID, map[string]any{"title": "Shop"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Checkout"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{
		Lane: "t1",
		Role: "engineer",
		Step: "engineer",
		Type: record.EvQuestion,
		Detail: map[string]any{
			"question":    "Which receipt format?",
			"options":     []string{"Email", "PDF", "None"},
			"recommended": "Option A",
		},
	}); err != nil {
		t.Fatal(err)
	}

	client := &ghapi.Client{Token: "tok", BaseURL: srv.URL}
	var log bytes.Buffer
	opened, err := syncNeedDecisionIssues(context.Background(), client, home, reqID, "acme/app", "", &log)
	if err != nil || opened != 1 {
		t.Fatalf("syncNeedDecisionIssues = %d, %v", opened, err)
	}
	if createCalls != 1 || !slices.Equal(gotLabels, []string{decisions.LabelNeedDecision}) || !slices.Equal(gotAssignees, []string{"ba-lead", "pm-owner"}) {
		t.Fatalf("calls=%d labels=%v assignees=%v", createCalls, gotLabels, gotAssignees)
	}
	if !strings.Contains(gotBody, "- **Option B:** PDF") || !strings.Contains(gotBody, "<!-- t12-decision: request=r-20261128-201000-aa11 lane=t1 step=engineer seq=3 -->") {
		t.Fatalf("unexpected issue body:\n%s", gotBody)
	}

	opened2, err := syncNeedDecisionIssues(context.Background(), client, home, reqID, "acme/app", "", &log)
	if err != nil || opened2 != 0 || createCalls != 1 {
		t.Fatalf("expected idempotent second sync, got opened=%d err=%v calls=%d", opened2, err, createCalls)
	}
}
