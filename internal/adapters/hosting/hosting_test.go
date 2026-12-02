package hosting

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	core "github.com/huyle-gradion/turbo-12f/internal/hosting"
)

type call struct {
	Method, Path, Query, Auth, Digest string
	Body                              []byte
}

type recorder struct {
	mu    sync.Mutex
	calls []call
}

func (r *recorder) add(req *http.Request) call {
	b, _ := io.ReadAll(req.Body)
	c := call{req.Method, req.URL.Path, req.URL.RawQuery, req.Header.Get("Authorization"), req.Header.Get("x-vercel-digest"), b}
	r.mu.Lock()
	r.calls = append(r.calls, c)
	r.mu.Unlock()
	return c
}

func (r *recorder) find(method, path string) []call {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []call
	for _, c := range r.calls {
		if c.Method == method && c.Path == path {
			out = append(out, c)
		}
	}
	return out
}

func writeSite(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestVercelDeployUploadsMissingFilesAndReturnsTheProductionAlias(t *testing.T) {
	rec := &recorder{}
	posted := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := rec.add(r)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v13/deployments":
			posted++
			if posted == 1 {
				var body struct {
					Files []struct{ SHA string } `json:"files"`
				}
				_ = json.Unmarshal(c.Body, &body)
				missing := []string{}
				for _, f := range body.Files {
					missing = append(missing, f.SHA)
				}
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "missing_files", "message": "Missing files", "missing": missing}})
				return
			}
			_, _ = w.Write([]byte(`{"id":"dpl_1","url":"sproutdo-abc.vercel.app","readyState":"QUEUED"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v13/deployments/dpl_1":
			_, _ = w.Write([]byte(`{"readyState":"READY","alias":["sproutdo.vercel.app","sproutdo-cone.vercel.app"]}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	dir := writeSite(t, map[string]string{"index.html": "<h1>hi</h1>", "assets/app.js": "console.log(1)"})
	v := Vercel{Token: "tok-vercel", Team: "cone-labs", BaseURL: srv.URL, Sleep: func(time.Duration) {}}
	res, err := v.Deploy(context.Background(), core.VercelDeploy{Project: "Sproutdo", Dir: dir, Production: true, Public: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.URL != "https://sproutdo.vercel.app" || res.Project != "sproutdo" {
		t.Fatalf("result = %+v", res)
	}
	deploys := rec.find(http.MethodPost, "/v13/deployments")
	if len(deploys) != 2 {
		t.Fatalf("deployment requests = %d, want 2 (refused for missing files, then accepted)", len(deploys))
	}
	for _, c := range rec.calls {
		if c.Auth != "Bearer tok-vercel" {
			t.Errorf("%s %s sent auth %q", c.Method, c.Path, c.Auth)
		}
		if !strings.Contains(c.Query, "slug=cone-labs") {
			t.Errorf("%s %s lacks the team: %q", c.Method, c.Path, c.Query)
		}
	}
	var body struct {
		Name   string `json:"name"`
		Target string `json:"target"`
		Files  []struct {
			File string `json:"file"`
			SHA  string `json:"sha"`
			Size int    `json:"size"`
		} `json:"files"`
	}
	if err := json.Unmarshal(deploys[1].Body, &body); err != nil {
		t.Fatal(err)
	}
	if body.Name != "sproutdo" || body.Target != "production" {
		t.Fatalf("body = %+v", body)
	}
	names := map[string]bool{}
	for _, f := range body.Files {
		names[f.File] = true
	}
	for _, want := range []string{"index.html", "assets/app.js", "vercel.json"} {
		if !names[want] {
			t.Errorf("deployment lacks %s: %v", want, names)
		}
	}
	uploads := rec.find(http.MethodPost, "/v2/files")
	if len(uploads) != 3 {
		t.Fatalf("uploaded %d files, want 3", len(uploads))
	}
	for _, u := range uploads {
		if u.Digest == "" || sha1Hex(u.Body) != u.Digest {
			t.Errorf("an upload's digest %q does not match its bytes", u.Digest)
		}
	}
	if len(rec.find(http.MethodPatch, "/v9/projects/sproutdo")) != 1 {
		t.Errorf("a public site must turn Vercel Authentication off")
	}
}

func TestVercelDeployAttachesTheDomainAndFallsBackWhenItCannot(t *testing.T) {
	for _, tc := range []struct {
		name       string
		domainCode int
		wantURL    string
		wantNote   bool
	}{
		{"attached", 200, "https://sproutdo.try.example.test", false},
		{"refused", 403, "https://sproutdo.vercel.app", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/v13/deployments" && r.Method == http.MethodPost:
					_, _ = w.Write([]byte(`{"id":"d","url":"x.vercel.app","readyState":"READY","alias":["sproutdo.vercel.app"]}`))
				case strings.HasSuffix(r.URL.Path, "/domains"):
					w.WriteHeader(tc.domainCode)
					_, _ = w.Write([]byte(`{"error":{"code":"forbidden","message":"domain not in team"}}`))
				default:
					_, _ = w.Write([]byte(`{}`))
				}
			}))
			defer srv.Close()
			dir := writeSite(t, map[string]string{"index.html": "x"})
			res, err := Vercel{Token: "t", BaseURL: srv.URL}.Deploy(context.Background(),
				core.VercelDeploy{Project: "sproutdo", Dir: dir, Production: true, Domain: "sproutdo.try.example.test"})
			if err != nil {
				t.Fatal(err)
			}
			if res.URL != tc.wantURL || (res.Note != "") != tc.wantNote {
				t.Fatalf("result = %+v", res)
			}
		})
	}
}

func TestVercelDeleteProjectTreatsGoneAsDone(t *testing.T) {
	rec := &recorder{}
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"gone"}}`))
	}))
	defer srv.Close()
	v := Vercel{Token: "t", Team: "team_abc", BaseURL: srv.URL}
	if err := v.DeleteProject(context.Background(), "try-sproutdo"); err != nil {
		t.Fatal(err)
	}
	status = http.StatusNotFound
	if err := v.DeleteProject(context.Background(), "try-sproutdo"); err != nil {
		t.Fatalf("a project already gone is not an error: %v", err)
	}
	status = http.StatusForbidden
	if err := v.DeleteProject(context.Background(), "try-sproutdo"); err == nil || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("a refused token must surface its status: %v", err)
	}
	if c := rec.calls[0]; c.Method != http.MethodDelete || c.Path != "/v9/projects/try-sproutdo" || !strings.Contains(c.Query, "teamId=team_abc") {
		t.Fatalf("call = %+v", c)
	}
}

const templateConfig = `{
  // the worker
  "name": "sproutdo",
  "compatibility_date": "2026-11-01",
  "main": "src/worker/index.ts",
  "assets": { "directory": "./dist/client", "binding": "ASSETS", "not_found_handling": "none" },
  "d1_databases": [
    { "binding": "DB", "database_name": "sproutdo", "database_id": "0000", "migrations_dir": "migrations", },
  ]
}`

func TestCloudflareDeployCreatesD1MigratesAndDeploysThePrebuiltWorker(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/acct1/d1/database":
			_, _ = w.Write([]byte(`{"result":[]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/accounts/acct1/d1/database":
			_, _ = w.Write([]byte(`{"result":{"uuid":"d1-uuid","name":"sproutdo"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg, err := core.ParseWorkerConfig([]byte(templateConfig))
	if err != nil {
		t.Fatal(err)
	}
	dist := writeSite(t, map[string]string{"client/index.html": "<h1>x</h1>", "worker/index.js": "export default {}"})
	type ran struct {
		dir    string
		env    []string
		argv   []string
		config string
	}
	var runs []ran
	exec := func(_ context.Context, dir string, env []string, argv ...string) (string, error) {
		cfgText, _ := os.ReadFile(filepath.Join(dir, "wrangler.json"))
		if _, err := os.Stat(filepath.Join(dir, "migrations", "0001_posts.sql")); err != nil {
			t.Errorf("the migrations are not in the deploy folder: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "dist", "client", "index.html")); err != nil {
			t.Errorf("the built files are not in the deploy folder: %v", err)
		}
		runs = append(runs, ran{dir, env, argv, string(cfgText)})
		return "Uploaded sproutdo\nDeployed sproutdo triggers\n  https://sproutdo.cone.workers.dev\n", nil
	}
	cf := Cloudflare{Token: "tok-cf", Account: "acct1", BaseURL: srv.URL, Wrangler: []string{"wrangler"}, Run: exec}
	res, err := cf.Deploy(context.Background(), core.CloudflareDeploy{Name: "sproutdo", Dist: dist,
		Project: core.Project{Config: &cfg, NeedsServer: true, Migrations: map[string][]byte{"migrations/0001_posts.sql": []byte("CREATE TABLE posts (id int);")}}})
	if err != nil {
		t.Fatal(err)
	}
	if res.URL != "https://sproutdo.cone.workers.dev" || res.Worker != "sproutdo" || len(res.D1) != 1 || res.D1[0] != "d1-uuid" {
		t.Fatalf("result = %+v", res)
	}
	for _, c := range rec.calls {
		if c.Auth != "Bearer tok-cf" {
			t.Errorf("%s %s sent auth %q", c.Method, c.Path, c.Auth)
		}
	}
	if len(runs) != 2 {
		t.Fatalf("wrangler ran %d times, want 2 (migrations, deploy): %v", len(runs), runs)
	}
	if got := strings.Join(runs[0].argv, " "); got != "wrangler d1 migrations apply sproutdo --remote --config wrangler.json" {
		t.Errorf("migrations command = %q", got)
	}
	if got := strings.Join(runs[1].argv, " "); got != "wrangler deploy --config wrangler.json" {
		t.Errorf("deploy command = %q", got)
	}
	env := strings.Join(runs[1].env, "\n")
	for _, want := range []string{"CLOUDFLARE_API_TOKEN=tok-cf", "CLOUDFLARE_ACCOUNT_ID=acct1", "CLOUDFLARE_API_BASE_URL=" + srv.URL} {
		if !strings.Contains(env, want) {
			t.Errorf("wrangler env lacks %s: %v", want, runs[1].env)
		}
	}
	var rendered map[string]any
	if err := json.Unmarshal([]byte(runs[1].config), &rendered); err != nil {
		t.Fatalf("rendered config: %v\n%s", err, runs[1].config)
	}
	if rendered["main"] != "dist/worker/index.js" || rendered["name"] != "sproutdo" {
		t.Errorf("rendered config = %v", rendered)
	}
	if assets := rendered["assets"].(map[string]any); assets["directory"] != "./dist/client" {
		t.Errorf("assets = %v", assets)
	}
	if dbs := rendered["d1_databases"].([]any); dbs[0].(map[string]any)["database_id"] != "d1-uuid" {
		t.Errorf("d1 = %v", dbs)
	}
}

func TestCloudflareDeployFallsBackToTheAccountSubdomainAndServesStaticProjects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/accounts/acct1/workers/subdomain" {
			_, _ = w.Write([]byte(`{"result":{"subdomain":"cone"}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	dist := writeSite(t, map[string]string{"index.html": "<h1>x</h1>"})
	var rendered string
	exec := func(_ context.Context, dir string, _ []string, argv ...string) (string, error) {
		b, _ := os.ReadFile(filepath.Join(dir, "wrangler.json"))
		rendered = string(b)
		return "Deployed\n", nil
	}
	cf := Cloudflare{Token: "t", Account: "acct1", BaseURL: srv.URL, Wrangler: []string{"w"}, Run: exec}
	res, err := cf.Deploy(context.Background(), core.CloudflareDeploy{Name: "try-x", Dist: dist})
	if err != nil {
		t.Fatal(err)
	}
	if res.URL != "https://try-x.cone.workers.dev" {
		t.Fatalf("URL = %q", res.URL)
	}
	if !strings.Contains(rendered, `"directory": "./dist"`) || strings.Contains(rendered, `"main"`) {
		t.Fatalf("a static project deploys its files only:\n%s", rendered)
	}
}

func TestCloudflareDeleteWorkerAndDatabaseByName(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/a/d1/database":
			_, _ = w.Write([]byte(`{"result":[{"uuid":"u-1","name":"try-x"},{"uuid":"u-2","name":"try-xy"}]}`))
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/accounts/a/workers/scripts/"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errors":[{"code":10007,"message":"worker not found"}]}`))
		default:
			_, _ = w.Write([]byte(`{"result":{}}`))
		}
	}))
	defer srv.Close()
	cf := Cloudflare{Token: "t", Account: "a", BaseURL: srv.URL}
	if err := cf.DeleteWorker(context.Background(), "try-x"); err != nil {
		t.Fatalf("a Worker already gone is not an error: %v", err)
	}
	if err := cf.DeleteD1ByName(context.Background(), "try-x"); err != nil {
		t.Fatal(err)
	}
	if got := rec.find(http.MethodDelete, "/accounts/a/d1/database/u-1"); len(got) != 1 {
		t.Fatalf("must delete exactly the database named try-x: %v", rec.calls)
	}
	if got := rec.find(http.MethodDelete, "/accounts/a/d1/database/u-2"); len(got) != 0 {
		t.Fatalf("deleted a database that only shares a prefix")
	}
}

func TestAProviderRefusalCarriesItsStatusAndNeverTheToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"errors":[{"code":10000,"message":"Authentication error"}]}`))
	}))
	defer srv.Close()
	err := Cloudflare{Token: "super-secret-token", Account: "a", BaseURL: srv.URL}.Verify(context.Background())
	if err == nil || !strings.Contains(err.Error(), "HTTP 403") || strings.Contains(err.Error(), "super-secret-token") {
		t.Fatalf("err = %v", err)
	}
	// A server that is not there: the transport error must not quote the URL.
	srv.Close()
	err = Vercel{Token: "super-secret-token", Team: "t", BaseURL: srv.URL}.DeleteProject(context.Background(), "x")
	if err == nil || strings.Contains(err.Error(), "super-secret-token") {
		t.Fatalf("err = %v", err)
	}
}

func TestHealthRetriesUntilTheSiteAnswers(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()
	slept := 0
	h := Health{Tries: 5, Every: time.Second, Sleep: func(time.Duration) { slept++ }}
	if err := h.Check(context.Background(), srv.URL); err != nil || n != 3 || slept != 2 {
		t.Fatalf("err=%v requests=%d slept=%d", err, n, slept)
	}
	n = -100
	if err := (Health{Tries: 2, Sleep: func(time.Duration) {}}).Check(context.Background(), srv.URL); err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("a site that never answers must fail with its status: %v", err)
	}
}

func TestHealthTreatsVercelSignInAsUpButNotAnyOther401(t *testing.T) {
	protected := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if protected {
			w.Header().Set("X-Vercel-Id", "fra1::abc")
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	h := Health{Tries: 1}
	if err := h.Check(context.Background(), srv.URL); err != nil {
		t.Fatalf("Vercel's own sign-in wall means the site is up: %v", err)
	}
	protected = false
	if err := h.Check(context.Background(), srv.URL); err == nil {
		t.Fatal("a plain 401 is not a healthy site")
	}
}
