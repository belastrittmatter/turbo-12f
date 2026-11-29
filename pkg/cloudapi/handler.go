package cloudapi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"github.com/huyle-gradion/turbo-12f/internal/migrate"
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
	"github.com/huyle-gradion/turbo-12f/internal/cloud/backend"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghstate"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/llm"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

type cloudRuntime struct {
	syncMu        sync.Mutex
	state         *ghstate.Store
	backend       *backend.Backend
	server        *ui.Server
	handler       http.Handler
	token         string
	env           string
	stateRepo     string
	stateBranch   string
	stateDir      string
	baseURL       string
	webhookSecret string
	bootDone      bool
}

var (
	rtMu sync.Mutex
	rt   *cloudRuntime
)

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

func resolveCloudRuntimeParams() (env, stateRepo, stateBranch, workflowRepo, workflowFile, workflowRef, stateDir string) {
	env = resolveCloudEnv()
	stateRepo = strings.TrimSpace(os.Getenv("T12_STATE_REPO"))
	if env == "staging" {
		if sr := strings.TrimSpace(os.Getenv("T12_STAGING_STATE_REPO")); sr != "" {
			stateRepo = sr
		}
		stateBranch = cmp.Or(
			strings.TrimSpace(os.Getenv("T12_STAGING_STATE_BRANCH")),
			strings.TrimSpace(os.Getenv("T12_STATE_BRANCH")),
			"staging",
		)
		workflowRef = cmp.Or(
			strings.TrimSpace(os.Getenv("T12_WORKFLOW_REF")),
			strings.TrimSpace(os.Getenv("VERCEL_GIT_COMMIT_REF")),
			"staging",
		)
	} else {
		stateBranch = cmp.Or(strings.TrimSpace(os.Getenv("T12_STATE_BRANCH")), "main")
		workflowRef = cmp.Or(strings.TrimSpace(os.Getenv("T12_WORKFLOW_REF")), "main")
	}
	workflowRepo = cmp.Or(strings.TrimSpace(os.Getenv("T12_WORKFLOW_REPO")), stateRepo)
	workflowFile = cmp.Or(strings.TrimSpace(os.Getenv("T12_WORKFLOW_FILE")), "t12-worker.yml")
	stateDir = strings.TrimSpace(os.Getenv("T12_HOME"))
	if stateDir == "" {
		stateDir = filepath.Join(os.TempDir(), "t12-cloud-home-"+env+"-"+sanitizePathPart(stateBranch))
	}
	return env, stateRepo, stateBranch, workflowRepo, workflowFile, workflowRef, stateDir
}

func getRuntime(r *http.Request) (*cloudRuntime, error) {
	token := strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
	env, stateRepo, stateBranch, workflowRepo, workflowFile, workflowRef, stateDir := resolveCloudRuntimeParams()
	if token == "" || stateRepo == "" {
		return nil, fmt.Errorf("missing cloud configuration: set GITHUB_TOKEN and T12_STATE_REPO")
	}
	baseURL := resolveBaseURL(r)

	rtMu.Lock()
	defer rtMu.Unlock()
	if rt != nil && rt.token == token && rt.env == env && rt.stateRepo == stateRepo && rt.stateBranch == stateBranch && rt.stateDir == stateDir && rt.baseURL == baseURL {
		return rt, nil
	}
	return newRuntimeWithEnv(env, token, stateRepo, stateBranch, workflowRepo, workflowFile, workflowRef, stateDir, baseURL, "", parseCSVEnv("T12_ALLOWED_REPOS"))
}

func parseBoolEnv(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func newRuntime(token, stateRepo, stateBranch, workflowRepo, workflowFile, workflowRef, stateDir, baseURL, ghBaseURL string) (*cloudRuntime, error) {
	return newRuntimeWithEnv("production", token, stateRepo, stateBranch, workflowRepo, workflowFile, workflowRef, stateDir, baseURL, ghBaseURL, nil)
}

func newRuntimeWithEnv(env, token, stateRepo, stateBranch, workflowRepo, workflowFile, workflowRef, stateDir, baseURL, ghBaseURL string, allowedRepos []string) (*cloudRuntime, error) {
	home, err := record.Open(stateDir)
	if err != nil {
		return nil, err
	}
	gh := &ghapi.Client{Token: token, BaseURL: ghBaseURL}
	st := &ghstate.Store{Client: gh, Repo: stateRepo, Branch: stateBranch, Dir: stateDir}
	bk := &backend.Backend{
		Client:       gh,
		Environment:  env,
		StateRepo:    stateRepo,
		StateBranch:  stateBranch,
		WorkflowRepo: workflowRepo,
		WorkflowFile: workflowFile,
		WorkflowRef:  workflowRef,
		GitHubOwner:  strings.TrimSpace(os.Getenv("T12_GITHUB_OWNER")),
		AllowedRepos: allowedRepos,
		LLMConfig:    llm.ResolveConfig(llm.Config{}),
		AskMode:      strings.TrimSpace(os.Getenv("T12_CLOUD_ASK_MODE")),
		AgyOAuth:     parseBoolEnv(os.Getenv("T12_AGY_OAUTH")),
	}
	srv := &ui.Server{
		Home:        home,
		Access:      access.Open(home),
		BaseURL:     baseURL,
		Log:         os.Stderr,
		Cloud:       bk,
		Environment: env,
		StateBranch: stateBranch,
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
	cur := &cloudRuntime{
		state:         st,
		backend:       bk,
		server:        srv,
		handler:       srv.Handler(),
		token:         token,
		env:           env,
		stateRepo:     stateRepo,
		stateBranch:   stateBranch,
		stateDir:      stateDir,
		baseURL:       baseURL,
		webhookSecret: strings.TrimSpace(os.Getenv("GITHUB_WEBHOOK_SECRET")),
	}
	rt = cur
	return cur, nil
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

func (c *cloudRuntime) ensureOperatorBootstrap(ctx context.Context) error {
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
	snap, err := c.state.Snapshot()
	if err != nil {
		return err
	}
	if _, _, err := c.server.Access.AskAccess(email, access.AskOptions{
		Password:      pw,
		FirstOperator: true,
	}); err != nil {
		return err
	}
	if _, err := c.state.CommitDiff(ctx, snap, "t12-ui: bootstrap operator"); err != nil {
		return err
	}
	c.bootDone = true
	return nil
}

// migrateState brings a freshly hydrated state tree to the current layout and commits the result: CommitDiff
// sends only what changed since a snapshot, so the renames are taken between a snapshot and the commit, and a
// tree that was migrated already costs one marker read.
func (c *cloudRuntime) migrateState(ctx context.Context) error {
	if !migrate.Needed(c.state.Dir) {
		return nil
	}
	snap, err := c.state.Snapshot()
	if err != nil {
		return err
	}
	if err := migrate.Home(c.state.Dir); err != nil {
		return err
	}
	_, err = c.state.CommitDiff(ctx, snap, "t12: migrate the state layout (product to project)")
	return err
}

type responseRecorder struct {
	header http.Header
	code   int
	body   bytes.Buffer
}

func newResponseRecorder() *responseRecorder {
	return &responseRecorder{header: make(http.Header)}
}

func (rr *responseRecorder) Header() http.Header { return rr.header }
func (rr *responseRecorder) WriteHeader(code int) {
	if rr.code == 0 {
		rr.code = code
	}
}
func (rr *responseRecorder) Write(b []byte) (int, error) {
	if rr.code == 0 {
		rr.code = http.StatusOK
	}
	return rr.body.Write(b)
}
func (rr *responseRecorder) Flush() {}

func writeConfigError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func serveWithRuntime(c *cloudRuntime, w http.ResponseWriter, r *http.Request) {
	restoreRewritePath(r)
	if r.URL.Path == "/api/webhooks/github" {
		c.handleGitHubWebhook(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		if u, err := url.Parse(c.baseURL); err == nil && u.Host != "" && r.Host == "" {
			r.Host = u.Host
		}
	}

	c.syncMu.Lock()
	defer c.syncMu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 55*time.Second)
	defer cancel()

	forceHydrate := r.Method != http.MethodGet && r.Method != http.MethodHead
	if err := c.state.Hydrate(ctx, forceHydrate); err != nil {
		writeConfigError(w, http.StatusServiceUnavailable, "failed to sync state from GitHub: "+err.Error())
		return
	}
	if err := c.migrateState(ctx); err != nil {
		writeConfigError(w, http.StatusServiceUnavailable, "failed to migrate state: "+err.Error())
		return
	}
	if err := c.ensureOperatorBootstrap(ctx); err != nil {
		writeConfigError(w, http.StatusServiceUnavailable, "failed to bootstrap operator: "+err.Error())
		return
	}

	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		c.handler.ServeHTTP(w, r)
		return
	}

	snap, err := c.state.Snapshot()
	if err != nil {
		writeConfigError(w, http.StatusInternalServerError, "snapshot state: "+err.Error())
		return
	}
	rec := newResponseRecorder()
	c.handler.ServeHTTP(rec, r)
	c.server.Idle()

	commitMsg := fmt.Sprintf("t12-ui: %s %s", r.Method, r.URL.Path)
	if _, err := c.state.CommitDiff(ctx, snap, commitMsg); err != nil {
		writeConfigError(w, http.StatusServiceUnavailable, "failed to commit state to GitHub: "+err.Error())
		return
	}
	for k, vals := range rec.header {
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	code := rec.code
	if code == 0 {
		code = http.StatusOK
	}
	w.WriteHeader(code)
	_, _ = w.Write(rec.body.Bytes())
}

func Handler(w http.ResponseWriter, r *http.Request) {
	cur, err := getRuntime(r)
	if err != nil {
		writeConfigError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	serveWithRuntime(cur, w, r)
}
