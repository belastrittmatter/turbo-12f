package intake

import (
	"strconv"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/intakefake"
)

type gitlabCase struct {
	*queueCase
	forge *intakefake.Issues
}

func newGitLab(t *testing.T) *gitlabCase {
	forge := &intakefake.Issues{}
	// The trailing slash of GITLAB_URL is dropped.
	return &gitlabCase{newCase(t, forge, map[string]string{"GITLAB_TOKEN": "t", "GITLAB_URL": "http://forge.test/"}), forge}
}

func (c *gitlabCase) intake(want int, items ...map[string]any) result {
	c.t.Helper()
	c.forge.Items = list(items...)
	res := c.run("gitlab-issues", "intake", "--out-dir", c.out, "--repo", "g/sub/p", "--label", "factory")
	if res.code != want {
		c.t.Fatalf("exit %d, want %d\nstdout:\n%s\nstderr:\n%s", res.code, want, res.stdout, res.stderr)
	}
	return res
}

func glIssue(iid int, body string, labels ...string) map[string]any {
	asAny := make([]any, len(labels))
	for i, l := range labels {
		asAny[i] = l
	}
	return map[string]any{"iid": iid, "title": "Fix greet", "description": body, "labels": asAny,
		"web_url": "https://gitlab.example/g/sub/p/-/issues/" + strconv.Itoa(iid)}
}

func TestAnIssueBecomesATaskOnGitLab(t *testing.T) {
	t.Parallel()
	c := newGitLab(t)
	c.intake(0, glIssue(7, goodBody, "factory", "x"), glIssue(8, "words", "factory"), glIssue(9, goodBody, "other"))
	equal(t, c.files(), []string{"gl-7.json"}, "files")
	equal(t, c.task("gl-7.json")["source"], map[string]any{"adapter": "gitlab-issues", "ref": "g/sub/p#7",
		"url": "https://gitlab.example/g/sub/p/-/issues/7"}, "source")
	first := c.forge.Requests()[0]
	equal(t, []string{first.Path, first.Query["state"], first.Query["labels"]},
		[]string{"/api/v4/projects/g/sub/p/issues", "opened", "factory"}, "first request")
}

func TestDependsOnTextIsReadWhereTheForgeHasNoNativeRelation(t *testing.T) {
	t.Parallel()
	c := newGitLab(t)
	c.intake(0, glIssue(7, goodBody+"Depends on: #3, gl-4\n", "factory"))
	equal(t, c.task("gl-7.json")["depends_on"], []string{"gl-3", "gl-4"}, "depends_on")
}

func TestAGitLabListingThatFailsWritesNothingAndFails(t *testing.T) {
	t.Parallel()
	for _, status := range []int{403, 500} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			t.Parallel()
			c := newGitLab(t)
			c.forge.Status = status
			res := c.intake(1, glIssue(7, goodBody, "factory"))
			mustContain(t, res.stderr, "nothing written")
			equal(t, c.files(), []string(nil), "files")
		})
	}
}

func TestADependsOnTaskFileIsThePythonBytes(t *testing.T) {
	t.Parallel()
	c := newGitLab(t)
	body := "### Acceptance criteria\n- say \"hi\" \\ <b>&amp; ünï\u007f\u2028 😀 \u0001\nTouches: a.py\nDepends on: gl-1\n"
	issue := glIssue(3, body, "factory")
	issue["title"] = "Grüße 😀"
	issue["web_url"] = "https://x.test/é"
	c.intake(0, issue)
	want := `{
  "acceptance_criteria": [
    "say \"hi\" \\ <b>&amp; \u00fcn\u00ef\u007f\u2028 \ud83d\ude00 \u0001"
  ],
  "depends_on": [
    "gl-1"
  ],
  "id": "gl-3",
  "source": {
    "adapter": "gitlab-issues",
    "ref": "g/sub/p#3",
    "url": "https://x.test/\u00e9"
  },
  "title": "Gr\u00fc\u00dfe \ud83d\ude00",
  "touches": [
    "a.py"
  ]
}
`
	if got := c.read("gl-3.json"); got != want {
		t.Errorf("task file:\n%s\nwant:\n%s", got, want)
	}
}

func TestAnIssueThatDependsOnItselfIsRefused(t *testing.T) {
	t.Parallel()
	c := newGitLab(t)
	res := c.intake(0, glIssue(7, goodBody+"Depends on: #7, #3\n", "factory"))
	equal(t, c.files(), []string(nil), "files")
	mustContain(t, res.stdout, "skipped gl-7: the issue depends on itself")
}
