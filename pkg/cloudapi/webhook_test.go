package cloudapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/decisions"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func signWebhook(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestGitHubWebhookNeedDecisionResumesAndIsIdempotent(t *testing.T) {
	const reqID = "r-20261128-202000-aa11"
	const secret = "top-secret-webhook-key"

	home := recordtest.New(t)
	if _, err := home.Create(reqID, map[string]any{"title": "Shop"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": "/tmp/shop", "github": "acme/shop"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Auth"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{Lane: "t1", Role: "analyzer", Step: "analyze", Type: record.EvQuestion, Detail: map[string]any{"question": "OAuth or magic link?"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{
		Lane: "t1",
		Step: "analyze",
		Type: decisions.EvDecisionIssueOpened,
		Detail: map[string]any{
			"repo":         "acme/shop",
			"number":       float64(7),
			"ref":          "acme/shop#7",
			"question_seq": float64(4),
		},
	}); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var dispatches int
	var dispatchedArgs map[string]string
	var commented, closed bool

	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		raw, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/factory/actions/workflows/t12-worker.yml/dispatches":
			dispatches++
			var body struct {
				Inputs map[string]string `json:"inputs"`
			}
			_ = json.Unmarshal(raw, &body)
			_ = json.Unmarshal([]byte(body.Inputs["args_json"]), &dispatchedArgs)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/shop/issues/7/comments":
			var cm struct {
				Body string `json:"body"`
			}
			_ = json.Unmarshal(raw, &cm)
			commented = strings.Contains(cm.Body, decisions.BotMarker)
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":1}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/acme/shop/issues/7":
			closed = strings.Contains(string(raw), `"closed"`)
			_, _ = w.Write([]byte(`{"number":7,"state":"closed"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghSrv.Close()

	cur, err := newRuntimeWithEnv(home.DB, "production", "tok", "acme/factory", "t12-worker.yml", "main", home.Dir, "https://t12.example.com", ghSrv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	cur.webhookSecret = secret

	_, issueBody := decisions.FormatIssue(decisions.Metadata{RequestID: reqID, Lane: "t1", Step: "analyze", QuestionSeq: 4},
		"Auth", "analyzer", "OAuth or magic link?", []string{"GitHub OAuth", "Magic email links"}, "Option A")

	send := func(eventName string, payload any, sigOverride string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/webhooks/github", strings.NewReader(string(raw)))
		req.Header.Set("X-GitHub-Event", eventName)
		sig := signWebhook(secret, raw)
		if sigOverride != "" {
			sig = sigOverride
		}
		req.Header.Set("X-Hub-Signature-256", sig)
		rec := httptest.NewRecorder()
		serveWithRuntime(cur, rec, req)
		return rec
	}

	// Bad signature rejected.
	if rec := send("issue_comment", map[string]any{"action": "created"}, "sha256=deadbeef"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad sig status=%d, want 401", rec.Code)
	}

	// Bot comment ignored.
	botPayload := map[string]any{
		"action": "created",
		"issue": map[string]any{
			"number": 7,
			"body":   issueBody,
			"labels": []map[string]string{{"name": decisions.LabelNeedDecision}},
		},
		"comment": map[string]any{
			"id":   10,
			"body": decisions.BotMarker + "\nOpening issue",
			"user": map[string]string{"login": "t12-bot", "type": "Bot"},
		},
		"repository": map[string]string{"full_name": "acme/shop"},
	}
	if rec := send("issue_comment", botPayload, ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ignored") {
		t.Fatalf("bot comment response=%d %s", rec.Code, rec.Body.String())
	}

	// Human Option B reply resumes lane.
	humanPayload := map[string]any{
		"action": "created",
		"issue": map[string]any{
			"number": 7,
			"body":   issueBody,
			"labels": []map[string]string{{"name": decisions.LabelNeedDecision}},
		},
		"comment": map[string]any{
			"id":   11,
			"body": "Option B please",
			"user": map[string]string{"login": "pm-jane", "type": "User"},
		},
		"repository": map[string]string{"full_name": "acme/shop"},
	}
	rec := send("issue_comment", humanPayload, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"resumed":true`) {
		t.Fatalf("human reply response=%d %s", rec.Code, rec.Body.String())
	}
	if dispatches != 1 || dispatchedArgs["lane"] != "t1" || !strings.HasPrefix(dispatchedArgs["answer"], "Option B: Magic email links") || !commented || !closed {
		t.Fatalf("dispatches=%d args=%+v commented=%v closed=%v", dispatches, dispatchedArgs, commented, closed)
	}

	// Duplicate webhook delivery is idempotent.
	rec2 := send("issue_comment", humanPayload, "")
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "already resolved") || dispatches != 1 {
		t.Fatalf("duplicate delivery response=%d %s dispatches=%d", rec2.Code, rec2.Body.String(), dispatches)
	}
}
