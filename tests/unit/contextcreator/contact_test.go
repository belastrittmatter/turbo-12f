package contextcreator_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
)

func TestAContactOffersARecommendedAnswerAndNumberedOptionsAndANumberPicksOne(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	g.reply(id, "tell me more")
	g.Out.Reset()
	g.reply(id, "right")
	out := g.Out.String()
	for _, want := range []string{"should messages that are already waiting be dropped?", "Recommended: Yes, drop them", "  1. Yes, drop them", "  2. No, keep them",
		"Type the number of an option, or answer in your own words."} {
		if !strings.Contains(out, want) {
			t.Errorf("the contact lacks %q:\n%s", want, out)
		}
	}
	st := g.state(id)
	if st.Pending == nil || st.Pending.Recommended != "Yes, drop them" || len(st.Pending.Options) != 2 || st.Pending.Move != "ask" {
		t.Fatalf("pending contact: %+v", st.Pending)
	}
	// A number picks the option: the person's words are the option's text, and the event says which.
	g.Out.Reset()
	g.reply(id, "1")
	turns, err := contextcreator.Store{Home: g.Repo.Home}.Transcript(id)
	if err != nil {
		t.Fatal(err)
	}
	var picked contextcreator.Turn
	for _, turn := range turns {
		if turn.Speaker == contextcreator.SpeakerPerson && turn.N == 3 {
			picked = turn
		}
	}
	if picked.Message != "Yes, drop them" {
		t.Errorf("the pick is %+v", picked)
	}
	var reply contextcreator.LogEvent
	for _, ev := range eventsOf(t, g, id) {
		if ev.Type == "person_reply" {
			reply = ev
		}
	}
	if reply.Option != 1 || reply.Text != "Yes, drop them" || reply.Channel != "terminal" {
		t.Errorf("event %+v", reply)
	}
	// What the agent was offered stays in the transcript it reads.
	last := g.S.of("-turn")[3].Prompt
	if !strings.Contains(last, "[recommended: Yes, drop them] [options: 1. Yes, drop them | 2. No, keep them]") || !strings.Contains(last, "[turn 3] PERSON: Yes, drop them") {
		t.Errorf("the transcript the agent reads:\n%s", last)
	}
	// A number out of range, or words, are just words.
	st = g.state(id)
	if st.Pending == nil || st.Pending.Move != "confirm" {
		t.Fatalf("pending after the pick: %+v", st.Pending)
	}
	g.reply(id, "7")
	turns, _ = contextcreator.Store{Home: g.Repo.Home}.Transcript(id)
	var lastPerson contextcreator.Turn
	for _, turn := range turns {
		if turn.Speaker == contextcreator.SpeakerPerson {
			lastPerson = turn
		}
	}
	if lastPerson.Message != "7" {
		t.Errorf("a number out of range: %+v", lastPerson)
	}
}

func TestTheYesOptionOfAConfirmIsAcceptedByTheFactoryWithoutAskingTheModel(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	g.reply(id, "tell me more")
	g.reply(id, "right")
	g.reply(id, "yes, drop them")
	g.Out.Reset()
	st := g.state(id)
	if st.Pending == nil || st.Pending.Move != "confirm" || len(st.Pending.Options) != 2 || st.Pending.Options[0] != contextcreator.ConfirmYes ||
		st.Pending.Options[1] != contextcreator.ConfirmChange {
		t.Fatalf("the confirm's options are the factory's: %+v", st.Pending)
	}
	turnsBefore := len(g.S.of("-turn"))
	g.reply(id, "1")
	st = g.state(id)
	if st.Status != contextcreator.StatusReady || !st.Accepted || st.AcceptedBy != "opener@example.com" || st.Forced || st.Turns != 5 {
		t.Fatalf("state: %+v", st)
	}
	if n := len(g.S.of("-turn")); n != turnsBefore {
		t.Errorf("the model was asked after a picked yes: %d turn sessions, %d before", n, turnsBefore)
	}
	if n := len(g.S.of("-spec-writer")); n != 1 {
		t.Errorf("%d spec-writer sessions", n)
	}
	out := g.Out.String()
	if !strings.Contains(out, contextcreator.HandoverMessage) || !strings.Contains(out, "Ready: the change folder passes the four gates") {
		t.Errorf("output:\n%s", out)
	}
}

func TestPickingTheOtherOptionOfAConfirmGoesBackToTalkingAndFreeTextNeedsTheModelsAcceptance(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	g.reply(id, "tell me more")
	g.reply(id, "right")
	g.reply(id, "yes, drop them")
	g.reply(id, "2")
	if st := g.state(id); st.Accepted || st.Status != contextcreator.StatusDrafting || len(g.S.of("-spec-writer")) != 0 {
		t.Errorf("state after the other option: %+v", st)
	}
	// On a free-text channel a number is words: the model reads "1" and the confirm is not accepted by the factory.
	g2 := newRig(t, rigOptions{})
	id2 := g2.start()
	for _, a := range []string{"tell me more", "right", "yes, drop them"} {
		g2.reply(id2, a)
	}
	if _, err := g2.engine().Step(t.Context(), id2, contextcreator.Event{Type: contextcreator.EventPersonReply, Channel: contextcreator.ChannelGitHub,
		Author: "octocat", Text: "1"}); err != nil {
		t.Fatal(err)
	}
	st := g2.state(id2)
	if st.Accepted && st.AcceptedBy != "octocat" {
		t.Errorf("accepted by %q", st.AcceptedBy)
	}
	turns, _ := contextcreator.Store{Home: g2.Repo.Home}.Transcript(id2)
	if got := turns[len(turns)-2]; got.Speaker != contextcreator.SpeakerPerson || got.Message != "1" {
		t.Errorf("the words on a free-text channel: %+v", turns[len(turns)-2:])
	}
}

func TestAConfirmCannotCarryOptionsOfItsOwn(t *testing.T) {
	t.Parallel()
	_, err := contextcreator.CheckTurn(turnArgs(map[string]any{"move": "confirm", "stage": "confirm", "options": []any{"Yes", "No"}}),
		tctx(func(c *contextcreator.TurnContext) { c.Gaps = nil }))
	if err == nil || !strings.Contains(err.Error(), "the options of a confirm are fixed by the factory") {
		t.Errorf("confirm with options: %v", err)
	}
	for name, args := range map[string]map[string]any{
		"blank option": turnArgs(map[string]any{"options": []any{"a", "  "}}),
		"six options":  turnArgs(map[string]any{"options": []any{"1", "2", "3", "4", "5", "6"}}),
	} {
		if _, err := contextcreator.CheckTurn(args, tctx(nil)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	r, err := contextcreator.CheckTurn(turnArgs(map[string]any{"move": "ask", "recommended": " yes ", "options": []any{"yes", "no"}}), tctx(nil))
	if err != nil || r.Recommended != "yes" || len(r.Options) != 2 {
		t.Errorf("an ask with options: %+v %v", r, err)
	}
}
