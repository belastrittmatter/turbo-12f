package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
)

type envPageResp struct {
	CanEdit bool `json:"canEdit"`
	Vars    []struct {
		Name         string   `json:"name"`
		Environments []string `json:"environments"`
		UpdatedBy    string   `json:"updatedBy"`
	} `json:"vars"`
}

func TestProjectEnvEndpointsStoreSealedValuesAndNeverReturnThem(t *testing.T) {
	projectenvtest.UseKey(t) // the master key is an environment variable, so this test cannot be parallel
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "view@example.com", "bakery-blog", "viewer")
	editor := a.member(op, "ed@example.com", "bakery-blog", "editor")
	outsider := a.member(op, "out@example.com", "florist", "editor")
	const secret = "pk_live_very-secret-value-42"

	if rec := a.post("/api/p/bakery-blog/env", url.Values{"name": {"PAYMENTS_KEY"}, "value": {secret}, "environments": {"preview", "production"}}, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer POST env = %d %s, want 403", rec.Code, rec.Body.String())
	}
	if rec := a.get("/api/p/bakery-blog/env", outsider); rec.Code != http.StatusNotFound {
		t.Fatalf("outsider GET env = %d, want 404", rec.Code)
	}
	if rec := a.post("/api/p/bakery-blog/env", url.Values{"name": {"HOME"}, "value": {"x"}}, editor); rec.Code != http.StatusBadRequest {
		t.Fatalf("reserved name = %d %s, want 400", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/p/bakery-blog/env", url.Values{"name": {"PAYMENTS_KEY"}, "value": {secret}, "environments": {"preview,production"}}, editor); rec.Code != http.StatusOK {
		t.Fatalf("editor POST env = %d %s", rec.Code, rec.Body.String())
	}

	for who, session := range map[string]string{"operator": op, "editor": editor, "viewer": viewer} {
		rec := a.get("/api/p/bakery-blog/env", session)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s GET env = %d %s", who, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatalf("%s got the plaintext value back: %s", who, rec.Body.String())
		}
		page := decode[envPageResp](t, rec)
		if len(page.Vars) != 1 || page.Vars[0].Name != "PAYMENTS_KEY" || page.Vars[0].UpdatedBy != "ed@example.com" ||
			strings.Join(page.Vars[0].Environments, ",") != "preview,production" {
			t.Fatalf("%s page = %+v", who, page)
		}
		if want := who != "viewer"; page.CanEdit != want {
			t.Fatalf("%s canEdit = %v, want %v", who, page.CanEdit, want)
		}
	}

	got, err := projectenv.Open(a.home).Resolve("bakery-blog", projectenv.Production)
	if err != nil || got["PAYMENTS_KEY"] != secret {
		t.Fatalf("the saved value must reach the production environment: %v %v", got, err)
	}
	if dev, _ := projectenv.Open(a.home).Resolve("bakery-blog", projectenv.Development); len(dev) != 0 {
		t.Fatalf("a preview+production variable reached development: %v", dev)
	}

	if rec := a.post("/api/p/bakery-blog/env/delete", url.Values{"name": {"PAYMENTS_KEY"}}, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer delete = %d, want 403", rec.Code)
	}
	if rec := a.post("/api/p/bakery-blog/env/delete", url.Values{"name": {"PAYMENTS_KEY"}}, editor); rec.Code != http.StatusOK {
		t.Fatalf("editor delete = %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/p/bakery-blog/env/delete", url.Values{"name": {"PAYMENTS_KEY"}}, editor); rec.Code != http.StatusNotFound {
		t.Fatalf("second delete = %d, want 404", rec.Code)
	}
	if page := decode[envPageResp](t, a.get("/api/p/bakery-blog/env", op)); len(page.Vars) != 0 {
		t.Fatalf("variables after delete: %+v", page.Vars)
	}
}

func TestProjectLogsPagesAndFiltersEventsAcrossConversationsWithoutSecrets(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	for i, text := range []string{"first", "second", "third"} {
		if _, err := a.home.Append(bakeryReq, record.Event{Type: record.EvDecision, Detail: map[string]any{"note": text, "token": "tok-" + text, "n": i}}); err != nil {
			t.Fatal(err)
		}
	}
	type logsResp struct {
		Total  int                                       `json:"total"`
		Offset int                                       `json:"offset"`
		Limit  int                                       `json:"limit"`
		Rows   []struct{ Request, Kind, Summary string } `json:"rows"`
		Kinds  []struct {
			Kind  string
			Count int
		} `json:"kinds"`
		Conversations []struct {
			ID    string
			Count int
		} `json:"conversations"`
	}
	rec := a.get("/api/p/bakery-blog/logs?kind=decision&limit=2", op)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET logs = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "tok-") {
		t.Fatalf("a token field reached the log: %s", rec.Body.String())
	}
	first := decode[logsResp](t, rec)
	if first.Total != 3 || len(first.Rows) != 2 || first.Limit != 2 {
		t.Fatalf("page 1 = %+v", first)
	}
	if first.Rows[0].Kind != record.EvDecision || first.Rows[0].Request != bakeryReq {
		t.Fatalf("row = %+v", first.Rows[0])
	}
	if len(first.Kinds) < 2 || len(first.Conversations) == 0 {
		t.Fatalf("facets = %+v %+v", first.Kinds, first.Conversations)
	}
	second := decode[logsResp](t, a.get("/api/p/bakery-blog/logs?kind=decision&limit=2&offset=2", op))
	if second.Total != 3 || len(second.Rows) != 1 || second.Offset != 2 {
		t.Fatalf("page 2 = %+v", second)
	}
	all := decode[logsResp](t, a.get("/api/p/bakery-blog/logs?conversation="+bakeryReq, op))
	if all.Total < 5 {
		t.Fatalf("conversation filter total = %d", all.Total)
	}
	if rec := a.get("/api/p/bakery-blog/logs?conversation="+floristReq, op); rec.Code != http.StatusNotFound {
		t.Fatalf("another project's conversation = %d, want 404", rec.Code)
	}
}

func TestProjectStorageReportsUsageAndClearsOnlyTheBuildCache(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "view@example.com", "bakery-blog", "viewer")
	cache := filepath.Join(a.home.Dir, "go-cache", "bakery-blog")
	if err := os.MkdirAll(filepath.Join(cache, "ab"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "ab", "entry"), []byte(strings.Repeat("x", 8192)), 0o600); err != nil {
		t.Fatal(err)
	}
	type storageResp struct {
		Total    int64 `json:"total"`
		CanClean bool  `json:"canClean"`
		Items    []struct {
			Key       string `json:"key"`
			Bytes     int64  `json:"bytes"`
			Cleanable bool   `json:"cleanable"`
		} `json:"items"`
	}
	page := decode[storageResp](t, a.get("/api/p/bakery-blog/storage", op))
	var caches, records int64
	cleanable := false
	for _, it := range page.Items {
		switch it.Key {
		case "caches":
			caches, cleanable = it.Bytes, it.Cleanable
		case "records":
			records = it.Bytes
		}
	}
	if caches < 8192 || !cleanable || records == 0 || page.Total < caches {
		t.Fatalf("storage page = %+v", page)
	}
	if vp := decode[storageResp](t, a.get("/api/p/bakery-blog/storage", viewer)); vp.CanClean {
		t.Fatalf("a viewer must not be offered the cleanup: %+v", vp)
	}
	if rec := a.post("/api/p/bakery-blog/storage/cleanup", url.Values{"target": {"caches"}}, viewer); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer cleanup = %d, want 403", rec.Code)
	}
	if rec := a.post("/api/p/bakery-blog/storage/cleanup", url.Values{"target": {"evidence"}}, op); rec.Code != http.StatusBadRequest {
		t.Fatalf("cleanup of evidence = %d, want 400", rec.Code)
	}
	if rec := a.post("/api/p/bakery-blog/storage/cleanup", url.Values{"target": {"caches"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("cleanup = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("the cache is still there: %v", err)
	}
	if _, err := a.home.Events(bakeryReq); err != nil {
		t.Fatalf("the records must survive a cache cleanup: %v", err)
	}
}

func TestProjectUsageIsTheScorecardOfOneProject(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	viewer := a.member(op, "view@example.com", "bakery-blog", "viewer")
	type usageResp struct {
		Days      int   `json:"days"`
		Requests  int   `json:"requests"`
		Proposals []any `json:"proposals"`
		Projects  []struct {
			Project string `json:"project"`
		} `json:"projects"`
	}
	for who, session := range map[string]string{"operator": op, "viewer": viewer} {
		rec := a.get("/api/p/bakery-blog/usage?days=7", session)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s usage = %d %s", who, rec.Code, rec.Body.String())
		}
		page := decode[usageResp](t, rec)
		if page.Days != 7 || page.Requests != 1 || len(page.Proposals) != 0 {
			t.Fatalf("%s usage = %+v", who, page)
		}
		for _, p := range page.Projects {
			if p.Project == "florist" {
				t.Fatalf("%s usage includes another project: %+v", who, page.Projects)
			}
		}
	}
}

func TestProjectDeploymentsListsPromotionsBuildsAndTheLiveOne(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	if _, err := a.home.DB.PutDoc(t.Context(), devops.ArtifactKind, "bakery-blog/tree-live",
		devops.Artifact{Project: "bakery-blog", Tree: "tree-live", Commit: "c1", Request: bakeryReq, At: 1700000100}, db.Absent); err != nil {
		t.Fatal(err)
	}
	for _, p := range []devops.Promotion{
		{Tree: "tree-old", Commit: "c0", Deployer: "dry-run only", Outcome: "promoted", At: 1700000000},
		{Tree: "tree-live", Commit: "c1", Deployer: "dry-run only", Outcome: "promoted", At: 1700000200},
		{Tree: "tree-bad", Commit: "c2", Deployer: "dry-run only", Outcome: "failed", Class: "transient", Detail: "exit 1", At: 1700000300},
	} {
		if _, err := a.home.DB.AppendLog(t.Context(), "promotions:bakery-blog", p); err != nil {
			t.Fatal(err)
		}
	}
	type deploymentsResp struct {
		Live *struct {
			Tree string `json:"tree"`
		} `json:"live"`
		Promotions []struct {
			Tree    string `json:"tree"`
			Outcome string `json:"outcome"`
		} `json:"promotions"`
		Builds []struct {
			Tree    string `json:"tree"`
			Request string `json:"request"`
		} `json:"builds"`
	}
	page := decode[deploymentsResp](t, a.get("/api/p/bakery-blog/deployments", op))
	if page.Live == nil || page.Live.Tree != "tree-live" {
		t.Fatalf("live = %+v", page.Live)
	}
	if len(page.Promotions) != 3 || page.Promotions[0].Tree != "tree-bad" || page.Promotions[0].Outcome != "failed" {
		t.Fatalf("promotions newest first = %+v", page.Promotions)
	}
	if len(page.Builds) != 1 || page.Builds[0].Tree != "tree-live" || page.Builds[0].Request != bakeryReq {
		t.Fatalf("builds = %+v", page.Builds)
	}
}

func TestProjectCICombinesGateChecksWithWorkflowRunsAndSaysWhenThereIsNoRepo(t *testing.T) {
	t.Parallel()
	a, op, _ := seedContractApp(t)
	ledger := release.LedgerOf(a.home, "bakery-blog")
	if err := ledger.SaveChecks(release.Checks{Tree: "tree-1", Commit: "commit-1", At: 1700000000, Checks: []release.Check{
		{Name: "unit", Verdict: "pass"}, {Name: "e2e", Verdict: "fail", Findings: 2, Failed: []string{"checkout flow"}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := ledger.SignOff(release.SignOff{Request: workedReq, Tree: "tree-1", By: "lan@example.com", At: 1700000100}); err != nil {
		t.Fatal(err)
	}
	type ciResp struct {
		Candidates []struct {
			Tree      string   `json:"tree"`
			Pass      bool     `json:"pass"`
			SignedOff []string `json:"signedOff"`
			Checks    []struct {
				Name, Verdict string
				Findings      int
				Failed        []string
			} `json:"checks"`
		} `json:"candidates"`
		Workflows struct {
			Available bool `json:"available"`
			Runs      []struct {
				ID         int64  `json:"id"`
				Conclusion string `json:"conclusion"`
			} `json:"runs"`
		} `json:"workflows"`
	}
	page := decode[ciResp](t, a.get("/api/p/bakery-blog/ci", op))
	if len(page.Candidates) != 1 || page.Candidates[0].Pass || len(page.Candidates[0].Checks) != 2 ||
		len(page.Candidates[0].SignedOff) != 1 || page.Candidates[0].Checks[1].Failed[0] != "checkout flow" {
		t.Fatalf("candidates = %+v", page.Candidates)
	}
	if !page.Workflows.Available || len(page.Workflows.Runs) != 1 || page.Workflows.Runs[0].Conclusion != "success" {
		t.Fatalf("workflows = %+v", page.Workflows)
	}

	// A project with no GitHub repository gets an honest empty state, not an error.
	draft := filepath.Join(a.home.Dir, "draft-only")
	if err := os.MkdirAll(draft, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := a.home.RegisterProject(record.ConnectedProject{Name: "draft-only", RepoDir: draft}); err != nil {
		t.Fatal(err)
	}
	rec := a.get("/api/p/draft-only/ci", op)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET ci of a project with no repository = %d %s", rec.Code, rec.Body.String())
	}
	var empty struct {
		Workflows struct {
			Available bool   `json:"available"`
			Reason    string `json:"reason"`
		} `json:"workflows"`
	}
	empty = decode[struct {
		Workflows struct {
			Available bool   `json:"available"`
			Reason    string `json:"reason"`
		} `json:"workflows"`
	}](t, rec)
	if empty.Workflows.Available || !strings.Contains(empty.Workflows.Reason, "no GitHub repository") {
		t.Fatalf("workflows = %+v", empty.Workflows)
	}
}
