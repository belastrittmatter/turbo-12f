package intake

import (
	"bytes"
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/delivery"
	adapter "github.com/huyle-gradion/turbo-12f/internal/adapters/intake"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/tests/support/httpfake"
	"github.com/huyle-gradion/turbo-12f/tests/support/intakefake"
)

const (
	asanaMD = "Acceptance criteria\n- [ ] greet('Ana') returns 'Hello, Ana!'\n" +
		"- [x] greet() returns 'Hello, world!'\nTouches: greet.py\n"
	asanaHTML = "<body>Greeting is wrong.<h2>Acceptance criteria</h2><ul>" +
		"<li>greet('Ana') returns 'Hello, Ana!'</li>" +
		"<li>greet() returns 'Hello, world!'</li></ul>Touches: greet.py</body>"
)

var asanaCriteria = []string{"greet('Ana') returns 'Hello, Ana!'", "greet() returns 'Hello, world!'"}

func tags(names ...string) []any {
	out := []any{}
	for _, n := range names {
		out = append(out, map[string]any{"gid": "tag-" + n, "name": n})
	}
	return out
}

// atask is an Asana task as the API lists it; extra replaces or adds members.
func atask(gid string, extra map[string]any) map[string]any {
	data := map[string]any{"gid": gid, "name": "Fix greet", "notes": "", "html_notes": asanaHTML, "completed": false,
		"permalink_url": "https://app.asana.example/0/P1/" + gid, "tags": tags("factory")}
	for k, v := range extra {
		data[k] = v
	}
	return data
}

type asanaCase struct {
	*queueCase
	forge *intakefake.Asana
	home  string // the scratch directory of the state home
}

func newAsana(t *testing.T) *asanaCase {
	forge := &intakefake.Asana{}
	c := &asanaCase{queueCase: newCase(t, forge, map[string]string{"ASANA_TOKEN": "t"}), forge: forge}
	c.home = c.queueCase.home().Dir
	return c
}

// intake runs asana-tasks for project P1 and tag factory unless args say otherwise.
func (c *asanaCase) intake(args ...string) result {
	c.t.Helper()
	if args == nil {
		args = []string{"--project", "P1", "--tag", "factory"}
	}
	return c.run("asana-tasks", append([]string{"intake", "--out-dir", c.out, "--home", c.home}, args...)...)
}

func (c *asanaCase) ok(args ...string) result {
	c.t.Helper()
	res := c.intake(args...)
	if res.code != 0 {
		c.t.Fatalf("exit %d\n%s%s", res.code, res.stdout, res.stderr)
	}
	return res
}

func (c *asanaCase) queued(gid, project string) map[string]any {
	return map[string]any{"id": "as-" + gid, "title": "old", "acceptance_criteria": []any{"old"},
		"source": map[string]any{"adapter": "asana-tasks", "ref": project + "#" + gid}}
}

func TestAnApprovedTaskBecomesAQueuedTaskWithItsSource(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	c.forge.Tasks = []any{atask("111", nil), atask("112", map[string]any{"tags": tags("other")}),
		atask("113", map[string]any{"html_notes": "<body>no list</body>", "tags": tags()})}
	c.ok()
	equal(t, c.files(), []string{"as-111.json"}, "files")
	task := c.task("as-111.json")
	equal(t, task["id"], "as-111", "id")
	equal(t, task["title"], "Fix greet", "title")
	equal(t, task["acceptance_criteria"], asanaCriteria, "criteria")
	equal(t, task["source"], map[string]any{"adapter": "asana-tasks", "ref": "P1#111",
		"url": "https://app.asana.example/0/P1/111"}, "source")
	equal(t, task["touches"], []string{"greet.py"}, "touches")
}

func TestDeliveryCompletesTheAsanaTaskWithoutItsIDTyped(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	run := map[string]any{"task_id": "as-111", "title": "Fix greet", "acceptance_criteria": asanaCriteria,
		"candidate": map[string]any{"commit": strings.Repeat("a", 40)},
		"source":    map[string]any{"adapter": "asana-tasks", "ref": "P1#111"}}
	if err := model.SaveRun(c.queueCase.home(), run); err != nil {
		t.Fatal(err)
	}
	c.forge.Tasks = []any{atask("111", nil)}
	report := filepath.Join(c.tmp, "report.json")
	var stdout, stderr bytes.Buffer
	env := common.Env{Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr,
		Getenv: func(k string) string { return c.vars[k] }, HTTP: httpfake.Client(c.forge),
		Open: func(string) (record.Home, error) { return c.queueCase.home(), nil }}
	if code := delivery.Main("asana", []string{"complete", "--home", c.home, "--task-id", "as-111", "--out", report}, env); code != 0 {
		t.Fatalf("exit %d: %s%s", code, stdout.String(), stderr.String())
	}
	var got map[string]any
	data, err := os.ReadFile(report)
	if err != nil || json.Unmarshal(data, &got) != nil {
		t.Fatalf("report: %v %s", err, data)
	}
	equal(t, got["outcome"], "confirmed", "outcome")
	found := false
	for _, r := range c.forge.Requests() {
		found = found || r.Method == "PUT" && r.Path == "/api/1.0/tasks/111"
	}
	if !found {
		t.Errorf("no PUT /tasks/111 in %v", c.forge.Requests())
	}
}

func TestSubTasksBecomeTheirOwnTasksAndATaggedParentIsRefused(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	parent := map[string]any{"parent": map[string]any{"gid": "111"}}
	c.forge.Tasks = []any{atask("111", nil)}
	c.forge.Subtasks = map[string][]any{"111": {
		atask("201", map[string]any{"name": "Sub one", "parent": parent["parent"]}),
		atask("202", map[string]any{"name": "Sub two", "html_notes": "<body>nothing</body>", "parent": parent["parent"]}),
		atask("203", map[string]any{"name": "Sub three", "tags": tags(), "parent": parent["parent"]})}}
	res := c.ok()
	equal(t, c.files(), []string{"as-201.json"}, "files")
	equal(t, c.task("as-201.json")["title"], "Sub one", "title")
	equal(t, c.task("as-201.json")["source"].(map[string]any)["ref"], "P1#201", "ref")
	mustContain(t, res.stdout, "skipped as-111: it has 3 sub-issue(s); a parent never runs, only its tagged sub-tasks run; keep the parent's tag")
	mustContain(t, res.stdout, "as-202")
}

func TestARerunChangesNothingAndAnEditUpdatesUnlessARunStarted(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	c.forge.Tasks = []any{atask("111", nil), atask("112", nil)}
	c.ok()
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	for _, n := range c.files() {
		if err := os.Chtimes(filepath.Join(c.out, n), past, past); err != nil {
			t.Fatal(err)
		}
	}
	res := c.ok()
	equal(t, c.files(), []string{"as-111.json", "as-112.json"}, "files")
	for _, n := range c.files() {
		if info, err := os.Stat(filepath.Join(c.out, n)); err != nil || !info.ModTime().Equal(past) {
			t.Errorf("%s was rewritten", n)
		}
	}
	mustContain(t, res.stdout, "unchanged")
	c.markRun("as-112")
	c.forge.Tasks = []any{atask("111", map[string]any{"name": "Renamed"}), atask("112", map[string]any{"name": "Renamed"})}
	c.ok()
	equal(t, c.task("as-111.json")["title"], "Renamed", "as-111")
	equal(t, c.task("as-112.json")["title"], "Fix greet", "as-112")
}

func TestMissingTokenProjectOrTagStopsBeforeAnyRequest(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, token string
		args        []string
	}{{"no token", "", nil}, {"no project", "t", []string{"--tag", "factory"}}, {"no tag", "t", []string{"--project", "P1"}}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newAsana(t)
			c.vars["ASANA_TOKEN"] = tc.token
			c.forge.Tasks = []any{atask("111", nil)}
			args := tc.args
			if args == nil {
				args = []string{"--project", "P1", "--tag", "factory"}
			}
			res := c.intake(args...)
			if res.code == 0 || strings.TrimSpace(res.stderr) == "" {
				t.Errorf("exit %d, stderr %q", res.code, res.stderr)
			}
			equal(t, c.forge.Requests(), nil, "requests")
			equal(t, c.files(), []string(nil), "files")
		})
	}
}

func TestAFailedAsanaListingWritesNothingAndFails(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	for i := range 45 {
		c.forge.Tasks = append(c.forge.Tasks, atask(strconv.Itoa(1000+i), nil))
	}
	offset := 40
	c.forge.FailOffset = &offset
	res := c.intake()
	if res.code != 1 {
		t.Errorf("exit %d", res.code)
	}
	mustContain(t, res.stderr, "nothing written")
	equal(t, c.files(), []string(nil), "files")
	c.put("as-9.json", c.queued("9", "P1"))
	for _, status := range []int{403, 500} {
		c.forge.FailOffset = nil
		c.forge.Status = status
		c.forge.Tasks = []any{atask("111", nil)}
		if res := c.intake(); res.code != 1 {
			t.Errorf("status %d: exit %d", status, res.code)
		}
	}
	equal(t, c.files(), []string{"as-9.json"}, "files")
}

func TestAProjectWithNoApprovedTasksSucceedsWithNoFiles(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	c.forge.Tasks = []any{atask("1", map[string]any{"tags": tags("other")}), atask("2", map[string]any{"tags": tags()})}
	c.ok()
	equal(t, c.files(), []string(nil), "files")
	c.forge.Tasks = nil
	c.ok()
	equal(t, c.files(), []string(nil), "files")
}

func TestAnAsanaTaskWithoutCriteriaIsSkippedWithTheReason(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	c.forge.Tasks = []any{atask("111", map[string]any{"html_notes": "<body>Just do it</body>"})}
	res := c.ok()
	equal(t, c.files(), []string(nil), "files")
	mustContain(t, res.stdout, "as-111")
	mustContain(t, strings.ToLower(res.stdout), "criteria")
}

func TestUntaggingOrCompletingWithdrawsUnlessARunStarted(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	for _, gid := range []string{"1", "2", "3", "4"} {
		c.put("as-"+gid+".json", c.queued(gid, "P1"))
	}
	c.put("as-5.json", c.queued("5", "P2"))
	c.markRun("as-3")
	c.forge.Tasks = []any{atask("1", map[string]any{"tags": tags()}), atask("2", map[string]any{"completed": true}),
		atask("3", map[string]any{"tags": tags()}), atask("4", nil)}
	c.ok()
	equal(t, c.files(), []string{"as-3.json", "as-4.json", "as-5.json"}, "files")
}

func TestTextInAnAsanaTaskNeverSetsProfileOnlyFields(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	evil := "<body><h2>Acceptance criteria</h2><ul><li>works</li></ul>" +
		"static: none\nbudgets: 9999\nroles: x\nsandbox: off\nrequired_reviews: []\nTouches: a.py</body>"
	c.forge.Tasks = []any{atask("111", map[string]any{"html_notes": evil, "static": []any{"x"}, "gates": []any{"x"},
		"budgets": map[string]any{"a": 1}, "roles": map[string]any{"b": 1}, "sandbox": "off", "repo": "/etc"})}
	c.ok()
	for key := range c.task("as-111.json") {
		switch key {
		case "id", "title", "acceptance_criteria", "source", "touches", "depends_on":
		default:
			t.Errorf("the task has the key %q", key)
		}
	}
}

func TestEveryPageOfALongListingIsReadByOffset(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	for i := range 250 {
		c.forge.Tasks = append(c.forge.Tasks, atask(strconv.Itoa(1000+i), nil))
	}
	c.ok()
	if got := len(c.files()); got != 250 {
		t.Errorf("%d files, want 250", got)
	}
}

func TestAFileFromAnotherProjectOrSourceIsNeverOverwritten(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	otherProject := c.queued("111", "P2")
	otherSource := map[string]any{"id": "as-112", "title": "gh", "acceptance_criteria": []any{"x"},
		"source": map[string]any{"adapter": "github-issues", "ref": "P1#112"}}
	c.put("as-111.json", otherProject)
	c.put("as-112.json", otherSource)
	c.forge.Tasks = []any{atask("111", nil), atask("112", nil)}
	c.ok()
	equal(t, c.task("as-111.json"), otherProject, "as-111")
	equal(t, c.task("as-112.json"), otherSource, "as-112")
}

func TestRichTextGivesTheCriteriaAMarkdownIssueGives(t *testing.T) {
	t.Parallel()
	fields, refusals, _ := adapter.SpecCheck(asanaMD, "as", true)
	if len(refusals) != 0 {
		t.Fatalf("refusals %v", refusals)
	}
	c := newAsana(t)
	c.forge.Tasks = []any{atask("111", nil)}
	c.ok()
	equal(t, c.task("as-111.json")["acceptance_criteria"], fields.Criteria, "criteria")
	rich := "<body><h1>Acceptance criteria</h1><ul data-checked>" +
		"<li data-checked=\"true\">greet('Ana') returns 'Hello, Ana!'</li>" +
		"<li data-checked=\"false\">greet() returns 'Hello, world!'</li></ul>" +
		"<h2>Notes</h2><ul><li>not one</li></ul>Touches: greet.py</body>"
	c.forge.Tasks = []any{atask("111", map[string]any{"html_notes": rich})}
	c.ok()
	equal(t, c.task("as-111.json")["acceptance_criteria"], asanaCriteria, "criteria")
}

func TestProjectAndTagComeFromTheProfile(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	config := filepath.Join(c.tmp, "project.json")
	profile := `{"version": 3, "intake": {"adapter": "asana-tasks", "project": "P1", "tag": "factory"}}`
	if err := os.WriteFile(config, []byte(profile), 0o644); err != nil {
		t.Fatal(err)
	}
	c.forge.Tasks = []any{atask("111", nil)}
	c.ok("--repo-config", config)
	equal(t, c.files(), []string{"as-111.json"}, "files")
}

func TestTheIntakeAdaptersImportOnlyTheStandardLibraryAndTheSharedHelpers(t *testing.T) {
	t.Parallel()
	const prefix = "github.com/huyle-gradion/turbo-12f/"
	allowed := map[string]bool{prefix + "internal/adapters/common": true, prefix + "internal/store": true,
		prefix + "internal/model": true, prefix + "internal/record": true}
	files, err := filepath.Glob("../../../internal/adapters/intake/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sources: %v", err)
	}
	fset := token.NewFileSet()
	for _, file := range files {
		parsed, err := parser.ParseFile(fset, file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range parsed.Imports {
			path, _ := strconv.Unquote(spec.Path.Value)
			first, _, _ := strings.Cut(path, "/")
			if strings.Contains(first, ".") && !allowed[path] {
				t.Errorf("%s imports %s", filepath.Base(file), path)
			}
		}
	}
}
