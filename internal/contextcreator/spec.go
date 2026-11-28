package contextcreator

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/change"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

// ChangeReply is an accepted call of the `change` tool: the folder, map.md included, and the result of gates 1 to
// 3 on it.
type ChangeReply struct {
	Files []change.File
	Gates change.Gates
}

// CheckChange judges the arguments of one call of the `change` tool: the schema, files that make a folder (safe
// relative paths, none twice, no file that is also a folder), then gates 1 to 3. map.md is the factory's: it is
// written from the map in the state (mapMarkdown), replacing any map.md the call has. The error lists every
// failure so the spec writer can repair the folder in the same session.
func CheckChange(args map[string]any, firstRun bool, mapMarkdown string) (ChangeReply, error) {
	var r ChangeReply
	if err := ChangeTool.Check(args); err != nil {
		return r, schemaError(ChangeTool, args, err)
	}
	data, err := json.Marshal(args)
	if err != nil {
		return r, err
	}
	var raw struct {
		Files []struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		} `json:"files"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return r, callError("schema", "", "wrong field type: %v", err)
	}
	for _, f := range raw.Files {
		if f.Path != "map.md" {
			r.Files = append(r.Files, change.File{Path: f.Path, Content: f.Content})
		}
	}
	r.Files = append(r.Files, change.File{Path: "map.md", Content: mapMarkdown})
	if err := change.ValidateFiles(r.Files); err != nil {
		return r, callError("change-files", "files", "%v", err)
	}
	r.Gates = change.Check(change.FromFiles(r.Files), firstRun)
	if !r.Gates.Passed() {
		return r, gateRefusal(r.Gates)
	}
	return r, nil
}

// gateRefusal is the refusal of a folder that fails gates 1 to 3: every failure, one per line.
func gateRefusal(g change.Gates) *CallError {
	var errs []GateError
	for _, f := range g.Errors {
		errs = append(errs, GateError{Gate: strconv.Itoa(f.Gate), Rule: f.Rule, Path: f.Path, Message: f.Message})
	}
	c := callErrors(errs...)
	c.GateRefused = true
	c.text = fmt.Sprintf("the change folder fails %d check(s); fix every one and call change again with the whole folder:\n- %s",
		len(g.Failures), strings.Join(g.Failures, "\n- "))
	return c
}

// specInput is what the spec writer's input template is filled with: everything the conversation settled (the
// map, the gaps and decisions) and the evidence behind it (the whole transcript, the brief, the attachments, the
// project frame and the living specs), in full.
type specInput struct {
	FirstRun    bool
	Brief       string
	Attachments string
	Project     string
	LivingSpecs string
	Map         string
	Decisions   string
	Transcript  string
	Forced      bool
	BuilderGaps string
	Errors      string
}

// runSpec runs one spec-writer session: it builds the change folder from the state, with the transcript as
// evidence. It returns the accepted folder, or a *sessionFail that says how the session ended; the session's usage
// is in the state either way.
func (e *Engine) runSpec(st *State) (*ChangeReply, *sessionFail, error) {
	fr, _, err := e.frameOf(st)
	if err != nil {
		return nil, nil, err
	}
	turns, err := e.store.Transcript(st.ID)
	if err != nil {
		return nil, nil, err
	}
	attachments, err := e.attachments(st)
	if err != nil {
		return nil, nil, err
	}
	var specs []namedText
	for _, s := range fr.Specs {
		specs = append(specs, namedText{name: s.Capability + "/spec.md", text: s.Text})
	}
	decisions := DecisionsText(st.Gaps)
	if decisions == "" {
		decisions = "(none)"
	}
	prompt, err := render(specTurnFile, specInput{
		FirstRun: st.FirstRun, Brief: strings.TrimRight(st.Request, "\n"), Attachments: fileBlock(attachments, "attachments/"),
		Project: projectText(fr.Has, fr.Project), LivingSpecs: fileBlock(specs, "living-specs/"), Map: MapText(st.Map),
		Decisions: decisions, Transcript: renderTranscript(turns, 1), Forced: st.Forced, BuilderGaps: gapsText(st.BuilderGaps),
		Errors: errorsText(st.Errors),
	})
	if err != nil {
		return nil, nil, err
	}
	files, err := e.sessionFiles(st, KindSpec)
	if err != nil {
		return nil, nil, err
	}
	mapMD := MapMarkdown(st.Map)
	var accepted *ChangeReply
	var last *CallError
	onCall := func(name string, args map[string]any) (bool, string, bool) {
		if name != "change" {
			return false, fmt.Sprintf("unknown tool %q: the only tool is change", name), false
		}
		reply, err := CheckChange(args, st.FirstRun, mapMD)
		if err != nil {
			ce, _ := err.(*CallError)
			if ce == nil {
				ce = callError("call", "", "%v", err)
			}
			last = ce
			return false, err.Error(), false
		}
		accepted = &reply
		return true, "accepted", true
	}
	began := e.Now()
	outcome, err := e.run(st, files, SpecSystemFile, prompt, []map[string]any{ChangeTool.Def()}, onCall, creatorModelTurns)
	if err != nil {
		return nil, nil, err
	}
	st.addUsage(usageOf(KindSpec, st.Config.promptOf(SpecSystemFile), st.Turns, outcome, began))
	if outcome.Status != omprpc.StatusAccepted || accepted == nil {
		fail := &sessionFail{status: outcome.Status, detail: outcome.Detail, what: "the spec writer's session"}
		if last != nil {
			fail.errs = last.Errors
			fail.gateRefused = outcome.Status == omprpc.StatusRejected && last.GateRefused
		}
		return nil, fail, nil
	}
	return accepted, nil, nil
}

// applySpec keeps the folder the spec writer made as the draft; gate 4 runs next.
func (e *Engine) applySpec(st *State, r *ChangeReply, now time.Time) error {
	if err := e.writeDraft(st, r.Files); err != nil {
		return err
	}
	g := r.Gates
	st.Gates = &GateResult{Gate1: g.Gate1, Gate2: g.Gate2, Gate3: g.Gate3, Requirements: g.Requirements,
		Warnings: nonNil(g.VagueWarnings), Notes: nonNil(g.Notes), At: now.UTC().Format(time.RFC3339)}
	st.Errors = nil
	_ = e.logEvent(st, LogEvent{Type: LogGateResult, Gate: "1-3", Passed: new(true)}, now)
	st.Next = NextGate4
	return nil
}
