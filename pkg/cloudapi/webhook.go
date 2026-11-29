package cloudapi

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/decisions"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func verifyGitHubSignature(secret string, body []byte, sigHeader string) bool {
	if secret == "" {
		return false
	}
	const prefix = "sha256="
	if !strings.HasPrefix(sigHeader, prefix) {
		return false
	}
	got, err := hex.DecodeString(strings.TrimPrefix(sigHeader, prefix))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}

type githubWebhookPayload struct {
	Action string `json:"action"`
	Issue  struct {
		Number  int    `json:"number"`
		Title   string `json:"title"`
		Body    string `json:"body"`
		HTMLURL string `json:"html_url"`
		Labels  []struct {
			Name string `json:"name"`
		} `json:"labels"`
	} `json:"issue"`
	Comment struct {
		ID   int64  `json:"id"`
		Body string `json:"body"`
		User struct {
			Login string `json:"login"`
			Type  string `json:"type"`
		} `json:"user"`
	} `json:"comment"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

func hasLabel(labels []struct {
	Name string `json:"name"`
}, want string) bool {
	for _, lb := range labels {
		if strings.EqualFold(strings.TrimSpace(lb.Name), want) {
			return true
		}
	}
	return false
}

func resolveProjectForRequest(home record.Home, reqID, fallbackRepo string) (prodName, repoSlug string) {
	repoSlug = strings.TrimSpace(fallbackRepo)
	events, err := home.Events(reqID)
	if err != nil {
		return "", repoSlug
	}
	for _, ev := range events {
		if ev.Type == record.EvProjectBound {
			if boundRepo, _ := ev.Detail["repo"].(string); boundRepo != "" {
				prodName = filepath.Base(boundRepo)
			}
			if boundGH, _ := ev.Detail["github"].(string); boundGH != "" {
				repoSlug = boundGH
			}
		}
	}
	if prodName == "" && repoSlug != "" {
		if cp, ok, err := home.FindProjectByRepo(repoSlug); err == nil && ok {
			prodName = cp.Name
		}
	}
	return prodName, repoSlug
}

func (c *cloudRuntime) handleGitHubWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeConfigError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	secret := cmp.Or(strings.TrimSpace(c.webhookSecret), strings.TrimSpace(os.Getenv("GITHUB_WEBHOOK_SECRET")))
	if secret == "" {
		writeConfigError(w, http.StatusServiceUnavailable, "GITHUB_WEBHOOK_SECRET is not configured")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeConfigError(w, http.StatusBadRequest, "failed to read webhook body")
		return
	}
	if !verifyGitHubSignature(secret, body, r.Header.Get("X-Hub-Signature-256")) {
		writeConfigError(w, http.StatusUnauthorized, "invalid GitHub webhook signature")
		return
	}

	evName := strings.TrimSpace(r.Header.Get("X-GitHub-Event"))
	if evName == "ping" {
		writeJSONResponse(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if evName != "issue_comment" {
		writeJSONResponse(w, http.StatusOK, map[string]any{"ignored": "event " + evName})
		return
	}

	var payload githubWebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		writeConfigError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	if payload.Action != "created" {
		writeJSONResponse(w, http.StatusOK, map[string]any{"ignored": "action " + payload.Action})
		return
	}
	if !hasLabel(payload.Issue.Labels, decisions.LabelNeedDecision) {
		writeJSONResponse(w, http.StatusOK, map[string]any{"ignored": "missing need-decision label"})
		return
	}
	meta, ok := decisions.ParseMetadata(payload.Issue.Body)
	if !ok {
		writeJSONResponse(w, http.StatusOK, map[string]any{"ignored": "missing decision metadata"})
		return
	}
	if !decisions.IsHumanReply(payload.Comment.User.Login, payload.Comment.User.Type, payload.Comment.Body) {
		writeJSONResponse(w, http.StatusOK, map[string]any{"ignored": "non-human or bot comment"})
		return
	}

	c.syncMu.Lock()
	defer c.syncMu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 55*time.Second)
	defer cancel()

	if err := c.state.Hydrate(ctx, true); err != nil {
		writeConfigError(w, http.StatusServiceUnavailable, "failed to sync state from GitHub: "+err.Error())
		return
	}
	if err := c.migrateState(ctx); err != nil {
		writeConfigError(w, http.StatusServiceUnavailable, "failed to migrate state: "+err.Error())
		return
	}

	events, err := c.server.Home.Events(meta.RequestID)
	if err != nil {
		writeConfigError(w, http.StatusNotFound, "unknown request "+meta.RequestID)
		return
	}
	repoSlug := strings.TrimSpace(payload.Repository.FullName)
	issueRef := fmt.Sprintf("%s#%d", repoSlug, payload.Issue.Number)
	open := decisions.OpenDecisionIssues(meta.RequestID, events)
	stillOpen := false
	for _, iss := range open {
		if (iss.Number > 0 && iss.Number == payload.Issue.Number) || (iss.Lane == meta.Lane && iss.QuestionSeq == meta.QuestionSeq) {
			stillOpen = true
			break
		}
	}
	if !stillOpen {
		writeJSONResponse(w, http.StatusOK, map[string]any{"ignored": "decision already resolved"})
		return
	}

	resolved := decisions.ResolveReply(payload.Issue.Body, payload.Comment.Body)
	author := cmp.Or(strings.TrimSpace(payload.Comment.User.Login), "github-user")
	prodName, resolvedRepo := resolveProjectForRequest(c.server.Home, meta.RequestID, repoSlug)

	snap, err := c.state.Snapshot()
	if err != nil {
		writeConfigError(w, http.StatusInternalServerError, "snapshot state: "+err.Error())
		return
	}

	if c.backend != nil {
		if err := c.backend.Dispatch(c.server.Home, "run-"+meta.RequestID, meta.RequestID, "run", prodName, resolvedRepo, "github:"+author, map[string]string{
			"lane":           meta.Lane,
			"answer":         resolved,
			"by":             "github:" + author,
			"decision_issue": issueRef,
		}); err != nil {
			writeConfigError(w, http.StatusConflict, "failed to resume lane: "+err.Error())
			return
		}
	}

	if _, err := c.server.Home.Append(meta.RequestID, record.Event{
		Lane: meta.Lane,
		Step: meta.Step,
		Type: decisions.EvDecisionIssueResolved,
		Detail: map[string]any{
			"ref":          issueRef,
			"number":       payload.Issue.Number,
			"question_seq": meta.QuestionSeq,
			"by":           "github:" + author,
			"answer":       resolved,
		},
	}); err != nil {
		writeConfigError(w, http.StatusInternalServerError, "record resolution: "+err.Error())
		return
	}

	if _, err := c.state.CommitDiff(ctx, snap, "t12-webhook: resume "+meta.RequestID+" from "+issueRef); err != nil {
		writeConfigError(w, http.StatusServiceUnavailable, "failed to commit state to GitHub: "+err.Error())
		return
	}

	if c.backend != nil && c.backend.Client != nil && repoSlug != "" {
		ack := fmt.Sprintf("%s\nRecorded decision from @%s and triggered resume for lane `%s`.", decisions.BotMarker, author, meta.Lane)
		_ = c.backend.Client.CreateIssueComment(ctx, repoSlug, payload.Issue.Number, ack)
		_ = c.backend.Client.CloseIssue(ctx, repoSlug, payload.Issue.Number)
	}

	writeJSONResponse(w, http.StatusOK, map[string]any{
		"resumed":   true,
		"requestId": meta.RequestID,
		"lane":      meta.Lane,
		"answer":    resolved,
	})
}

func writeJSONResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
