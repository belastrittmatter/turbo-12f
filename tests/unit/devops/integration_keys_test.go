package devops_test

import (
	stdcontext "context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	adapterhosting "github.com/huyle-gradion/turbo-12f/internal/adapters/hosting"
	"github.com/huyle-gradion/turbo-12f/internal/integrations"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

const (
	sentinelID     = "sentinel-client-id-7f3a91"
	sentinelSecret = "sentinel-client-secret-c04e55"
)

func TestProductionWaitsForAnIntegrationKeyAndThenSetsItAsASecretOnTheWorker(t *testing.T) {
	projectenvtest.UseKey(t)
	home, req := newHome(t)
	repo := stagedProject(t, home, req,
		map[string]string{"wrangler.jsonc": workerConfig, "src/worker/index.ts": "export default {}", "migrations/0001_posts.sql": "CREATE TABLE posts (id int);"},
		map[string]string{"client/index.html": "<h1>x</h1>", "worker/index.js": "export default {}"})
	store := projectenv.Open(home)
	google := integrations.Integration{Provider: "google", Use: "People sign in with their Google account", Auth: integrations.OAuthApp,
		EnvVars: []string{"GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET"}}
	if err := store.SetIntegrations("sproutdo", req, []integrations.Integration{google}); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	secretBodies := map[string]string{}
	var otherCalls []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/acct123/d1/database":
			_, _ = w.Write([]byte(`{"result":[{"uuid":"existing-d1","name":"sproutdo"}]}`))
		case r.Method == http.MethodPut && r.URL.Path == "/accounts/acct123/workers/scripts/sproutdo/secrets":
			body, _ := io.ReadAll(r.Body)
			var got struct{ Name, Text, Type string }
			_ = json.Unmarshal(body, &got)
			mu.Lock()
			secretBodies[got.Name] = got.Text
			mu.Unlock()
			_, _ = w.Write([]byte(`{"result":{"name":"x"}}`))
		default:
			mu.Lock()
			otherCalls = append(otherCalls, r.Method+" "+r.URL.Path)
			mu.Unlock()
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(api.Close)
	var wrangler [][]string
	var wranglerEnv []string
	deployer := func() *devops.AccountDeployer {
		d := devops.Account{Cloudflare: devops.CloudflareAccount{Token: "cf-token-1", ID: "acct123"}}.WithKeys(store).Deployer("sproutdo", repo).(*devops.AccountDeployer)
		d.Ops = adapterhosting.Direct{
			CloudflareURL: api.URL,
			Wrangler:      []string{"wrangler"},
			Exec: func(_ stdcontext.Context, _ string, env []string, argv ...string) (string, error) {
				wrangler = append(wrangler, argv)
				wranglerEnv = env
				return "Deployed sproutdo\n  https://sproutdo.cone.workers.dev\n", nil
			},
			Health: adapterhosting.Health{HTTP: &http.Client{Transport: &answers200{}}, Tries: 1},
		}
		return d
	}

	res, err := devops.Promote(home, devops.PromoteSpec{Request: req, Project: "sproutdo", RepoDir: repo, Deployer: deployer()})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Blocked || res.Promotion.Outcome != "refused" {
		t.Fatalf("a missing key must hold production, not fail it: %+v", res)
	}
	for _, want := range []string{"Add your Google key", "GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET", "Production"} {
		if !strings.Contains(res.Promotion.Detail, want) {
			t.Errorf("the refusal %q lacks %q", res.Promotion.Detail, want)
		}
	}
	if len(wrangler) != 0 || len(secretBodies) != 0 {
		t.Fatalf("nothing may be deployed while a key is missing: wrangler %v, secrets %v", wrangler, secretBodies)
	}

	for name, value := range map[string]string{"GOOGLE_CLIENT_ID": sentinelID, "GOOGLE_CLIENT_SECRET": sentinelSecret} {
		if _, err := store.Set("sproutdo", name, value, projectenv.RuntimeEnvironments, "ada"); err != nil {
			t.Fatal(err)
		}
	}
	res, err = devops.Promote(home, devops.PromoteSpec{Request: req, Project: "sproutdo", RepoDir: repo, Deployer: deployer()})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass || res.Promotion.Outcome != "promoted" {
		t.Fatalf("with the keys set production deploys: %+v", res)
	}
	if secretBodies["GOOGLE_CLIENT_ID"] != sentinelID || secretBodies["GOOGLE_CLIENT_SECRET"] != sentinelSecret || len(secretBodies) != 2 {
		t.Fatalf("the Worker must receive exactly the integration keys as secrets, got %v", secretBodies)
	}

	history, _ := devops.Promotions(home, "sproutdo")
	evidence, _ := json.Marshal(struct {
		Result   devops.PromoteResult
		History  []devops.Promotion
		Wrangler [][]string
		Env      []string
		Other    []string
	}{res, history, wrangler, wranglerEnv, otherCalls})
	reports, _ := home.Reports(req)
	reportJSON, _ := json.Marshal(reports)
	for _, text := range []string{string(evidence), string(reportJSON)} {
		if strings.Contains(text, sentinelID) || strings.Contains(text, sentinelSecret) {
			t.Fatalf("a key value reached the recorded evidence: %.300s", text)
		}
	}
}
