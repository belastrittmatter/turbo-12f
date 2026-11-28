// Package core holds the unit tests of the core's own behaviour that the other areas do not own:
// the context a role is given, the shape of the run record and the profile. A run record is built
// by hand, git is a map of files per commit, nothing starts a process.
package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/tdd"
)

const (
	baseCommit  = "b1b1b1b1b1b1b1b1b1b1b1b1b1b1b1b1b1b1b1b1"
	trunkCommit = "c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2c2"
)

// fakeGit answers the few git questions `prepare` and `context` ask: the trunk and the base are
// two fixed commits, and a file is whatever the test put at that commit.
type fakeGit struct {
	gitio.Git
	files map[string]string // "commit:path" -> text
}

func (g fakeGit) IsClean(string) (bool, error) { return true, nil }

func (g fakeGit) RevParse(_, ref string) (string, error) {
	if ref == "refs/heads/main" {
		return trunkCommit, nil
	}
	return baseCommit, nil
}

func (g fakeGit) SharesHistory(_, _, _ string) bool { return true }

func (g fakeGit) FileAt(_, commit, path string) ([]byte, error) {
	text, ok := g.files[commit+":"+path]
	if !ok {
		return nil, nil
	}
	return []byte(text), nil
}

// fakeTree is the tree of a commit, for the paths a skill's `when.files` is matched against.
type fakeTree struct {
	tdd.Repo
	files map[string]string
}

func (t fakeTree) TrackedFiles() ([]string, error) { return nil, nil }

func (t fakeTree) ChangedPaths(string, string) ([]string, error) { return nil, nil }

func (t fakeTree) BlobMap(commit string, keep func(string) bool) (map[string]string, error) {
	out := map[string]string{}
	for key := range t.files {
		if path, ok := strings.CutPrefix(key, commit+":"); ok && keep(path) {
			out[path] = "blob"
		}
	}
	return out, nil
}

// world is a state home with one prepared run and the git that answers for its repo.
type world struct {
	t    *testing.T
	home string
	git  fakeGit
	run  model.Run
	deps cli.Deps
}

// profileDoc is a version 2 profile with a unit tier and the extra members given.
func profileDoc(extra string) string {
	doc := `{"version": 3, "tiers": {"unit": {"command": ["go", "test", "./..."], "globs": ["**/*_test.go"]}}`
	if extra != "" {
		doc += ", " + extra
	}
	return doc + "}"
}

const taskDoc = `{"id": "demo-1", "title": "Add greet()", "acceptance_criteria": ["greet returns Hello"],
 "base": "main", "static": [{"name": "unit", "command": ["go", "test", "./..."]}]}`

// bareHome is a state home bound to a repo whose trunk commit carries the profile, with no run.
// files are extra files of the base commit (keyed by path).
func bareHome(t *testing.T, profileText string, files map[string]string) *world {
	t.Helper()
	w := &world{t: t, home: t.TempDir()}
	w.git = fakeGit{files: map[string]string{trunkCommit + ":" + profile.Path: profileText}}
	for path, text := range files {
		w.git.files[baseCommit+":"+path] = text
	}
	for _, sub := range []string{"runs", "evidence", "worktrees"} {
		if err := os.MkdirAll(filepath.Join(w.home, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w.writeConfig()
	w.deps = cli.Deps{Git: w.git, Trees: func(string) tdd.Repo { return fakeTree{files: w.git.files} }}
	return w
}

// newWorld builds the run the way `prepare` does, up to phase ready.
func newWorld(t *testing.T, profileText string, files map[string]string) *world {
	t.Helper()
	w := bareHome(t, profileText, files)
	prof, err := profile.Parse([]byte(profileText))
	if err != nil {
		t.Fatal(err)
	}
	var task map[string]any
	if err := store.Decode([]byte(taskDoc), &task); err != nil {
		t.Fatal(err)
	}
	merged, err := profile.Apply(prof, task)
	if err != nil {
		t.Fatal(err)
	}
	run, err := model.NewRun(merged, "/repo", w.home, baseCommit, prof.Roles, model.NewRunOptions{SandboxAdapter: "none"})
	if err != nil {
		t.Fatal(err)
	}
	run["trunk"], run["trunk_commit"] = "main", trunkCommit
	run["protected_paths"], run["security_review_paths"] = prof.ProtectedPaths, prof.SecurityReviewPaths
	if run["tdd"], err = model.NewTDD(prof, merged, baseCommit, model.DefaultMaxLanes); err != nil {
		t.Fatal(err)
	}
	if err := model.Transition(run, "ready"); err != nil {
		t.Fatal(err)
	}
	w.run = run
	w.save()
	return w
}

func (w *world) writeConfig() {
	w.t.Helper()
	if err := os.WriteFile(filepath.Join(w.home, "config.json"), []byte(`{"repo": "/repo", "trunk": "main"}`), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

// save writes the run record and one event, so the chain matches the record.
func (w *world) save() {
	w.t.Helper()
	if err := model.SaveRun(w.home, w.run); err != nil {
		w.t.Fatal(err)
	}
	if _, err := model.AppendEvent(w.home, w.run, "prepared", nil); err != nil {
		w.t.Fatal(err)
	}
}

// t12 runs one command in this process.
func (w *world) t12(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	defer func() {
		if p := recover(); p != nil { // a command that went on into code the fake git does not answer
			code, stdout, stderr = -1, out.String(), fmt.Sprint("panic: ", p)
		}
	}()
	code = cli.Main(args, &out, &errOut, w.deps)
	return code, out.String(), errOut.String()
}

// context is the JSON half of `t12 context` for a role.
func (w *world) context(role string) map[string]any {
	w.t.Helper()
	code, out, stderr := w.t12("context", "--home", w.home, "--task-id", "demo-1", "--role", role, "--phase", "ready")
	if code != 0 {
		w.t.Fatalf("context --role %s exited %d: %s", role, code, stderr)
	}
	_, text, ok := strings.Cut(out, "--- context (JSON) ---\n")
	if !ok {
		w.t.Fatalf("no context JSON in:\n%s", out)
	}
	var context map[string]any
	if err := json.Unmarshal([]byte(text), &context); err != nil {
		w.t.Fatal(err)
	}
	return context
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
