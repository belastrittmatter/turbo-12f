package cloudapi

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/chatdb"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/backend"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/llm"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
	"github.com/huyle-gradion/turbo-12f/internal/feedbackdb"
	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

type cloudRuntime struct {
	backend       *backend.Backend
	server        *ui.Server
	handler       http.Handler
	token         string
	env           string
	scratchDir    string
	baseURL       string
	webhookSecret string

	bootMu   sync.Mutex
	bootDone bool
}

var (
	rtMu sync.Mutex
	rt   *cloudRuntime

	dbMu     sync.Mutex
	dbClient *db.Client

	metricsOnce sync.Once
)

func sharedDB(ctx context.Context) (*db.Client, error) {
	dbMu.Lock()
	defer dbMu.Unlock()
	if dbClient != nil {
		return dbClient, nil
	}
	c, err := schema.Open(ctx)
	if err != nil {
		return nil, err
	}
	dbClient = c
	return c, nil
}

func resolveBaseURL(r *http.Request) string {
	for _, raw := range []string{
		os.Getenv("T12_PUBLIC_URL"),
		os.Getenv("VERCEL_PROJECT_PRODUCTION_URL"),
		os.Getenv("VERCEL_URL"),
	} {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if !strings.HasPrefix(v, "http://") && !strings.HasPrefix(v, "https://") {
			v = "https://" + v
		}
		return strings.TrimRight(v, "/")
	}
	if r != nil && r.Host != "" {
		scheme := "https"
		if p := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); p == "http" || p == "https" {
			scheme = p
		} else if strings.HasPrefix(r.Host, "127.0.0.1") || strings.HasPrefix(r.Host, "localhost") {
			scheme = "http"
		}
		return scheme + "://" + r.Host
	}
	return "https://localhost"
}

func resolveCloudEnv() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("T12_ENV"))) {
	case "staging", "stage", "preview":
		return "staging"
	case "production", "prod":
		return "production"
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("VERCEL_ENV"))) {
	case "preview":
		return "staging"
	case "production":
		return "production"
	}
	return "production"
}

func sanitizePathPart(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return cmp.Or(strings.Trim(b.String(), "-"), "default")
}

func parseCSVEnv(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func resolveCloudRuntimeParams() (env, workflowRepo, workflowFile, workflowRef, scratchDir string) {
	env = resolveCloudEnv()
	if env == "staging" {
		workflowRef = cmp.Or(
			strings.TrimSpace(os.Getenv("T12_WORKFLOW_REF")),
			strings.TrimSpace(os.Getenv("VERCEL_GIT_COMMIT_REF")),
			"staging",
		)
	} else {
		workflowRef = cmp.Or(strings.TrimSpace(os.Getenv("T12_WORKFLOW_REF")), "main")
	}
	workflowRepo = strings.TrimSpace(os.Getenv("T12_WORKFLOW_REPO"))
	workflowFile = cmp.Or(strings.TrimSpace(os.Getenv("T12_WORKFLOW_FILE")), "t12-worker.yml")
	scratchDir = strings.TrimSpace(os.Getenv("T12_HOME"))
	if scratchDir == "" {
		scratchDir = filepath.Join(os.TempDir(), "t12-cloud-home-"+sanitizePathPart(env))
	}
	return env, workflowRepo, workflowFile, workflowRef, scratchDir
}

func getRuntime(r *http.Request) (*cloudRuntime, error) {
	token := strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
	env, workflowRepo, workflowFile, workflowRef, scratchDir := resolveCloudRuntimeParams()
	if token == "" {
		return nil, fmt.Errorf("missing cloud configuration: set GITHUB_TOKEN")
	}
	baseURL := resolveBaseURL(r)

	rtMu.Lock()
	defer rtMu.Unlock()
	if rt != nil && rt.token == token && rt.env == env && rt.scratchDir == scratchDir && rt.baseURL == baseURL &&
		rt.backend.WorkflowRepo == workflowRepo && rt.backend.WorkflowFile == workflowFile && rt.backend.WorkflowRef == workflowRef {
		return rt, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	c, err := sharedDB(ctx)
	if err != nil {
		if errors.Is(err, db.ErrQuota) {
			return nil, &quotaError{err}
		}
		return nil, fmt.Errorf("database: %w", err)
	}
	metricsOnce.Do(func() { _ = metrics.StartFromEnv() })
	cur, err := newRuntimeWithEnv(c, env, token, workflowRepo, workflowFile, workflowRef, scratchDir, baseURL, "", parseCSVEnv("T12_ALLOWED_REPOS"))
	if err != nil {
		return nil, err
	}
	rt = cur
	return cur, nil
}

func parseBoolEnv(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func newRuntimeWithEnv(c *db.Client, env, token, workflowRepo, workflowFile, workflowRef, scratchDir, baseURL, ghBaseURL string, allowedRepos []string) (*cloudRuntime, error) {
	home, err := record.Open(c, scratchDir)
	if err != nil {
		return nil, err
	}
	gh := &ghapi.Client{Token: token, BaseURL: ghBaseURL}
	bk := &backend.Backend{
		Client:       gh,
		Environment:  env,
		WorkflowRepo: workflowRepo,
		WorkflowFile: workflowFile,
		WorkflowRef:  workflowRef,
		GitHubOwner:  strings.TrimSpace(os.Getenv("T12_GITHUB_OWNER")),
		AllowedRepos: allowedRepos,
		LLMConfig:    llm.ResolveConfig(llm.Config{}),
		AskMode:      strings.TrimSpace(os.Getenv("T12_CLOUD_ASK_MODE")),
		AgyOAuth:     parseBoolEnv(os.Getenv("T12_AGY_OAUTH")),
		GitHubApp:    connections.GitHubAppFromEnv(os.Getenv),
	}
	chat, err := chatdb.Open(os.Getenv)
	if err != nil {
		return nil, err
	}
	feedback, err := feedbackdb.Open(os.Getenv, home.DB)
	if err != nil {
		return nil, err
	}
	srv := &ui.Server{
		Home:        home,
		Chat:        chat,
		Feedback:    feedback,
		Access:      access.Open(home.DB),
		BaseURL:     baseURL,
		GitHub:      ui.GitHubOAuthFromEnv(os.Getenv),
		Log:         os.Stderr,
		Cloud:       bk,
		Environment: env,
		StartedAt:   time.Now(),
		CheckGitHubAuth: func() (ghrepo.AuthStatus, error) {
			return gh.CheckAuth(context.Background())
		},
		ListGitHubRepos: func(query string, limit int) ([]ghrepo.Repo, error) {
			return gh.ListRepos(context.Background(), query, limit)
		},
		GetGitHubRepo: func(ref string) (ghrepo.Repo, error) {
			return gh.GetRepo(context.Background(), ref)
		},
		ListGitHubIssues: func(repoSlug, state, query string, limit int) ([]ghissue.IssueSummary, error) {
			return gh.ListIssues(context.Background(), repoSlug, state, query, limit)
		},
		ReadIssue: func(ref string) (ghissue.Issue, error) {
			return gh.ReadIssue(context.Background(), ref)
		},
	}
	return &cloudRuntime{
		backend:       bk,
		server:        srv,
		handler:       srv.Handler(),
		token:         token,
		env:           env,
		scratchDir:    scratchDir,
		baseURL:       baseURL,
		webhookSecret: strings.TrimSpace(os.Getenv("GITHUB_WEBHOOK_SECRET")),
	}, nil
}

func restoreRewritePath(r *http.Request) {
	q := r.URL.Query()
	if p := q.Get("__path"); p != "" {
		r.URL.Path = "/api/" + strings.TrimLeft(p, "/")
		q.Del("__path")
		r.URL.RawQuery = q.Encode()
	} else if r.URL.Path == "/api/index" {
		r.URL.Path = "/api/session"
	}
}

func (c *cloudRuntime) ensureOperatorBootstrap() error {
	c.bootMu.Lock()
	defer c.bootMu.Unlock()
	if c.bootDone {
		return nil
	}
	st, err := c.server.Access.Read()
	if err != nil {
		return err
	}
	if st.HasOperator() {
		c.bootDone = true
		return nil
	}
	email := strings.TrimSpace(os.Getenv("T12_OPERATOR_EMAIL"))
	pw := os.Getenv("T12_OPERATOR_PASSWORD")
	if email == "" || pw == "" {
		return nil
	}
	if err := c.server.Access.SetPasswordFromShell(email, pw, true); err != nil {
		if again, rerr := c.server.Access.Read(); rerr == nil && again.HasOperator() {
			c.bootDone = true
			return nil
		}
		return err
	}
	c.bootDone = true
	return nil
}

func writeConfigError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func serveWithRuntime(c *cloudRuntime, w http.ResponseWriter, r *http.Request) {
	restoreRewritePath(r)
	defer func() {
		c.server.Idle()
		if metrics.Default() != nil {
			metrics.Flush(5 * time.Second)
		}
	}()
	if r.URL.Path == "/api/webhooks/github" {
		c.handleGitHubWebhook(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		if u, err := url.Parse(c.baseURL); err == nil && u.Host != "" && r.Host == "" {
			r.Host = u.Host
		}
	}
	if err := c.ensureOperatorBootstrap(); err != nil {
		if chatdb.Down(err) && c.server.Chat != nil {
			ui.ChatOnly(c.server.Chat, c.server.Feedback, os.Stderr).ServeHTTP(w, r)
			return
		}
		writeConfigError(w, http.StatusServiceUnavailable, "failed to bootstrap operator: "+err.Error())
		return
	}
	c.handler.ServeHTTP(w, r)
}

// quotaError is the factory database being over its plan; it still says db.ErrQuota to errors.Is.
type quotaError struct{ cause error }

func (e *quotaError) Error() string {
	return "the factory's database is over its plan limit (Neon quota); it works again once the limit resets or the plan is upgraded"
}

func (e *quotaError) Unwrap() error { return e.cause }

var (
	offlineMu     sync.Mutex
	chatStore     *chatdb.Store
	feedbackStore *feedbackdb.Store
	offlineOpened bool
)

// sharedOffline is the chat database when T12_CHAT_DATABASE_URL is set, and the feedback database when
// T12_FEEDBACK_DATABASE_URL is: with the factory database unreachable they are all that can still answer a
// conversation or take a report.
func sharedOffline() (*chatdb.Store, *feedbackdb.Store) {
	offlineMu.Lock()
	defer offlineMu.Unlock()
	if !offlineOpened {
		c, err := chatdb.Open(os.Getenv)
		if err != nil {
			fmt.Fprintf(os.Stderr, "t12 cloud: %v\n", err)
		}
		f, err := feedbackdb.Open(os.Getenv, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "t12 cloud: %v\n", err)
		}
		chatStore, feedbackStore, offlineOpened = c, f, true
	}
	return chatStore, feedbackStore
}

func Handler(w http.ResponseWriter, r *http.Request) {
	cur, err := getRuntime(r)
	if err != nil && chatdb.Down(err) {
		if chat, feedback := sharedOffline(); chat != nil {
			restoreRewritePath(r)
			ui.ChatOnly(chat, feedback, os.Stderr).ServeHTTP(w, r)
			return
		}
	}
	if err != nil {
		status := http.StatusServiceUnavailable
		msg := err.Error()
		if errors.Is(err, db.ErrNoDatabaseURL) {
			msg = "missing cloud configuration: set DATABASE_URL (the Neon Postgres pooled connection string)"
		}
		writeConfigError(w, status, msg)
		return
	}
	serveWithRuntime(cur, w, r)
}
