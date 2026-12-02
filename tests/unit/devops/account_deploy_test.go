package devops_test

import (
	stdcontext "context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	adapterhosting "github.com/huyle-gradion/turbo-12f/internal/adapters/hosting"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

type seen struct{ method, path, query, auth string }

type fakeAPI struct {
	srv   *httptest.Server
	mu    sync.Mutex
	calls []seen
}

func newFakeAPI(t *testing.T, h func(w http.ResponseWriter, r *http.Request)) *fakeAPI {
	t.Helper()
	f := &fakeAPI{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		f.mu.Lock()
		f.calls = append(f.calls, seen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")})
		f.mu.Unlock()
		h(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) count(method, path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.method == method && c.path == path {
			n++
		}
	}
	return n
}

// answers200 is a health check that reaches no network: every address "answers", and the requested ones are recorded.
type answers200 struct {
	mu   sync.Mutex
	hits []string
}

func (a *answers200) RoundTrip(r *http.Request) (*http.Response, error) {
	a.mu.Lock()
	a.hits = append(a.hits, r.URL.String())
	a.mu.Unlock()
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok")), Header: http.Header{}, Request: r}, nil
}

// stagedProject is a repository whose staging and main branches hold the given files, with the artifact of that tree
// kept for the promotion and its built files (dist) on this host.
func stagedProject(t *testing.T, home record.Home, req string, repoFiles, dist map[string]string) (repo string) {
	t.Helper()
	repo, tree, git := releaseRepo(t)
	if repoFiles == nil {
		repoFiles = map[string]string{"README": "a project"}
	}
	for name, body := range repoFiles {
		p := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "-A")
	git("commit", "-q", "-m", "app")
	git("branch", "-f", "main", "staging")
	built := filepath.Join(t.TempDir(), "dist")
	for name, body := range dist {
		p := filepath.Join(built, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := devops.KeepArtifact(home, devops.Artifact{Project: "sproutdo", Tree: tree("staging"), Commit: git("rev-parse", "staging"), Request: req}, built); err != nil {
		t.Fatal(err)
	}
	return repo
}

const workerConfig = `{
  "name": "sproutdo",
  "compatibility_date": "2026-11-01",
  "main": "src/worker/index.ts",
  "assets": { "directory": "./dist/client" },
  "d1_databases": [{ "binding": "DB", "database_name": "sproutdo", "database_id": "0", "migrations_dir": "migrations" }]
}`

func TestNoAccountKeepsTheDryRunAndProductionPointsToConnections(t *testing.T) {
	home, req := newHome(t)
	repo := stagedProject(t, home, req, nil, map[string]string{"index.html": "x"})
	d := devops.AccountFromEnv(func(string) string { return "" }).Deployer("sproutdo", repo)
	if _, ok := d.(devops.DryRunOnly); !ok {
		t.Fatalf("with nothing connected the deployer must be the dry run, got %T", d)
	}
	res, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "sproutdo", RepoDir: repo, Deployer: d})
	if err != nil || res.Promotion.URL != "" || !strings.Contains(res.Promotion.Deployer, "dry-run") {
		t.Fatalf("dry run: %+v %v", res, err)
	}

	// On a host with no built files (a fresh worker job) and nothing connected, production is refused and says what to do.
	home2, req2 := newHome(t)
	repo2 := stagedProject(t, home2, req2, nil, map[string]string{"index.html": "x"})
	arts, _ := devops.Artifacts(home2, "sproutdo")
	if err := os.RemoveAll(filepath.Dir(mustLoad(t, home2, arts[0].Tree).Dir)); err != nil {
		t.Fatal(err)
	}
	res, err = devops.Promote(home2, devops.PromoteSpec{Request: req2, Project: "sproutdo", RepoDir: repo2, Deployer: d})
	if err != nil {
		t.Fatal(err)
	}
	if res.Promotion.Outcome != "refused" || res.Verdict != record.Blocked ||
		!strings.Contains(res.Promotion.Detail, "Your connections") || !strings.Contains(res.Promotion.Detail, "Try it online for 2 hours") {
		t.Fatalf("refusal = %+v", res.Promotion)
	}
}

func mustLoad(t *testing.T, home record.Home, tree string) devops.Artifact {
	t.Helper()
	a, err := devops.LoadArtifact(home, "sproutdo", tree)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestCloudflareAccountDeploysTheWorkerWithWranglerAndPromotionShowsTheRealURL(t *testing.T) {
	home, req := newHome(t)
	repo := stagedProject(t, home, req,
		map[string]string{"wrangler.jsonc": workerConfig, "src/worker/index.ts": "export default {}", "migrations/0001_posts.sql": "CREATE TABLE posts (id int);"},
		map[string]string{"client/index.html": "<h1>x</h1>", "worker/index.js": "export default {}"})
	api := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/acct123/d1/database":
			_, _ = w.Write([]byte(`{"result":[{"uuid":"existing-d1","name":"sproutdo"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	var wrangler [][]string
	var wranglerEnv []string
	var cfg string
	hits := &answers200{}
	d := devops.Account{Cloudflare: devops.CloudflareAccount{Token: "cf-token-1", ID: "acct123"}}.Deployer("sproutdo", repo).(*devops.AccountDeployer)
	d.Ops = adapterhosting.Direct{
		CloudflareURL: api.srv.URL,
		Wrangler:      []string{"wrangler"},
		Exec: func(_ stdcontext.Context, dir string, env []string, argv ...string) (string, error) {
			wrangler = append(wrangler, argv)
			wranglerEnv = env
			b, _ := os.ReadFile(filepath.Join(dir, "wrangler.json"))
			cfg = string(b)
			return "Deployed sproutdo\n  https://sproutdo.cone.workers.dev\n", nil
		},
		Health: adapterhosting.Health{HTTP: &http.Client{Transport: hits}, Tries: 1},
	}

	res, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "sproutdo", RepoDir: repo, Deployer: d})
	if err != nil {
		t.Fatal(err)
	}
	p := res.Promotion
	if p.Outcome != "promoted" || res.Verdict != record.Pass || p.URL != "https://sproutdo.cone.workers.dev" || !strings.Contains(p.Deployer, "Cloudflare") {
		t.Fatalf("promotion = %+v", p)
	}
	if len(hits.hits) != 1 || hits.hits[0] != p.URL {
		t.Fatalf("the health check must ask the live URL, asked %v", hits.hits)
	}
	if len(wrangler) != 2 || strings.Join(wrangler[0], " ") != "wrangler d1 migrations apply sproutdo --remote --config wrangler.json" ||
		strings.Join(wrangler[1], " ") != "wrangler deploy --config wrangler.json" {
		t.Fatalf("wrangler ran %v", wrangler)
	}
	if env := strings.Join(wranglerEnv, "\n"); !strings.Contains(env, "CLOUDFLARE_API_TOKEN=cf-token-1") || !strings.Contains(env, "CLOUDFLARE_ACCOUNT_ID=acct123") {
		t.Fatalf("wrangler must get the person's token and account: %v", wranglerEnv)
	}
	var rendered struct {
		Main string `json:"main"`
		D1   []struct {
			ID string `json:"database_id"`
		} `json:"d1_databases"`
	}
	if err := json.Unmarshal([]byte(cfg), &rendered); err != nil || rendered.Main != "dist/worker/index.js" || rendered.D1[0].ID != "existing-d1" {
		t.Fatalf("deploy config = %s (%v)", cfg, err)
	}
	for _, c := range api.calls {
		if c.auth != "Bearer cf-token-1" {
			t.Errorf("%s %s used auth %q", c.method, c.path, c.auth)
		}
	}
	history, _ := devops.Promotions(home, "sproutdo")
	if len(history) != 1 || history[0].URL != p.URL {
		t.Fatalf("the run must record the real URL: %+v", history)
	}
}

func TestVercelAccountDeploysTheStaticOutputThroughTheRESTAPI(t *testing.T) {
	home, req := newHome(t)
	repo := stagedProject(t, home, req, map[string]string{"package.json": "{}"}, map[string]string{"index.html": "<h1>x</h1>", "assets/a.js": "1"})
	api := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v13/deployments" {
			_, _ = w.Write([]byte(`{"id":"dpl_9","url":"sproutdo-xyz.vercel.app","readyState":"READY","alias":["sproutdo.vercel.app"]}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	hits := &answers200{}
	d := devops.Account{Vercel: devops.VercelAccount{Token: "vc-token-1", Team: "cone-labs"}}.Deployer("sproutdo", repo).(*devops.AccountDeployer)
	d.Ops = adapterhosting.Direct{VercelURL: api.srv.URL, Health: adapterhosting.Health{HTTP: &http.Client{Transport: hits}, Tries: 1}}
	res, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "sproutdo", RepoDir: repo, Deployer: d})
	if err != nil {
		t.Fatal(err)
	}
	if res.Promotion.Outcome != "promoted" || res.Promotion.URL != "https://sproutdo.vercel.app" || !strings.Contains(res.Promotion.Deployer, "Vercel") {
		t.Fatalf("promotion = %+v", res.Promotion)
	}
	if api.count(http.MethodPost, "/v13/deployments") != 1 {
		t.Fatalf("calls = %v", api.calls)
	}
	for _, c := range api.calls {
		if c.auth != "Bearer vc-token-1" || !strings.Contains(c.query, "slug=cone-labs") {
			t.Errorf("%s %s?%s auth %q: the person's own token, scoped to their team", c.method, c.path, c.query, c.auth)
		}
	}
	if len(hits.hits) != 1 || hits.hits[0] != "https://sproutdo.vercel.app" {
		t.Fatalf("health asked %v", hits.hits)
	}
}

func TestVercelOnlyCannotDeployAProjectThatNeedsItsWorker(t *testing.T) {
	home, req := newHome(t)
	repo := stagedProject(t, home, req,
		map[string]string{"wrangler.jsonc": workerConfig, "src/worker/index.ts": "export default {}"},
		map[string]string{"client/index.html": "x", "worker/index.js": "x"})
	api := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) })
	d := devops.Account{Vercel: devops.VercelAccount{Token: "t"}}.Deployer("sproutdo", repo).(*devops.AccountDeployer)
	d.Ops = adapterhosting.Direct{VercelURL: api.srv.URL}
	res, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "sproutdo", RepoDir: repo, Deployer: d})
	if err != nil {
		t.Fatal(err)
	}
	if res.Promotion.Outcome != "refused" || res.Verdict != record.Blocked || !strings.Contains(res.Promotion.Detail, "Cloudflare") || len(api.calls) != 0 {
		t.Fatalf("promotion = %+v, calls %v", res.Promotion, api.calls)
	}
}

func TestAProviderRejectingThePersonsTokenIsACredentialProblemNotAnIncident(t *testing.T) {
	home, req := newHome(t)
	repo := stagedProject(t, home, req, nil, map[string]string{"index.html": "x"})
	api := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":"forbidden","message":"Not authorized"}}`))
	})
	d := devops.Account{Vercel: devops.VercelAccount{Token: "expired"}}.Deployer("sproutdo", repo).(*devops.AccountDeployer)
	d.Ops = adapterhosting.Direct{VercelURL: api.srv.URL}
	res, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "sproutdo", RepoDir: repo, Deployer: d})
	if err != nil {
		t.Fatal(err)
	}
	if res.Promotion.Outcome != "failed" || res.Promotion.Class != string(devops.Credential) || res.Verdict != record.Blocked {
		t.Fatalf("promotion = %+v", res.Promotion)
	}
}

func TestAccountFromEnvNeedsBothCloudflareValuesAndPrefersCloudflare(t *testing.T) {
	env := map[string]string{"CLOUDFLARE_API_TOKEN": "t"}
	get := func(k string) string { return env[k] }
	if devops.AccountFromEnv(get).Connected() {
		t.Fatal("a Cloudflare token without its account id is not a connection")
	}
	env["CLOUDFLARE_ACCOUNT_ID"] = "a"
	env["VERCEL_TOKEN"] = "v"
	a := devops.AccountFromEnv(get)
	if a.Cloudflare.ID != "a" || a.Vercel.Token != "v" || !strings.Contains(a.Names(), "Cloudflare") || !strings.Contains(a.Names(), "Vercel") {
		t.Fatalf("account = %+v", a)
	}
}
