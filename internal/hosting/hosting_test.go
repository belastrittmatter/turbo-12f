package hosting

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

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

type fakeReader map[string]string

func (f fakeReader) FileAt(_, path string) ([]byte, error) {
	if s, ok := f[path]; ok {
		return []byte(s), nil
	}
	return nil, nil
}

func (f fakeReader) Files(_, prefix string) ([]string, error) {
	var out []string
	for p := range f {
		if strings.HasPrefix(p, prefix+"/") {
			out = append(out, p)
		}
	}
	return out, nil
}

func TestInspectTellsWhetherAProjectNeedsItsServer(t *testing.T) {
	for _, tc := range []struct {
		name    string
		files   fakeReader
		server  bool
		whyHas  string
		migrate int
	}{
		{"no configuration is a static site", fakeReader{"index.html": "x"}, false, "", 0},
		{"assets only", fakeReader{"wrangler.jsonc": `{"name":"a","assets":{"directory":"./dist"}}`}, false, "", 0},
		{"a worker that only serves the shell", fakeReader{
			"wrangler.jsonc": `{"name":"a","main":"src/worker.ts","assets":{"directory":"./dist/client"}}`,
			"src/worker.ts":  `app.get("*", (c) => c.env.ASSETS.fetch(c.req.raw))`,
		}, false, "", 0},
		{"a worker with an api", fakeReader{
			"wrangler.jsonc": `{"name":"a","main":"src/worker.ts"}`,
			"src/worker.ts":  `app.get("/api/posts", list)`,
		}, true, "/api", 0},
		{"a database", fakeReader{
			"wrangler.jsonc":            templateConfig,
			"src/worker/index.ts":       "export default {}",
			"migrations/0001_posts.sql": "CREATE TABLE posts (id int);",
			"migrations/notes.txt":      "not sql",
		}, true, "D1", 1},
		{"a cron", fakeReader{"wrangler.jsonc": `{"name":"a","triggers":{"crons":["* * * * *"]}}`}, true, "schedule", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := Inspect(tc.files, "HEAD")
			if err != nil {
				t.Fatal(err)
			}
			if p.NeedsServer != tc.server || !strings.Contains(p.Why, tc.whyHas) || len(p.Migrations) != tc.migrate {
				t.Fatalf("project = needs %v (%s), %d migrations", p.NeedsServer, p.Why, len(p.Migrations))
			}
		})
	}
}

func TestStripJSONCKeepsCommentLikeTextInStrings(t *testing.T) {
	got := string(StripJSONC([]byte("{\n \"url\": \"https://x.test/a//b\", // c\n /* d */ \"a\": [1, 2,],\n}")))
	var v map[string]any
	if err := json.Unmarshal([]byte(got), &v); err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	if v["url"] != "https://x.test/a//b" {
		t.Fatalf("url = %v", v["url"])
	}
}

// fakeOps records what reached the adapter's side of the wire and answers as told.
type fakeOps struct {
	cfAcct CloudflareAccount
	cf     CloudflareDeploy
	name   string
	deploy CloudflareResult
	err    error
}

func (f *fakeOps) DeployCloudflare(_ context.Context, a CloudflareAccount, d CloudflareDeploy) (CloudflareResult, error) {
	f.cfAcct, f.cf = a, d
	return f.deploy, f.err
}
func (f *fakeOps) DeployVercel(context.Context, VercelAccount, VercelDeploy) (VercelResult, error) {
	return VercelResult{}, f.err
}
func (f *fakeOps) DeleteWorker(_ context.Context, a CloudflareAccount, name string) error {
	f.cfAcct, f.name = a, name
	return f.err
}
func (f *fakeOps) DeleteD1ByName(context.Context, CloudflareAccount, string) error  { return f.err }
func (f *fakeOps) DeleteVercelProject(context.Context, VercelAccount, string) error { return f.err }
func (f *fakeOps) CheckHealth(context.Context, string) error                        { return f.err }

func inProcess(ops Ops) Adapter {
	return Adapter{Run: func(ctx context.Context, in []byte) ([]byte, error) {
		var out bytes.Buffer
		err := Serve(ctx, ops, bytes.NewReader(in), &out)
		return out.Bytes(), err
	}}
}

func TestAdapterCarriesTheWholeProjectAndKeepsAPartialResultWithTheProvidersRefusal(t *testing.T) {
	cfg, err := ParseWorkerConfig([]byte(templateConfig))
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeOps{
		deploy: CloudflareResult{Worker: "sproutdo", D1: []string{"d1-made"}},
		err:    &APIError{Provider: "Cloudflare", Status: 403, Message: "token wire-secret-1 is not allowed"},
	}
	res, err := inProcess(fake).DeployCloudflare(context.Background(), CloudflareAccount{Token: "wire-secret-1", Account: "acct"},
		CloudflareDeploy{Name: "sproutdo", Dist: "/tmp/dist", D1Names: map[string]string{"DB": "try-sproutdo"},
			Project: Project{Config: &cfg, NeedsServer: true, Why: "D1", Migrations: map[string][]byte{"migrations/0001.sql": []byte("CREATE TABLE t (id int);")}}})

	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 403 || strings.Contains(err.Error(), "wire-secret-1") {
		t.Fatalf("the refusal must come back as a scrubbed APIError: %v", err)
	}
	if len(res.D1) != 1 || res.D1[0] != "d1-made" {
		t.Fatalf("what the deploy created must survive its failure: %+v", res)
	}
	got := fake.cf
	if fake.cfAcct.Token != "wire-secret-1" || fake.cfAcct.Account != "acct" || got.Dist != "/tmp/dist" || got.D1Names["DB"] != "try-sproutdo" {
		t.Fatalf("call = %+v %+v", fake.cfAcct, got)
	}
	if got.Project.Config == nil || got.Project.Config.Main() != "src/worker/index.ts" || len(got.Project.Config.D1()) != 1 ||
		string(got.Project.Migrations["migrations/0001.sql"]) != "CREATE TABLE t (id int);" || !got.Project.NeedsServer {
		t.Fatalf("project = %+v", got.Project)
	}
	if _, err := json.Marshal(got.Project); err != nil {
		t.Fatal(err)
	}
}

func TestAdapterKeepsAProviders404RecognisableAndANilErrorNil(t *testing.T) {
	fake := &fakeOps{err: &APIError{Provider: "Cloudflare", Status: 404, Message: "Not Found"}}
	if err := inProcess(fake).DeleteWorker(context.Background(), CloudflareAccount{Token: "t", Account: "a"}, "gone"); !IsNotFound(err) || fake.name != "gone" {
		t.Fatalf("err = %v, name %q", err, fake.name)
	}
	fake.err = nil
	if err := inProcess(fake).CheckHealth(context.Background(), "https://x.test"); err != nil {
		t.Fatalf("err = %v", err)
	}
}
