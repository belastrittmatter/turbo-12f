// Package ccfake is the fake model of the Context creator's tests. It decides, from the text of a session's
// first message, which host tool call a model would make: the Context creator walks a fixed conversation
// (capture, mirror, ask, confirm, hand over), the builders write one test per requirement, and the comparison
// agrees or, on request, disagrees. Two drivers share it: Session runs it in this process behind the
// contextcreator.Env.Session hook (no process, no omp), and the program tests/support/bin/ccdelegate answers
// the fake omp's FAKE_OMP_DELEGATE hook with the same decisions.
//
// Knobs (Options; the delegate reads them from the environment):
//
//	BadFirst      CCFAKE_BAD_FIRST      the first hand-over lacks map.md; the repair after the refusal is right
//	BadCalls      CCFAKE_BAD_CALLS      the first try of turn 1 quotes words the person never said, and the first try of
//	                                    turn 3 is a confirm with a must-settle gap open: the factory refuses both and the
//	                                    repair in the same session is right
//	Broken        CCFAKE_BROKEN         every hand-over lacks map.md, in every session: the retry tokens run out
//	ReadFile      CCFAKE_READ_FILE      the first turn reads the first attachment of the index with read_file before it answers
//	DisagreeOnce  CCFAKE_DISAGREE_ONCE  the first hand-over says "a few messages", the comparison disagrees on
//	                                    it, the Context creator asks, and the second hand-over says 3
package ccfake

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

// Step is one host tool call.
type Step struct {
	Tool string         `json:"tool"`
	Args map[string]any `json:"args"`
}

// Options are the knobs of the fake.
type Options struct {
	BadFirst     bool
	BadCalls     bool
	Broken       bool
	DisagreeOnce bool
	ReadFile     bool
	// Cost is what each session reports in USD; 0 reports none.
	Cost float64
}

// FromEnv reads the knobs of the delegate.
func FromEnv(get func(string) string) Options {
	return Options{BadFirst: get("CCFAKE_BAD_FIRST") != "", BadCalls: get("CCFAKE_BAD_CALLS") != "", Broken: get("CCFAKE_BROKEN") != "",
		DisagreeOnce: get("CCFAKE_DISAGREE_ONCE") != "", ReadFile: get("CCFAKE_READ_FILE") != ""}
}

// Kind of a session, read from its first message.
const (
	KindCreator = "creator"
	KindSpec    = "spec"
	KindBuilder = "builder"
	KindCompare = "compare"
)

// KindOf says which role a first message is for.
func KindOf(prompt string) string {
	switch {
	case strings.Contains(prompt, "<turns_left>"):
		return KindCreator
	case strings.Contains(prompt, "<decisions>"):
		return KindSpec
	case strings.Contains(prompt, "<writers>"):
		return KindCompare
	}
	return KindBuilder
}

// Decide is the model's call for a session's first message, or, when toolError is not "", for the repair after
// the tool refused the last call with that text.
func Decide(prompt, toolError string, o Options) Step {
	switch KindOf(prompt) {
	case KindCreator:
		return creator(prompt, toolError, o)
	case KindSpec:
		return specWriter(prompt, toolError, o)
	case KindCompare:
		return compare(prompt, o)
	}
	return builder(prompt)
}

var (
	turnsLeftRe = regexp.MustCompile(`<turns_left>(\d+)</turns_left>`)
	creatorRe   = regexp.MustCompile(`(?m)^\[turn \d+\] CONTEXT CREATOR \((\w+)\):`)
	personRe    = regexp.MustCompile(`(?m)^\[turn (\d+)\] PERSON:`)
	firstRunRe  = regexp.MustCompile(`<first_run>(true|false)</first_run>`)
)

// section is the text between <tag> and </tag>.
func section(text, tag string) string {
	i := strings.Index(text, "<"+tag+">")
	j := strings.Index(text, "</"+tag+">")
	if i < 0 || j < i {
		return ""
	}
	return strings.Trim(text[i+len(tag)+2:j], "\n")
}

func creator(prompt, toolError string, o Options) Step {
	left := 1
	if m := turnsLeftRe.FindStringSubmatch(prompt); m != nil {
		fmt.Sscan(m[1], &left)
	}
	transcript := section(prompt, "transcript")
	people := lastPersonTurn(transcript)
	if o.ReadFile && !strings.Contains(prompt, "<tool_result>") && people == 0 {
		if path := firstAttachment(section(prompt, "index")); path != "" {
			return Step{Tool: "read_file", Args: map[string]any{"path": path}}
		}
	}
	moves := creatorRe.FindAllStringSubmatch(transcript, -1)
	lastMove := ""
	if len(moves) > 0 {
		lastMove = moves[len(moves)-1][1]
	}
	gaps := section(prompt, "builder_gaps")
	brief := section(prompt, "brief")
	answered := personAfterLastCreator(transcript)

	// handover is the call after the person accepted a confirm (or the last turn): the factory then has the
	// spec writer write the folder.
	handover := func(accepted bool) Step {
		args := map[string]any{"move": "confirm", "message": "Handing this over to be built.", "stage": "confirm"}
		if accepted {
			args["confirm_accepted"] = true
		}
		return Step{Tool: "contact_person", Args: args}
	}
	say := func(move, stage, message string, extra map[string]any) Step {
		args := map[string]any{"move": move, "message": message, "stage": stage}
		maps.Copy(args, extra)
		return Step{Tool: "contact_person", Args: args}
	}
	said := func(sectionName, text, quote string, turn int) map[string]any {
		return map[string]any{"section": sectionName, "text": text, "tag": "said", "quote": quote, "turn": turn}
	}
	switch {
	case left == 0:
		return handover(false)
	case gaps != "":
		askedSinceConfirm := false
		seenConfirm := false
		for _, m := range moves {
			seenConfirm = seenConfirm || m[1] == "confirm"
			askedSinceConfirm = askedSinceConfirm || (seenConfirm && m[1] == "ask")
		}
		switch {
		case lastMove == "confirm" && answered && askedSinceConfirm:
			return handover(true)
		case lastMove == "ask" && answered:
			return say("confirm", "confirm", "Summary of what changed: "+firstGap(gaps)+" Shall I hand this over to be built?", nil)
		}
		return say("ask", "specify", "One thing is still unclear: "+firstGap(gaps)+" What exactly should happen? I suggest exactly 3 messages. Is that right?", map[string]any{
			"recommended": "Yes, exactly 3 messages", "options": []any{"Yes, exactly 3 messages", "No, a different number"}})
	}
	switch people {
	case 0:
		quote := firstLine(brief)
		if o.BadCalls && toolError == "" {
			quote = "never said this"
		}
		read := ""
		if r := section(prompt, "tool_result"); r != "" {
			_, text, _ := strings.Cut(r, "\n")
			read = " I read " + readPathRe.FindStringSubmatch(r)[1] + ": " + firstLine(strings.TrimSpace(text)) + "."
		}
		return say("capture", "explore", "Thanks, I read your request ("+firstLine(brief)+") and the attachments."+read+" Tell me more.", map[string]any{
			"map_delta": map[string]any{"add": []any{said("Actors", "A sales rep who ticks chats.", quote, 0)}}})
	case 1:
		return say("mirror", "shape", "So unticking a chat stops its new messages. Right?", map[string]any{
			"map_delta": map[string]any{"add": []any{said("Journeys", "The rep unticks a chat and its messages stop.", lastPerson(transcript), 1)}},
			"gaps":      []any{map[string]any{"text": "Should messages already waiting from an unticked chat be dropped?", "tier": "must-settle"}}})
	case 2:
		if o.BadCalls && toolError == "" {
			return say("confirm", "confirm", "Shall I hand this over to be built?", nil)
		}
		return say("ask", "specify", "When a chat is unticked, should messages that are already waiting be dropped? I suggest yes, so \"yes\" accepts it.", map[string]any{
			"recommended": "Yes, drop them", "options": []any{"Yes, drop them", "No, keep them"}})
	case 3:
		return say("confirm", "confirm", "Summary: the chat picker and the outbox change. Shall I hand this over to be built?", map[string]any{
			"map_delta": map[string]any{"add": []any{map[string]any{"section": "Rules", "text": "Waiting messages of an unticked chat are dropped.", "tag": "accepted"}}},
			"gaps":      []any{map[string]any{"id": firstGapID(section(prompt, "gaps")), "status": "settled", "resolution": "dropped: the person said yes"}}})
	}
	if answered && lastMove == "confirm" && strings.HasPrefix(lastPerson(transcript), "No") {
		return say("mirror", "shape", "Understood. What would you like to change?", nil)
	}
	// The factory takes a plain answer to a hand-over (a conversation that was ready) for no acceptance: confirm again.
	if answered && lastMove == "confirm" && !handedOver(transcript) {
		return handover(true)
	}
	return say("confirm", "confirm", "Shall I hand this over to be built?", nil)
}

var gapIDRe = regexp.MustCompile(`\[(g\d+)\]`)

// firstGapID is the id of the first open gap the factory listed, "g1" when it listed none.
func firstGapID(gaps string) string {
	if m := gapIDRe.FindStringSubmatch(gaps); m != nil {
		return m[1]
	}
	return "g1"
}

var readPathRe = regexp.MustCompile(`=== (\S+) \(`)

// lastPersonTurn is the highest turn number of a PERSON line of the transcript, 0 when there is none: the turns
// the person has answered, even when the input shows only the last few.
func lastPersonTurn(transcript string) int {
	n := 0
	for _, m := range personRe.FindAllStringSubmatch(transcript, -1) {
		var v int
		fmt.Sscan(m[1], &v)
		n = max(n, v)
	}
	return n
}

// firstAttachment is the path of the first attachment the index lists, "" when it lists none.
func firstAttachment(index string) string {
	for line := range strings.SplitSeq(index, "\n") {
		if rest, ok := strings.CutPrefix(line, "- attachments/"); ok {
			path, _, _ := strings.Cut(rest, " ")
			return "attachments/" + path
		}
	}
	return ""
}

// lastPerson is the words of the last PERSON line of the transcript, cut to whole words within 40 characters.
func lastPerson(transcript string) string {
	last := ""
	for line := range strings.SplitSeq(transcript, "\n") {
		if _, after, ok := strings.Cut(line, "] PERSON: "); ok && strings.HasPrefix(line, "[turn ") {
			last = after
		}
	}
	return clip(last, 40)
}

// clip cuts s to whole words within n bytes: the factory matches quotes on word boundaries.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if i := strings.LastIndexByte(s[:n+1], ' '); i > 0 {
		return strings.TrimRight(s[:i], " ,.;:")
	}
	return s[:n]
}

// handedOver is true when the last message of the Context creator is the hand-over the person was told.
func handedOver(transcript string) bool {
	last := ""
	for line := range strings.SplitSeq(transcript, "\n") {
		if strings.Contains(line, "CONTEXT CREATOR (") {
			last = line
		}
	}
	return strings.Contains(last, "Handing this over to be built.")
}

func personAfterLastCreator(transcript string) bool {
	lines := strings.Split(transcript, "\n")
	for _, line := range slices.Backward(lines) {
		if strings.Contains(line, "CONTEXT CREATOR (") {
			return false
		}
		if strings.Contains(line, "] PERSON:") {
			return true
		}
	}
	return false
}

func firstGap(gaps string) string {
	line, _, _ := strings.Cut(gaps, "\n")
	return strings.TrimPrefix(line, "- ")
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return clip(line, 60)
}

func without(files []any, path string) []any {
	var out []any
	for _, f := range files {
		if f.(map[string]any)["path"] != path {
			out = append(out, f)
		}
	}
	return out
}

var reqIDRe = regexp.MustCompile(`(?m)^(R\d+):`)

func requirementIDs(prompt string) []string {
	var ids []string
	for _, m := range reqIDRe.FindAllStringSubmatch(section(prompt, "requirements"), -1) {
		ids = append(ids, m[1])
	}
	return ids
}

func builder(prompt string) Step {
	var reqs []any
	for _, id := range requirementIDs(prompt) {
		reqs = append(reqs, map[string]any{"requirement": id, "tests": []any{map[string]any{
			"name": "test " + id, "given": "the app is running", "when": "the user does what " + id + " says", "then": "the visible result " + id + " names happens"}}})
	}
	return Step{Tool: "tests", Args: map[string]any{"requirements": reqs}}
}

// specWriter is the spec writer's call: the change folder without map.md (the factory writes it). The first
// folder of a DisagreeOnce run says "a few messages"; once builders disagreed (<builder_gaps>) it says 3.
func specWriter(prompt, toolError string, o Options) Step {
	firstRun := section(prompt, "scenario") != "" && strings.Contains(prompt, "<first_run>true</first_run>")
	vague := o.DisagreeOnce && !strings.Contains(prompt, "<builder_gaps>")
	files := without(Folder(firstRun, vague), "map.md")
	if o.Broken || (o.BadFirst && toolError == "" && !strings.Contains(prompt, "<last_errors>")) {
		files = without(files, "decisions.md")
	}
	return Step{Tool: "change", Args: map[string]any{"files": files}}
}

func compare(prompt string, o Options) Step {
	ids := requirementIDs(prompt)
	vague := strings.Contains(prompt, "a few messages")
	var verdicts []any
	for i, id := range ids {
		verdict, reason := "agree", "the writers accept the same behaviour"
		if o.DisagreeOnce && vague && i == len(ids)-1 {
			verdict, reason = "disagree", "one writer expects 2 messages dropped and another 5: how many is \"a few\"?"
		}
		verdicts = append(verdicts, map[string]any{"requirement": id, "verdict": verdict, "reason": reason})
	}
	return Step{Tool: "verdicts", Args: map[string]any{"requirements": verdicts}}
}

// Session is an in-process omp: it runs the model's calls through the session's OnCall the way omprpc's
// driver does (a refused call is answered and the model tries again, up to MaxRejections; an accepted final
// call ends the session; the result of a call that is not final is shown to the model in the next prompt, in
// <tool_result>) and reports a usage of o.Cost. decide is Decide with the options bound, or a test's own.
func Session(decide func(prompt, toolError string) Step, o Options) func(omprpc.Spec) omprpc.Outcome {
	return func(spec omprpc.Spec) omprpc.Outcome {
		out := omprpc.Outcome{Status: omprpc.StatusNoCall, Calls: []omprpc.Call{}}
		if o.Cost > 0 {
			out.Usage = []omprpc.ModelUsage{{Model: "fake-model", Input: 10, Output: 5, CacheRead: 3, CacheWrite: 2, Reasoning: 4, CostUSD: o.Cost}}
		}
		prompt, toolError, rejections := spec.Prompt, "", 0
		for range 100 {
			step := decide(prompt, toolError)
			out.Turns++
			ok, message, final := spec.OnCall(step.Tool, step.Args)
			out.Calls = append(out.Calls, omprpc.Call{Tool: step.Tool, Args: step.Args, OK: ok, Message: message})
			switch {
			case ok && final:
				out.Status, out.Detail = omprpc.StatusAccepted, message
				return out
			case !ok && final:
				out.Status, out.Detail = omprpc.StatusRejected, message
				return out
			case !ok:
				rejections++
				toolError = message
				if rejections > spec.MaxRejections {
					out.Status, out.Detail = omprpc.StatusRejected, message
					return out
				}
			default:
				prompt += "\n<tool_result>\n" + message + "\n</tool_result>\n"
				toolError = ""
			}
		}
		out.Detail = "the fake model made 100 calls"
		return out
	}
}

// Default is Session with Decide and the options.
func Default(o Options) func(omprpc.Spec) omprpc.Outcome {
	return Session(func(prompt, toolError string) Step { return Decide(prompt, toolError, o) }, o)
}

// Delegate is the program of the fake omp's FAKE_OMP_DELEGATE: the prompt, `TOOL ERROR: ...` after a refusal
// or `TOOL RESULT: ...` after a call that was not final arrives on stdin and one JSON step goes to stdout (a
// step with no tool ends the session). The fake omp starts the delegate afresh for each call, so it keeps the
// Context creator's last prompt, with the tool results so far, in dir.
func Delegate(stdin []byte, get func(string) string, dir string) ([]byte, error) {
	text := string(stdin)
	last := filepath.Join(dir, "last-creator-prompt.txt")
	toolError := ""
	earlier := func() (string, error) {
		b, err := os.ReadFile(last)
		if err != nil {
			return "", fmt.Errorf("a refusal or a result with no earlier prompt: %v", err)
		}
		return string(b), nil
	}
	if rest, ok := strings.CutPrefix(text, "TOOL ERROR: "); ok {
		toolError = rest
		var err error
		if text, err = earlier(); err != nil {
			return nil, err
		}
	} else if rest, ok := strings.CutPrefix(text, "TOOL RESULT: "); ok {
		if rest == "accepted" {
			return json.Marshal(Step{})
		}
		var err error
		if text, err = earlier(); err != nil {
			return nil, err
		}
		text += "\n<tool_result>\n" + rest + "\n</tool_result>\n"
		if err := os.WriteFile(last, []byte(text), 0o644); err != nil {
			return nil, err
		}
	} else if k := KindOf(text); k == KindCreator || k == KindSpec {
		if err := os.WriteFile(last, stdin, 0o644); err != nil {
			return nil, err
		}
	}
	return json.Marshal(Decide(text, toolError, FromEnv(get)))
}
