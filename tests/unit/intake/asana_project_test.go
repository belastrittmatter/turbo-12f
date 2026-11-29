package intake

import (
	"os"
	"path/filepath"
	"testing"
)

const asanaProjectsProfile = `{"version": 3,
 "projects": {"factory": {"paths": ["factory/**"]}, "chatbridge": {"paths": ["chatbridge/**"]}},
 "intake": {"adapter": "asana-tasks", "project": "P1", "tag": "factory"}}`

// withProjects is an Asana case whose intake reads a profile that declares the projects
// factory and chatbridge.
func withProjects(t *testing.T) (*asanaCase, []string) {
	t.Helper()
	c := newAsana(t)
	config := filepath.Join(c.tmp, "project.json")
	if err := os.WriteFile(config, []byte(asanaProjectsProfile), 0o644); err != nil {
		t.Fatal(err)
	}
	return c, []string{"--repo-config", config}
}

func TestTheProjectOfAnAsanaTaskIsTheOneProjectTagItCarries(t *testing.T) {
	t.Parallel()
	c, args := withProjects(t)
	c.forge.Tasks = []any{
		atask("111", map[string]any{"tags": tags("factory", "project:factory")}),
		atask("112", map[string]any{"tags": tags("project:chatbridge", "factory", "bug")}),
		atask("113", map[string]any{"tags": tags("factory", "Project:Factory")}),
	}
	c.ok(args...)
	equal(t, c.files(), []string{"as-111.json", "as-112.json", "as-113.json"}, "files")
	equal(t, c.task("as-111.json")["project"], "factory", "as-111 project")
	equal(t, c.task("as-112.json")["project"], "chatbridge", "as-112 project")
	equal(t, c.task("as-113.json")["project"], "factory", "a tag in another case")
}

func TestAnAsanaTaskWithNoUnknownOrTwoProjectTagsIsSkippedWithTheReason(t *testing.T) {
	t.Parallel()
	c, args := withProjects(t)
	c.forge.Tasks = []any{
		atask("111", map[string]any{"tags": tags("factory")}),
		atask("112", map[string]any{"tags": tags("factory", "project:mobile")}),
		atask("113", map[string]any{"tags": tags("factory", "project:factory", "project:chatbridge")}),
		atask("114", map[string]any{"tags": tags("factory", "project:")}),
		atask("115", map[string]any{"tags": tags("factory", "project:factory")}),
	}
	res := c.ok(args...)
	equal(t, c.files(), []string{"as-115.json"}, "files")
	mustContain(t, res.stdout, "skipped as-111: the task has no project:<name> tag; the profile declares the projects chatbridge, factory")
	mustContain(t, res.stdout, "skipped as-112: the tag project:mobile names no project the profile declares (chatbridge, factory)")
	mustContain(t, res.stdout, "skipped as-113: the task has 2 project tags (factory, chatbridge); it needs exactly one")
	mustContain(t, res.stdout, "skipped as-114: the tag project: names no project")
}

func TestASubTaskTakesItsProjectFromItsOwnTags(t *testing.T) {
	t.Parallel()
	c, args := withProjects(t)
	parent := map[string]any{"gid": "111"}
	c.forge.Tasks = []any{atask("111", map[string]any{"tags": tags("factory", "project:factory")})}
	c.forge.Subtasks = map[string][]any{"111": {
		atask("201", map[string]any{"parent": parent, "tags": tags("factory", "project:chatbridge")}),
		atask("202", map[string]any{"parent": parent, "tags": tags("factory")})}}
	res := c.ok(args...)
	equal(t, c.files(), []string{"as-201.json"}, "files")
	equal(t, c.task("as-201.json")["project"], "chatbridge", "the sub-task's project, not its parent's")
	mustContain(t, res.stdout, "skipped as-202: the task has no project:<name> tag")
}

func TestAProfileWithoutProjectsLeavesTheProjectTagAloneAndWritesNoProject(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	config := filepath.Join(c.tmp, "project.json")
	if err := os.WriteFile(config, []byte(`{"version": 3, "intake": {"adapter": "asana-tasks", "project": "P1", "tag": "factory"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c.forge.Tasks = []any{atask("111", map[string]any{"tags": tags("factory", "project:factory")}), atask("112", nil)}
	c.ok("--repo-config", config)
	equal(t, c.files(), []string{"as-111.json", "as-112.json"}, "files")
	for _, name := range c.files() {
		if _, has := c.task(name)["project"]; has {
			t.Errorf("%s names a project although the profile declares none", name)
		}
	}
}

func TestProjectsThatAreNotAnObjectStopTheIntake(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	config := filepath.Join(c.tmp, "project.json")
	if err := os.WriteFile(config, []byte(`{"version": 3, "projects": ["factory"], "intake": {"adapter": "asana-tasks", "project": "P1", "tag": "factory"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c.forge.Tasks = []any{atask("111", nil)}
	res := c.intake("--repo-config", config)
	if res.code != 2 {
		t.Errorf("exit %d", res.code)
	}
	mustContain(t, res.stderr, "projects is not an object")
	equal(t, c.forge.Requests(), nil, "requests")
}

func TestGitHubIntakeNeverWritesAProjectEvenForAProfileWithProjects(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	config := filepath.Join(c.tmp, "project.json")
	profile := `{"version": 3, "projects": {"factory": {"paths": ["factory/**"]}}, "intake": {"adapter": "github-issues", "repo": "o/r", "label": "factory"}}`
	if err := os.WriteFile(config, []byte(profile), 0o644); err != nil {
		t.Fatal(err)
	}
	c.ok(list(goodIssue(4)), "--repo-config", config)
	equal(t, c.files(), []string{"gh-4.json"}, "files")
	if _, has := c.task("gh-4.json")["project"]; has {
		t.Error("a GitHub task names a project: prepare refuses it, as the profile says")
	}
}
