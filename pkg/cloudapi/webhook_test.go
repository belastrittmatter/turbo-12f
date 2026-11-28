package cloudapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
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
)

func signWebhook(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestGitHubWebhookNeedDecisionResumesAndIsIdempotent(t *testing.T) {
	const reqID = "r-20261128-202000-aa11"
	const secret = "top-secret-webhook-key"

	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Create(reqID, map[string]any{"title": "Shop"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append(reqID, record.Event{Type: record.EvProductBound, Detail: map[string]any{"repo": "/tmp/shop", "github": "acme/shop"}}); err != nil {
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

	eventsRaw, err := readEventsJSONL(home, reqID)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	head := "c1"
	tree := "t1"
	files := map[string]string{
		".gitignore":                          "*.lock\n",
		"requests/" + reqID + "/events.jsonl": eventsRaw,
	}
	blobs := map[string]string{}
	var dispatches int
	var dispatchedArgs map[string]string
	var commented, closed bool

	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		raw, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/state/git/ref/heads/main":
			_, _ = w.Write([]byte(`{"object":{"sha":"` + head + `"}}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/repos/acme/state/tarball/"):
			_, _ = w.Write(makeTar(t, "acme-state-"+head, files))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/repos/acme/state/git/commits/"):
			_, _ = w.Write([]byte(`{"tree":{"sha":"` + tree + `"}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/state/git/blobs":
			var req struct {
				Content string `json:"content"`
			}
			_ = json.Unmarshal(raw, &req)
			sum := sha256.Sum256([]byte(req.Content))
			sha := hex.EncodeToString(sum[:8])
			blobs[sha] = req.Content
			_, _ = w.Write([]byte(`{"sha":"` + sha + `"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/state/git/trees":
			var req struct {
				Tree []struct {
					Path string  `json:"path"`
					SHA  *string `json:"sha"`
				} `json:"tree"`
			}
			_ = json.Unmarshal(raw, &req)
			for _, e := range req.Tree {
				if e.SHA != nil {
					dec, _ := base64.StdEncoding.DecodeString(blobs[*e.SHA])
					files[e.Path] = string(dec)
				} else {
					delete(files, e.Path)
				}
			}
			_, _ = w.Write([]byte(`{"sha":"t2"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/state/git/commits":
			_, _ = w.Write([]byte(`{"sha":"c2"}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/acme/state/git/refs/heads/main":
			head = "c2"
			tree = "t2"
			_, _ = w.Write([]byte(`{"object":{"sha":"c2"}}`))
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

	cur, err := newRuntime("tok", "acme/state", "main", "acme/factory", "t12-worker.yml", "main", t.TempDir(), "https://t12.example.com", ghSrv.URL)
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

func readEventsJSONL(h record.Home, reqID string) (string, error) {
	events, err := h.Events(reqID)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for _, e := range events {
		raw, err := json.Marshal(e)
		if err != nil {
			return "", err
		}
		out.Write(raw)
		out.WriteByte('\n')
	}
	return out.String(), nil
}
