package wizard_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A workspace made before the project rename keeps working: its `product_repo` key is renamed in the file and the
// clone folder <work dir>/product becomes <work dir>/project.
func TestAWorkspaceFromBeforeTheProjectRenameIsMigratedOnFirstUse(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", map[string]any{"omp_model": "m"})
	path := filepath.Join(w.wd, "t12-workspace.json")
	var doc map[string]any
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	doc["product_repo"] = doc["project_repo"]
	delete(doc, "project_repo")
	data, _ = json.Marshal(doc)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(w.wd, "product"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(w.wd, "project")); err != nil {
		t.Fatal(err)
	}

	r := w.wizard("sync")
	if r.code != 0 {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got["project_repo"] != "https://github.com/acme/shop.git" || got["product_repo"] != nil || got["omp_model"] != "m" {
		t.Errorf("workspace file = %v", got)
	}
	if _, err := os.Stat(filepath.Join(w.wd, "project")); err != nil {
		t.Errorf("the clone folder was not renamed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.wd, "product")); err == nil {
		t.Error("the old clone folder is still there")
	}
}
