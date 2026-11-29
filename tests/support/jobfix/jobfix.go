// Package jobfix is a project repo whose trunk carries a profile with jobs, and the state
// home `t12 init` would have written for it, for the t12-job tests (integration and e2e).
package jobfix

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

// SkipWithoutSandbox skips a test that runs a real command job on a host with no sandbox adapter
// (no Landlock, no docker): t12-job refuses to run a command unsandboxed and exits 2.
func SkipWithoutSandbox(t testing.TB) {
	t.Helper()
	if adapter, _, err := sandbox.ResolveAdapter(sandbox.OSHost, "", ""); err != nil || adapter == "none" {
		t.Skip("no sandbox adapter on this host (need Landlock or docker)")
	}
}

// Fix is one repo in a temp dir and one state home: a record.Home on its own test schema (H) whose scratch
// directory is Home.
type Fix struct {
	T               testing.TB
	Tmp, Repo, Home string
	H               record.Home
}

// Open is common.Env.Open for an in-process run: whatever directory the command names, its home is the fixture's.
func (f *Fix) Open(string) (record.Home, error) { return f.H, nil }

// Job is a command job.
func Job(name string, command ...string) map[string]any {
	argv := make([]any, len(command))
	for i, c := range command {
		argv[i] = c
	}
	return map[string]any{"name": name, "command": argv}
}

// New makes the repo with a profile (version 2, plus the given keys) committed on main and
// a home whose config names the repo and trunk main.
func New(t testing.TB, profile map[string]any) *Fix {
	t.Helper()
	tmp, err := filepath.EvalSymlinks(t.TempDir()) // macOS's /var/folders is a link to /private/var
	if err != nil {
		t.Fatal(err)
	}
	h := recordtest.New(t)
	f := &Fix{T: t, Tmp: tmp, Repo: filepath.Join(tmp, "project"), Home: h.Dir, H: h}
	if err := os.MkdirAll(f.Repo, 0o755); err != nil {
		t.Fatal(err)
	}
	f.Git("init", "-q", "-b", "main")
	f.SetProfile(profile)
	f.WriteConfig(map[string]any{"version": 4, "repo": f.Repo, "trunk": "main"})
	return f
}

// Git runs git in the repo with a fixed identity.
func (f *Fix) Git(args ...string) string {
	f.T.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=T", "-c", "user.email=t@example.com",
		"-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = f.Repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.T.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// SetProfile commits profile (version 2 added) as .t12/project.json.
func (f *Fix) SetProfile(profile map[string]any) {
	f.T.Helper()
	doc := map[string]any{"version": 3}
	maps.Copy(doc, profile)
	data, err := json.Marshal(doc)
	if err != nil {
		f.T.Fatal(err)
	}
	f.WriteRepo(".t12/project.json", string(data))
	f.Git("add", ".")
	f.Git("commit", "-qm", "profile")
}

// WriteRepo writes a file in the project repo's working tree.
func (f *Fix) WriteRepo(rel, text string) {
	f.T.Helper()
	path := filepath.Join(f.Repo, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.T.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		f.T.Fatal(err)
	}
}

// WriteConfig replaces the home's config document.
func (f *Fix) WriteConfig(doc map[string]any) {
	f.T.Helper()
	if err := f.H.SaveConfig(doc); err != nil {
		f.T.Fatal(err)
	}
}

// Tip is the commit main points at.
func (f *Fix) Tip() string { return f.Git("rev-parse", "main") }

// JobDir is where a job's findings go.
func (f *Fix) JobDir(name string) string { return filepath.Join(f.Home, "jobs", name) }

// FindingsPath is the Nth findings file of a job.
func (f *Fix) FindingsPath(name string, n int) string {
	return filepath.Join(f.JobDir(name), "findings-"+strconv.Itoa(n)+".json")
}

// Exists says whether the Nth findings file is there.
func (f *Fix) Exists(name string, n int) bool {
	_, err := os.Stat(f.FindingsPath(name, n))
	return err == nil
}

// Record is the Nth findings file, decoded.
func (f *Fix) Record(name string, n int) map[string]any {
	f.T.Helper()
	data, err := os.ReadFile(f.FindingsPath(name, n))
	if err != nil {
		f.T.Fatalf("no findings file: %v", err)
	}
	var rec map[string]any
	if err := json.Unmarshal(data, &rec); err != nil {
		f.T.Fatal(err)
	}
	return rec
}

// Details are the detail texts of the Nth findings file's findings.
func (f *Fix) Details(name string, n int) []string {
	f.T.Helper()
	var out []string
	findings, _ := f.Record(name, n)["findings"].([]any)
	for _, x := range findings {
		d, _ := x.(map[string]any)["detail"].(string)
		out = append(out, d)
	}
	return out
}

// Fingerprints are the fingerprints of the Nth findings file's findings.
func (f *Fix) Fingerprints(name string, n int) []string {
	f.T.Helper()
	var out []string
	findings, _ := f.Record(name, n)["findings"].([]any)
	for _, x := range findings {
		fp, _ := x.(map[string]any)["fingerprint"].(string)
		out = append(out, fp)
	}
	return out
}

// ModuleRoot is the directory of go.mod, for `go build` of the programs under test.
func ModuleRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "..")
}

// Build compiles the package (a path under the module root, like ./cmd/t12-job) into dir
// as a binary called name and returns its path.
func Build(dir, name, pkg string) (string, error) {
	bin := filepath.Join(dir, name)
	cmd := exec.Command("go", "build", "-buildvcs=false", "-o", bin, pkg)
	cmd.Dir = ModuleRoot()
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", &buildError{name, string(out)}
	}
	return bin, nil
}

type buildError struct{ name, out string }

func (e *buildError) Error() string { return "go build " + e.name + ": " + e.out }
