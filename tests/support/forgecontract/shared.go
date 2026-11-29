package forgecontract

import (
	"regexp"
	"strings"

	"github.com/huyle-gradion/turbo-12f/tests/support/forgefake"
)

// Forge describes one forge to the shared cases.
type Forge struct {
	Name, Adapter, Command, TokenEnv string
	// URLEnv or URLFlag carries the API base (one of them); URLSuffix is appended to it.
	URLEnv, URLFlag, URLSuffix string
	// TargetFlag is the explicit repo or project flag; TaskField the run record's field for it.
	TargetFlag, TaskField, TaskTarget string
	// BodyKey is the key of the change request body in the create payload.
	BodyKey string
	// RefPrefix is the prefix of every ref the fake answers with.
	RefPrefix string
	// SameHead is the head the forge shows for the candidate (Bitbucket abbreviates it).
	SameHead string
	New      func(forgefake.Scenario) forgefake.Fake
	// Specific are the cases only this forge has.
	Specific []Case
}

// Forges are GitHub, GitLab and Bitbucket.
var Forges = []Forge{githubForge, gitlabForge, bitbucketForge}

var (
	inertKeywords = regexp.MustCompile(`(?i)\b(close[sd]?|fix(e[sd])?)\b`)
	keywords      = regexp.MustCompile(`(?i)\b(close[sd]?|fix(e[sd])?|resolve[sd]?)\b`)
	fenceOpening  = regexp.MustCompile("(?m)^(`{3,})text$")
	issueNumber   = regexp.MustCompile(`#\d+`)
)

// existing is a change request on the forge with the head the forge shows for the candidate.
func (c *Ctx) existing(number int) *forgefake.Existing {
	return &forgefake.Existing{Number: number, Head: c.F.SameHead}
}

var shared = []Case{
	{Name: "create_confirmed_after_readback", Program: true, Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{})
		c.Outcome(report, "confirmed")
		c.Equal("head", report["head"], forgefake.Candidate)
		c.Equal("ref", report["ref"], c.F.RefPrefix+"/7")
		c.Equal("created", len(c.Posts()), 1)
		requests := c.Fake.Requests()
		c.Equal("last request", requests[len(requests)-1].Method, "GET")
	}},
	{Name: "existing_same_head_confirmed_without_create", Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{Existing: c.existing(3)})
		c.Outcome(report, "confirmed")
		c.Equal("ref", report["ref"], c.F.RefPrefix+"/3")
		c.NoPosts()
	}},
	{Name: "existing_other_head_rejected", Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{
			Existing: &forgefake.Existing{Number: 3, Head: forgefake.OtherHead}})
		c.Outcome(report, "rejected")
		c.Detail(report, forgefake.OtherHead[:12])
		c.NoPosts()
	}},
	{Name: "branch_not_pushed_rejected", Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{BranchMissing: true})
		c.Outcome(report, "rejected")
		c.Detail(report, "not on the remote")
		c.NoPosts()
	}},
	{Name: "branch_404_on_an_unreadable_project_is_uncertain", Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{BranchMissing: true, ProjectMissing: true})
		c.Outcome(report, "uncertain")
		c.NoPosts()
	}},
	{Name: "a_pr_to_another_target_does_not_shadow_delivery_to_base", Run: func(c *Ctx) {
		existing := c.existing(3)
		existing.Target = "release"
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{Existing: existing})
		c.Outcome(report, "confirmed")
		c.Equal("created", len(c.Posts()), 1)
	}},
	{Name: "existing_same_head_on_another_target_rejected", Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{Existing: c.existing(3), Target: "release"})
		c.Outcome(report, "rejected")
		c.Detail(report, "release")
		c.NoPosts()
	}},
	{Name: "issue_text_in_the_body_and_title_is_inert", Run: func(c *Ctx) {
		home := c.Home(map[string]any{"title": "Fixes #41",
			"acceptance_criteria": []any{"closes GH-2", "<!-- the rest is hidden"}})
		c.Forge(home, forgefake.Scenario{})
		payload := c.Posts()[0].Payload
		body, _ := payload[c.F.BodyKey].(string)
		if inertKeywords.MatchString(body) {
			c.T.Errorf("the body holds a closing keyword:\n%s", body)
		}
		c.Equal("title", payload["title"], "F\u2060ixes #\u206041")
		m := fenceOpening.FindStringSubmatch(body)
		if m == nil {
			c.T.Fatalf("the body has no fenced block:\n%s", body)
		}
		inside, _, _ := strings.Cut(strings.SplitN(body, m[1]+"text", 2)[1], m[1])
		if !strings.Contains(inside, "<!-- the rest is hidden") {
			c.T.Errorf("the hidden-comment text is not inside the fence:\n%s", body)
		}
	}},
	{Name: "create_forbidden_denied", Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{CreateStatus: 403})
		c.Outcome(report, "denied")
	}},
	{Name: "create_definite_4xx_rejected", Program: true, Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{CreateStatus: 409})
		c.Outcome(report, "rejected")
	}},
	{Name: "create_server_error_uncertain", Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{CreateStatus: 503})
		c.Outcome(report, "uncertain")
	}},
	{Name: "list_forbidden_is_uncertain_not_denied", Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{ListStatus: 403})
		c.Outcome(report, "uncertain")
		c.NoPosts()
	}},
	{Name: "list_unauthorized_is_uncertain_not_rejected", Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{ListStatus: 401})
		c.Outcome(report, "uncertain")
	}},
	{Name: "readback_server_error_uncertain", Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{ReadbackStatus: 500})
		c.Outcome(report, "uncertain")
		c.Equal("created", len(c.Posts()), 1)
	}},
	{Name: "readback_other_head_uncertain", Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{ReadbackHead: forgefake.OtherHead})
		c.Outcome(report, "uncertain")
	}},
	{Name: "create_timeout_uncertain", Program: true, Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{CreateDelay: Hang}, "--timeout", "1")
		c.Outcome(report, "uncertain")
		c.Detail(report, "transport:")
	}},
	{Name: "missing_token_exits_nonzero_without_report", Program: true, Run: func(c *Ctx) {
		c.NoToken = true
		res, out := c.Run(c.Home(nil), forgefake.Scenario{})
		c.Equal("exit code", res.Code, 2)
		if !strings.Contains(res.Stderr, c.F.TokenEnv+" is not set") {
			c.T.Errorf("stderr %q does not name %s", res.Stderr, c.F.TokenEnv)
		}
		c.NoReport(out)
		c.Equal("requests", len(c.Fake.Requests()), 0)
	}},
	{Name: "no_target_exits_nonzero_without_report", Program: true, Run: func(c *Ctx) {
		res, out := c.Run(MakeHome(c.T, c.T.TempDir()), forgefake.Scenario{})
		c.Equal("exit code", res.Code, 2)
		c.NoReport(out)
		c.Equal("requests", len(c.Fake.Requests()), 0)
	}},
	{Name: "explicit_flag_overrides_task_field", Program: true, Run: func(c *Ctx) {
		home := c.Home(map[string]any{c.F.TaskField: "wrong/place"})
		report, _ := c.Forge(home, forgefake.Scenario{}, "--"+c.F.TargetFlag, c.F.TaskTarget)
		c.Outcome(report, "confirmed")
	}},

	// Not in the Python tests: contracts the Go adapters pin.
	{Name: "stdout_names_the_outcome_the_ref_and_the_report", Program: true, Run: func(c *Ctx) {
		res, out := c.Run(c.Home(nil), forgefake.Scenario{})
		c.Equal("exit code", res.Code, 0)
		c.Equal("stdout", res.Stdout, c.F.Adapter+" confirmed ref="+c.F.RefPrefix+"/7\nreport: "+out+"\n")
	}},
	{Name: "no_ref_in_the_stdout_line_when_the_outcome_has_none", Program: true, Run: func(c *Ctx) {
		res, out := c.Run(c.Home(nil), forgefake.Scenario{BranchMissing: true})
		c.Equal("exit code", res.Code, 0)
		if !strings.HasPrefix(res.Stdout, c.F.Adapter+" rejected\nreport: "+out) {
			c.T.Errorf("stdout %q", res.Stdout)
		}
	}},
	{Name: "report_has_the_documented_fields", Program: true, Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{})
		for _, key := range []string{"adapter", "checked_at", "detail", "head", "outcome", "ref", "task_id"} {
			if _, ok := report[key]; !ok {
				c.T.Errorf("report has no %q: %v", key, report)
			}
		}
		if len(report) != 7 {
			c.T.Errorf("report has other fields: %v", report)
		}
		c.Equal("adapter", report["adapter"], c.F.Adapter)
		c.Equal("task_id", report["task_id"], "demo-1")
	}},
	{Name: "every_request_carries_the_bearer_token", Run: func(c *Ctx) {
		c.Forge(c.Home(nil), forgefake.Scenario{})
		for _, r := range c.Fake.Requests() {
			if r.Auth != "Bearer fake-token" {
				c.T.Errorf("%s %s sent Authorization %q", r.Method, r.Path, r.Auth)
			}
		}
	}},
	{Name: "no_run_record_exits_1_without_report", Program: true, Run: func(c *Ctx) {
		res, out := c.Run(c.EmptyHome(), forgefake.Scenario{})
		c.Equal("exit code", res.Code, 1)
		if !strings.Contains(res.Stderr, "no run record for demo-1") {
			c.T.Errorf("stderr %q", res.Stderr)
		}
		c.NoReport(out)
		c.Equal("requests", len(c.Fake.Requests()), 0)
	}},
	{Name: "no_staged_candidate_exits_1_without_report", Program: true, Run: func(c *Ctx) {
		res, out := c.Run(c.Home(map[string]any{"candidate": nil}), forgefake.Scenario{})
		c.Equal("exit code", res.Code, 1)
		if !strings.Contains(res.Stderr, "run has no staged candidate") {
			c.T.Errorf("stderr %q", res.Stderr)
		}
		c.NoReport(out)
		c.Equal("requests", len(c.Fake.Requests()), 0)
	}},
	{Name: "usage_errors_exit_2", Program: true, Run: func(c *Ctx) {
		home := c.Home(nil)
		c.Start(forgefake.Scenario{})
		c.started = false
		env := map[string]string{c.F.TokenEnv: "fake-token"}
		base := []string{c.F.Command, "--home", home.Dir, "--task-id", "demo-1"}
		for name, args := range map[string][]string{
			"no arguments":         nil,
			"unknown command":      {"bogus", "--home", home.Dir},
			"no --out":             base,
			"no --home":            {c.F.Command, "--task-id", "demo-1", "--out", c.Dir + "/r.json"},
			"timeout not a number": append(append([]string(nil), base...), "--out", c.Dir+"/r.json", "--timeout", "soon"),
			"stray argument":       append(append([]string(nil), base...), "--out", c.Dir+"/r.json", "extra"),
			"unknown flag":         append(append([]string(nil), base...), "--out", c.Dir+"/r.json", "--merge"),
		} {
			if res := c.H.Run(c.T, c.F.Adapter, args, withDB(env, home), home); res.Code != 2 {
				c.T.Errorf("%s: exit %d, want 2 (stderr %q)", name, res.Code, res.Stderr)
			}
		}
		c.Equal("requests", len(c.Fake.Requests()), 0)
	}},
	{Name: "branch_read_server_error_is_uncertain_and_creates_nothing", Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{BranchStatus: 500})
		c.Outcome(report, "uncertain")
		c.Detail(report, "could not check remote branch", "read returned 500")
		c.NoPosts()
	}},
	{Name: "a_list_that_is_not_a_list_is_uncertain_and_creates_nothing", Run: func(c *Ctx) {
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{ListGarbage: true})
		c.Outcome(report, "uncertain")
		c.Detail(report, "could not list", "read returned 200")
		c.NoPosts()
	}},
	{Name: "an_explicit_title_and_body_are_used_as_given", Run: func(c *Ctx) {
		home := c.Home(nil)
		c.Forge(home, forgefake.Scenario{}, "--title", "Fixes #1 mine", "--body", "Closes #2 mine")
		payload := c.Posts()[0].Payload
		c.Equal("title", payload["title"], "Fixes #1 mine")
		c.Equal("body", payload[c.F.BodyKey], "Closes #2 mine")
		c.Forge(home, forgefake.Scenario{}, "--body", "")
		payload = c.Posts()[0].Payload
		c.Equal("an empty body", payload[c.F.BodyKey], "")
		c.Equal("title", payload["title"], "Add greet()")
	}},
	{Name: "a_trailing_slash_on_the_api_base_is_trimmed", Run: func(c *Ctx) {
		c.Slash = true
		report, _ := c.Forge(c.Home(nil), forgefake.Scenario{})
		c.Outcome(report, "confirmed")
	}},
}
