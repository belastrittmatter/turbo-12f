package wizard_test

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/wizardfake"
)

// steps are the calls a command made, without the login and board reads.
func steps(calls []wizardfake.Call) []wizardfake.Call {
	var out []wizardfake.Call
	for _, c := range calls {
		if c.Tool == "gh" && c.Args[0] == "auth" || c.Tool == "t12" && c.Args[0] == "board" {
			continue
		}
		out = append(out, c)
	}
	return out
}

func (w *world) delivering() *world {
	w.workspace("main", nil)
	w.run("local-verified", nil)
	return w
}

func question(text string) map[string]any {
	return map[string]any{"escalations": []any{map[string]any{"question": text, "answer": nil}}}
}

func TestAnswerShowsTheQuestionAndRecordsATypedOrFlagAnswer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	w.run("paused", question("Which currency?"))
	r := w.wizardIn(w.wd, "euros\n", "answer", "7")
	if r.code != 0 || !strings.HasPrefix(r.out, "Which currency?\nYour answer: ") ||
		!strings.HasSuffix(r.out, "answer recorded for gh-7; rerun the factory with `t12-wizard run`\n") {
		t.Fatalf("code %d: %q", r.code, r.all())
	}
	state := filepath.Join(w.wd, "state")
	resume := steps(w.log())
	want := []string{"resume", "--home", state, "--task-id", "gh-7", "--answer", "euros"}
	if len(resume) != 1 || resume[0].Tool != "t12" || resume[0].Exe != w.tool("t12") || !reflect.DeepEqual(resume[0].Args, want) {
		t.Fatalf("calls = %v, want t12 %v", resume, want)
	}

	w = newWorld(t)
	w.workspace("main", nil)
	w.run("paused", question("Which currency?"))
	r = w.wizardIn(w.wd, "", "answer", "7", "--answer", "dollars")
	if r.code != 0 || strings.Contains(r.out, "Your answer") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	if got := steps(w.log()); len(got) != 1 || flagValue(got[0].Args, "--answer") != "dollars" {
		t.Fatalf("calls = %v", got)
	}
}

func TestAnswerNeverAnswersByItself(t *testing.T) {
	t.Parallel()
	for name, stdin := range map[string]string{"end of input": "", "an empty line": "\n  \n"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.workspace("main", nil)
			w.run("paused", question("Which currency?"))
			r := w.wizardIn(w.wd, stdin, "answer", "7")
			if r.code != 1 || !strings.Contains(r.errOut, "no answer given; nothing recorded. Type one, or pass --answer TEXT") {
				t.Fatalf("code %d: %s", r.code, r.all())
			}
			if got := steps(w.log()); len(got) != 0 {
				t.Fatalf("an answer was recorded without one given: %v", got)
			}
		})
	}
	w := newWorld(t)
	w.workspace("main", nil)
	w.run("paused", question("Which currency?"))
	if r := w.wizard("answer", "7", "--answer", ""); r.code != 1 || len(steps(w.log())) != 0 {
		t.Fatalf("an empty --answer was recorded: %s", r.all())
	}
}

func TestAnswerRefusesARunWithoutAnOpenQuestionOrWithoutARun(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		extra map[string]any
		want  string
	}{
		"no escalation":    {nil, "gh-7 has no open question (phase: paused)"},
		"already answered": {map[string]any{"escalations": []any{map[string]any{"question": "Q?", "answer": "A"}}}, "gh-7 has no open question (phase: paused)"},
		"a blank question": {map[string]any{"escalations": []any{map[string]any{"question": "", "answer": nil}}}, "gh-7 has no open question (phase: paused)"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.workspace("main", nil)
			w.run("paused", tc.extra)
			r := w.wizardIn(w.wd, "yes\n", "answer", "7")
			if r.code != 1 || !strings.Contains(r.errOut, tc.want) || len(steps(w.log())) != 0 {
				t.Fatalf("code %d: %s", r.code, r.all())
			}
		})
	}
	w := newWorld(t)
	w.workspace("main", nil)
	for _, cmd := range []string{"answer", "deliver"} {
		r := w.wizard(cmd, "7")
		if r.code != 1 || !strings.Contains(r.errOut, "no run for issue 7; start one with `t12-wizard take 7`") {
			t.Fatalf("%s: code %d: %s", cmd, r.code, r.all())
		}
	}
}

func TestAnswerRecordingFailureIsReported(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	w.run("paused", question("Which currency?"))
	w.env["FAKE_FAIL"] = "t12 resume"
	r := w.wizard("answer", "7", "--answer", "euros")
	if r.code != 1 || !strings.Contains(r.errOut, "could not record the answer: boom from t12 resume") || strings.Contains(r.out, "answer recorded") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
}

func TestDeliverPushesOpensThePullRequestRecordsAndPrintsTheLink(t *testing.T) {
	t.Parallel()
	w := newWorld(t).delivering()
	r := w.wizard("deliver", "7")
	if r.code != 0 || r.out != "gh-7 delivered: "+wizardfake.PR+"\n" {
		t.Fatalf("code %d: %q", r.code, r.all())
	}
	state, wt := filepath.Join(w.wd, "state"), filepath.Join(w.wd, "state", "worktrees", "gh-7")
	report := filepath.Join(state, "reports", "gh-7-delivery.json")
	got := steps(w.log())
	want := []struct {
		tool, exe string
		args      []string
	}{
		{"git", "git", []string{"push", "origin", "task/gh-7"}},
		{"t12-adapter", w.tool("t12-adapter"), []string{"github", "create-pr", "--home", state, "--task-id", "gh-7", "--out", report}},
		{"t12", w.tool("t12"), []string{"deliver", "--home", state, "--task-id", "gh-7", "--adapter", "github", "--report", report}},
	}
	if len(got) != len(want) {
		t.Fatalf("steps = %v", got)
	}
	for i, c := range got {
		if c.Tool != want[i].tool || c.Exe != want[i].exe || !reflect.DeepEqual(c.Args, want[i].args) {
			t.Fatalf("step %d = %s %v, want %s %v", i, c.Exe, c.Args, want[i].exe, want[i].args)
		}
		if c.Cwd != wt {
			t.Fatalf("step %d ran in %s, want the run's worktree %s", i, c.Cwd, wt)
		}
		if c.Token != "tok-123" {
			t.Fatalf("step %d token = %q, want the one gh printed", i, c.Token)
		}
	}
}

func TestDeliverFallsBackToTheEnvironmentTokenWhenGhHasNone(t *testing.T) {
	t.Parallel()
	w := newWorld(t).delivering()
	w.env["FAKE_NO_AUTH"] = "1"
	w.env["GITHUB_TOKEN"] = "env-token"
	if r := w.wizard("deliver", "7"); r.code != 0 {
		t.Fatal(r.all())
	}
	for _, c := range steps(w.log()) {
		if c.Token != "env-token" {
			t.Fatalf("%s got token %q", c.Tool, c.Token)
		}
	}
}

func TestDeliverUsesTheMergeRequestCommandForGitlab(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	w.run("local-verified", map[string]any{"delivery_adapter": "gitlab"})
	if r := w.wizard("deliver", "7"); r.code != 0 {
		t.Fatal(r.all())
	}
	adapter := callsOf(w.log(), "t12-adapter")
	if len(adapter) != 1 || adapter[0].Args[0] != "gitlab" || adapter[0].Args[1] != "create-mr" {
		t.Fatalf("adapter call = %v", adapter)
	}
	if deliver := callsOf(w.log(), "t12", "deliver"); len(deliver) != 1 || flagValue(deliver[0].Args, "--adapter") != "gitlab" {
		t.Fatalf("t12 deliver = %v", deliver)
	}
}

func TestDeliverRefusesARunThatIsNotLocalVerified(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{"green", "paused", "qc", "stopped", "delivered"} {
		w := newWorld(t)
		w.workspace("main", nil)
		w.run(phase, nil)
		r := w.wizard("deliver", "7")
		want := "gh-7 is in phase '" + phase + "', not local-verified; nothing was pushed"
		if r.code != 1 || !strings.Contains(r.errOut, want) {
			t.Fatalf("%s: code %d: %s", phase, r.code, r.all())
		}
		if got := steps(w.log()); len(got) != 0 {
			t.Fatalf("%s: delivery ran: %v", phase, got)
		}
	}
}

func TestDeliverRefusesARunWithoutADeliveryAdapter(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	w.run("local-verified", map[string]any{"delivery_adapter": nil})
	r := w.wizard("deliver", "7")
	if r.code != 1 || !strings.Contains(r.errOut, "gh-7 has no delivery adapter") || !strings.Contains(r.errOut, "nothing was pushed") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	if got := steps(w.log()); len(got) != 0 {
		t.Fatalf("delivery ran: %v", got)
	}
}

func TestAFailedDeliveryStepStopsThereAndNamesOneRetry(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, fail, step, retry string
		ran                     []string
	}{
		{"push", "git push", "push branch", "git push origin task/gh-7", []string{"git"}},
		{"open", "create-pr", "open pull request", "create-pr", []string{"git", "t12-adapter"}},
		{"record", "t12 deliver", "record delivery", "deliver", []string{"git", "t12-adapter", "t12"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t).delivering()
			w.env["FAKE_FAIL"] = tc.fail
			r := w.wizard("deliver", "7")
			if r.code != 1 || !strings.Contains(r.errOut, "delivery failed at step '"+tc.step+"':\nboom from "+tc.fail) {
				t.Fatalf("code %d: %s", r.code, r.all())
			}
			var retries []string
			for _, l := range strings.Split(r.all(), "\n") {
				if strings.Contains(strings.ToLower(l), "retry") {
					retries = append(retries, l)
				}
			}
			if len(retries) != 1 || !strings.HasPrefix(retries[0], "retry: ") || !strings.Contains(retries[0], tc.retry) {
				t.Fatalf("retry lines = %q", retries)
			}
			var ran []string
			for _, c := range steps(w.log()) {
				ran = append(ran, c.Tool)
			}
			if !reflect.DeepEqual(ran, tc.ran) {
				t.Fatalf("steps run = %v, want %v", ran, tc.ran)
			}
			if strings.Contains(r.out, wizardfake.PR) {
				t.Fatal("a failed delivery printed the link")
			}
		})
	}
}

func TestADeliveryTheForgeDidNotConfirmIsNotReportedAsDelivered(t *testing.T) {
	t.Parallel()
	w := newWorld(t).delivering()
	w.env["FAKE_OUTCOME"] = "uncertain"
	r := w.wizard("deliver", "7")
	if r.code != 1 || strings.Contains(r.all(), "delivered") ||
		!strings.Contains(r.errOut, "gh-7: delivery uncertain: the forge said so") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	if len(callsOf(w.log(), "t12", "deliver")) != 1 {
		t.Fatal("the report was not recorded")
	}
}

func TestTheWizardNeverMergesAndNeverAnswersByItself(t *testing.T) {
	t.Parallel()
	w := newWorld(t).delivering()
	if r := w.wizard("deliver", "7"); r.code != 0 {
		t.Fatal(r.all())
	}
	for _, c := range w.log() {
		if strings.Contains(strings.ToLower(strings.ReplaceAll(strings.Join(c.Args, " "), w.root, "")), "merge") {
			t.Fatalf("a call mentions merge: %v", c)
		}
		if c.Tool == "gh" && c.Args[0] == "pr" {
			t.Fatalf("the wizard ran gh pr: %v", c)
		}
	}

	w = newWorld(t)
	w.workspace("main", nil)
	w.run("paused", question("Which currency?"))
	w.wizardIn(w.wd, "", "answer", "7")
	if got := callsOf(w.log(), "t12", "resume"); len(got) != 0 {
		t.Fatalf("answered by itself: %v", got)
	}
}

func TestADamagedRunRecordIsReported(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.workspace("main", nil)
	w.run("local-verified", nil)
	if _, err := w.home().DB.Exec(context.Background(), `UPDATE runs SET doc = '[1]'::jsonb WHERE id = 'gh-7'`); err != nil {
		t.Fatal(err)
	}
	r := w.wizard("deliver", "7")
	if r.code != 1 || !strings.Contains(r.errOut, "could not read the run of issue 7") {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
}
