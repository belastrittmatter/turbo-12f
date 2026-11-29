// Package migrate brings a state home written before the project rename (the domain noun was `product`)
// to the layout this binary reads. Every entry point that opens a state home calls Home first.
//
// The migration is one idempotent function guarded by a marker file. It derives each step from what is on
// disk, never from what an earlier run meant to do, so a kill at any point leaves a home the next run
// finishes. It runs under the home's `migrate` flock, so concurrent starts take turns and the second finds the
// marker. The marker is written last.
//
// It renames files and rewrites keys in mutable records only. Append-only, hash-chained logs
// (requests/<id>/events.jsonl, runs/<id>.events.jsonl) and the blobs their events reference are never
// rewritten: their readers accept the old names (record.Home.Events, spec.Change, observer.Entry,
// devops.Artifact). A version 7 run record is upgraded by model.UpgradeRuns, which appends one `migrated` event.
//
// Entry points call Home or FromFlags: t12 (every command's flag parse), t12-ui, t12-runner, t12-cc, t12-queue,
// t12-job and the adapters (flag parse), the cloud worker (after it clones the state repository) and the serverless
// handler (after each hydrate). t12-cage is the one exception: it runs inside a sandbox with a read-only home, after
// t12 has migrated it.
package migrate

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	// Layout is the state home layout this binary writes. A home with no marker is layout 1: the `product` names.
	Layout = 2
	// MarkerFile records the layout of a home that is fully migrated.
	MarkerFile = "state-layout.json"

	lockName = "migrate"
)

// LegacyPaths are the state home paths (relative, slash-separated) the migration moves away; a store that
// mirrors the home (the cloud worker's git state repository) stages their deletion.
var LegacyPaths = []string{"products.json", "products", "products.lock"}

type marker struct {
	Layout     int    `json:"layout"`
	MigratedAt string `json:"migrated_at"`
}

// Needed says whether Home has work to do: the directory exists and carries no marker of this layout.
func Needed(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir() && layoutOf(dir) < Layout
}

func layoutOf(dir string) int {
	data, err := os.ReadFile(filepath.Join(dir, MarkerFile))
	if err != nil {
		return 0
	}
	var m marker
	if json.Unmarshal(data, &m) != nil {
		return 0
	}
	return m.Layout
}

// Home migrates the state home at dir to the current layout. A directory that does not exist is not created:
// there is nothing to migrate and the first open makes a current home. Calling it again, or from a second
// process at the same time, is safe and does nothing once the marker is there.
func Home(dir string) error {
	_, err := HomeReport(dir)
	return err
}

// HomeReport is Home that also says what it changed, one line per step that did something.
func HomeReport(dir string) ([]string, error) {
	if !Needed(dir) {
		return nil, nil
	}
	var did []string
	err := record.Home{Dir: dir}.LockWait(lockName, func() error {
		if layoutOf(dir) >= Layout {
			return nil
		}
		for _, s := range steps {
			n, err := s.run(dir)
			if err != nil {
				return fmt.Errorf("migrate state home %s: %s: %w", dir, s.name, err)
			}
			if n > 0 {
				did = append(did, fmt.Sprintf("%s: %d", s.name, n))
			}
		}
		return store.SaveJSON(filepath.Join(dir, MarkerFile), marker{Layout: Layout, MigratedAt: time.Now().UTC().Format(time.RFC3339)})
	})
	return did, err
}

// FromFlags migrates the state home a parsed command line names with --home (or $T12_HOME, or the default home when
// the flag is empty), before the command reads it. A flag set with no `home` flag, an unusable path and a home that does not
// exist yet are nothing to migrate: the command reports its own errors.
func FromFlags(set *flag.FlagSet) error {
	f := set.Lookup("home")
	if f == nil {
		return nil
	}
	dir, err := record.ResolveHome(f.Value.String())
	if err != nil {
		return nil
	}
	return Home(dir)
}

type step struct {
	name string
	run  func(dir string) (changed int, err error)
}

var steps = []step{
	{"registry", migrateRegistry},
	{"cloud snapshots", migrateSnapshots},
	{"access", migrateAccess},
	{"observer setting", migrateObserver},
	{"request state", migrateRequestState},
	{"cloud jobs", migrateJobs},
	{"project env", migrateProjectEnv},
	{"context creator state", migrateContextCreator},
	{"runs", migrateRuns},
}

// migrateRegistry renames products.json to projects.json. A crash after the new file was written but before
// the old one went leaves both: the entries of the old one that the new one lacks are merged in, then it goes.
func migrateRegistry(dir string) (int, error) {
	changed := 0
	if gone, err := removeIfExists(filepath.Join(dir, "products.lock")); err != nil {
		return changed, err
	} else if gone {
		changed++
	}
	oldPath, newPath := filepath.Join(dir, "products.json"), filepath.Join(dir, "projects.json")
	old, err := os.ReadFile(oldPath)
	if errors.Is(err, fs.ErrNotExist) {
		return changed, nil
	}
	if err != nil {
		return changed, err
	}
	cur, err := os.ReadFile(newPath)
	switch {
	case errors.Is(err, fs.ErrNotExist) || (err == nil && strings.TrimSpace(string(cur)) == ""):
		if err := os.Rename(oldPath, newPath); err != nil {
			return changed, err
		}
		return changed + 1, nil
	case err != nil:
		return changed, err
	}
	merged, err := mergeRegistry(cur, old)
	if err != nil {
		return changed, err
	}
	if err := store.AtomicWrite(newPath, merged, 0o600); err != nil {
		return changed, err
	}
	return changed + 1, os.Remove(oldPath)
}

// mergeRegistry is the entries of cur plus those of old whose name or repository cur does not have, in name order.
func mergeRegistry(cur, old []byte) ([]byte, error) {
	var a, b []map[string]any
	if len(strings.TrimSpace(string(old))) > 0 {
		if err := json.Unmarshal(old, &b); err != nil {
			return nil, fmt.Errorf("products.json: %w", err)
		}
	}
	if err := json.Unmarshal(cur, &a); err != nil {
		return nil, fmt.Errorf("projects.json: %w", err)
	}
	seen := map[string]bool{}
	for _, e := range a {
		seen[fmt.Sprint(e["name"])], seen[strings.ToLower(fmt.Sprint(e["repository"]))] = true, true
	}
	for _, e := range b {
		name, repo := fmt.Sprint(e["name"]), strings.ToLower(fmt.Sprint(e["repository"]))
		if seen[name] || (repo != "" && seen[repo]) {
			continue
		}
		a = append(a, e)
	}
	slices.SortStableFunc(a, func(x, y map[string]any) int { return strings.Compare(fmt.Sprint(x["name"]), fmt.Sprint(y["name"])) })
	out, err := json.MarshalIndent(a, "", "  ")
	return append(out, '\n'), err
}

// migrateSnapshots moves the cloud worker's per-project cache products/<slug>/ to projects/<slug>/, with
// product.json becoming config.json.
func migrateSnapshots(dir string) (int, error) {
	oldRoot, newRoot := filepath.Join(dir, "products"), filepath.Join(dir, "projects")
	if info, err := os.Stat(oldRoot); err != nil || !info.IsDir() {
		return 0, nil
	}
	changed := 0
	var dirs []string
	err := filepath.WalkDir(oldRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		rel, err := filepath.Rel(oldRoot, p)
		if err != nil {
			return err
		}
		if filepath.Base(rel) == "product.json" {
			rel = filepath.Join(filepath.Dir(rel), "config.json")
		}
		dst := filepath.Join(newRoot, rel)
		changed++
		if _, err := os.Lstat(dst); err == nil {
			return os.Remove(p) // the new layout already has it: it wins
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		return os.Rename(p, dst)
	})
	if err != nil {
		return changed, err
	}
	for _, d := range slices.Backward(dirs) { // deepest first; a directory that kept something is left alone
		_ = os.Remove(d)
	}
	return changed, nil
}

func migrateAccess(dir string) (int, error) {
	return rewriteJSON(filepath.Join(dir, "access", "access.json"), func(doc map[string]any) bool {
		changed := false
		workspaces, _ := doc["workspaces"].(map[string]any)
		for _, w := range workspaces {
			if team, ok := w.(map[string]any); ok {
				changed = renameKey(team, "products", "projects") || changed
			}
		}
		return changed
	})
}

func migrateObserver(dir string) (int, error) {
	return rewriteJSON(filepath.Join(dir, "access", "observer.json"), func(doc map[string]any) bool {
		return renameKey(doc, "products", "projects")
	})
}

// migrateRequestState renames the keys of requests/<id>/context/state.json: the project, its type, and the
// draft's project and existing_project.
func migrateRequestState(dir string) (int, error) {
	ids, err := record.Home{Dir: dir}.Requests()
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, id := range ids {
		n, err := rewriteJSON(filepath.Join(dir, "requests", id, "context", "state.json"), func(doc map[string]any) bool {
			c := renameKey(doc, "product", "project")
			c = renameKey(doc, "product_type", "project_type") || c
			if draft, ok := doc["draft"].(map[string]any); ok {
				c = renameKey(draft, "product", "project") || c
				c = renameKey(draft, "existing_product", "existing_project") || c
			}
			return c
		})
		if err != nil {
			return changed, fmt.Errorf("request %s: %w", id, err)
		}
		changed += n
	}
	return changed, nil
}

func migrateJobs(dir string) (int, error) {
	return rewriteEach(filepath.Join(dir, "cloud", "jobs"), func(doc map[string]any) bool {
		return renameKey(doc, "product", "project")
	})
}

func migrateProjectEnv(dir string) (int, error) {
	return rewriteEach(filepath.Join(dir, "project-env"), func(doc map[string]any) bool {
		return renameKey(doc, "product", "project")
	})
}

// migrateContextCreator covers the standalone Context creator (t12-cc), whose conversations live under
// <home>/context/<id>/state.json.
func migrateContextCreator(dir string) (int, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "context"))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		n, err := rewriteJSON(filepath.Join(dir, "context", e.Name(), "state.json"), func(doc map[string]any) bool {
			return renameKey(doc, "product", "project")
		})
		if err != nil {
			return changed, err
		}
		changed += n
	}
	return changed, nil
}

func migrateRuns(dir string) (int, error) {
	upgraded, err := model.UpgradeRuns(dir)
	return len(upgraded), err
}

// rewriteEach applies edit to every *.json file directly inside dir.
func rewriteEach(dir string, edit func(map[string]any) bool) (int, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	changed := 0
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		n, err := rewriteJSON(filepath.Join(dir, e.Name()), edit)
		if err != nil {
			return changed, err
		}
		changed += n
	}
	return changed, nil
}

// rewriteJSON edits one JSON object file in place, atomically, and only when edit changed something. A file
// that is missing is nothing to do; one that is not a JSON object is left as it is.
func rewriteJSON(path string, edit func(map[string]any) bool) (int, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	var doc map[string]any
	if err := store.Decode(data, &doc); err != nil || doc == nil {
		return 0, nil
	}
	if !edit(doc) {
		return 0, nil
	}
	out, err := store.Canonical(doc)
	if err != nil {
		return 0, err
	}
	return 1, store.AtomicWrite(path, append(out, '\n'), info.Mode().Perm())
}

// renameKey moves doc[from] to doc[to] unless to is already set (the new name wins), and reports a change.
func renameKey(doc map[string]any, from, to string) bool {
	v, ok := doc[from]
	if !ok {
		return false
	}
	if _, set := doc[to]; !set {
		doc[to] = v
	}
	delete(doc, from)
	return true
}

func removeIfExists(path string) (bool, error) {
	err := os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
