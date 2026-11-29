package forgecontract

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/tests/support/forgefake"
)

// asanaForge is the Asana adapter in the shape the cases above share; it has no
// create-request flow, so its cases are the list below, not the forge table.
var asanaForge = Forge{
	Name: "Asana", Adapter: "asana", Command: "complete", TokenEnv: "ASANA_TOKEN",
	URLFlag: "--api-base", TargetFlag: "task", TaskField: "asana_task_gid", TaskTarget: "123",
	RefPrefix: "https://asana.example/123",
}

// RunAsana runs the Asana cases as parallel subtests: Asana/case_name.
func RunAsana(t *testing.T, newHarness NewHarness, programOnly bool) {
	t.Helper()
	t.Run("Asana", func(t *testing.T) {
		for _, c := range asanaCases {
			if programOnly && !c.Program {
				continue
			}
			t.Run(c.Name, func(t *testing.T) {
				t.Parallel()
				c.Run(&Ctx{T: t, H: newHarness(t), F: asanaForge, Dir: t.TempDir()})
			})
		}
	})
}

// complete runs the adapter against a fake Asana in the scenario. The task GID is passed
// with --task 123 unless viaFlag is false.
func (c *Ctx) complete(home record.Home, s forgefake.AsanaScenario, viaFlag bool, extra ...string) (Result, string) {
	c.T.Helper()
	c.start(forgefake.Asana(s))
	if viaFlag {
		extra = append([]string{"--task", "123"}, extra...)
	}
	return c.Run(home, forgefake.Scenario{}, extra...)
}

// completed is complete for a case that expects a report.
func (c *Ctx) completed(home record.Home, s forgefake.AsanaScenario, extra ...string) map[string]any {
	c.T.Helper()
	res, out := c.complete(home, s, true, extra...)
	if res.Code != 0 {
		c.T.Fatalf("exit %d, stderr: %s", res.Code, res.Stderr)
	}
	return ReadReport(c.T, out)
}

func (c *Ctx) mutations() []string {
	var calls []string
	for _, r := range c.Fake.Requests() {
		if r.Method != "GET" {
			calls = append(calls, r.Method+" "+r.Path)
		}
	}
	return calls
}

func (c *Ctx) noMutation() {
	c.T.Helper()
	if calls := c.mutations(); len(calls) != 0 {
		c.T.Errorf("the adapter changed the task: %v", calls)
	}
}

// commentText is the text of the comment the adapter posted.
func (c *Ctx) commentText() string {
	c.T.Helper()
	for _, r := range c.Fake.Requests() {
		if r.Method == "POST" {
			data, _ := r.Payload["data"].(map[string]any)
			text, _ := data["text"].(string)
			return text
		}
	}
	c.T.Fatal("the adapter posted no comment")
	return ""
}

var asanaCases = []Case{
	{Name: "complete_confirmed", Program: true, Run: func(c *Ctx) {
		report := c.completed(c.Home(nil), forgefake.AsanaScenario{})
		c.Outcome(report, "confirmed")
		c.Equal("ref", report["ref"], "https://asana.example/123")
		c.Equal("head", report["head"], forgefake.Candidate)
		c.Equal("changes", strings.Join(c.mutations(), ", "), "POST /tasks/123/stories, PUT /tasks/123")
		var calls []string
		for _, r := range c.Fake.Requests() {
			calls = append(calls, r.Method)
		}
		c.Equal("order", strings.Join(calls, " "), "GET POST PUT GET")
	}},
	{Name: "already_complete_confirmed_without_mutation", Run: func(c *Ctx) {
		report := c.completed(c.Home(nil), forgefake.AsanaScenario{Completed: true})
		c.Outcome(report, "confirmed")
		c.Detail(report, "already complete")
		c.noMutation()
	}},
	{Name: "complete_forbidden_denied", Run: func(c *Ctx) {
		report := c.completed(c.Home(nil), forgefake.AsanaScenario{CompleteStatus: 403})
		c.Outcome(report, "denied")
		c.Detail(report, "could not complete Asana task")
	}},
	{Name: "read_server_error_uncertain", Run: func(c *Ctx) {
		report := c.completed(c.Home(nil), forgefake.AsanaScenario{ReadStatus: 500})
		c.Outcome(report, "uncertain")
		c.Detail(report, "could not read Asana task: read returned 500")
		c.noMutation()
	}},
	{Name: "task_missing_rejected", Run: func(c *Ctx) {
		report := c.completed(c.Home(nil), forgefake.AsanaScenario{TaskMissing: true})
		c.Outcome(report, "rejected")
		c.Detail(report, "Asana task 123 not found")
		c.noMutation()
	}},
	{Name: "readback_still_incomplete_uncertain", Run: func(c *Ctx) {
		report := c.completed(c.Home(nil), forgefake.AsanaScenario{ReadbackIncomplete: true})
		c.Outcome(report, "uncertain")
		c.Detail(report, "still shows incomplete after completing it")
		c.Equal("ref", report["ref"], "https://asana.example/123")
	}},

	// Not in the Python tests.
	{Name: "the_comment_carries_title_candidate_criteria_and_manifest", Run: func(c *Ctx) {
		c.completed(c.Home(nil), forgefake.AsanaScenario{})
		want := "Delivered by turbo-12f: Add greet()\n" +
			"Candidate: " + forgefake.Candidate + "\n" +
			"Acceptance criteria: greet('Ana') returns 'Hello, Ana!'\n" +
			"\nturbo-12f manifest — task demo-1\ncandidate commit: " + forgefake.Candidate + "\n"
		c.Equal("comment", c.commentText(), want)
	}},
	{Name: "criteria_are_joined_and_a_missing_manifest_adds_nothing", Run: func(c *Ctx) {
		home := c.Home(map[string]any{"acceptance_criteria": []any{"first", "second"}})
		RemoveManifest(c.T, home)
		c.completed(home, forgefake.AsanaScenario{})
		c.Equal("comment", c.commentText(), "Delivered by turbo-12f: Add greet()\n"+
			"Candidate: "+forgefake.Candidate+"\nAcceptance criteria: first; second\n")
	}},
	{Name: "the_comment_is_a_post_then_the_task_is_completed_with_a_put", Run: func(c *Ctx) {
		c.completed(c.Home(nil), forgefake.AsanaScenario{})
		for _, r := range c.Fake.Requests() {
			if r.Method == "PUT" {
				data, _ := r.Payload["data"].(map[string]any)
				c.Equal("completed", data["completed"], true)
			}
		}
	}},
	{Name: "comment_forbidden_denied_and_the_task_is_not_completed", Run: func(c *Ctx) {
		report := c.completed(c.Home(nil), forgefake.AsanaScenario{CommentStatus: 403})
		c.Outcome(report, "denied")
		c.Detail(report, "could not comment on Asana task")
		c.Equal("changes", strings.Join(c.mutations(), ", "), "POST /tasks/123/stories")
	}},
	{Name: "comment_server_error_uncertain", Run: func(c *Ctx) {
		report := c.completed(c.Home(nil), forgefake.AsanaScenario{CommentStatus: 503})
		c.Outcome(report, "uncertain")
		c.Detail(report, "could not comment on Asana task")
	}},
	{Name: "complete_server_error_uncertain", Run: func(c *Ctx) {
		report := c.completed(c.Home(nil), forgefake.AsanaScenario{CompleteStatus: 500})
		c.Outcome(report, "uncertain")
		c.Detail(report, "could not complete Asana task")
	}},
	{Name: "read_unauthorized_is_uncertain_not_rejected", Run: func(c *Ctx) {
		report := c.completed(c.Home(nil), forgefake.AsanaScenario{ReadStatus: 401})
		c.Outcome(report, "uncertain")
		c.noMutation()
	}},
	{Name: "the_task_is_read_with_the_fields_the_adapter_needs", Run: func(c *Ctx) {
		c.completed(c.Home(nil), forgefake.AsanaScenario{})
		if got := c.Fake.Requests()[0].Query; got != "opt_fields=completed,name,permalink_url" {
			c.T.Errorf("query %q", got)
		}
	}},
	{Name: "every_request_carries_the_bearer_token", Run: func(c *Ctx) {
		c.completed(c.Home(nil), forgefake.AsanaScenario{})
		for _, r := range c.Fake.Requests() {
			if r.Auth != "Bearer fake-token" {
				c.T.Errorf("%s %s sent Authorization %q", r.Method, r.Path, r.Auth)
			}
		}
	}},
	{Name: "explicit_task_flag_overrides_the_task_field", Program: true, Run: func(c *Ctx) {
		report := c.completed(c.Home(map[string]any{"asana_task_gid": "999"}), forgefake.AsanaScenario{})
		c.Outcome(report, "confirmed")
	}},
	{Name: "the_gid_comes_from_the_task_field_or_the_task_source", Program: true, Run: func(c *Ctx) {
		for name, fields := range map[string]map[string]any{
			"task field":       nil,
			"source ref":       {"asana_task_gid": nil, "source": map[string]any{"adapter": "asana-tasks", "ref": "proj#123"}},
			"source ref no #":  {"asana_task_gid": nil, "source": map[string]any{"adapter": "asana-tasks", "ref": "123"}},
			"source ref two #": {"asana_task_gid": nil, "source": map[string]any{"adapter": "asana-tasks", "ref": "a#b#123"}},
		} {
			res, out := c.complete(c.Home(fields), forgefake.AsanaScenario{}, false)
			if res.Code != 0 {
				c.T.Errorf("%s: exit %d: %s", name, res.Code, res.Stderr)
				continue
			}
			if got := ReadReport(c.T, out)["outcome"]; got != "confirmed" {
				c.T.Errorf("%s: outcome %v", name, got)
			}
		}
	}},
	{Name: "no_gid_exits_2_without_report", Program: true, Run: func(c *Ctx) {
		for name, fields := range map[string]map[string]any{
			"nothing":         {"asana_task_gid": nil},
			"another adapter": {"asana_task_gid": nil, "source": map[string]any{"adapter": "github-issues", "ref": "o/r#123"}},
			"empty ref":       {"asana_task_gid": nil, "source": map[string]any{"adapter": "asana-tasks", "ref": "proj#"}},
		} {
			res, out := c.complete(c.Home(fields), forgefake.AsanaScenario{}, false)
			if res.Code != 2 {
				c.T.Errorf("%s: exit %d, want 2", name, res.Code)
			}
			c.NoReport(out)
			c.Equal(name+": requests", len(c.Fake.Requests()), 0)
		}
	}},
	{Name: "missing_token_exits_2_without_report", Program: true, Run: func(c *Ctx) {
		c.NoToken = true
		res, out := c.complete(c.Home(nil), forgefake.AsanaScenario{}, true)
		c.Equal("exit code", res.Code, 2)
		if !strings.Contains(res.Stderr, "ASANA_TOKEN is not set") {
			c.T.Errorf("stderr %q", res.Stderr)
		}
		c.NoReport(out)
		c.Equal("requests", len(c.Fake.Requests()), 0)
	}},
	{Name: "no_run_record_exits_1_without_report", Program: true, Run: func(c *Ctx) {
		res, out := c.complete(c.EmptyHome(), forgefake.AsanaScenario{}, true)
		c.Equal("exit code", res.Code, 1)
		if !strings.Contains(res.Stderr, "no run record for demo-1") {
			c.T.Errorf("stderr %q", res.Stderr)
		}
		c.NoReport(out)
	}},
	{Name: "no_staged_candidate_exits_1_without_report", Program: true, Run: func(c *Ctx) {
		res, out := c.complete(c.Home(map[string]any{"candidate": nil}), forgefake.AsanaScenario{}, true)
		c.Equal("exit code", res.Code, 1)
		if !strings.Contains(res.Stderr, "run has no staged candidate") {
			c.T.Errorf("stderr %q", res.Stderr)
		}
		c.NoReport(out)
		c.Equal("requests", len(c.Fake.Requests()), 0)
	}},
	{Name: "stdout_names_the_outcome_the_ref_and_the_report", Program: true, Run: func(c *Ctx) {
		res, out := c.complete(c.Home(nil), forgefake.AsanaScenario{}, true)
		c.Equal("exit code", res.Code, 0)
		c.Equal("stdout", res.Stdout, "asana confirmed ref=https://asana.example/123\nreport: "+out+"\n")
	}},
	{Name: "a_trailing_slash_on_the_api_base_is_trimmed", Run: func(c *Ctx) {
		c.Slash = true
		c.Outcome(c.completed(c.Home(nil), forgefake.AsanaScenario{}), "confirmed")
	}},
	{Name: "usage_errors_exit_2", Program: true, Run: func(c *Ctx) {
		home := c.Home(nil)
		c.start(forgefake.Asana(forgefake.AsanaScenario{}))
		c.started = false
		env := map[string]string{"ASANA_TOKEN": "fake-token"}
		base := []string{"complete", "--home", home.Dir, "--task-id", "demo-1"}
		for name, args := range map[string][]string{
			"no arguments":         nil,
			"unknown command":      {"bogus", "--home", home.Dir},
			"no --out":             base,
			"timeout not a number": append(append([]string(nil), base...), "--out", c.Dir+"/r.json", "--timeout", "soon"),
			"stray argument":       append(append([]string(nil), base...), "--out", c.Dir+"/r.json", "extra"),
		} {
			if res := c.H.Run(c.T, "asana", args, withDB(env, home), home); res.Code != 2 {
				c.T.Errorf("%s: exit %d, want 2 (stderr %q)", name, res.Code, res.Stderr)
			}
		}
		c.Equal("requests", len(c.Fake.Requests()), 0)
	}},
}
