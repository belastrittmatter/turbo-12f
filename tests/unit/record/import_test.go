package record_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func writeLegacy(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The import fills the registry, one conversation per request folder (last_seq and times from its log), the role
// reports and the decisions, and merges the older products.json into the project registry.
func TestImportLoadsProjectsConversationsReportsAndDecisions(t *testing.T) {
	c := dbtest.New(t)
	home := filepath.Join(t.TempDir(), "home")
	writeLegacy(t, filepath.Join(home, "projects.json"),
		`[{"name":"shop","repo_dir":"/tmp/shop","repository":"acme/shop","default_branch":"main","staging_branch":"staging","connected_at":"2026-01-01T00:00:00Z"}]`)
	writeLegacy(t, filepath.Join(home, "products.json"),
		`[{"name":"shop","repository":"acme/shop"},{"name":"old","repository":"acme/old","connected_at":"2025-06-01T00:00:00Z"}]`)

	req := "r-1"
	first := `{"seq":1,"ts":1767225601.5,"request":"r-1","type":"request-opened","detail":{"title":"Build it","project":"shop"},"prev":"` + importer.RequestGenesis(req) + `","hash":"h1"}`
	writeLegacy(t, filepath.Join(home, "requests", req, "events.jsonl"), first+"\n")
	report := record.RoleReport{Role: "qc", Request: req, Step: "static", Verdict: record.Pass, Did: []string{"x"}, Next: "y", Ended: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	data, _ := json.Marshal(report)
	writeLegacy(t, filepath.Join(home, "requests", req, "reports", "0002-qc-static.json"), string(data))
	decision := record.Decision{ID: "d0003", Request: req, Kind: "scope", Question: "q", Choice: "c", Reason: "r", By: "me", Time: time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC)}
	data, _ = json.Marshal(decision)
	writeLegacy(t, filepath.Join(home, "requests", req, "decisions", "0003-d0003.json"), string(data))
	decision.ID, decision.Request = "cfg1", ""
	data, _ = json.Marshal(decision)
	writeLegacy(t, filepath.Join(home, "decisions", "cfg1.json"), string(data))

	for range 2 { // the second run changes nothing
		rep, err := importer.Run(context.Background(), c, home, importer.Options{Only: []string{"projects", "conversations"}})
		if err != nil || rep.Failed() {
			t.Fatalf("import: %v %+v", err, rep.Steps)
		}
	}
	h := record.Home{DB: c, Dir: t.TempDir()}
	list, err := h.ConnectedProjects()
	if err != nil || len(list) != 2 || list[0].Name != "old" || list[1].Name != "shop" || list[1].StagingBranch != "staging" {
		t.Fatalf("projects %+v (%v)", list, err)
	}
	if list[0].ConnectedAt != "2025-06-01T00:00:00Z" {
		t.Fatalf("connected_at %q", list[0].ConnectedAt)
	}
	seq, mod, ok := h.EventsStat(req)
	if !ok || seq != 1 || mod != 1767225601500000000 {
		t.Fatalf("EventsStat = %d %d %v", seq, mod, ok)
	}
	row, err := c.QueryRow(context.Background(), `SELECT title, project FROM conversations WHERE request_id = $1`, req)
	var title, project string
	if err != nil || row.Scan(&title, &project) != nil || title != "Build it" || project != "shop" {
		t.Fatalf("conversation row %q %q (%v)", title, project, err)
	}
	for q, want := range map[string]int{
		`SELECT count(*) FROM role_reports WHERE request_id = 'r-1' AND verdict = 'pass'`: 1,
		`SELECT count(*) FROM decisions WHERE scope = 'r-1' AND id = 'd0003'`:             1,
		`SELECT count(*) FROM decisions WHERE scope = '' AND id = 'cfg1'`:                 1,
	} {
		row, err := c.QueryRow(context.Background(), q)
		var n int
		if err != nil || row.Scan(&n) != nil || n != want {
			t.Errorf("%s = %d (%v), want %d", q, n, err, want)
		}
	}
}

// A conversation's project column comes from its project-bound event (matched to a connected project by directory),
// else from its context state; the live path sets it with SetProject.
func TestImportFillsTheConversationProjectAndSetProjectKeepsItCurrent(t *testing.T) {
	c := dbtest.New(t)
	home := filepath.Join(t.TempDir(), "home")
	writeLegacy(t, filepath.Join(home, "projects.json"), `[{"name":"shop","repo_dir":"/tmp/shop","repository":"acme/shop"}]`)
	open := func(req, extra string) {
		line := `{"seq":1,"ts":1767225601,"request":"` + req + `","type":"request-opened","detail":{"title":"x"},"prev":"` + importer.RequestGenesis(req) + `","hash":"h1"}`
		writeLegacy(t, filepath.Join(home, "requests", req, "events.jsonl"), line+"\n"+extra)
	}
	open("r-bound", `{"seq":2,"ts":1767225602,"request":"r-bound","type":"project-bound","detail":{"repo":"/tmp/shop"},"prev":"h1","hash":"h2"}`+"\n")
	open("r-state", "")
	writeLegacy(t, filepath.Join(home, "requests", "r-state", "context", "state.json"), `{"project":{"name":"blog"}}`)
	open("r-none", "")
	rep, err := importer.Run(context.Background(), c, home, importer.Options{Only: []string{"projects", "conversations"}})
	if err != nil || rep.Failed() {
		t.Fatalf("import: %v %+v", err, rep.Steps)
	}
	for req, want := range map[string]string{"r-bound": "shop", "r-state": "blog", "r-none": ""} {
		row, err := c.QueryRow(context.Background(), `SELECT project FROM conversations WHERE request_id = $1`, req)
		var got string
		if err != nil || row.Scan(&got) != nil || got != want {
			t.Errorf("%s project = %q (%v), want %q", req, got, err, want)
		}
	}
	h := record.Home{DB: c, Dir: t.TempDir()}
	if err := h.SetProject("r-none", "shop"); err != nil {
		t.Fatal(err)
	}
	if err := h.SetProject("r-none", ""); err != nil {
		t.Fatal(err)
	}
	row, _ := c.QueryRow(context.Background(), `SELECT project FROM conversations WHERE request_id = 'r-none'`)
	var got string
	if row.Scan(&got); got != "shop" {
		t.Errorf("after SetProject: %q", got)
	}
}

// A conversation bound to a repository the registry does not know is left empty by the conversations step; the
// project step resolves it the way the UI does, through the project the repository declares.
func TestProjectStepResolvesABoundRepositoryThroughItsProjectConfig(t *testing.T) {
	c := dbtest.New(t)
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	cat, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "repo")
	if err := project.Write(repo, cat.NewProject("bakery-blog"), project.DefaultPreferences()); err != nil {
		t.Fatal(err)
	}
	h := record.Home{DB: c, Dir: t.TempDir()}
	if _, err := h.Create("r-bound", map[string]any{"title": "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append("r-bound", record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}
	rep, err := importer.Run(context.Background(), c, home, importer.Options{Only: []string{"conversation-projects"}})
	if err != nil || rep.Failed() {
		t.Fatalf("import: %v %+v", err, rep.Steps)
	}
	row, err := c.QueryRow(context.Background(), `SELECT project FROM conversations WHERE request_id = 'r-bound'`)
	var got string
	if err != nil || row.Scan(&got) != nil || got != "bakery-blog" {
		t.Fatalf("project = %q (%v), want bakery-blog", got, err)
	}
}
