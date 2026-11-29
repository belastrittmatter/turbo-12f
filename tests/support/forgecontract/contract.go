// Package forgecontract is the behaviour every delivery adapter keeps, written once as a
// table of cases. A tier supplies a Harness (how the fake forge is reached and the adapter
// is run) and calls Run: the unit tier runs it in-process against httpfake, the integration
// tier in-process against a real listener and a real git checkout, the e2e tier against the
// built binary.
package forgecontract

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/forgefake"
)

// Result is a finished adapter run.
type Result struct {
	Code           int
	Stdout, Stderr string
}

// Harness is one test's way to reach the fake and run the adapter.
type Harness interface {
	// Serve makes the fake reachable and returns its base URL, with no trailing slash.
	Serve(t *testing.T, fake forgefake.Fake) string
	// SetOrigin makes `git remote get-url origin` of the checkout at repo answer url.
	SetOrigin(t *testing.T, repo, url string)
	// Run runs `<adapter> args...` with exactly the environment env. h is the state home the arguments name
	// (--home h.Dir): a harness that runs the adapter in this process hands it h as common.Env.Open; one that
	// starts a program finds h's database in env (recordtest.Env).
	Run(t *testing.T, adapter string, args []string, env map[string]string, h record.Home) Result
}

// NewHarness makes a fresh Harness for one test.
type NewHarness func(t *testing.T) Harness

// Case is one behaviour. Program cases are the ones that are about the program itself
// (arguments, exit codes, files, a real timeout); the e2e tier runs only those.
type Case struct {
	Name    string
	Program bool
	Run     func(c *Ctx)
}

// Ctx is one case's world.
type Ctx struct {
	T    *testing.T
	H    Harness
	F    Forge
	Dir  string
	Fake forgefake.Fake

	// Slash puts a trailing slash on the API base the adapter is given.
	Slash bool
	// NoToken runs the adapter without its token.
	NoToken bool
	base    string
	started bool
}

// Run runs every case of every forge as parallel subtests: Forge/case_name. programOnly
// keeps only the Program cases.
func Run(t *testing.T, newHarness NewHarness, programOnly bool) {
	t.Helper()
	for _, f := range Forges {
		cases := append(append([]Case(nil), shared...), f.Specific...)
		t.Run(f.Name, func(t *testing.T) {
			for _, c := range cases {
				if programOnly && !c.Program {
					continue
				}
				t.Run(c.Name, func(t *testing.T) {
					t.Parallel()
					c.Run(&Ctx{T: t, H: newHarness(t), F: f, Dir: t.TempDir()})
				})
			}
		})
	}
}

// --- the world a case builds -------------------------------------------------------------

// Home is a state home (its own database schema) with a local-verified run of the task demo-1, whose
// target field (the forge's repo or project) is set unless fields says otherwise. Its checkout is the
// folder `project` next to the home's scratch directory.
func (c *Ctx) Home(fields map[string]any) record.Home {
	c.T.Helper()
	return MakeHome(c.T, c.T.TempDir(), map[string]any{c.F.TaskField: c.F.TaskTarget}, fields)
}

// EmptyHome is a state home that holds no run.
func (c *Ctx) EmptyHome() record.Home {
	c.T.Helper()
	return openHome(c.T, c.T.TempDir())
}

// Project is the checkout of the run whose home is h.
func Project(h record.Home) string { return filepath.Join(filepath.Dir(h.Dir), "project") }

func openHome(t *testing.T, dir string) record.Home {
	t.Helper()
	scratch := filepath.Join(dir, "state")
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		t.Fatal(err)
	}
	h, err := record.Open(dbtest.New(t), scratch)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// MakeHome opens a home (scratch directory dir/state, a test schema of its own) and stores the run
// record and manifest of the task demo-1 in it.
func MakeHome(t *testing.T, dir string, layers ...map[string]any) record.Home {
	t.Helper()
	h := openHome(t, dir)
	run := model.Run{
		"task_id":             "demo-1",
		"title":               "Add greet()",
		"acceptance_criteria": []any{"greet('Ana') returns 'Hello, Ana!'"},
		"base":                "main",
		"branch":              "factory/demo-1",
		"repo":                filepath.Join(dir, "project"),
		"candidate":           map[string]any{"commit": forgefake.Candidate},
		"phase":               "local-verified",
	}
	for _, layer := range layers {
		maps.Copy(run, layer)
	}
	if err := model.SaveRun(h, run); err != nil {
		t.Fatal(err)
	}
	WriteManifest(t, h, "turbo-12f manifest — task demo-1\ncandidate commit: "+forgefake.Candidate+"\n")
	return h
}

// WriteManifest stores text as the run's manifest evidence.
func WriteManifest(t *testing.T, h record.Home, text string) {
	t.Helper()
	if _, err := evidence.Write(h, "demo-1", "manifest.txt", []byte(text)); err != nil {
		t.Fatal(err)
	}
}

// RemoveManifest deletes the run's manifest evidence.
func RemoveManifest(t *testing.T, h record.Home) {
	t.Helper()
	if _, err := h.DB.ExecIdem(context.Background(), `DELETE FROM files WHERE scope = $1 AND path = 'manifest.txt'`,
		model.RunScope("demo-1")); err != nil {
		t.Fatal(err)
	}
}

// Start serves a fake of the scenario and returns the base URL the adapter will be given.
// A Forge or Run call right after uses this fake instead of starting its own.
func (c *Ctx) Start(s forgefake.Scenario) string {
	c.T.Helper()
	return c.start(c.F.New(s))
}

func (c *Ctx) start(fake forgefake.Fake) string {
	c.Fake = fake
	c.base = c.H.Serve(c.T, fake)
	c.started = true
	url := c.base + c.F.URLSuffix
	if c.Slash {
		url += "/"
	}
	return url
}

// Run runs the adapter for the home with the standard arguments and the fake's URL, and
// returns the result and the report path (which may not exist).
func (c *Ctx) Run(home record.Home, s forgefake.Scenario, extra ...string) (Result, string) {
	c.T.Helper()
	if !c.started {
		c.Start(s)
	}
	c.started = false
	url := c.base + c.F.URLSuffix
	if c.Slash {
		url += "/"
	}
	out := filepath.Join(c.T.TempDir(), "report.json")
	args := append([]string{c.F.Command, "--home", home.Dir, "--task-id", "demo-1", "--out", out}, extra...)
	env := map[string]string{}
	if !c.NoToken {
		env[c.F.TokenEnv] = "fake-token"
	}
	if c.F.URLFlag != "" {
		args = append(args, c.F.URLFlag, url)
	}
	if c.F.URLEnv != "" {
		env[c.F.URLEnv] = url
	}
	return c.H.Run(c.T, c.F.Adapter, args, withDB(env, home), home), out
}

// Forge is Run for a case that expects a report: it fails unless the adapter exited 0.
func (c *Ctx) Forge(home record.Home, s forgefake.Scenario, extra ...string) (map[string]any, Result) {
	c.T.Helper()
	res, out := c.Run(home, s, extra...)
	if res.Code != 0 {
		c.T.Fatalf("exit %d, stderr: %s", res.Code, res.Stderr)
	}
	return ReadReport(c.T, out), res
}

// withDB adds the variables a program needs to reach home's database to env.
func withDB(env map[string]string, home record.Home) map[string]string {
	for _, kv := range recordtest.Env(home) {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	return env
}

// ReadReport is the JSON report at path.
func ReadReport(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("no report: %v", err)
	}
	var report map[string]any
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("report is not JSON: %v\n%s", err, data)
	}
	return report
}

// Posts are the POST requests the fake got.
func (c *Ctx) Posts() []forgefake.Request {
	var posts []forgefake.Request
	for _, r := range c.Fake.Requests() {
		if r.Method == "POST" {
			posts = append(posts, r)
		}
	}
	return posts
}

// --- checks ------------------------------------------------------------------------------

// Outcome fails unless the report holds the outcome.
func (c *Ctx) Outcome(report map[string]any, want string) {
	c.T.Helper()
	if report["outcome"] != want {
		c.T.Errorf("outcome %v (%v), want %s", report["outcome"], report["detail"], want)
	}
}

// Detail fails unless the report's detail holds every part.
func (c *Ctx) Detail(report map[string]any, parts ...string) {
	c.T.Helper()
	detail, _ := report["detail"].(string)
	for _, part := range parts {
		if !strings.Contains(detail, part) {
			c.T.Errorf("detail %q lacks %q", detail, part)
		}
	}
}

// Equal fails when got differs from want.
func (c *Ctx) Equal(what string, got, want any) {
	c.T.Helper()
	if got != want {
		c.T.Errorf("%s = %v, want %v", what, got, want)
	}
}

// NoPosts fails when the adapter created something.
func (c *Ctx) NoPosts() {
	c.T.Helper()
	if posts := c.Posts(); len(posts) != 0 {
		c.T.Errorf("the adapter created something: %v", posts)
	}
}

// NoReport fails when the adapter wrote the report.
func (c *Ctx) NoReport(out string) {
	c.T.Helper()
	if _, err := os.Stat(out); err == nil {
		c.T.Errorf("a report was written at %s", out)
	}
}

// OutsideFences are the lines of markdown that are not inside a code fence.
func OutsideFences(markdown string) []string {
	fenceStart := regexp.MustCompile("^`{3,}")
	var lines []string
	fence := ""
	for line := range strings.SplitSeq(markdown, "\n") {
		opener := fenceStart.FindString(line)
		switch {
		case fence != "":
			trimmed := strings.TrimSpace(line)
			if opener != "" && trimmed == strings.Repeat("`", len(trimmed)) && len(trimmed) >= len(fence) {
				fence = ""
			}
		case opener != "":
			fence = opener
		default:
			lines = append(lines, line)
		}
	}
	return lines
}

// Hang is a create that takes longer than the one-second timeout the case passes.
const Hang = 3 * time.Second
