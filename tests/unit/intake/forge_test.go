package intake

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/intakefake"
)

func TestAnIssueBecomesATaskOverARealSocket(t *testing.T) {
	t.Parallel()
	q := newQueue(t)
	q.forge.Items = list(issueIO(12, goodBodyIO))
	res := q.github()
	if res.code != 0 {
		t.Fatalf("exit %d: %s%s", res.code, res.stdout, res.stderr)
	}
	equal(t, strings.Split(strings.TrimSpace(res.stdout), "\n"), []string{"wrote gh-12: " + filepath.Join(q.out, "gh-12.json")}, "stdout")
	want := `{
  "acceptance_criteria": [
    "greet('Ana') returns 'Hello, Ana!'",
    "greet() returns 'Hello, world!'"
  ],
  "id": "gh-12",
  "source": {
    "adapter": "github-issues",
    "ref": "o/r#12",
    "url": "https://github.example/o/r/issues/12"
  },
  "title": "Fix greet",
  "touches": [
    "greet.py"
  ]
}
`
	if got := q.read(filepath.Join(q.out, "gh-12.json")); got != want {
		t.Errorf("task file:\n%s", got)
	}
	// The query is Python's urlencode order, and every call carries the bearer token.
	equal(t, q.uris[0], "/repos/o/r/issues?state=open&labels=factory&per_page=100&page=1", "first request")
}

func TestEveryPageOfAGitHubListingIsReadOverASocket(t *testing.T) {
	t.Parallel()
	q := newQueue(t)
	var items []map[string]any
	for n := 1; n <= 150; n++ {
		items = append(items, issueIO(n, goodBodyIO))
	}
	q.forge.Items = list(items...)
	q.forge.FailPage = 2
	if res := q.github(); res.code != 1 || len(q.files()) != 0 {
		t.Fatalf("a failed page: exit %d, files %d\n%s", res.code, len(q.files()), res.stderr)
	}
	q.forge.FailPage = 0
	if res := q.github(); res.code != 0 {
		t.Fatalf("exit %d: %s", res.code, res.stderr)
	}
	if got := len(q.files()); got != 150 {
		t.Errorf("%d files, want 150", got)
	}
}

func TestAGitLabProjectPathTravelsAsOneEncodedSegment(t *testing.T) {
	t.Parallel()
	q := newQueue(t)
	q.forge.Items = []any{map[string]any{"iid": 7, "title": "Fix greet", "description": goodBodyIO,
		"labels": []any{"factory"}, "web_url": "https://gitlab.example/g/sub/p/-/issues/7"}}
	vars := map[string]string{"GITLAB_TOKEN": "t", "GITLAB_URL": q.server.URL + "/"}
	res := q.runAdapter("gitlab-issues", vars, "intake", "--out-dir", q.out, "--repo", "g/sub/p", "--label", "factory")
	if res.code != 0 {
		t.Fatalf("exit %d: %s%s", res.code, res.stdout, res.stderr)
	}
	equal(t, q.uris[0], "/api/v4/projects/g%2Fsub%2Fp/issues?state=opened&labels=factory&per_page=100&page=1", "first request")
	equal(t, q.files(), []string{"gl-7.json"}, "files")
}

func TestAnAsanaListingIsReadByOffsetOverASocket(t *testing.T) {
	t.Parallel()
	forge := &intakefake.Asana{}
	html := "<body><h2>Acceptance criteria</h2><ul><li>works</li></ul>Touches: a.py</body>"
	for i := range 45 {
		gid := strconv.Itoa(1000 + i)
		forge.Tasks = append(forge.Tasks, map[string]any{"gid": gid, "name": "Task", "html_notes": html,
			"completed": false, "permalink_url": "https://app.asana.example/0/P1/" + gid,
			"tags": []any{map[string]any{"name": "factory"}}})
	}
	q := newQueue(t)
	q.server.Config.Handler = forge
	args := []string{"intake", "--out-dir", q.out, "--home", filepath.Join(q.tmp, "state"),
		"--project", "P1", "--tag", "factory", "--api-base", q.server.URL + "/api/1.0"}
	res := q.runAdapter("asana-tasks", map[string]string{"ASANA_TOKEN": "t"}, args...)
	if res.code != 0 {
		t.Fatalf("exit %d: %s%s", res.code, res.stdout, res.stderr)
	}
	if got := len(q.files()); got != 45 {
		t.Errorf("%d files, want 45", got)
	}
	offset := 40
	forge.FailOffset = &offset
	if err := os.RemoveAll(q.out); err != nil {
		t.Fatal(err)
	}
	res = q.runAdapter("asana-tasks", map[string]string{"ASANA_TOKEN": "t"}, args...)
	if res.code != 1 || len(q.files()) != 0 {
		t.Errorf("a failed page: exit %d, files %d", res.code, len(q.files()))
	}
}
