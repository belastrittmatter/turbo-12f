package intake

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestAnIssueWithCriteriaBecomesATask(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	res := c.factory(list(goodIssue(12)))
	equal(t, c.files(), []string{"gh-12.json"}, "files")
	equal(t, c.task("gh-12.json"), map[string]any{
		"id":    "gh-12",
		"title": "Fix greet",
		"acceptance_criteria": []any{"greet('Ana') returns 'Hello, Ana!'",
			"greet() returns 'Hello, world!'"},
		"source": map[string]any{"adapter": "github-issues", "ref": "o/r#12",
			"url": "https://github.example/o/r/issues/12"},
		"touches": []any{"greet.py"},
	}, "task")
	equal(t, res.lines(), []string{"wrote gh-12: " + filepath.Join(c.out, "gh-12.json")}, "stdout")
	first := c.forge.Requests()[0]
	equal(t, []string{first.Path, first.Query["labels"], first.Query["state"]},
		[]string{"/repos/o/r/issues", "factory", "open"}, "first request")
}

func TestTheTaskFileIsTheBytesPythonWrote(t *testing.T) {
	t.Parallel()
	// json.dumps(task, indent=2, sort_keys=True) + "\n": sorted keys, ASCII only (DEL,
	// U+2028 and astral characters escaped), a final newline.
	c := newGitHub(t)
	body := "### Acceptance criteria\n- say \"hi\" \\ <b>&amp; ünï\u007f\u2028 😀 \u0001\nTouches: a.py\n"
	c.factory(list(issue(3, body, map[string]any{"title": "Grüße \t 😀 ", "html_url": "https://x.test/é"})))
	want := `{
  "acceptance_criteria": [
    "say \"hi\" \\ <b>&amp; \u00fcn\u00ef\u007f\u2028 \ud83d\ude00 \u0001"
  ],
  "id": "gh-3",
  "source": {
    "adapter": "github-issues",
    "ref": "o/r#3",
    "url": "https://x.test/\u00e9"
  },
  "title": "Gr\u00fc\u00dfe \ud83d\ude00",
  "touches": [
    "a.py"
  ]
}
`
	if got := c.read("gh-3.json"); got != want {
		t.Errorf("task file:\n%s\nwant:\n%s", got, want)
	}
}

func TestTouchesComesFromItsLabelledLine(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	c.factory(list(issue(12, criteriaBody+"\nTouches: src/auth, ./tests/auth\n", nil)))
	equal(t, c.task("gh-12.json")["touches"], []string{"src/auth", "tests/auth"}, "touches")
}

func TestAnIssueWithoutTouchesIsSkipped(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	res := c.factory(list(issue(1, criteriaBody, nil)))
	equal(t, c.files(), []string(nil), "files")
	mustContain(t, res.stdout, "skipped gh-1: Touches must list")
}

func TestADependsOnLineIsRefusedOnGitHub(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	res := c.factory(list(issue(1, goodBody+"Depends on: #3\n", nil)))
	equal(t, c.files(), []string(nil), "files")
	mustContain(t, res.stdout, `native "blocked by"`)
}

func TestMoreThanTenCriteriaIsRefusedAndSevenWarns(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	res := c.factory(list(issue(1, criteria(11), nil), issue(2, criteria(7), nil), issue(3, criteria(6), nil)))
	equal(t, c.files(), []string{"gh-2.json", "gh-3.json"}, "files")
	mustContain(t, res.stdout, "skipped gh-1: 11 acceptance criteria, more than 10")
	mustContain(t, res.stdout, "warning gh-2: 7 acceptance criteria")
	mustNotContain(t, res.stdout, "gh-3: 6")
}

func TestOpenQuestionsAreRefused(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	bodies := []string{
		goodBody + "\n### Open questions\n- which name?\n",
		goodBody + "\n_Open question: which name?_\n",
		goodBody + "\n### Open questions\nNone.\n",
		goodBody + "\n_Open question: none._\n"}
	var items []map[string]any
	for i, b := range bodies {
		items = append(items, issue(i+1, b, nil))
	}
	res := c.factory(list(items...))
	equal(t, c.files(), []string{"gh-3.json", "gh-4.json"}, "files")
	mustContain(t, res.stdout, "skipped gh-1: open questions are left")
	mustContain(t, res.stdout, "skipped gh-2: open questions are left")
}

func TestAParentWithSubIssuesIsRefused(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	res := c.factory(list(issue(1, goodBody, map[string]any{"sub_issues_summary": map[string]any{"total": 2}})))
	equal(t, c.files(), []string(nil), "files")
	mustContain(t, res.stdout, "skipped gh-1: it has 2 sub-issue(s); a parent never runs, so remove its label and label the sub-issues")
}

func TestNativeBlockedBySetsTheOrder(t *testing.T) {
	t.Parallel()
	blocker := func(number int, state string, reason any, repo string) map[string]any {
		return map[string]any{"number": number, "state": state, "state_reason": reason,
			"repository_url": "https://api.github.example/repos/" + repo}
	}
	blocked := map[string]any{"issue_dependencies_summary": map[string]any{"total_blocked_by": 2}}
	c := newGitHub(t)
	c.forge.BlockedBy = map[string][]any{
		"1": {blocker(4, "open", nil, "o/r"), blocker(9, "closed", "completed", "o/r")},
		"2": {blocker(9, "closed", "not_planned", "o/r")},
		"3": {blocker(5, "open", nil, "other/r")}}
	res := c.factory(list(issue(1, goodBody, blocked), issue(2, goodBody, blocked), issue(3, goodBody, blocked), goodIssue(4)))
	equal(t, c.files(), []string{"gh-1.json", "gh-4.json"}, "files")
	equal(t, c.task("gh-1.json")["depends_on"], []string{"gh-4"}, "gh-1 depends_on")
	if _, has := c.task("gh-4.json")["depends_on"]; has {
		t.Error("gh-4 has depends_on")
	}
	mustContain(t, res.stdout, "skipped gh-2: it is blocked by o/r#9, which was closed without landing")
	mustContain(t, res.stdout, "skipped gh-3: it is blocked by other/r#5 in another repository")
}

func TestAFailedBlockedByReadWritesNothing(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	blocked := map[string]any{"issue_dependencies_summary": map[string]any{"total_blocked_by": 1}}
	res := c.intake(1, list(issue(1, goodBody, blocked), goodIssue(2)), "--label", "factory")
	equal(t, c.files(), []string(nil), "files")
	mustContain(t, res.stderr, "could not read what blocks #1")
	mustContain(t, res.stderr, "nothing written")
}

func TestAnIssueWithoutCriteriaIsSkippedWithTheReason(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	bodies := []any{"", "just words", "### Acceptance criteria\nsee the thread\n", "### Notes\n- a list\n", nil}
	var items []map[string]any
	for i, b := range bodies {
		items = append(items, issue(i+1, b, nil))
	}
	res := c.factory(list(items...))
	equal(t, c.files(), []string(nil), "files")
	if len(res.lines()) != 5 {
		t.Fatalf("lines = %q", res.lines())
	}
	for i, line := range res.lines() {
		want := "skipped gh-" + strconv.Itoa(i+1) + `: no "Acceptance criteria" heading`
		if !strings.HasPrefix(line, want) {
			t.Errorf("line %q does not start with %q", line, want)
		}
	}
}

func TestWhatTheCoreWouldRefuseIsNotWritten(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"Touches: ../outside", "Touches: /etc", "Touches: .git/hooks",
		"Touches:", "Depends on: no$pe", "Depends on: gh-1"} {
		t.Run(line, func(t *testing.T) {
			t.Parallel()
			c := newGitHub(t)
			c.factory(list(issue(1, criteriaBody+"\n"+line+"\n", nil)))
			equal(t, c.files(), []string(nil), line)
		})
	}
}

func TestAnIssueWithAnHTMLCommentIsSkipped(t *testing.T) {
	t.Parallel()
	for _, comment := range []string{"<!-- hidden -->", "<!-->", "<!---->", "`<!--`", "```x`\n<!--\n```\n-->"} {
		t.Run(comment, func(t *testing.T) {
			t.Parallel()
			c := newGitHub(t)
			res := c.factory(list(issue(1, goodBody+"\n"+comment+"\nTouches: docs/\n", nil)))
			equal(t, c.files(), []string(nil), comment)
			mustContain(t, res.stdout, "contains an HTML comment")
		})
	}
}

func TestEveryLineIsReadIncludingFencedOnes(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	c.factory(list(issue(1, criteriaBody+"```x`\nTouches: docs/\n```\n", nil)))
	equal(t, c.task("gh-1.json")["touches"], []string{"docs"}, "touches")
}

func TestACriteriaHeadingMayCarryANote(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	c.factory(list(issue(1, "## Acceptance Criteria (Testable)\n- works\nTouches: a.py\n", nil)))
	equal(t, c.task("gh-1.json")["acceptance_criteria"], []string{"works"}, "criteria")
}

func TestProfileControlledKeysInAnIssueNeverReachTheTask(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	body := goodBody + `
gates: [{"name": "x", "command": ["true"]}]
required_reviews: []
sandbox_adapter: none
verify_deps: [.venv]
protected_paths: []
roles: {"green": {"kind": "review"}}
time_limit_s: 1
intake: {"adapter": "evil"}
` + "```json\n" + `{"id": "pwned", "gates": [], "required_reviews": [], "source": {"adapter": "x", "ref": "y"}}` + "\n```\n"
	c.factory(list(issue(5, body, nil)))
	equal(t, c.files(), []string{"gh-5.json"}, "files")
	task := c.task("gh-5.json")
	keys := map[string]bool{}
	for k := range task {
		keys[k] = true
	}
	equal(t, keys, map[string]bool{"id": true, "title": true, "acceptance_criteria": true, "source": true, "touches": true}, "keys")
	equal(t, task["id"], "gh-5", "id")
	equal(t, task["source"].(map[string]any)["adapter"], "github-issues", "adapter")
}

func TestARerunIsIdempotentAndAnEditIsPickedUp(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	c.factory(list(goodIssue(1), goodIssue(2)))
	path := filepath.Join(c.out, "gh-1.json")
	// A rewrite would move the modification time off this one.
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	res := c.factory(list(goodIssue(1), goodIssue(2)))
	equal(t, c.files(), []string{"gh-1.json", "gh-2.json"}, "files")
	if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(past) {
		t.Errorf("gh-1.json was rewritten: %v %v", info, err)
	}
	for _, line := range res.lines() {
		if !strings.HasPrefix(line, "unchanged ") {
			t.Errorf("line %q", line)
		}
	}
	edited := strings.ReplaceAll(goodBody, "'Hello, Ana!'", "'Hi, Ana!'")
	res = c.factory(list(issue(1, edited, nil), goodIssue(2)))
	mustContain(t, res.stdout, "wrote gh-1")
	mustContain(t, res.stdout, "unchanged gh-2")
	mustContain(t, c.task("gh-1.json")["acceptance_criteria"].([]any)[0].(string), "'Hi, Ana!'")
}

func TestATaskThatAlreadyHasARunIsLeftAlone(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	home := filepath.Join(c.tmp, "state")
	c.markRun(home, "gh-1")
	c.factory(list(goodIssue(1)))
	equal(t, c.files(), []string{"gh-1.json"}, "files")
	before := c.task("gh-1.json")
	res := c.factory(list(issue(1, strings.ReplaceAll(goodBody, "Ana", "Bob"), nil), goodIssue(2)), "--home", home)
	equal(t, c.task("gh-1.json"), before, "gh-1")
	mustContain(t, res.stdout, "has-run gh-1: left alone, a run exists in "+home)
	mustContain(t, res.stdout, "wrote gh-2")
}

func TestAFileIntakeDidNotWriteIsNotOverwritten(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	c.put("gh-1.json", map[string]any{"id": "gh-1", "title": "by hand"})
	res := c.factory(list(goodIssue(1)))
	mustContain(t, res.stdout, "skipped gh-1")
	mustContain(t, res.stdout, "holds no intake source")
	equal(t, c.task("gh-1.json")["title"], "by hand", "title")
}

func TestAnotherReposTaskWithTheSameIDIsNotOverwritten(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	theirs := map[string]any{"id": "gh-1", "title": "from another repo", "acceptance_criteria": []any{"c"},
		"source": map[string]any{"adapter": "github-issues", "ref": "other/repo#1"}}
	c.put("gh-1.json", theirs)
	res := c.factory(list(goodIssue(1)))
	equal(t, c.task("gh-1.json"), theirs, "gh-1")
	mustContain(t, res.stdout, "skipped gh-1: "+filepath.Join(c.out, "gh-1.json")+
		" exists and holds github-issues other/repo#1, not github-issues o/r#1")
}

func TestAnIssueNoLongerListedIsWithdrawnFromTheQueue(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	home := filepath.Join(c.tmp, "state")
	c.markRun(home, "gh-3")
	c.factory(list(goodIssue(1), goodIssue(2), goodIssue(3)))
	c.put("gh-5.json", map[string]any{"id": "gh-5", "source": map[string]any{"adapter": "github-issues", "ref": "other/repo#5"}})
	c.put("gl-6.json", map[string]any{"id": "gl-6", "source": map[string]any{"adapter": "gitlab-issues", "ref": "o/r#6"}})
	c.put("hand-1.json", map[string]any{"id": "hand-1", "title": "by hand"})
	before := c.files()

	// A listing that fails withdraws nothing.
	c.forge.FailPage = 1
	c.intake(1, list(goodIssue(1)), "--label", "factory", "--home", home)
	equal(t, c.files(), before, "files after a failed listing")
	c.forge.FailPage = 0

	res := c.factory(list(goodIssue(1)), "--home", home)
	equal(t, c.files(), []string{"gh-1.json", "gh-3.json", "gh-5.json", "gl-6.json", "hand-1.json"}, "files")
	mustContain(t, strings.Join(res.lines(), "\n"), "withdrawn gh-2: "+filepath.Join(c.out, "gh-2.json"))
	mustContain(t, res.stdout, "has-run gh-3: no longer listed, left alone, a run exists in "+home)

	res = c.factory(nil)
	equal(t, c.files(), []string{"gh-5.json", "gl-6.json", "hand-1.json"}, "files after an empty listing")
	mustContain(t, res.stdout, "withdrawn gh-3")
}

func TestAFailedListingWritesNothingAndFails(t *testing.T) {
	t.Parallel()
	for _, status := range []int{403, 500, 502} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			t.Parallel()
			c := newGitHub(t)
			c.forge.Status = status
			res := c.intake(1, list(goodIssue(1)), "--label", "factory")
			mustContain(t, res.stderr, "returned "+strconv.Itoa(status))
			mustContain(t, res.stderr, "nothing written")
			equal(t, c.files(), []string(nil), "files")
			if _, err := os.Stat(c.out); !os.IsNotExist(err) {
				t.Errorf("the queue directory exists: %v", err)
			}
		})
	}
}

func TestAPageThatFailsMidwayDoesNotLeaveAPartialQueue(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	var items []map[string]any
	for n := 1; n <= 150; n++ {
		items = append(items, goodIssue(n))
	}
	c.forge.FailPage = 2
	c.intake(1, list(items...), "--label", "factory")
	equal(t, c.files(), []string(nil), "files")
	c.forge.FailPage = 0
	c.factory(list(items...))
	if got := len(c.files()); got != 150 {
		t.Errorf("%d files, want 150", got)
	}
}

func TestPullRequestsAndOtherLabelsAreNotTasks(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	c.ok(list(issue(1, goodBody, map[string]any{"pull_request": map[string]any{"url": "x"}}),
		issue(2, goodBody, map[string]any{"labels": []any{map[string]any{"name": "bug"}}}),
		goodIssue(3)), "--label", "Factory")
	equal(t, c.files(), []string{"gh-3.json"}, "files")
}

func TestItRefusesToRunWithoutATokenOrALabel(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	c.vars = map[string]string{}
	res := c.intake(2, list(goodIssue(1)), "--label", "factory")
	mustContain(t, res.stderr, "GITHUB_TOKEN is not set")
	c.vars = map[string]string{"GITHUB_TOKEN": "t"}
	res = c.intake(2, list(goodIssue(1)))
	mustContain(t, res.stderr, "without a label")
	equal(t, c.forge.Requests(), nil, "requests")
}

func TestRepoAndLabelDefaultFromTheProfile(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	config := filepath.Join(c.tmp, "project.json")
	write := func(adapter string) {
		profile := `{"version": 3, "intake": {"adapter": "` + adapter + `", "repo": "o/r", "label": "factory"}}`
		if err := os.WriteFile(config, []byte(profile), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("github-issues")
	c.ok(list(goodIssue(4)), "--repo-config", config)
	equal(t, c.files(), []string{"gh-4.json"}, "files")
	write("gitlab-issues")
	res := c.intake(2, list(goodIssue(4)), "--repo-config", config)
	mustContain(t, res.stderr, "does not name 'github-issues' as its intake adapter")
}

func TestTheProfileIsReadFromTheCommittedTrunk(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	c.git = fakeGit(map[string]string{"main": `{"version": 3, "intake": {"adapter": "github-issues", "repo": "o/r", "label": "factory"}}`})
	c.forge.Items = list(goodIssue(4))
	res := c.run("github-issues", "intake", "--out-dir", c.out, "--api-base", "http://forge.test", "--trunk-repo", "/product", "--trunk", "main")
	if res.code != 0 {
		t.Fatalf("exit %d: %s%s", res.code, res.stdout, res.stderr)
	}
	equal(t, c.files(), []string{"gh-4.json"}, "files")
	first := c.forge.Requests()[0]
	equal(t, []string{first.Path, first.Query["labels"]}, []string{"/repos/o/r/issues", "factory"}, "first request")
}

func TestAMissingBranchOrProfileIsNamed(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	c.git = fakeGit(map[string]string{"main": `{"intake": {"repo": "o/r", "label": "factory"}}`, "bare": ""})
	refused := func(args ...string) string {
		t.Helper()
		res := c.run("github-issues", append([]string{"intake", "--out-dir", c.out, "--api-base", "http://forge.test"}, args...)...)
		if res.code == 0 {
			t.Fatalf("exit 0: %s", res.stdout)
		}
		mustNotContain(t, res.stderr, "unrecognized arguments")
		if _, err := os.Stat(c.out); !os.IsNotExist(err) {
			t.Errorf("the queue directory exists")
		}
		return res.stderr
	}
	mustContain(t, refused("--trunk-repo", "/product", "--trunk", "no-such-branch"), "no-such-branch")
	stderr := refused("--trunk-repo", "/product", "--trunk", "bare")
	mustContain(t, stderr, "bare")
	mustContain(t, stderr, ".t12/project.json")
	mustContain(t, refused("--trunk", "main"), "--trunk-repo and --trunk go together")
}

func TestRepoConfigAndTrunkTogetherAreRefused(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	c.git = fakeGit(map[string]string{"main": `{"intake": {"repo": "o/r", "label": "factory"}}`})
	config := filepath.Join(c.tmp, "project.json")
	if err := os.WriteFile(config, []byte(`{"intake": {"repo": "o/r", "label": "factory"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	res := c.run("github-issues", "intake", "--out-dir", c.out, "--api-base", "http://forge.test",
		"--repo-config", config, "--trunk-repo", "/product", "--trunk", "main")
	if res.code == 0 {
		t.Fatalf("exit 0: %s", res.stdout)
	}
	mustContain(t, res.stderr, "--repo-config")
	mustContain(t, res.stderr, "--trunk")
	equal(t, c.forge.Requests(), nil, "requests")
}

func TestASourceURLThatIsNotAWebLinkIsLeftOut(t *testing.T) {
	t.Parallel()
	for _, link := range []any{"javascript:alert(1)", "https://x.test/a b", "https://x.test/\nCloses #1", "", nil, "ftp://x.test/1"} {
		c := newGitHub(t)
		c.factory(list(issue(1, goodBody, map[string]any{"html_url": link})))
		if _, has := c.task("gh-1.json")["source"].(map[string]any)["url"]; has {
			t.Errorf("html_url %v reached the task: %s", link, c.read("gh-1.json"))
		}
	}
}

func TestAFileWhoseIDIsNotItsNameIsNotWithdrawn(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	c.put("gh-7.json", map[string]any{"id": "gh-8", "source": map[string]any{"adapter": "github-issues", "ref": "o/r#7"}})
	c.put("gh-9.json", map[string]any{"id": "gh-9", "source": map[string]any{"adapter": "github-issues", "ref": "o/r#9"}})
	res := c.factory(nil)
	equal(t, c.files(), []string{"gh-7.json"}, "files")
	mustContain(t, res.stdout, "withdrawn gh-9")
}

func TestAFileThatIsNotATaskObjectIsNeverWithdrawn(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	for name, text := range map[string]string{
		"list.json": `[1]`, "broken.json": `{"id": "broken"`, "string-source.json": `{"id": "string-source", "source": "o/r#1"}`,
		"trailing.json": `{"id": "trailing", "source": {"adapter": "github-issues", "ref": "o/r#5"}} x`, "empty.json": ``,
		"note.txt": `{"id": "note", "source": {"adapter": "github-issues", "ref": "o/r#6"}}`,
	} {
		if err := os.MkdirAll(c.out, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(c.out, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before := c.files()
	res := c.factory(nil)
	equal(t, c.files(), before, "files")
	equal(t, res.lines(), []string(nil), "stdout")
}
