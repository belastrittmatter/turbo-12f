package intake

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	adapter "github.com/huyle-gradion/turbo-12f/internal/adapters/intake"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/httpfake"
	"github.com/huyle-gradion/turbo-12f/tests/support/intakefake"
)

const criteriaBody = `Greeting is wrong.

### Acceptance criteria
- [ ] greet('Ana') returns 'Hello, Ana!'
- [x] greet() returns 'Hello, world!'

### Notes
- not a criterion
`

const goodBody = criteriaBody + "\nTouches: greet.py\n"

// criteria is a body with n acceptance criteria and a Touches line.
func criteria(n int) string {
	return "### Acceptance criteria\n" + strings.Repeat("- case\n", n) + "Touches: a.py\n"
}

// issue is a GitHub issue as the API lists it, with the label the tests select on.
func issue(number int, body any, extra map[string]any) map[string]any {
	data := map[string]any{"number": number, "title": "Fix greet", "body": body,
		"html_url": fmt.Sprintf("https://github.example/o/r/issues/%d", number),
		"labels":   []any{map[string]any{"name": "factory"}}}
	for k, v := range extra {
		data[k] = v
	}
	return data
}

func goodIssue(number int) map[string]any { return issue(number, goodBody, nil) }

func list(items ...map[string]any) []any {
	out := make([]any, len(items))
	for i, item := range items {
		out[i] = item
	}
	return out
}

// result is what an adapter run printed and exited with.
type result struct {
	code           int
	stdout, stderr string
}

func (r result) lines() []string {
	if r.stdout == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n")
}

// fakeGit answers the two git calls intake makes about a committed profile, from a table
// of branch to the profile text committed on it ("" for a branch without one).
func fakeGit(profiles map[string]string) func(string, ...string) (string, error) {
	return func(dir string, args ...string) (string, error) {
		switch args[0] {
		case "rev-parse":
			branch := strings.TrimPrefix(args[len(args)-1], "refs/heads/")
			if _, ok := profiles[branch]; !ok {
				return "", errors.New("exit status 1")
			}
			return "hash-of-" + branch + "\n", nil
		case "show":
			branch := strings.TrimSuffix(strings.TrimPrefix(args[1], "hash-of-"), ":.t12/project.json")
			if profiles[branch] == "" {
				return "", errors.New("exit status 128")
			}
			return profiles[branch], nil
		}
		return "", fmt.Errorf("unexpected git call %v", args)
	}
}

// queueCase is one intake run against a fake forge, into a queue directory of its own.
type queueCase struct {
	t        *testing.T
	tmp, out string
	handler  http.Handler
	vars     map[string]string
	git      func(string, ...string) (string, error)
	h        record.Home
}

// home is the state home the adapters read and write: a test schema of its own, made on first use.
func (c *queueCase) home() record.Home {
	c.t.Helper()
	if c.h.DB == nil {
		c.h = recordtest.New(c.t)
	}
	return c.h
}

func newCase(t *testing.T, handler http.Handler, vars map[string]string) *queueCase {
	t.Helper()
	tmp := t.TempDir()
	return &queueCase{t: t, tmp: tmp, out: filepath.Join(tmp, "queue"), handler: handler, vars: vars}
}

func (c *queueCase) run(name string, args ...string) result {
	c.t.Helper()
	var stdout, stderr bytes.Buffer
	env := common.Env{Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr,
		Getenv: func(k string) string { return c.vars[k] }, HTTP: httpfake.Client(c.handler), Git: c.git,
		Open: func(string) (record.Home, error) { return c.home(), nil }}
	code := adapter.Main(name, args, env)
	return result{code, stdout.String(), stderr.String()}
}

func (c *queueCase) files() []string {
	entries, err := os.ReadDir(c.out)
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

func (c *queueCase) read(name string) string {
	c.t.Helper()
	data, err := os.ReadFile(filepath.Join(c.out, name))
	if err != nil {
		c.t.Fatal(err)
	}
	return string(data)
}

func (c *queueCase) task(name string) map[string]any {
	c.t.Helper()
	var task map[string]any
	if err := json.Unmarshal([]byte(c.read(name)), &task); err != nil {
		c.t.Fatal(err)
	}
	return task
}

func (c *queueCase) put(name string, data any) {
	c.t.Helper()
	if err := os.MkdirAll(c.out, 0o755); err != nil {
		c.t.Fatal(err)
	}
	text, err := json.Marshal(data)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(c.out, name), text, 0o644); err != nil {
		c.t.Fatal(err)
	}
}

// markRun records that the state home holds a run for the task.
func (c *queueCase) markRun(taskID string) {
	c.t.Helper()
	if err := model.SaveRun(c.home(), model.Run{"task_id": taskID}); err != nil {
		c.t.Fatal(err)
	}
}

// githubCase runs github-issues; the forge's issues are set per run.
type githubCase struct {
	*queueCase
	forge *intakefake.Issues
}

func newGitHub(t *testing.T) *githubCase {
	forge := &intakefake.Issues{}
	return &githubCase{newCase(t, forge, map[string]string{"GITHUB_TOKEN": "t"}), forge}
}

// intake lists the issues and runs the adapter with the labels flag first, as every
// Python test did; the exit status must be want.
func (c *githubCase) intake(want int, items []any, extra ...string) result {
	c.t.Helper()
	c.forge.Items = items
	args := []string{"intake", "--out-dir", c.out, "--api-base", "http://forge.test"}
	args = append(args, extra...)
	if !contains(extra, "--repo-config") {
		args = append(args, "--repo", "o/r")
	}
	res := c.run("github-issues", args...)
	if res.code != want {
		c.t.Fatalf("exit %d, want %d\nstdout:\n%s\nstderr:\n%s", res.code, want, res.stdout, res.stderr)
	}
	return res
}

func (c *githubCase) ok(items []any, extra ...string) result {
	c.t.Helper()
	return c.intake(0, items, extra...)
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func (c *githubCase) factory(items []any, extra ...string) result {
	c.t.Helper()
	return c.ok(items, append([]string{"--label", "factory"}, extra...)...)
}

func equal(t *testing.T, got, want any, what string) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Errorf("%s = %s, want %s", what, g, w)
	}
}

func mustContain(t *testing.T, text, want string) {
	t.Helper()
	if !strings.Contains(text, want) {
		t.Errorf("%q not found in:\n%s", want, text)
	}
}

func mustNotContain(t *testing.T, text, unwanted string) {
	t.Helper()
	if strings.Contains(text, unwanted) {
		t.Errorf("%q found in:\n%s", unwanted, text)
	}
}
