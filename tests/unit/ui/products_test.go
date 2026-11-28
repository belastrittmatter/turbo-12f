package ui_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

type productsPayload struct {
	Seen []string `json:"seen"`
}

func newEmptyProductsApp(t *testing.T) (*app, string) {
	t.Helper()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	acc := access.Store{Dir: filepath.Join(h.Dir, "access"), Now: func() time.Time { return time.Date(2026, 11, 22, 20, 0, 0, 0, time.UTC) }}
	log := &syncLog{}
	srv := (&ui.Server{Home: h, Access: acc, BaseURL: base, Log: log}).Handler()
	a := &app{t: t, srv: srv, acc: acc, home: h, log: log, origin: base}
	return a, a.operator()
}

func seedUnboundDraft(t *testing.T, a *app, id, product string) {
	t.Helper()
	if _, err := a.home.Create(id, map[string]any{"title": "Unconfirmed draft", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Blob(id, "context/state.json", []byte(fmt.Sprintf(`{"product":{"name":%q}}`, product))); err != nil {
		t.Fatal(err)
	}
}

func createAndBindRepo(t *testing.T, a *app, reqID, productName string) {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo-"+reqID)
	if err := os.MkdirAll(filepath.Join(repo, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".t12", "product.json"), []byte(fmt.Sprintf(`{"name":%q}`, productName)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(reqID, record.Event{Type: record.EvProductBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}
}

func bindNamedProduct(t *testing.T, a *app, reqID, productName string) {
	t.Helper()
	if _, err := a.home.Create(reqID, map[string]any{"title": "Product " + productName, "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	createAndBindRepo(t, a, reqID, productName)
}

func seedOwnedStagedRequest(t *testing.T, a *app) {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	events, err := a.home.Events(bakeryReq)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) < 2 {
		t.Fatalf("bakery events = %d, want at least 2", len(events))
	}
	repo, _ := events[1].Detail["repo"].(string)

	cmd := exec.Command(realGit, "rev-parse", "staging^{tree}")
	cmd.Dir = repo
	treeOut, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	ledger := release.LedgerOf(a.home, "bakery-blog")
	if err := ledger.SaveChecks(release.Checks{Tree: strings.TrimSpace(string(treeOut)), Checks: []release.Check{{Name: "e2e", Verdict: "pass"}}}); err != nil {
		t.Fatal(err)
	}

	const ownedID = "r-20261122-100009-own1"
	if _, err := a.home.Create(ownedID, map[string]any{"title": "Staged bakery work", "opened_by": "person:lan@example.com"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.home.Append(ownedID, record.Event{Type: record.EvProductBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}
	planRef, err := a.home.Blob(ownedID, "lanes/t1/plan.json", []byte(`{"criteria":[{"id":"BAK-SC-1","name":"Comment works"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Type: record.EvConfirmed},
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"title": "Staged task"}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Analyze, Detail: map[string]any{"plan": planRef.Path, "plan_sha256": planRef.SHA256}},
		{Lane: "t1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}},
	} {
		if _, err := a.home.Append(ownedID, ev); err != nil {
			t.Fatal(err)
		}
	}
}

func wrapGitInPath(t *testing.T) string {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	wrapDir := t.TempDir()
	gitLog := filepath.Join(wrapDir, "git.log")
	wrapper := "#!/bin/sh\nprintf '%s\\t%s\\n' \"$PWD\" \"$*\" >> '" + gitLog + "'\nexec '" + realGit + "' \"$@\"\n"
	if err := exefile.Write(filepath.Join(wrapDir, "git"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", wrapDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return gitLog
}

func assertProductsOK(t *testing.T, rec *httptest.ResponseRecorder, want []string, label string) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status = %d %s, want 200", label, rec.Code, rec.Body.String())
	}
	if p := decode[productsPayload](t, rec); !slices.Equal(p.Seen, want) {
		t.Fatalf("%s: seen = %v, want %v", label, p.Seen, want)
	}
}

func TestProductsEndpointEmptyAndAuth(t *testing.T) {
	t.Parallel()
	a, op := newEmptyProductsApp(t)

	unauth := a.get("/api/products", "")
	if unauth.Code != http.StatusUnauthorized || decode[errorBody](t, unauth).Error != "sign in" {
		t.Fatalf("unauthenticated GET /api/products: %d %s", unauth.Code, unauth.Body.String())
	}

	rec := a.get("/api/products", op)
	assertProductsOK(t, rec, []string{}, "empty GET /api/products")
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	if etag := rec.Header().Get("ETag"); etag != "" {
		t.Fatalf("ETag = %q, want empty", etag)
	}
	if !strings.Contains(rec.Body.String(), `"seen":[]`) {
		t.Fatalf("empty products JSON = %s, want non-null empty array", rec.Body.String())
	}
}

func TestProductsEndpointUpdatesOnProductBound(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()

	assertProductsOK(t, a.get("/api/products", op), []string{"bakery-blog", "florist"}, "GET /api/products")

	const unboundID = "r-20261122-100005-cccc"
	seedUnboundDraft(t, a, unboundID, "unconfirmed-app")
	assertProductsOK(t, a.get("/api/products", op), []string{"bakery-blog", "florist"}, "unconfirmed draft")

	createAndBindRepo(t, a, unboundID, "pastry-shop")
	assertProductsOK(t, a.get("/api/products", op), []string{"bakery-blog", "florist", "pastry-shop"}, "after EvProductBound")

	bindNamedProduct(t, a, "r-20261122-100006-empt", "")
	assertProductsOK(t, a.get("/api/products", op), []string{"bakery-blog", "florist", "pastry-shop"}, "empty product name repo ignored")
}

func TestProductsEndpointIsolatesUsersAndUpdatesOnAccessChange(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	flora := a.member(op, "flora@example.com", "florist", "viewer")

	assertProductsOK(t, a.get("/api/products", flora), []string{"florist"}, "member GET /api/products")
	assertProductsOK(t, a.get("/api/products", op), []string{"bakery-blog", "florist"}, "operator GET /api/products")

	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for name, sess := range map[string]string{"op": op, "flora": flora} {
		wg.Add(1)
		go func(who, s string) {
			defer wg.Done()
			want := []string{"bakery-blog", "florist"}
			if who == "flora" {
				want = []string{"florist"}
			}
			for range 8 {
				rec := a.get("/api/products", s)
				if rec.Code != http.StatusOK {
					errs <- fmt.Errorf("%s status = %d", who, rec.Code)
					return
				}
				var payload productsPayload
				if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
					errs <- fmt.Errorf("%s decode: %w", who, err)
					return
				}
				if !slices.Equal(payload.Seen, want) {
					errs <- fmt.Errorf("%s seen = %v, want %v", who, payload.Seen, want)
					return
				}
			}
		}(name, sess)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	grantRec := a.post("/api/access/invite", url.Values{"email": {"flora@example.com"}, "product": {"bakery-blog"}, "level": {"editor"}}, op)
	if grantRec.Code != http.StatusOK {
		t.Fatalf("grant bakery-blog: %d %s", grantRec.Code, grantRec.Body.String())
	}
	assertProductsOK(t, a.get("/api/products", flora), []string{"bakery-blog", "florist"}, "member after grant")

	revokeRec := a.post("/api/access/level", url.Values{"email": {"flora@example.com"}, "product": {"bakery-blog"}, "level": {""}}, op)
	if revokeRec.Code != http.StatusOK {
		t.Fatalf("revoke bakery-blog: %d %s", revokeRec.Code, revokeRec.Body.String())
	}
	assertProductsOK(t, a.get("/api/products", flora), []string{"florist"}, "member after revoke")

	makeOpRec := a.post("/api/access/operator", url.Values{"email": {"flora@example.com"}, "operator": {"1"}}, op)
	if makeOpRec.Code != http.StatusOK {
		t.Fatalf("promote operator: %d %s", makeOpRec.Code, makeOpRec.Body.String())
	}
	assertProductsOK(t, a.get("/api/products", flora), []string{"bakery-blog", "florist"}, "promoted operator")
}

func TestProductsEndpointRunsZeroGitSubprocesses(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	seedOwnedStagedRequest(t, a)
	gitLog := wrapGitInPath(t)

	for i := range 3 {
		assertProductsOK(t, a.get("/api/products", op), []string{"bakery-blog", "florist"}, fmt.Sprintf("call %d GET /api/products", i))
	}

	if data, err := os.ReadFile(gitLog); err == nil && len(data) > 0 {
		t.Fatalf("GET /api/products spawned git subprocesses:\n%s", string(data))
	} else if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}

	homeRec := a.get("/api/home", op)
	if homeRec.Code != http.StatusOK {
		t.Fatalf("control GET /api/home: %d %s", homeRec.Code, homeRec.Body.String())
	}
	data, err := os.ReadFile(gitLog)
	if err != nil {
		t.Fatalf("control GET /api/home did not log git invocations: %v", err)
	}
	if !strings.Contains(string(data), "rev-parse") {
		t.Fatalf("control GET /api/home git log = %q, want rev-parse gate check", string(data))
	}
}
