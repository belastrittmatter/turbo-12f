package contextcreator_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
	"github.com/huyle-gradion/turbo-12f/tests/support/ccfake"
)

func eventsOf(t *testing.T, g *rig, id string) []contextcreator.LogEvent {
	t.Helper()
	events, err := contextcreator.Store{Home: g.Repo.Home}.Events(id)
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func countType(events []contextcreator.LogEvent, kind string) int {
	n := 0
	for _, ev := range events {
		if ev.Type == kind {
			n++
		}
	}
	return n
}

func TestRetryTokensRunOutAProblemIsFiledTheConversationPausesAndTheNextRunShowsTheProblem(t *testing.T) {
	t.Parallel()
	broken := true
	g := newRig(t, rigOptions{})
	g.S.inner = ccfake.Session(func(prompt, toolError string) ccfake.Step {
		step := ccfake.Decide(prompt, toolError, ccfake.Options{})
		if broken && step.Tool == "change" {
			step.Args["files"] = withoutPath(step.Args["files"].([]any), "decisions.md")
		}
		return step
	}, ccfake.Options{Cost: 0.01})
	id := g.start()
	for _, a := range []string{"a", "b", "c"} {
		g.reply(id, a)
	}
	// The spec writer's folder is refused by gates 1 to 3 in every session: three sessions, one token each, then the problem.
	if err := g.engine().Reply(id, "d"); err != nil {
		t.Fatalf("a conversation that pauses for a problem is not an error: %v", err)
	}
	st := g.state(id)
	if st.PausedFor != contextcreator.PausedProblem || st.Next != contextcreator.NextSpec || st.RetryTokensLeft != 0 || st.RetryTokens != 3 ||
		st.Status != contextcreator.StatusDrafting || st.Turns != 5 || len(st.Problems) != 1 || st.Problems[0].Shown || !st.Accepted {
		t.Fatalf("state: paused %s next %s tokens %d turns %d problems %+v", st.PausedFor, st.Next, st.RetryTokensLeft, st.Turns, st.Problems)
	}
	if n, m := len(g.S.of("-turn")), len(g.S.of("-spec-writer")); n != 5 || m != 3 {
		t.Errorf("%d turn sessions and %d spec-writer sessions, want 5 and 3", n, m)
	}
	problem := st.Problems[0].Text
	if st.Problems[0].Gate != "1-3" || !strings.HasPrefix(problem, "I could not put what we agreed into a form the factory accepts, after 3 tries.") ||
		!strings.Contains(problem, "required file decisions.md is missing") || strings.Contains(problem, "gate 2") {
		t.Errorf("the problem is not plain language: %q", problem)
	}
	if len(st.Errors) < 1 || st.Errors[0].Gate == "" || st.Errors[0].Rule == "" || st.Errors[0].Message == "" {
		t.Errorf("structured errors: %+v", st.Errors)
	}
	found := false
	for _, e := range st.Errors {
		found = found || (e == contextcreator.GateError{Gate: "2", Rule: "required-file", Path: "decisions.md", Message: "required file decisions.md is missing"})
	}
	if !found {
		t.Errorf("errors lack the decisions.md failure: %+v", st.Errors)
	}
	events := eventsOf(t, g, id)
	if countType(events, "retry") != 3 || countType(events, "problem") != 1 || countType(events, "gate_result") < 3 || countType(events, "person_reply") != 4 {
		t.Errorf("events: %+v", events)
	}
	if !strings.Contains(g.Out.String(), "The conversation is paused") {
		t.Errorf("output:\n%s", g.Out)
	}
	// `resume` runs the spec writer again with the errors, and the person is told the problem first.
	g.Out.Reset()
	broken = false
	if err := g.engine().Resume(id); err != nil {
		t.Fatalf("resume: %v", err)
	}
	specs := g.S.of("-spec-writer")
	last := specs[len(specs)-1].Prompt
	for _, want := range []string{"<last_errors>", "gate 2 (required-file, decisions.md)"} {
		if !strings.Contains(last, want) {
			t.Errorf("the resumed spec writer's input lacks %q:\n%s", want, last)
		}
	}
	st = g.state(id)
	if st.Status != contextcreator.StatusReady || !st.Problems[0].Shown || st.RetryTokensLeft != 3 || len(st.Errors) != 0 {
		t.Errorf("state after the resume: %+v", st)
	}
	if !strings.Contains(g.Out.String(), "Before we go on, something I could not solve on my own: I could not put what we agreed") ||
		!strings.Contains(g.Out.String(), "Handing this over to be built.") {
		t.Errorf("the person was not told the problem:\n%s", g.Out)
	}
	// A problem is shown once.
	if got := g.state(id).Problems; len(got) != 1 {
		t.Errorf("problems %+v", got)
	}
}

func TestEveryGateFourSendBackCostsATokenAndTheLastOneFilesAProblem(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{model: ccfake.Options{DisagreeOnce: true}, opts: func(o *contextcreator.Options) { o.RetryTokens = 1 }})
	id := g.start()
	for _, a := range []string{"tell me more", "right", "drop them", "hand it over"} {
		g.reply(id, a)
	}
	st := g.state(id)
	if st.PausedFor != contextcreator.PausedProblem || st.Next != contextcreator.NextTurn || st.RetryTokensLeft != 0 || st.Turns != 5 ||
		len(st.Problems) != 1 || st.Problems[0].Gate != "4" || len(st.BuilderGaps) != 1 {
		t.Fatalf("state: paused %s next %s tokens %d turns %d problems %+v", st.PausedFor, st.Next, st.RetryTokensLeft, st.Turns, st.Problems)
	}
	if n := len(g.S.of("-turn")); n != 5 {
		t.Errorf("%d turn sessions: the factory ran the turn for the gaps although the tokens were spent", n)
	}
	want := "The people who would build this still read it differently after 1 rounds. They disagree on: Dropped messages are counted (one writer expects 2 messages dropped"
	if !strings.HasPrefix(st.Problems[0].Text, want) {
		t.Errorf("problem %q", st.Problems[0].Text)
	}
	g.Out.Reset()
	if err := g.engine().Resume(id); err != nil {
		t.Fatal(err)
	}
	out := g.Out.String()
	if !strings.Contains(out, "Before we go on, something I could not solve on my own: The people who would build this") ||
		!strings.Contains(out, "One thing is still unclear") {
		t.Errorf("output after the resume:\n%s", out)
	}
	if st := g.state(id); st.PausedFor != contextcreator.PausedPerson || st.RetryTokensLeft != 1 || !st.Problems[0].Shown {
		t.Errorf("state: %+v", st)
	}
}

func TestARateLimitPausesTheConversationWithoutCostingATokenAndTheEventIsLogged(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	limited := true
	inner := g.S.inner
	g.S.inner = func(spec omprpcSpec) omprpcOutcome {
		if limited && strings.Contains(strings.Join(spec.Argv, " "), "-turn.system.md") {
			return omprpcOutcome{Status: "rate-limited", Detail: "429 busy"}
		}
		return inner(spec)
	}
	_, err := g.engine().Start(startArgs(g))
	if err == nil {
		t.Fatal("a rate limit must be reported")
	}
	entries := g.conversations()
	st := g.state(entries[0])
	if st.PausedFor != contextcreator.PausedRateLimit || st.RetryTokensLeft != 3 {
		t.Errorf("state: %+v", st)
	}
	if n := countType(eventsOf(t, g, entries[0]), "rate_limit"); n != 1 {
		t.Errorf("%d rate_limit events", n)
	}
	limited = false
	if err := g.engine().Resume(entries[0]); err != nil {
		t.Fatal(err)
	}
	if st := g.state(entries[0]); st.PausedFor != contextcreator.PausedPerson {
		t.Errorf("state after the resume: %+v", st)
	}
	// Resume says no when the conversation waits for the person.
	if err := g.engine().Resume(entries[0]); err == nil || !strings.Contains(err.Error(), "waits for the person's answer") {
		t.Errorf("resume while the person is to answer: %v", err)
	}
}

func TestEveryStepIsOneEventOnOneEntryPointAndThePersonReplyKeepsItsChannelAndAuthor(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	res, err := g.engine().Step(t.Context(), id, contextcreator.Event{Type: contextcreator.EventPersonReply, Channel: contextcreator.ChannelGitHub,
		Author: "octocat", Text: "Tell me more."})
	if err != nil {
		t.Fatal(err)
	}
	if c := res.Contact(); c == nil || c.Move != "mirror" || c.Turn != 2 || res.PausedFor != contextcreator.PausedPerson || len(res.Usage) != 1 {
		t.Errorf("result: %+v contact %+v", res, res.Contact())
	}
	events := eventsOf(t, g, id)
	if len(events) < 2 || events[0].Type != "start" || events[1].Type != "person_reply" || events[1].Channel != "github" || events[1].Author != "octocat" ||
		events[1].Text != "Tell me more." {
		t.Errorf("events: %+v", events)
	}
	for name, ev := range map[string]contextcreator.Event{
		"unknown channel": {Type: contextcreator.EventPersonReply, Channel: "sms", Author: "x", Text: "hi"},
		"unknown type":    {Type: "shout", Channel: contextcreator.ChannelTerminal},
		"no author":       {Type: contextcreator.EventPersonReply, Channel: contextcreator.ChannelTerminal, Text: "hi"},
	} {
		if _, err := g.engine().Step(t.Context(), id, ev); err == nil || !strings.Contains(err.Error(), "the event is refused") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
