package contextcreator_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/ccfake"
)

func TestStartOpensAConversationAndPrintsTheFirstMessage(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	write(t, filepath.Dir(g.Repo.Dir), "notes.md", "# Notes\nreps use phones\n")
	id := g.start(filepath.Join(filepath.Dir(g.Repo.Dir), "notes.md"))

	if !strings.HasPrefix(id, "cc-20261120T103") || !strings.HasSuffix(id, "-reps-want-to-untick-chats") {
		t.Errorf("id %q is not cc-<UTC time>-<slug of the request>", id)
	}
	out := g.Out.String()
	if !strings.Contains(out, "conversation "+id) || !strings.Contains(out, "Thanks, I read your request") {
		t.Errorf("output:\n%s", out)
	}
	st := g.state(id)
	if st.Status != contextcreator.StatusDrafting || st.PausedFor != contextcreator.PausedPerson || st.Next != contextcreator.NextTurn || st.Turns != 1 ||
		st.Opener != "opener@example.com" || !st.FirstRun || st.Root != "chatbridge" || !st.Named || st.Trunk != "main" {
		t.Errorf("state: %+v", st)
	}
	dir := filepath.Join(g.Repo.Home, "context", id)
	for _, p := range []string{"state.json", "transcript.jsonl", "inputs/notes.md.txt", "draft"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("conversation folder lacks %s", p)
		}
	}
	if read(t, dir, "inputs/notes.md.txt") != "# Notes\nreps use phones\n" {
		t.Error("the input is not kept as text")
	}
	if len(st.Usage) != 1 || st.Usage[0].Kind != "turn" || st.Usage[0].CostUSD != 0.0125 || st.Usage[0].Models[0].Model != "fake-model" ||
		st.Usage[0].Models[0].Output != 5 {
		t.Errorf("usage %+v", st.Usage)
	}
}

func TestATurnIsOneOmpSessionWithNoToolsTheSystemPromptAndTheTurnTool(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{opts: func(o *contextcreator.Options) {
		o.OmpCmd, o.Profile, o.Model, o.Thinking = []string{"bunx", "omp"}, "p1", "m1", "low"
		cost := 0.5
		o.MaxCost = &cost
	}})
	write(t, filepath.Dir(g.Repo.Dir), "notes.md", "# Notes\nreps use phones\n")
	id := g.start(filepath.Join(filepath.Dir(g.Repo.Dir), "notes.md"))
	_ = id

	turns := g.S.of("-turn")
	if len(turns) != 1 {
		t.Fatalf("%d turn sessions", len(turns))
	}
	spec := turns[0]
	argv := strings.Join(spec.Argv, " ")
	for _, want := range []string{"bunx omp --mode rpc", "--no-tools", "--profile p1", "--model m1", "--thinking low", "--system-prompt "} {
		if !strings.Contains(argv, want) {
			t.Errorf("argv lacks %q: %s", want, argv)
		}
	}
	if strings.Contains(argv, "--tools ") {
		t.Errorf("a turn has built-in tools: %s", argv)
	}
	if len(spec.HostTools) != 2 || spec.HostTools[0]["name"] != "contact_person" || spec.HostTools[1]["name"] != "read_file" {
		t.Errorf("host tools %v", spec.HostTools)
	}
	if spec.MaxCost == nil || *spec.MaxCost != 0.5 || spec.MaxRejections != omprpc.DefaultMaxRejections {
		t.Errorf("max cost %v rejections %d", spec.MaxCost, spec.MaxRejections)
	}
	system := read(t, "", spec.Argv[indexOf(spec.Argv, "--system-prompt")+1])
	if !strings.HasPrefix(system, "# Context creator prompt") || !strings.Contains(system, "four moves") {
		t.Errorf("system prompt:\n%.200s", system)
	}
	for _, want := range []string{"<first_run>true</first_run>", "Reps want to untick chats", "<index>", "- attachments/notes.md (24 bytes): Notes",
		"- transcript.md (", "- project.md: none (this is a first run", "<turns_left>29</turns_left>", "(nothing yet)",
		"call the `contact_person` tool exactly once", "you may call `read_file`"} {
		if !strings.Contains(spec.Prompt, want) {
			t.Errorf("first message lacks %q:\n%s", want, spec.Prompt)
		}
	}
}

func indexOf(list []string, want string) int {
	for i, s := range list {
		if s == want {
			return i
		}
	}
	return -1
}

func TestAConversationGoesFromDraftingToReadyToConfirmedToArchived(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	g.toReady(id)

	st := g.state(id)
	if st.Status != contextcreator.StatusReady || st.Gates == nil || st.Gates.Gate4 != "agree" || st.Gates.Builders != 2 ||
		!st.Gates.Gate1 || !st.Gates.Gate2 || !st.Gates.Gate3 || st.Turns != 5 {
		t.Fatalf("state after the hand-over: %+v gates %+v", st, st.Gates)
	}
	kinds := map[string]int{}
	for _, u := range st.Usage {
		kinds[u.Kind]++
	}
	if kinds["turn"] != 5 || kinds["builder"] != 2 || kinds["comparison"] != 1 {
		t.Errorf("sessions by kind: %v", kinds)
	}
	if out := g.Out.String(); !strings.Contains(out, "Handing this over to be built.") || !strings.Contains(out, "Ready: the change folder passes the four gates") ||
		!strings.Contains(out, "t12-cc confirm --home "+g.Repo.Home+" --id "+id) {
		t.Errorf("ready output:\n%s", out)
	}

	if err := g.engine().Confirm(id, "", "", false); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	st = g.state(id)
	branch := "changes/" + id
	if st.Status != contextcreator.StatusConfirmed || st.Confirmation == nil || st.Confirmation.Branch != branch || len(st.Confirmation.Tasks) != 2 {
		t.Fatalf("state after confirm: %+v", st)
	}
	if got := g.Repo.git("rev-parse", "--abbrev-ref", "HEAD"); got != "main" {
		t.Errorf("confirm moved the checkout to %s", got)
	}
	if status := g.Repo.git("status", "--porcelain"); status != "" {
		t.Errorf("confirm dirtied the checkout:\n%s", status)
	}
	prefix := "chatbridge/changes/" + id + "/"
	files := g.Repo.git("ls-tree", "-r", "--name-only", branch)
	for _, want := range []string{prefix + "proposal.md", prefix + "map.md", prefix + "decisions.md", prefix + "specs/chat-picker/spec.md",
		prefix + "specs/outbox/spec.md", "chatbridge/specs/project.md"} {
		if !strings.Contains(files, want+"\n") && !strings.HasSuffix(files, want) {
			t.Errorf("branch %s lacks %s:\n%s", branch, want, files)
		}
	}
	if strings.Contains(files, prefix+"project.md") {
		t.Error("project.md was written into the change folder, not the project frame")
	}
	if author := g.Repo.git("log", "-1", "--format=%an <%ae>", branch); author != "Opener <opener@example.com>" {
		t.Errorf("commit author %q is not the repo's identity", author)
	}
	var task contextcreator.TaskFile
	if err := json.Unmarshal([]byte(read(t, g.Repo.Home, "queue/"+id+"-chat-picker.json")), &task); err != nil {
		t.Fatal(err)
	}
	if task.Base != branch || task.Project != "chatbridge" || task.Source != (contextcreator.TaskSource{Adapter: "context", Ref: id}) {
		t.Errorf("task %+v", task)
	}

	// The change is merged like any change, then archived.
	g.Repo.git("merge", "--no-ff", "-qm", "merge change", branch)
	if err := g.engine().Archive(id, g.Repo.Dir, "main"); err != nil {
		t.Fatalf("archive: %v", err)
	}
	st = g.state(id)
	if st.Status != contextcreator.StatusArchived || st.Archival == nil || st.Archival.Branch != "archive/"+id {
		t.Fatalf("state after archive: %+v", st)
	}
	spec := g.Repo.git("show", "archive/"+id+":chatbridge/specs/chat-picker/spec.md")
	if !strings.HasPrefix(spec, "# chat-picker\n\n## Requirements\n") || !strings.Contains(spec, "### Requirement: Unticking a chat stops new messages") {
		t.Errorf("living spec:\n%s", spec)
	}
	moved := g.Repo.git("ls-tree", "-r", "--name-only", "archive/"+id, "chatbridge/changes")
	if !strings.Contains(moved, "chatbridge/changes/archive/2026-11-20-"+id+"/proposal.md") || strings.Contains(moved, prefix+"proposal.md") {
		t.Errorf("changes after archive:\n%s", moved)
	}
	if err := g.engine().Reply(id, "more"); err == nil || !strings.Contains(err.Error(), "archived") {
		t.Errorf("a reply to an archived conversation: %v", err)
	}
}

func TestTheBuildersSendTheConversationBackToDraftingWithTheirGaps(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{model: ccfake.Options{DisagreeOnce: true}})
	id := g.start()
	for _, answer := range []string{"tell me more", "right", "drop them", "hand it over"} {
		g.reply(id, answer)
	}
	st := g.state(id)
	// The hand-over was sent back, and the factory ran the next turn at once: it asks about the gap.
	if st.Status != contextcreator.StatusDrafting || st.PausedFor != contextcreator.PausedPerson || st.Turns != 6 ||
		st.Gates.Gate4 != "disagree" || len(st.BuilderGaps) != 1 || st.BuilderGaps[0].Requirement != "R2" || st.BuilderGaps[0].Name != "Dropped messages are counted" ||
		!strings.Contains(st.BuilderGaps[0].Reason, "how many is") {
		t.Fatalf("state after the send-back: %+v gates %+v gaps %+v", st, st.Gates, st.BuilderGaps)
	}
	out := g.Out.String()
	if !strings.Contains(out, "Gate 4: the builders disagree on 1 of 2 requirements") || !strings.Contains(out, "One thing is still unclear") {
		t.Errorf("output:\n%s", out)
	}
	if strings.Contains(out, "Ready:") || strings.Count(out, "Handing this over to be built.") != 0 {
		t.Errorf("a hand-over the builders refused reached the person:\n%s", out)
	}
	turns := g.S.of("-turn")
	last := turns[len(turns)-1].Prompt
	if !strings.Contains(last, "<builder_gaps>") || !strings.Contains(last, `R2 (specs/outbox/spec.md, "Dropped messages are counted")`) {
		t.Errorf("the next turn did not get the gaps:\n%s", last)
	}
	if strings.Contains(last, "Handing this over") {
		t.Error("the withheld hand-over message is in the next turn's transcript")
	}
	if err := g.engine().Confirm(id, "", "", false); err == nil || !strings.Contains(err.Error(), "drafting") {
		t.Errorf("confirm of a conversation the builders sent back: %v", err)
	}

	g.reply(id, "exactly 3 messages")
	// The gap is settled, but a send-back needs a new accepted confirm before the next hand-over.
	if st := g.state(id); st.Status != contextcreator.StatusDrafting || st.Turns != 7 || st.Gates.Gate4 != "disagree" {
		t.Fatalf("state after the answer to the gap: %+v gates %+v", st, st.Gates)
	}
	g.reply(id, "yes, hand it over")
	st = g.state(id)
	if st.Status != contextcreator.StatusReady || st.Gates.Gate4 != "agree" || len(st.BuilderGaps) != 0 {
		t.Errorf("state after the gap was settled: %+v gates %+v", st, st.Gates)
	}
	if !strings.Contains(read(t, g.Repo.Home, "context/"+id+"/draft/specs/outbox/spec.md"), "with 3 messages waiting") {
		t.Error("the draft does not say 3")
	}
}

func TestTheOpenerConfirmsAndSomeoneElseNeedsTheOverride(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	g.toReady(id)
	git(t, g.Repo.Dir, "config", "user.email", "other@example.com")

	err := g.engine().Confirm(id, "", "", false)
	if err == nil || !strings.Contains(err.Error(), "only the person who opened") || !strings.Contains(err.Error(), "opener@example.com") ||
		!strings.Contains(err.Error(), "other@example.com") || !strings.Contains(err.Error(), "--as-opener-override") {
		t.Fatalf("confirm by someone else: %v", err)
	}
	if g.state(id).Status != contextcreator.StatusReady || g.Repo.git("branch", "--list", "changes/*") != "" {
		t.Error("a refused confirm changed something")
	}
	if err := g.engine().Confirm(id, "", "", true); err != nil {
		t.Fatalf("confirm with the override: %v", err)
	}
}

func TestOnlyAReadyConversationCanBeConfirmedAndOnlyAMergedOneArchived(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	if err := g.engine().Confirm(id, "", "", false); err == nil || !strings.Contains(err.Error(), "drafting") {
		t.Errorf("confirm while drafting: %v", err)
	}
	g.toReady(id)
	if err := g.engine().Archive(id, g.Repo.Dir, "main"); err == nil || !strings.Contains(err.Error(), "only a confirmed change") {
		t.Errorf("archive of a ready conversation: %v", err)
	}
	if err := g.engine().Confirm(id, "", "", false); err != nil {
		t.Fatal(err)
	}
	err := g.engine().Archive(id, g.Repo.Dir, "main")
	if err == nil || !strings.Contains(err.Error(), "is not in the history of main yet") {
		t.Errorf("archive before the merge: %v", err)
	}
	if g.state(id).Status != contextcreator.StatusConfirmed || g.Repo.git("branch", "--list", "archive/*") != "" {
		t.Error("a refused archive changed something")
	}
	if err := g.engine().Confirm(id, "", "", false); err == nil || !strings.Contains(err.Error(), "confirmed") {
		t.Errorf("a second confirm: %v", err)
	}
}

func TestAReplyIsRefusedWhenNoTextIsGivenAndNothingFailed(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	err := g.engine().Reply(id, "  ")
	if err == nil || !strings.Contains(err.Error(), "waits for the person's answer") {
		t.Errorf("empty reply: %v", err)
	}
	if len(g.S.specs) != 1 {
		t.Errorf("an empty reply started %d sessions", len(g.S.specs)-1)
	}
}

func TestATurnThatFailsLeavesTheConversationAndReplyWithNoTextRunsItAgain(t *testing.T) {
	t.Parallel()
	failing := true
	g := newRig(t, rigOptions{})
	ok := g.S.inner
	g.S.inner = func(spec omprpc.Spec) omprpc.Outcome {
		if failing {
			return omprpc.Outcome{Status: omprpc.StatusRateLimited, Detail: "429 slow down"}
		}
		return ok(spec)
	}
	_, err := g.engine().Start(contextcreator.StartArgs{Repo: g.Repo.Dir, Project: "chatbridge", Request: "Reps want to untick chats"})
	if err == nil || !strings.Contains(err.Error(), "rate-limited") || !strings.Contains(err.Error(), "429 slow down") ||
		!strings.Contains(err.Error(), "t12-cc resume --home") {
		t.Fatalf("start with a failing session: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(g.Repo.Home, "context"))
	if len(entries) != 1 {
		t.Fatalf("conversations: %v", entries)
	}
	id := entries[0].Name()
	st := g.state(id)
	if st.PausedFor != contextcreator.PausedRateLimit || st.Next != contextcreator.NextTurn || st.Turns != 0 || len(st.Usage) != 1 || st.Usage[0].Status != "rate-limited" {
		t.Errorf("state: %+v", st)
	}
	failing = false
	g.reply(id, "")
	st = g.state(id)
	if st.PausedFor != contextcreator.PausedPerson || st.Turns != 1 || len(st.Usage) != 2 {
		t.Errorf("state after the retry: %+v", st)
	}
	if !strings.Contains(g.Out.String(), "Thanks, I read your request") {
		t.Errorf("output:\n%s", g.Out)
	}
}

func TestTheLastTurnForcesTheHandOver(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{opts: func(o *contextcreator.Options) { o.MaxTurns = 2 }})
	id := g.start()
	g.reply(id, "tell me more")
	st := g.state(id)
	if st.Status != contextcreator.StatusReady || st.Turns != 2 {
		t.Fatalf("state after the last turn: %+v", st)
	}
	turns := g.S.of("-turn")
	if !strings.Contains(turns[0].Prompt, "<turns_left>1</turns_left>") || !strings.Contains(turns[1].Prompt, "<turns_left>0</turns_left>") ||
		!strings.Contains(turns[1].Prompt, "No turns are left. This is your last message") {
		t.Errorf("turns left:\n%s\n---\n%s", turns[0].Prompt, turns[1].Prompt)
	}
}

func TestADisagreementAfterTheLastTurnWaitsForMoreTurnsInsteadOfLooping(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{model: ccfake.Options{DisagreeOnce: true}, opts: func(o *contextcreator.Options) { o.MaxTurns = 2 }})
	// Turn 2 is the last: the factory hands over what it has, the spec writer's first folder is the vague one, and
	// the builders disagree on it.
	id := g.start()
	g.reply(id, "tell me more")
	st := g.state(id)
	if st.Status != contextcreator.StatusDrafting || st.PausedFor != contextcreator.PausedPerson || st.Turns != 2 || len(st.BuilderGaps) != 1 {
		t.Fatalf("state: %+v", st)
	}
	if !strings.Contains(g.Out.String(), "No turns are left (2 of 2): raise --max-turns") {
		t.Errorf("output:\n%s", g.Out)
	}
	if n := len(g.S.of("-turn")); n != 2 {
		t.Errorf("%d turn sessions: the factory ran a turn that was not allowed", n)
	}
}

func TestGateFourThatCannotFinishKeepsTheDraftAndReplyWithNoTextRunsItAgain(t *testing.T) {
	t.Parallel()
	for name, failing := range map[string]string{"builder": "-builder", "comparison": "-comparison"} {
		g := newRig(t, rigOptions{})
		ok := g.S.inner
		broken := true
		g.S.inner = func(spec omprpc.Spec) omprpc.Outcome {
			if broken && strings.Contains(strings.Join(spec.Argv, " "), failing+".system.md") {
				return omprpc.Outcome{Status: omprpc.StatusTimeout, Detail: "ran out of time"}
			}
			return ok(spec)
		}
		id := g.start()
		for _, answer := range []string{"a", "b", "c"} {
			g.reply(id, answer)
		}
		err := g.engine().Reply(id, "yes, hand it over")
		want := `gate 4 could not finish: builder 1 ended "timeout": ran out of time`
		if name == "comparison" {
			want = `gate 4 could not finish: the comparison ended "timeout": ran out of time`
		}
		if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "t12-cc resume --home") {
			t.Fatalf("%s: reply: %v", name, err)
		}
		st := g.state(id)
		if st.Status != contextcreator.StatusDrafting || st.PausedFor != contextcreator.PausedGate4 || st.Next != contextcreator.NextGate4 || st.Gates.Gate4 != "error" || st.Turns != 5 || st.Handover == nil {
			t.Fatalf("%s: state: %+v gates %+v", name, st, st.Gates)
		}
		if strings.Contains(g.Out.String(), "Handing this over") {
			t.Errorf("%s: a hand-over that gate 4 did not clear reached the person", name)
		}
		turnsBefore := len(g.S.of("-turn"))
		broken = false
		g.reply(id, "")
		st = g.state(id)
		if st.Status != contextcreator.StatusReady || st.Gates.Gate4 != "agree" || st.Handover != nil || len(g.S.of("-turn")) != turnsBefore {
			t.Errorf("%s: after the retry: %+v gates %+v, %d turn sessions (was %d)", name, st, st.Gates, len(g.S.of("-turn")), turnsBefore)
		}
		if !strings.Contains(g.Out.String(), "Handing this over to be built.") {
			t.Errorf("%s: the hand-over message did not reach the person after gate 4 passed", name)
		}
	}
}

func TestAKillWhileASessionRunsLeavesAStateThatResumeRuns(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	ok := g.S.inner
	var during string
	g.S.inner = func(spec omprpc.Spec) omprpc.Outcome {
		during = g.state(id).PausedFor
		return ok(spec)
	}
	g.reply(id, "tell me more")
	if during != contextcreator.PausedInterrupted {
		t.Errorf("while the session ran the state was paused for %q, not %q: a kill there leaves nothing for resume to run", during, contextcreator.PausedInterrupted)
	}
}

// sentBackAtTheCap is a conversation whose last turn handed over and the builders disagreed: no turns are left.
func sentBackAtTheCap(t *testing.T, maxTurns int, answers ...string) (*rig, string) {
	t.Helper()
	g := newRig(t, rigOptions{model: ccfake.Options{DisagreeOnce: true}, opts: func(o *contextcreator.Options) { o.MaxTurns = maxTurns }})
	id := g.start()
	for _, answer := range answers {
		g.reply(id, answer)
	}
	if st := g.state(id); st.Status != contextcreator.StatusDrafting || st.PausedFor != contextcreator.PausedPerson || st.Turns != maxTurns || len(st.BuilderGaps) != 1 {
		t.Fatalf("not sent back at the cap: %+v", st)
	}
	return g, id
}

func TestTheRetryTokenSpentOnASendBackAtTheCapIsSaved(t *testing.T) {
	t.Parallel()
	g, id := sentBackAtTheCap(t, 2, "tell me more")
	if st := g.state(id); st.RetryTokensLeft != st.RetryTokens-1 {
		t.Errorf("retry tokens left %d of %d: the send-back spent one", st.RetryTokensLeft, st.RetryTokens)
	}
}

func TestAReplyAfterASendBackWithNoTurnsLeftIsRefusedUnlessItRaisesTheCap(t *testing.T) {
	t.Parallel()
	g, id := sentBackAtTheCap(t, 2, "tell me more")
	builders := len(g.S.of("-builder"))
	err := g.engine().Reply(id, "exactly 3 messages")
	if err == nil || !strings.Contains(err.Error(), "no turns are left (2 of 2): raise --max-turns") {
		t.Fatalf("a reply with no turn left: %v", err)
	}
	if st := g.state(id); st.Turns != 2 || len(g.S.of("-builder")) != builders || len(g.S.of("-turn")) != 2 {
		t.Errorf("the refused reply changed or ran something: turns %d, %d builder sessions (was %d)", st.Turns, len(g.S.of("-builder")), builders)
	}
	g.Opts.MaxTurns = 6
	g.reply(id, "exactly 3 messages")
	if st := g.state(id); st.Turns != 3 {
		t.Errorf("a reply that raises --max-turns did not run a turn: %+v", st)
	}
}

func TestAnOldAcceptedConfirmIsNotTheAnswerToTheReplyAfterAWithheldHandOver(t *testing.T) {
	t.Parallel()
	// Turn 4 is a confirm the person accepted; turn 5 is the hand-over the builders sent back; the person then answers
	// the gap. A model that calls that answer an accepted confirm is refused: nothing was confirmed since.
	g, id := sentBackAtTheCap(t, 5, "tell me more", "right", "drop them", "hand it over")
	var refusals []string
	g.S.inner = ccfake.Session(func(prompt, toolError string) ccfake.Step {
		if toolError != "" {
			refusals = append(refusals, toolError)
		}
		if ccfake.KindOf(prompt) == ccfake.KindCreator && toolError == "" {
			return ccfake.Step{Tool: "contact_person", Args: map[string]any{"move": "confirm", "message": "Handing this over to be built.", "stage": "confirm", "confirm_accepted": true}}
		}
		return ccfake.Decide(prompt, toolError, ccfake.Options{DisagreeOnce: true})
	}, ccfake.Options{Cost: 0.0125})
	builders := len(g.S.of("-builder"))
	g.Opts.MaxTurns = 8
	g.reply(id, "exactly 3 messages")
	st := g.state(id)
	if len(refusals) != 1 || !strings.Contains(refusals[0], "the move they answered is none") {
		t.Errorf("refusals: %q", refusals)
	}
	if st.Status != contextcreator.StatusDrafting || st.Pending == nil || st.Pending.Move != "ask" || len(g.S.of("-builder")) != builders {
		t.Errorf("the answer to a gap was taken for an accepted confirm: %+v", st)
	}
}

func TestAReplyToAConfirmThatStoppedHalfWayForgetsItsBranch(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	g.toReady(id)
	queue := filepath.Join(filepath.Dir(g.Repo.Dir), "queue")
	write(t, filepath.Dir(queue), "queue", "a file, not a folder")
	if err := g.engine().Confirm(id, queue, "", false); err == nil {
		t.Fatal("confirm into a queue that is a file")
	}
	if st := g.state(id); st.Status != contextcreator.StatusReady || st.Confirmation == nil || st.Confirmation.Done {
		t.Fatalf("state after the interrupted confirm: %+v", st)
	}
	g.reply(id, "No, wait: tell me what you understood.")
	if st := g.state(id); st.Status != contextcreator.StatusDrafting || st.Confirmation != nil {
		t.Errorf("the answer left the old confirmation: %+v", st.Confirmation)
	}
}

func TestAConfirmThatCouldNotSaveItsStateReusesItsBranchOnTheNextTry(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	g := newRig(t, rigOptions{})
	id := g.start()
	g.toReady(id)
	dir := filepath.Join(g.Repo.Home, "context", id)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	if err := g.engine().Confirm(id, "", "", false); err == nil {
		t.Fatal("confirm with a state that cannot be saved")
	}
	branch := contextcreator.BranchOf(id)
	tip := g.Repo.git("rev-parse", branch)
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := g.engine().Confirm(id, "", "", false); err != nil {
		t.Fatalf("the next confirm: %v", err)
	}
	if st := g.state(id); st.Status != contextcreator.StatusConfirmed || st.Confirmation == nil || st.Confirmation.Commit != tip {
		t.Errorf("state: %+v", st.Confirmation)
	}
}

func TestARetriedConfirmKeepsTheBaseOfTheFirstTry(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	id := g.start()
	g.toReady(id)
	g.Repo.git("branch", "other")
	root := filepath.Dir(g.Repo.Dir)
	write(t, root, "queue", "a file, not a folder")
	if err := g.engine().Confirm(id, filepath.Join(root, "queue"), "", false); err == nil {
		t.Fatal("confirm into a queue that is a file")
	}
	g.Out.Reset()
	if err := g.engine().Confirm(id, filepath.Join(root, "queue2"), "other", false); err != nil {
		t.Fatal(err)
	}
	if st := g.state(id); st.Confirmation.Base != "main" || !strings.Contains(g.Out.String(), "from main)") {
		t.Errorf("the retry recorded base %q:\n%s", st.Confirmation.Base, g.Out)
	}
}

func TestPickingNoOnAConfirmIsNeverAnAcceptedConfirm(t *testing.T) {
	t.Parallel()
	var refusals []string
	g := newRig(t, rigOptions{decide: func(prompt, toolError string) ccfake.Step {
		if toolError != "" {
			refusals = append(refusals, toolError)
		}
		if ccfake.KindOf(prompt) == ccfake.KindCreator && toolError == "" && strings.Contains(prompt, "PERSON: "+contextcreator.ConfirmChange) {
			return ccfake.Step{Tool: "contact_person", Args: map[string]any{"move": "confirm", "message": "Handing this over to be built.", "stage": "confirm", "confirm_accepted": true}}
		}
		return ccfake.Decide(prompt, toolError, ccfake.Options{})
	}})
	id := g.start()
	for _, answer := range []string{"tell me more", "right", "yes, drop them"} {
		g.reply(id, answer)
	}
	g.reply(id, "2")
	st := g.state(id)
	if len(refusals) != 1 || !strings.Contains(refusals[0], "picked the option that says no") {
		t.Errorf("refusals: %q", refusals)
	}
	if st.Status != contextcreator.StatusDrafting || st.Pending == nil || st.Pending.Move != "mirror" || len(g.S.of("-builder")) != 0 {
		t.Errorf("a picked no was taken for an accepted confirm: %+v", st)
	}
}

func TestACommandOnAConversationThatDoesNotExistCreatesNothing(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	for name, err := range map[string]error{"resume": g.engine().Resume("cc-typo"), "confirm": g.engine().Confirm("cc-typo", "", "", false)} {
		if err == nil || !strings.Contains(err.Error(), "no conversation cc-typo") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if entries := g.conversations(); len(entries) != 0 {
		t.Errorf("conversations: %v", entries)
	}
}
