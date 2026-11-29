package migrate_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/migrate"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// A state home written before the project rename called the domain noun `product`. The fixture below writes one
// the way the old binary did: the old names are spelled out on purpose, they are the thing under test.

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func exists(path string) bool { _, err := os.Lstat(path); return err == nil }

func jsonFile(t *testing.T, path string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(read(t, path)), &doc); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return doc
}

// tree is every file under dir with its content, to prove a second migration touches nothing.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || strings.HasSuffix(p, ".lock") {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		out[rel] = read(t, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type legacyHome struct {
	dir       string
	requestID string
	taskID    string
	eventsRaw string // requests/<id>/events.jsonl as written, byte for byte
	runLogRaw string
}

func newLegacyHome(t *testing.T) legacyHome {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "home")
	h, err := record.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	lh := legacyHome{dir: dir, requestID: "r-20250101-000000-abcd", taskID: "task-1"}

	write(t, filepath.Join(dir, "products.json"), `[
  {"name": "shop", "repo_dir": "/tmp/shop", "repository": "acme/shop", "default_branch": "main", "staging_branch": "staging", "connected_at": "2025-01-01T00:00:00Z"}
]
`)
	write(t, filepath.Join(dir, "products.lock"), "")
	write(t, filepath.Join(dir, "products", "shop", "product.json"), `{"name":"shop","repository":"acme/shop"}`)
	write(t, filepath.Join(dir, "products", "shop", "preferences.json"), `{"roles":{}}`)
	write(t, filepath.Join(dir, "products", "shop", "meta.json"), `{"staging_tree":"abc"}`)
	write(t, filepath.Join(dir, "access", "access.json"), `{"teams":{"products":{"a@example.com":"editor"}},"workspaces":{"alpha":{"slug":"alpha","name":"Alpha","members":{"a@example.com":"owner"},"products":["shop"]}}}`)
	write(t, filepath.Join(dir, "access", "observer.json"), `{"on":true,"by":"a@example.com","since":"now","products":["shop"],"conversations":["c-1"]}`)
	write(t, filepath.Join(dir, "cloud", "jobs", "j1.json"), `{"key":"j1","action":"init-product","product":"shop","status":"completed"}`)
	write(t, filepath.Join(dir, "product-env-note.json"), `{"product":"left alone: not a migrated path"}`)
	write(t, filepath.Join(dir, "project-env", "shop.json"), `{"product":"shop","vars":{}}`)
	write(t, filepath.Join(dir, "project-env", "key"), "not json")
	write(t, filepath.Join(dir, "context", "c-1", "state.json"), `{"version":1,"id":"c-1","product":"shop","named":true}`)

	// The request log is hash-chained: the old binary wrote `product-bound` with a `product` detail key.
	if _, err := h.Create(lh.requestID, map[string]any{"title": "t"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(lh.requestID, record.Event{Type: "product-bound", Detail: map[string]any{"product": "shop", "repo": "/tmp/shop"}}); err != nil {
		t.Fatal(err)
	}
	lh.eventsRaw = read(t, filepath.Join(dir, "requests", lh.requestID, "events.jsonl"))
	write(t, filepath.Join(dir, "requests", lh.requestID, "context", "state.json"),
		`{"version":1,"product_type":"web-app","turns":2,"product":{"name":"shop","type":"web-app","dir":"/tmp/shop"},"draft":{"title":"t","product":"shop","existing_product":true}}`)

	// A live version 7 run, with its chain, and an archived one that must stay as it is.
	run := model.Run{"version": 7, "task_id": lh.taskID, "phase": "ready", "product": "shop", "product_paths": []any{"shop/**"}}
	if err := os.MkdirAll(filepath.Join(dir, "runs"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := model.SaveRun(dir, run); err != nil {
		t.Fatal(err)
	}
	if _, err := model.AppendEvent(dir, run, "prepared", map[string]any{"by": "test"}); err != nil {
		t.Fatal(err)
	}
	lh.runLogRaw = read(t, model.EventsPath(dir, lh.taskID))
	write(t, filepath.Join(dir, "runs", "old-1.superseded-1.json"), `{"version":6,"task_id":"old-1","product":"shop"}`)
	return lh
}

func TestAStateHomeFromBeforeTheRenameIsMigratedCompletely(t *testing.T) {
	lh := newLegacyHome(t)
	did, err := migrate.HomeReport(lh.dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(did) == 0 {
		t.Fatal("the legacy home needed migrating but nothing was reported")
	}

	for _, gone := range []string{"products.json", "products.lock", "products"} {
		if exists(filepath.Join(lh.dir, gone)) {
			t.Errorf("%s survived the migration", gone)
		}
	}
	reg, err := record.Home{Dir: lh.dir}.ConnectedProjects()
	if err != nil || len(reg) != 1 || reg[0].Name != "shop" || reg[0].Repository != "acme/shop" {
		t.Fatalf("registry = %+v, %v", reg, err)
	}
	for _, rel := range []string{"config.json", "preferences.json", "meta.json"} {
		if !exists(filepath.Join(lh.dir, "projects", "shop", rel)) {
			t.Errorf("projects/shop/%s is missing", rel)
		}
	}

	access := jsonFile(t, filepath.Join(lh.dir, "access", "access.json"))
	ws := access["workspaces"].(map[string]any)["alpha"].(map[string]any)
	if _, old := ws["products"]; old || fmt.Sprint(ws["projects"]) != "[shop]" {
		t.Errorf("workspace = %v", ws)
	}
	if _, kept := access["teams"].(map[string]any)["products"]; !kept {
		t.Errorf("a team that is named like the old key lost its name: %v", access["teams"])
	}
	obs := jsonFile(t, filepath.Join(lh.dir, "access", "observer.json"))
	if _, old := obs["products"]; old || fmt.Sprint(obs["projects"]) != "[shop]" || obs["on"] != true {
		t.Errorf("observer setting = %v", obs)
	}
	if st, err := observer.ReadSetting(filepath.Join(lh.dir, "access")); err != nil || len(st.Projects) != 1 {
		t.Errorf("observer.ReadSetting = %+v, %v", st, err)
	}
	if job := jsonFile(t, filepath.Join(lh.dir, "cloud", "jobs", "j1.json")); job["project"] != "shop" || job["product"] != nil {
		t.Errorf("job = %v", job)
	}
	if env := jsonFile(t, filepath.Join(lh.dir, "project-env", "shop.json")); env["project"] != "shop" || env["product"] != nil {
		t.Errorf("project env = %v", env)
	}
	if read(t, filepath.Join(lh.dir, "project-env", "key")) != "not json" {
		t.Error("the project-env key file was touched")
	}
	if cc := jsonFile(t, filepath.Join(lh.dir, "context", "c-1", "state.json")); cc["project"] != "shop" || cc["product"] != nil {
		t.Errorf("context creator state = %v", cc)
	}
	if note := jsonFile(t, filepath.Join(lh.dir, "product-env-note.json")); note["product"] == nil {
		t.Error("a file outside the migrated paths was rewritten")
	}
	state := jsonFile(t, filepath.Join(lh.dir, "requests", lh.requestID, "context", "state.json"))
	draft := state["draft"].(map[string]any)
	proj := state["project"].(map[string]any)
	if state["project_type"] != "web-app" || proj["name"] != "shop" || draft["project"] != "shop" || draft["existing_project"] != true ||
		state["product"] != nil || state["product_type"] != nil || draft["product"] != nil || draft["existing_product"] != nil {
		t.Errorf("request state = %v", state)
	}

	// The hash-chained request log is byte-identical, still verifies, and reads with the new names.
	h := record.Home{Dir: lh.dir}
	if got := read(t, filepath.Join(lh.dir, "requests", lh.requestID, "events.jsonl")); got != lh.eventsRaw {
		t.Fatal("the request event log was rewritten")
	}
	if problems := h.Verify(lh.requestID); len(problems) != 0 {
		t.Fatalf("the legacy request log no longer verifies: %v", problems)
	}
	events, err := h.Events(lh.requestID)
	if err != nil {
		t.Fatal(err)
	}
	bound := events[len(events)-1]
	if bound.Type != record.EvProjectBound || bound.Detail["project"] != "shop" || bound.Detail["product"] != nil || bound.Detail["repo"] != "/tmp/shop" {
		t.Errorf("legacy event reads as %+v", bound)
	}

	// The live run is version 8 with the new keys, its chain is intact and gained exactly one `migrated` event.
	run, err := model.LoadRun(lh.dir, lh.taskID)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(run["version"]) != "8" || run["project"] != "shop" || run["product"] != nil || run["product_paths"] != nil || fmt.Sprint(run["project_paths"]) != "[shop/**]" {
		t.Errorf("run = %v", run)
	}
	if problems := model.VerifyChain(lh.dir, run); len(problems) != 0 {
		t.Fatalf("the run chain after the upgrade: %v", problems)
	}
	log := read(t, model.EventsPath(lh.dir, lh.taskID))
	if !strings.HasPrefix(log, lh.runLogRaw) || strings.Count(log, "\n") != strings.Count(lh.runLogRaw, "\n")+1 || !strings.Contains(log[len(lh.runLogRaw):], `"type":"migrated"`) {
		t.Errorf("the run log must keep its lines and gain one migrated event:\n%s", log)
	}
	if archived := read(t, filepath.Join(lh.dir, "runs", "old-1.superseded-1.json")); !strings.Contains(archived, `"product"`) {
		t.Error("an archived run was rewritten")
	}

	if got := jsonFile(t, filepath.Join(lh.dir, migrate.MarkerFile)); fmt.Sprint(got["layout"]) != fmt.Sprint(migrate.Layout) {
		t.Errorf("marker = %v", got)
	}
}

func TestMigratingTwiceChangesNothingTheSecondTime(t *testing.T) {
	lh := newLegacyHome(t)
	if err := migrate.Home(lh.dir); err != nil {
		t.Fatal(err)
	}
	before := tree(t, lh.dir)
	did, err := migrate.HomeReport(lh.dir)
	if err != nil || len(did) != 0 {
		t.Fatalf("second run did %v, %v", did, err)
	}
	if migrate.Needed(lh.dir) {
		t.Fatal("a migrated home still needs migrating")
	}
	after := tree(t, lh.dir)
	if len(after) != len(before) {
		t.Fatalf("file count %d -> %d", len(before), len(after))
	}
	for rel, text := range before {
		if after[rel] != text {
			t.Errorf("%s changed on the second run", rel)
		}
	}
}

func TestAMigrationThatWasKilledHalfWayIsFinishedByTheNextRun(t *testing.T) {
	lh := newLegacyHome(t)
	// The kill fell after projects.json was written and before products.json went, and the marker was never written.
	write(t, filepath.Join(lh.dir, "projects.json"), `[{"name":"blog","repo_dir":"/tmp/blog","repository":"acme/blog","default_branch":"main","staging_branch":"staging","connected_at":"x"}]`)
	if err := migrate.Home(lh.dir); err != nil {
		t.Fatal(err)
	}
	reg, err := record.Home{Dir: lh.dir}.ConnectedProjects()
	if err != nil || len(reg) != 2 || reg[0].Name != "blog" || reg[1].Name != "shop" {
		t.Fatalf("the merged registry = %+v, %v", reg, err)
	}
	if exists(filepath.Join(lh.dir, "products.json")) {
		t.Fatal("products.json survived")
	}
}

func TestARunWhoseUpgradeWasKilledBetweenTheEventAndTheSaveIsUpgradedOnce(t *testing.T) {
	lh := newLegacyHome(t)
	// The event is appended first: simulate the kill after it by appending the event the upgrade would.
	run, err := model.ReadRun(lh.dir, lh.taskID)
	if err != nil {
		t.Fatal(err)
	}
	run["project"], run["project_paths"], run["version"] = run["product"], run["product_paths"], model.Version
	delete(run, "product")
	delete(run, "product_paths")
	if _, err := model.AppendEvent(lh.dir, run, "migrated", map[string]any{"interrupted": true}); err != nil {
		t.Fatal(err)
	}
	if err := migrate.Home(lh.dir); err != nil {
		t.Fatal(err)
	}
	run, err = model.LoadRun(lh.dir, lh.taskID)
	if err != nil {
		t.Fatal(err)
	}
	if problems := model.VerifyChain(lh.dir, run); len(problems) != 0 {
		t.Fatalf("chain after a retried upgrade: %v", problems)
	}
}

func TestConcurrentStartsMigrateOnce(t *testing.T) {
	lh := newLegacyHome(t)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- migrate.Home(lh.dir)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	log := read(t, model.EventsPath(lh.dir, lh.taskID))
	if n := strings.Count(log, `"type":"migrated"`); n != 1 {
		t.Fatalf("%d migrated events, want 1", n)
	}
	run, _ := model.LoadRun(lh.dir, lh.taskID)
	if problems := model.VerifyChain(lh.dir, run); len(problems) != 0 {
		t.Fatalf("chain: %v", problems)
	}
}

func TestAHomeThatDoesNotExistIsNotCreated(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nowhere")
	if err := migrate.Home(dir); err != nil {
		t.Fatal(err)
	}
	if exists(dir) {
		t.Fatal("migrate created the home")
	}
}

func TestAFreshHomeIsMarkedAndNeedsNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "home")
	if _, err := record.Open(dir); err != nil {
		t.Fatal(err)
	}
	did, err := migrate.HomeReport(dir)
	if err != nil || len(did) != 0 {
		t.Fatalf("a fresh home did %v, %v", did, err)
	}
	if migrate.Needed(dir) {
		t.Fatal("a fresh home was not marked")
	}
}

func TestLegacyNamesStillDecodeWhereAnAppendOnlyRecordKeepsThem(t *testing.T) {
	var change spec.Change
	if err := store.Decode([]byte(`{"id":"c","title":"t","product":"shop","existing_product":true,"why":"w"}`), &change); err != nil {
		t.Fatal(err)
	}
	if change.Project != "shop" || !change.ExistingProject || change.ID != "c" || change.Why != "w" {
		t.Errorf("legacy spec.Change = %+v", change)
	}
	var entry observer.Entry
	if err := json.Unmarshal([]byte(`{"request":"r","product":"shop","kind":"question"}`), &entry); err != nil || entry.Project != "shop" || entry.Request != "r" {
		t.Errorf("legacy observer.Entry = %+v, %v", entry, err)
	}
	var art devops.Artifact
	if err := json.Unmarshal([]byte(`{"product":"shop","tree":"t"}`), &art); err != nil || art.Project != "shop" || art.Tree != "t" {
		t.Errorf("legacy devops.Artifact = %+v, %v", art, err)
	}
}

func TestLegacyNamesStillReadInRepositoryFiles(t *testing.T) {
	p, err := profile.Parse([]byte(`{"version":3,"products":{"web":{"paths":["web/**"]}}}`))
	if err != nil || len(p.Projects) != 1 {
		t.Fatalf("a profile with the old `products` key: %+v, %v", p.Projects, err)
	}
	if _, err := profile.Parse([]byte(`{"version":3,"products":{"web":{"paths":["web/**"]}},"projects":{"web":{"paths":["web/**"]}}}`)); err == nil {
		t.Error("a profile with both keys was accepted")
	}
	if name, err := profile.TaskProject(map[string]any{"product": "web"}); err != nil || name != "web" {
		t.Errorf("a task with the old `product` key names %q, %v", name, err)
	}

	repo := t.TempDir()
	write(t, filepath.Join(repo, project.LegacyConfigPath), `{"name":"shop"}`)
	if got := project.ConfigPathIn(repo); !strings.HasSuffix(got, project.LegacyConfigPath) {
		t.Errorf("config path = %s", got)
	}
	if name, err := project.NameAt(repo); err != nil || name != "shop" {
		t.Errorf("project.NameAt of a legacy repository = %q, %v", name, err)
	}
	write(t, filepath.Join(repo, project.ConfigPath), `{"name":"shop-new"}`)
	if name, _ := project.NameAt(repo); name != "shop-new" {
		t.Errorf("the new config path must win, got %q", name)
	}

	for _, line := range []string{"- **Product:** shop", "- **Project:** shop"} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "changes", "c-1", "proposal.md"), "# T\n\n- **Change:** c-1\n"+line+"\n- **Existing "+map[bool]string{true: "project", false: "product"}[strings.Contains(line, "Project")]+":** yes\n")
		c, err := spec.LoadDir(filepath.Join(dir, "changes", "c-1"), "c-1")
		if err != nil || c.Project != "shop" || !c.ExistingProject {
			t.Errorf("%q: %+v, %v", line, c, err)
		}
	}
}
