package forgecontract

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/huyle-gradion/turbo-12f/tests/support/forgefake"
)

// listRequest is the request that listed the change requests; suffix is the collection.
func (c *Ctx) listRequest(suffix string) (forgefake.Request, url.Values) {
	c.T.Helper()
	for _, r := range c.Fake.Requests() {
		if r.Method == "GET" && strings.HasSuffix(r.Path, suffix) {
			q, err := url.ParseQuery(r.Query)
			if err != nil {
				c.T.Fatal(err)
			}
			return r, q
		}
	}
	c.T.Fatalf("no request listed %s: %v", suffix, c.Fake.Requests())
	return forgefake.Request{}, nil
}

// resolve runs the adapter for a run that names no target, whose origin remote is
// origin(apiBase). The fake is already started, so origin can name its host.
func resolve(c *Ctx, origin func(apiBase string) string) (Result, string) {
	c.T.Helper()
	apiBase := c.Start(forgefake.Scenario{})
	home := MakeHome(c.T, c.T.TempDir())
	c.H.SetOrigin(c.T, Project(home), origin(apiBase))
	return c.Run(home, forgefake.Scenario{})
}

// resolvesTo runs resolve and fails unless the adapter found the fake's target and confirmed.
func resolvesTo(c *Ctx, origin func(apiBase string) string) {
	c.T.Helper()
	res, out := resolve(c, origin)
	if res.Code != 0 {
		c.T.Fatalf("exit %d: %s", res.Code, res.Stderr)
	}
	c.Outcome(ReadReport(c.T, out), "confirmed")
}

// resolvesToNothing fails unless the adapter could not name a target: exit 2, no report, no request.
func resolvesToNothing(c *Ctx, origin func(apiBase string) string) {
	c.T.Helper()
	res, out := resolve(c, origin)
	c.Equal("exit code", res.Code, 2)
	c.NoReport(out)
	c.Equal("requests", len(c.Fake.Requests()), 0)
}

func fixed(origin string) func(string) string { return func(string) string { return origin } }

func hostOf(apiBase string) string {
	u, err := url.Parse(apiBase)
	if err != nil {
		panic(err)
	}
	return u.Hostname()
}

var githubForge = Forge{
	Name: "GitHub", Adapter: "github", Command: "create-pr", TokenEnv: "GITHUB_TOKEN",
	URLFlag: "--api-base", TargetFlag: "repo", TaskField: "github_repo", TaskTarget: "o/r",
	BodyKey: "body", RefPrefix: forgefake.GitHubURL, SameHead: forgefake.Candidate,
	New: forgefake.GitHub,
	Specific: []Case{
		{Name: "pr_body_closes_a_same_repo_issue_and_links_its_source", Run: func(c *Ctx) {
			link := "https://github.example/o/r/issues/12"
			body := githubBody(c, map[string]any{"adapter": "github-issues", "ref": "o/r#12", "url": link})
			if !strings.Contains(body, "\nCloses #12\n") {
				c.T.Errorf("no closing line in\n%s", body)
			}
			if !strings.Contains(body, "\nSource: "+link+"\n") {
				c.T.Errorf("no source line in\n%s", body)
			}
		}},
		{Name: "pr_body_only_links_an_issue_from_elsewhere", Run: func(c *Ctx) {
			link := "https://gitlab.example/g/p/-/issues/3"
			for _, source := range []map[string]any{
				{"adapter": "gitlab-issues", "ref": "g/p#3", "url": link},
				{"adapter": "github-issues", "ref": "other/repo#3", "url": link},
			} {
				body := githubBody(c, source)
				if strings.Contains(body, "Closes") {
					c.T.Errorf("%v: the body closes the issue:\n%s", source, body)
				}
				if !strings.Contains(body, "Source: "+link) {
					c.T.Errorf("%v: no source line in\n%s", source, body)
				}
			}
		}},
		{Name: "pr_body_without_a_source_is_unchanged", Run: func(c *Ctx) {
			c.Forge(c.Home(nil), forgefake.Scenario{})
			if body, _ := c.Posts()[0].Payload["body"].(string); strings.Contains(body, "Source:") {
				c.T.Errorf("the body names a source:\n%s", body)
			}
		}},
		{Name: "task_text_in_the_pr_cannot_close_issues_or_hide_the_body", Run: func(c *Ctx) {
			link := "https://github.example/o/r/issues/12"
			home := MakeHome(c.T, c.T.TempDir(), map[string]any{
				"github_repo": "o/r", "title": "Fixes #41",
				"acceptance_criteria": []any{"closes #42", "fixes owner/other#7", "<!-- the rest is hidden",
					"a ```` run cannot end the block"},
				"source": map[string]any{"adapter": "github-issues", "ref": "o/r#12", "url": link}})
			write(c.T, home+"/evidence/demo-1/manifest.txt",
				"turbo-12f manifest — task demo-1: Fixes #41\n  - <!-- hide\n")
			c.Forge(home, forgefake.Scenario{})
			sent := c.Posts()[0].Payload
			body, _ := sent["body"].(string)
			if got := issueNumber.FindAllString(body, -1); len(got) != 1 || got[0] != "#12" {
				c.T.Errorf("issue references in the body: %v", got)
			}
			for _, want := range []string{"c\u2060loses #\u206042", "f\u2060ixes owner/other#\u20607",
				"a ```` run cannot end the block"} {
				if !strings.Contains(body, want) {
					c.T.Errorf("the body lacks %q:\n%s", want, body)
				}
			}
			withoutOurs := strings.ReplaceAll(body, "Closes #12", "")
			if keyword := keywords.FindString(withoutOurs); keyword != "" {
				c.T.Errorf("a closing keyword %q is left in the body:\n%s", keyword, body)
			}
			visible := OutsideFences(body)
			var closes, source bool
			for _, line := range visible {
				closes = closes || line == "Closes #12"
				source = source || line == "Source: "+link
				for _, text := range []string{"Fixes", "closes", "<!--", "````"} {
					if strings.Contains(line, text) {
						c.T.Errorf("the visible line %q holds %q", line, text)
					}
				}
			}
			if !closes || !source {
				c.T.Errorf("the factory's own lines are not visible: %q", visible)
			}
			c.Equal("title", sent["title"], "F\u2060ixes #\u206041")
		}},
		{Name: "an_explicit_body_is_used_as_given", Run: func(c *Ctx) {
			source := map[string]any{"adapter": "github-issues", "ref": "o/r#12"}
			c.Equal("body", githubBody(c, source, "--body", "mine"), "mine")
		}},

		// Not in the Python tests.
		{Name: "the_list_asks_for_open_pull_requests_from_the_branch_to_the_base", Run: func(c *Ctx) {
			c.Forge(c.Home(nil), forgefake.Scenario{})
			_, q := c.listRequest("/pulls")
			c.Equal("state", q.Get("state"), "open")
			c.Equal("head", q.Get("head"), "o:factory/demo-1")
			c.Equal("base", q.Get("base"), "main")
		}},
		{Name: "create_posts_branches_title_and_body", Run: func(c *Ctx) {
			c.Forge(c.Home(nil), forgefake.Scenario{})
			payload := c.Posts()[0].Payload
			c.Equal("head", payload["head"], "factory/demo-1")
			c.Equal("base", payload["base"], "main")
			c.Equal("title", payload["title"], "Add greet()")
			if body, _ := payload["body"].(string); !strings.Contains(body, forgefake.Candidate) {
				c.T.Errorf("the body does not name the candidate:\n%s", body)
			}
		}},
		{Name: "the_origin_remote_names_the_repo_in_every_github_form", Program: true, Run: func(c *Ctx) {
			for _, row := range []struct{ origin, want string }{
				{"git@github.com:o/r.git", "o/r"},
				{"git@github.com:o/r", "o/r"},
				{"https://github.com/o/r", "o/r"},
				{"https://github.com/o/r.git", "o/r"},
				{"https://github.com/my-org/my.repo.git", "my-org/my.repo"},
				{"https://github.com/o/r/pull/3", ""},
				{"git@gitlab.com:o/r.git", ""},
				{"http://github.com/o/r", ""},
				{"ssh://git@github.com/o/r.git", ""},
				{"https://github.com.evil.example/o/r", ""},
				{"", ""},
			} {
				if row.want == "" {
					resolvesToNothing(c, fixed(row.origin))
					continue
				}
				if res, _ := resolve(c, fixed(row.origin)); res.Code != 0 {
					c.T.Errorf("%s: exit %d: %s", row.origin, res.Code, res.Stderr)
					continue
				}
				if got := c.Fake.Requests()[0].Path; got != "/repos/"+row.want+"/branches/factory/demo-1" {
					c.T.Errorf("%s: the first request was %s", row.origin, got)
				}
			}
		}},
		{Name: "the_task_field_comes_before_the_origin_remote", Program: true, Run: func(c *Ctx) {
			c.Start(forgefake.Scenario{})
			home := c.Home(nil)
			c.H.SetOrigin(c.T, Project(home), "https://github.com/other/thing.git")
			report, _ := c.Forge(home, forgefake.Scenario{})
			c.Outcome(report, "confirmed")
		}},
	},
}

func githubBody(c *Ctx, source map[string]any, extra ...string) string {
	c.T.Helper()
	home := MakeHome(c.T, c.T.TempDir(), map[string]any{"github_repo": "o/r", "source": source})
	c.Forge(home, forgefake.Scenario{}, extra...)
	body, _ := c.Posts()[0].Payload["body"].(string)
	return body
}

var gitlabForge = Forge{
	Name: "GitLab", Adapter: "gitlab", Command: "create-mr", TokenEnv: "GITLAB_TOKEN",
	URLEnv: "GITLAB_URL", TargetFlag: "project", TaskField: "gitlab_project", TaskTarget: "g/sub/n",
	BodyKey: "description", RefPrefix: forgefake.GitLabURL, SameHead: forgefake.Candidate,
	New: forgefake.GitLab,
	Specific: []Case{
		{Name: "create_posts_branches_and_title", Run: func(c *Ctx) {
			c.Forge(c.Home(nil), forgefake.Scenario{})
			payload := c.Posts()[0].Payload
			c.Equal("source_branch", payload["source_branch"], "factory/demo-1")
			c.Equal("target_branch", payload["target_branch"], "main")
			c.Equal("title", payload["title"], "Add greet()")
			if body, _ := payload["description"].(string); !strings.Contains(body, forgefake.Candidate) {
				c.T.Errorf("the description does not name the candidate:\n%s", body)
			}
		}},
		{Name: "origin_remote_on_gitlab_host_names_the_project", Program: true, Run: func(c *Ctx) {
			resolvesTo(c, func(apiBase string) string { return apiBase + "/g/sub/n.git" })
		}},

		// Not in the Python tests.
		{Name: "the_origin_remote_names_the_project_only_on_the_gitlab_host", Program: true, Run: func(c *Ctx) {
			resolvesTo(c, func(apiBase string) string { return "git@" + hostOf(apiBase) + ":g/sub/n.git" })
			resolvesTo(c, func(apiBase string) string {
				host := hostOf(apiBase)
				return strings.Replace(apiBase, host, strings.ToUpper(host), 1) + "/g/sub/n"
			})
			resolvesToNothing(c, fixed("https://other.example/g/sub/n.git"))
			resolvesToNothing(c, fixed("git@github.com:g/sub/n.git"))
			resolvesToNothing(c, fixed(""))
		}},
		{Name: "the_task_field_comes_before_the_origin_remote", Program: true, Run: func(c *Ctx) {
			c.Start(forgefake.Scenario{})
			home := c.Home(nil)
			c.H.SetOrigin(c.T, Project(home), "https://other.example/not/this.git")
			report, _ := c.Forge(home, forgefake.Scenario{})
			c.Outcome(report, "confirmed")
		}},
		{Name: "the_list_asks_for_open_merge_requests_from_the_branch_to_the_base", Run: func(c *Ctx) {
			c.Forge(c.Home(nil), forgefake.Scenario{})
			_, q := c.listRequest("/merge_requests")
			c.Equal("state", q.Get("state"), "opened")
			c.Equal("source_branch", q.Get("source_branch"), "factory/demo-1")
			c.Equal("target_branch", q.Get("target_branch"), "main")
		}},
	},
}

var bitbucketForge = Forge{
	Name: "Bitbucket", Adapter: "bitbucket", Command: "create-pr", TokenEnv: "BITBUCKET_TOKEN",
	URLEnv: "BITBUCKET_URL", URLSuffix: "/2.0", TargetFlag: "repo", TaskField: "bitbucket_repo",
	TaskTarget: "ws/slug", BodyKey: "description", RefPrefix: forgefake.BitbucketURL,
	SameHead: forgefake.Candidate[:12],
	New:      forgefake.Bitbucket,
	Specific: []Case{
		{Name: "existing_full_hash_also_confirmed", Run: func(c *Ctx) {
			report, _ := c.Forge(c.Home(nil), forgefake.Scenario{
				Existing: &forgefake.Existing{Number: 3, Head: forgefake.Candidate}})
			c.Outcome(report, "confirmed")
		}},
		{Name: "short_hash_prefix_of_other_commit_rejected", Run: func(c *Ctx) {
			report, _ := c.Forge(c.Home(nil), forgefake.Scenario{
				Existing: &forgefake.Existing{Number: 3, Head: forgefake.OtherHead[:12]}})
			c.Outcome(report, "rejected")
		}},
		{Name: "branch_tip_sharing_the_short_prefix_rejected", Run: func(c *Ctx) {
			tip := forgefake.Candidate[:12] + strings.Repeat("f", 28)
			report, _ := c.Forge(c.Home(nil), forgefake.Scenario{Existing: c.existing(3), BranchTip: tip})
			c.Outcome(report, "rejected")
			c.NoPosts()
		}},
		{Name: "hash_shorter_than_twelve_is_uncertain_not_confirmed", Run: func(c *Ctx) {
			report, _ := c.Forge(c.Home(nil), forgefake.Scenario{
				Existing: &forgefake.Existing{Number: 3, Head: forgefake.Candidate[:8]}})
			c.Outcome(report, "uncertain")
			c.NoPosts()
		}},
		{Name: "create_posts_branches_and_title", Run: func(c *Ctx) {
			c.Forge(c.Home(nil), forgefake.Scenario{})
			payload := c.Posts()[0].Payload
			c.Equal("source", mustJSON(c, payload["source"]), `{"branch":{"name":"factory/demo-1"}}`)
			c.Equal("destination", mustJSON(c, payload["destination"]), `{"branch":{"name":"main"}}`)
			c.Equal("title", payload["title"], "Add greet()")
		}},
		{Name: "origin_remote_on_bitbucket_org_names_the_repo", Program: true, Run: func(c *Ctx) {
			resolvesTo(c, fixed("git@bitbucket.org:ws/slug.git"))
		}},

		// Not in the Python tests.
		{Name: "the_origin_remote_names_the_repo_only_on_bitbucket_org_with_two_parts", Program: true, Run: func(c *Ctx) {
			resolvesTo(c, fixed("https://bitbucket.org/ws/slug.git"))
			resolvesTo(c, fixed("https://bitbucket.org/ws/slug"))
			resolvesTo(c, fixed("https://user@bitbucket.org/ws/slug.git"))
			resolvesToNothing(c, fixed("https://bitbucket.org/ws/slug/extra"))
			resolvesToNothing(c, fixed("https://bitbucket.org/slug"))
			resolvesToNothing(c, fixed("git@github.com:ws/slug.git"))
			resolvesToNothing(c, fixed("https://bitbucket.example/ws/slug.git"))
			resolvesToNothing(c, fixed(""))
		}},
		{Name: "the_task_field_comes_before_the_origin_remote", Program: true, Run: func(c *Ctx) {
			c.Start(forgefake.Scenario{})
			home := c.Home(nil)
			c.H.SetOrigin(c.T, Project(home), "git@bitbucket.org:other/thing.git")
			report, _ := c.Forge(home, forgefake.Scenario{})
			c.Outcome(report, "confirmed")
		}},
		{Name: "a_hash_is_compared_from_twelve_characters_as_a_prefix_ignoring_case", Run: func(c *Ctx) {
			upper := strings.ToUpper(forgefake.Candidate)
			for _, row := range []struct{ head, outcome string }{
				{forgefake.Candidate[:12], "confirmed"},
				{upper[:12], "confirmed"},
				{upper, "confirmed"},
				{forgefake.Candidate[:11], "uncertain"},
				{"", "uncertain"},
				{forgefake.Candidate[:12-1] + "b", "rejected"},
				{forgefake.Candidate[:20] + "b", "rejected"},
			} {
				report, _ := c.Forge(c.Home(nil), forgefake.Scenario{
					Existing: &forgefake.Existing{Number: 3, Head: row.head}})
				if report["outcome"] != row.outcome {
					c.T.Errorf("head %q: %v (%v), want %s", row.head, report["outcome"], report["detail"], row.outcome)
				}
				c.NoPosts()
			}
		}},
		{Name: "a_missing_head_is_named_missing_and_a_short_one_is_named", Run: func(c *Ctx) {
			report, _ := c.Forge(c.Home(nil), forgefake.Scenario{
				Existing: &forgefake.Existing{Number: 3, Head: ""}})
			c.Detail(report, "head hash 'missing' is too short to compare with the reviewed head "+forgefake.Candidate[:12])
			report, _ = c.Forge(c.Home(nil), forgefake.Scenario{
				Existing: &forgefake.Existing{Number: 3, Head: forgefake.Candidate[:8]}})
			c.Detail(report, "head hash '"+forgefake.Candidate[:8]+"' is too short")
		}},
		{Name: "a_short_hash_after_create_is_uncertain", Run: func(c *Ctx) {
			report, _ := c.Forge(c.Home(nil), forgefake.Scenario{ReadbackHead: forgefake.Candidate[:8]})
			c.Outcome(report, "uncertain")
			c.Detail(report, "PR #7 head is "+forgefake.Candidate[:8]+", not the reviewed head "+forgefake.Candidate[:12])
			c.Equal("created", len(c.Posts()), 1)
		}},
		{Name: "the_branch_tip_is_compared_in_full_before_anything_is_listed", Run: func(c *Ctx) {
			report, _ := c.Forge(c.Home(nil), forgefake.Scenario{BranchTip: forgefake.OtherHead})
			c.Outcome(report, "rejected")
			c.Detail(report, "branch 'factory/demo-1' is at "+forgefake.OtherHead[:12]+
				", not the reviewed head "+forgefake.Candidate[:12]+"; push the reviewed head")
			if len(c.Fake.Requests()) != 1 {
				c.T.Errorf("the adapter asked for more than the branch: %v", c.Fake.Requests())
			}
			report, _ = c.Forge(c.Home(nil), forgefake.Scenario{BranchTip: strings.ToUpper(forgefake.Candidate)})
			c.Outcome(report, "confirmed")
		}},
		{Name: "a_branch_tip_that_is_not_a_full_hash_is_uncertain", Run: func(c *Ctx) {
			for _, tip := range []string{forgefake.Candidate[:12], forgefake.Candidate + "a"} {
				report, _ := c.Forge(c.Home(nil), forgefake.Scenario{BranchTip: tip})
				c.Outcome(report, "uncertain")
				c.Detail(report, "could not read the full head of branch 'factory/demo-1'")
				c.NoPosts()
			}
		}},
		{Name: "the_list_asks_for_open_pull_requests_from_the_branch_to_the_base", Run: func(c *Ctx) {
			c.Forge(c.Home(nil), forgefake.Scenario{})
			_, q := c.listRequest("/pullrequests")
			c.Equal("state", q.Get("state"), "OPEN")
			c.Equal("q", q.Get("q"), `source.branch.name="factory/demo-1" AND destination.branch.name="main"`)
		}},
	},
}

// mustJSON is v as compact JSON, keys sorted.
func mustJSON(c *Ctx, v any) string {
	c.T.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		c.T.Fatal(err)
	}
	return string(data)
}
