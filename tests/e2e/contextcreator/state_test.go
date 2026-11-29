package contextcreator

import (
	"path/filepath"
	"strings"
	"testing"
)

// The map and the gaps live in the state, not in the messages: a call that quotes words the person never said
// and a confirm with a must-settle gap open are refused in the session and repaired there, and what stays is the
// accepted call's map, gaps and stage, with the event of every reply.
func TestTheMapAndTheGapsAreKeptInTheStateAndTwoRuleBreakingCallsAreRepairedInTheirSessions(t *testing.T) {
	t.Parallel()
	p := newProject(t, "CCFAKE_BAD_CALLS=1")
	p.cc("", "start", "--repo", p.Repo, "--project", "chatbridge", "--request", "Reps want to untick chats, so they stop reaching the CRM")
	id := p.conversation()
	for _, answer := range []string{"Yes, and they should work offline.", "Right.", "Yes, drop them.", "Yes, hand it over."} {
		p.cc("", "reply", "--id", id, "--text", answer)
	}
	st := p.state(id)
	if st["status"] != "ready" || st["stage"] != "confirm" {
		t.Fatalf("state %v", st)
	}
	bullets := st["map"].([]any)
	first := bullets[0].(map[string]any)
	if len(bullets) != 3 || first["id"] != "b1" || first["tag"] != "said" || first["turn"] != float64(0) ||
		first["quote"] != "Reps want to untick chats, so they stop reaching the CRM" {
		t.Errorf("map %v", bullets)
	}
	second := bullets[1].(map[string]any)
	if second["section"] != "Journeys" || second["quote"] != "Yes, and they should work offline." || second["turn"] != float64(1) {
		t.Errorf("second bullet %v", second)
	}
	gap := st["gaps"].([]any)[0].(map[string]any)
	if len(st["gaps"].([]any)) != 1 || gap["id"] != "g1" || gap["tier"] != "must-settle" || gap["status"] != "settled" || gap["resolution"] == "" {
		t.Errorf("gaps %v", st["gaps"])
	}
	// Turns 1 and 3 each took two model calls (the refused one and the repair): 0.02, the others 0.01.
	var costs []float64
	for _, u := range st["usage"].([]any) {
		if u := u.(map[string]any); u["kind"] == "turn" {
			costs = append(costs, u["cost_usd"].(float64))
		}
	}
	if len(costs) != 5 || costs[0] < 0.019 || costs[0] > 0.021 || costs[1] > 0.011 || costs[2] < 0.019 || costs[2] > 0.021 || costs[3] > 0.011 {
		t.Errorf("turn costs %v", costs)
	}
	shown := p.cc("", "show", "--id", id).Stdout
	for _, want := range []string{"== project map (stage: confirm) ==", "## Actors", "- [b1] [said] A sales rep who ticks chats. (turn 0: \"Reps want to untick chats, so they stop reaching the CRM\")",
		"## Rules", "[accepted] Waiting messages of an unticked chat are dropped.", "== gaps ==", "settled: dropped: the person said yes"} {
		if !strings.Contains(shown, want) {
			t.Errorf("show lacks %q:\n%s", want, shown)
		}
	}
	var replies int
	for _, ev := range p.events(id) {
		if ev["type"] == "person_reply" {
			replies++
			if ev["channel"] != "terminal" || ev["author"] != "opener@example.com" {
				t.Errorf("event %v", ev)
			}
		}
	}
	if replies != 4 {
		t.Errorf("%d person_reply events", replies)
	}
}

// Retry tokens: a hand-over the gates refuse in every session spends a token each time; the last one files a
// problem and pauses the conversation; the next run tells the person first.
func TestRetryTokensRunOutThenTheConversationPausesAndTheNextResumeShowsTheProblem(t *testing.T) {
	t.Parallel()
	p := newProject(t, "CCFAKE_BROKEN=1")
	p.cc("", "start", "--repo", p.Repo, "--project", "chatbridge", "--request", "Reps want to untick chats", "--retry-tokens", "2")
	id := p.conversation()
	for _, answer := range []string{"a", "b", "c"} {
		p.cc("", "reply", "--id", id, "--text", answer)
	}
	r := p.cc("", "reply", "--id", id, "--text", "Yes, hand it over.")
	if !strings.Contains(r.Stdout, "The conversation is paused: a problem the Context creator cannot solve alone is filed") {
		t.Errorf("reply output:\n%s", r.Stdout)
	}
	st := p.state(id)
	if st["paused_for"] != "problem" || st["status"] != "drafting" || st["retry_tokens_left"] != float64(0) || st["retry_tokens"] != float64(2) ||
		len(st["problems"].([]any)) != 1 || st["problems"].([]any)[0].(map[string]any)["shown"] != false {
		t.Fatalf("state %v", st)
	}
	status := p.cc("", "status", "--id", id).Stdout
	if !strings.Contains(status, "paused for: problem") || !strings.Contains(status, "problem:   1 (gate 1-3, not told yet)") ||
		!strings.Contains(status, "required file decisions.md is missing") {
		t.Errorf("status:\n%s", status)
	}
	p.setenv("CCFAKE_BROKEN", "")
	r = p.cc("", "resume", "--id", id)
	if !strings.Contains(r.Stdout, "Before we go on, something I could not solve on my own: I could not put what we agreed into a form the factory accepts, after 2 tries.") ||
		!strings.Contains(r.Stdout, "Handing this over to be built.") {
		t.Errorf("resume output:\n%s", r.Stdout)
	}
	st = p.state(id)
	if st["status"] != "ready" || st["problems"].([]any)[0].(map[string]any)["shown"] != true || st["retry_tokens_left"] != float64(2) {
		t.Errorf("state after the resume %v", st)
	}
	kinds := map[string]int{}
	for _, ev := range p.events(id) {
		kinds[ev["type"].(string)]++
	}
	if kinds["retry"] != 2 || kinds["problem"] != 1 || kinds["resume"] < 1 || kinds["ready"] != 1 {
		t.Errorf("events %v", kinds)
	}
}

// read_file is a tool that is not an answer: the fake omp follows its result with the model's real answer in
// the same session, and the turn input shows only the last turns.
func TestReadFileBringsInAnAttachmentInTheSameSessionAndOnlyTheLastTurnsAreInTheInput(t *testing.T) {
	t.Parallel()
	p := newProject(t, "CCFAKE_READ_FILE=1", "FAKE_OMP_DELEGATE_RESULTS=1")
	write(t, filepath.Join(p.Root, "notes.md"), "# Notes\nreps work on phones and laptops\n")
	r := p.cc("", "start", "--repo", p.Repo, "--project", "chatbridge", "--request", "Reps want to untick chats", "--file", filepath.Join(p.Root, "notes.md"),
		"--recent-turns", "2")
	id := p.conversation()
	if !strings.Contains(r.Stdout, "I read attachments/notes.md: # Notes.") {
		t.Errorf("start output:\n%s", r.Stdout)
	}
	st := p.state(id)
	if st["turns"] != float64(1) || st["paused_for"] != "person-reply" {
		t.Errorf("state %v", st)
	}
	for _, answer := range []string{"Yes, and they should work offline.", "Right.", "Yes, drop them.", "Yes, hand it over."} {
		p.cc("", "reply", "--id", id, "--text", answer)
	}
	if st := p.state(id); st["status"] != "ready" || st["turns"] != float64(5) {
		t.Errorf("state after the conversation %v", st)
	}
	log := read(t, p.Log)
	if !strings.Contains(log, `"name":"read_file"`) {
		t.Errorf("the fake omp's log lacks the read_file tool")
	}
}
