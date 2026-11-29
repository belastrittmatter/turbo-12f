package intake

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	adapter "github.com/huyle-gradion/turbo-12f/internal/adapters/intake"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagehost"
	"github.com/huyle-gradion/turbo-12f/tests/support/intakefake"
)

const goodBodyIO = `Greeting is wrong.

### Acceptance criteria
- [ ] greet('Ana') returns 'Hello, Ana!'
- [x] greet() returns 'Hello, world!'

### Notes
- not a criterion

Touches: greet.py
`

func issueIO(number int, body any) map[string]any {
	return map[string]any{"number": number, "title": "Fix greet", "body": body,
		"html_url": fmt.Sprintf("https://github.example/o/r/issues/%d", number),
		"labels":   []any{map[string]any{"name": "factory"}}}
}

type resultIO struct {
	code           int
	stdout, stderr string
}

// queue is one intake run against a real HTTP server (a socket) and real files and git.
type queue struct {
	t        *testing.T
	tmp, out string
	forge    *intakefake.Issues
	server   *httptest.Server
	mu       sync.Mutex
	uris     []string
	h        record.Home
}

// home is the state home the adapter uses: a test schema of its own, made on first use.
func (q *queue) home() record.Home {
	q.t.Helper()
	if q.h.DB == nil {
		q.h = recordtest.New(q.t)
	}
	return q.h
}

func newQueue(t *testing.T) *queue {
	t.Helper()
	cagehost.SkipInside(t, "the fake forge listens on loopback")
	q := &queue{t: t, tmp: t.TempDir(), forge: &intakefake.Issues{}}
	q.out = filepath.Join(q.tmp, "queue")
	q.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q.mu.Lock()
		q.uris = append(q.uris, r.RequestURI)
		q.mu.Unlock()
		q.forge.ServeHTTP(w, r)
	}))
	t.Cleanup(q.server.Close)
	return q
}

// runAdapter runs an intake adapter in this process, with the real network and real git.
func (q *queue) runAdapter(name string, vars map[string]string, args ...string) resultIO {
	q.t.Helper()
	var stdout, stderr bytes.Buffer
	env := common.OSEnv()
	env.Stdin, env.Stdout, env.Stderr = strings.NewReader(""), &stdout, &stderr
	env.Getenv = func(k string) string { return vars[k] }
	env.Open = func(string) (record.Home, error) { return q.home(), nil }
	code := adapter.Main(name, args, env)
	return resultIO{code, stdout.String(), stderr.String()}
}

func (q *queue) github(extra ...string) resultIO {
	q.t.Helper()
	args := []string{"intake", "--out-dir", q.out, "--api-base", q.server.URL, "--repo", "o/r", "--label", "factory"}
	return q.runAdapter("github-issues", map[string]string{"GITHUB_TOKEN": "t"}, append(args, extra...)...)
}

func (q *queue) files() []string {
	entries, err := os.ReadDir(q.out)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func (q *queue) write(path, text string) {
	q.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		q.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		q.t.Fatal(err)
	}
}

func (q *queue) read(path string) string {
	q.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		q.t.Fatal(err)
	}
	return string(data)
}

// profileText is a profile whose intake key names the GitHub adapter.
func profileText(repo, label string) string {
	data, _ := json.Marshal(map[string]any{"version": 3, "intake": map[string]any{
		"adapter": "github-issues", "repo": repo, "label": label}})
	return string(data)
}

// trunkRepo makes a git checkout whose branch main commits the profile, whose branch bare
// commits none, and whose working tree holds the uncommitted profile working (when not "").
func trunkRepo(t *testing.T, path, committed, working string) {
	t.Helper()
	profile := filepath.Join(path, ".t12", "project.json")
	if err := os.MkdirAll(filepath.Dir(profile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profile, []byte(committed), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.email", "t@example.com"},
		{"config", "user.name", "T"}, {"add", "."}, {"commit", "-qm", "profile"},
		{"checkout", "-qb", "bare"}, {"rm", "-q", ".t12/project.json"}, {"commit", "-qm", "no profile"},
		{"checkout", "-q", "main"}} {
		c := exec.Command("git", cmd...)
		c.Dir = path
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", cmd, err, out)
		}
	}
	if working != "" {
		if err := os.WriteFile(profile, []byte(working), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
