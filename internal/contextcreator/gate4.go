package contextcreator

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/change"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

// BuilderTest is one scenario a builder would test.
type BuilderTest struct {
	Name  string `json:"name"`
	Given string `json:"given"`
	When  string `json:"when"`
	Then  string `json:"then"`
}

// BuilderRequirement is what a builder would test for one requirement.
type BuilderRequirement struct {
	Requirement string        `json:"requirement"`
	Tests       []BuilderTest `json:"tests"`
}

// Verdict is the comparison's answer for one requirement.
type Verdict struct {
	Requirement string `json:"requirement"`
	Verdict     string `json:"verdict"`
	Reason      string `json:"reason"`
}

// Verdicts are the two answers of a comparison.
const (
	Agree    = "agree"
	Disagree = "disagree"
)

// CheckBuilder judges the arguments of a call of the `tests` tool: every requirement id exactly once, each
// with at least one test that has a name, a WHEN and a THEN.
func CheckBuilder(args map[string]any, ids []string) ([]BuilderRequirement, error) {
	if err := TestsTool.Check(args); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var in struct {
		Requirements []BuilderRequirement `json:"requirements"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("wrong field type: %v", err)
	}
	got := make([]string, len(in.Requirements))
	for i, r := range in.Requirements {
		got[i] = r.Requirement
	}
	if err := exactlyOnce("requirements", got, ids); err != nil {
		return nil, err
	}
	for _, r := range in.Requirements {
		if len(r.Tests) == 0 {
			return nil, fmt.Errorf("requirement %s has no tests", r.Requirement)
		}
		for i, t := range r.Tests {
			if strings.TrimSpace(t.Name) == "" || strings.TrimSpace(t.When) == "" || strings.TrimSpace(t.Then) == "" {
				return nil, fmt.Errorf("test %d of requirement %s needs a name, a when and a then", i+1, r.Requirement)
			}
		}
	}
	return in.Requirements, nil
}

// CheckVerdicts judges the arguments of a call of the `verdicts` tool: every requirement id exactly once, each
// agree or disagree with a reason.
func CheckVerdicts(args map[string]any, ids []string) ([]Verdict, error) {
	if err := VerdictsTool.Check(args); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var in struct {
		Requirements []Verdict `json:"requirements"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return nil, fmt.Errorf("wrong field type: %v", err)
	}
	got := make([]string, len(in.Requirements))
	for i, r := range in.Requirements {
		got[i] = r.Requirement
	}
	if err := exactlyOnce("requirements", got, ids); err != nil {
		return nil, err
	}
	for _, v := range in.Requirements {
		if strings.TrimSpace(v.Reason) == "" {
			return nil, fmt.Errorf("requirement %s: give a reason", v.Requirement)
		}
	}
	return in.Requirements, nil
}

func exactlyOnce(what string, got, want []string) error {
	seen := map[string]int{}
	for _, g := range got {
		seen[g]++
	}
	var bad []string
	for _, g := range got {
		if !slices.Contains(want, g) {
			bad = append(bad, fmt.Sprintf("unknown id %q", g))
		}
	}
	for _, w := range want {
		switch seen[w] {
		case 0:
			bad = append(bad, fmt.Sprintf("%s is missing", w))
		case 1:
		default:
			bad = append(bad, fmt.Sprintf("%s appears %d times", w, seen[w]))
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("%s: %s", what, strings.Join(bad, ", "))
	}
	return nil
}

// builderRun is what one builder session gave back.
type builderRun struct {
	tests  []BuilderRequirement
	usage  SessionUsage
	status string
	detail string
	err    error
}

func (b builderRun) ok() bool {
	return b.err == nil && b.status == omprpc.StatusAccepted && b.tests != nil
}

// runGates is gate 4: K builders, each of which sees only the change folder and the living specs, write the
// scenarios they would test for every requirement, and one comparison marks each requirement agree or
// disagree. All agree: the conversation is ready. Otherwise the gaps are saved and the conversation goes back to
// drafting. sentBack is true when the builders disagreed.
func (e *Engine) runGates(st *State, res *Result) (sentBack bool, err error) {
	folder, err := e.readDraft(st)
	if err != nil {
		return false, err
	}
	now := e.Now()
	if st.Gates == nil {
		g := change.Check(folder, st.FirstRun)
		st.Gates = &GateResult{Gate1: g.Gate1, Gate2: g.Gate2, Gate3: g.Gate3, Requirements: g.Requirements,
			Warnings: nonNil(g.VagueWarnings), Notes: nonNil(g.Notes), At: now.UTC().Format(time.RFC3339)}
	}
	reqs := folder.Requirements()
	ids := change.IDs(reqs)
	if len(reqs) == 0 {
		// A change with no behaviour (skip_specs) has nothing for builders to test.
		st.Gates.Gate4, st.Gates.Builders, st.Gates.Detail = Agree, 0, "no requirement: nothing for builders to test (skip_specs)"
		return false, e.ready(st, res)
	}
	fr, _, err := e.frameOf(st)
	if err != nil {
		return false, err
	}
	var specs []namedText
	for _, s := range fr.Specs {
		specs = append(specs, namedText{name: s.Capability + "/spec.md", text: s.Text})
	}
	living, rendered, index := fileBlock(specs, "living-specs/"), folder.Render(), change.Index(reqs)

	files := make([]sessionFiles, e.Builders)
	for i := range files {
		if files[i], err = e.sessionFiles(st, KindBuilder); err != nil {
			return false, err
		}
	}
	runs := make([]builderRun, e.Builders)
	var wg sync.WaitGroup
	for i := range runs {
		wg.Go(func() {
			runs[i] = e.runBuilder(st, files[i], rendered, index, living, ids)
		})
	}
	wg.Wait()
	var failed []string
	rateLimited := false
	for i, r := range runs {
		if r.usage.Kind != "" {
			st.addUsage(r.usage)
		}
		if !r.ok() {
			detail := r.detail
			if r.err != nil {
				detail = r.err.Error()
			}
			failed = append(failed, fmt.Sprintf("builder %d ended %q: %s", i+1, r.status, detail))
			rateLimited = rateLimited || r.status == omprpc.StatusRateLimited
		}
	}
	if len(failed) > 0 {
		return false, e.gate4Error(st, now, "gate 4 could not finish: "+strings.Join(failed, "; "), rateLimited)
	}

	var writers strings.Builder
	for i, r := range runs {
		b, _ := json.MarshalIndent(map[string]any{"requirements": r.tests}, "", "  ")
		fmt.Fprintf(&writers, "=== writer %d ===\n%s\n\n", i+1, b)
	}
	cfiles, err := e.sessionFiles(st, KindComparison)
	if err != nil {
		return false, err
	}
	prompt, err := render(compareTurnFile, map[string]string{"Change": rendered, "Requirements": index, "Writers": writers.String()})
	if err != nil {
		return false, err
	}
	var verdicts []Verdict
	onCall := func(name string, args map[string]any) (bool, string, bool) {
		if name != "verdicts" {
			return false, fmt.Sprintf("unknown tool %q: the only tool is verdicts", name), false
		}
		v, err := CheckVerdicts(args, ids)
		if err != nil {
			return false, err.Error(), false
		}
		verdicts = v
		return true, "accepted", true
	}
	began := e.Now()
	outcome, err := e.run(st, cfiles, compareSystemFile, prompt, []map[string]any{VerdictsTool.Def()}, onCall, builderModelTurns)
	if err != nil {
		return false, err
	}
	st.addUsage(usageOf(KindComparison, st.Config.promptOf(compareSystemFile), st.Turns, outcome, began))
	if outcome.Status != omprpc.StatusAccepted || verdicts == nil {
		return false, e.gate4Error(st, now, fmt.Sprintf("gate 4 could not finish: the comparison ended %q: %s", outcome.Status, outcome.Detail),
			outcome.Status == omprpc.StatusRateLimited)
	}

	var gaps []BuilderGap
	for _, v := range verdicts {
		if v.Verdict != Disagree {
			continue
		}
		for _, r := range reqs {
			if r.ID == v.Requirement {
				gaps = append(gaps, BuilderGap{Requirement: r.ID, Spec: r.Spec, Name: r.Name, Reason: v.Reason})
			}
		}
	}
	st.Gates.Builders, st.Gates.Detail = e.Builders, ""
	if len(gaps) == 0 {
		st.Gates.Gate4 = Agree
		return false, e.ready(st, res)
	}
	st.Gates.Gate4, st.BuilderGaps = Disagree, gaps
	st.Gates.Detail = fmt.Sprintf("the builders disagree on %d of %d requirements", len(gaps), len(reqs))
	if err := e.releaseHandover(st, true); err != nil {
		return false, err
	}
	st.Status, st.Accepted, st.AcceptedBy = StatusDrafting, false, ""
	st.Next, st.PausedFor = NextTurn, PausedPerson
	_ = e.logEvent(st, LogEvent{Type: LogGateResult, Gate: "4", Passed: new(false), Detail: st.Gates.Detail}, e.Now())
	res.note("\nGate 4: %s. Gaps:\n%s\n", st.Gates.Detail, gapsText(gaps))
	if st.Turns < st.MaxTurns {
		st.PausedFor = ""
		res.note("The Context creator takes them to you next.\n")
	} else {
		res.note("No turns are left (%d of %d): raise --max-turns on `reply` to go on.\n", st.Turns, st.MaxTurns)
	}
	return true, e.store.Save(st, e.Now())
}

// gate4Error is gate 4 that could not finish: a builder or the comparison failed. The draft stays and resume
// runs gate 4 again.
type gate4Error struct {
	msg         string
	rateLimited bool
}

func (g *gate4Error) Error() string { return g.msg }

func (e *Engine) gate4Error(st *State, now time.Time, detail string, rateLimited bool) error {
	st.Gates.Gate4, st.Gates.Detail, st.Gates.At = "error", detail, now.UTC().Format(time.RFC3339)
	return &gate4Error{msg: detail, rateLimited: rateLimited}
}

func (e *Engine) runBuilder(st *State, files sessionFiles, rendered, index, living string, ids []string) builderRun {
	prompt, err := render(builderTurnFile, map[string]string{"Change": rendered, "Requirements": index, "LivingSpecs": living})
	if err != nil {
		return builderRun{err: err, status: omprpc.StatusError}
	}
	var tests []BuilderRequirement
	onCall := func(name string, args map[string]any) (bool, string, bool) {
		if name != "tests" {
			return false, fmt.Sprintf("unknown tool %q: the only tool is tests", name), false
		}
		t, err := CheckBuilder(args, ids)
		if err != nil {
			return false, err.Error(), false
		}
		tests = t
		return true, "accepted", true
	}
	began := e.Now()
	// run reads the state only for its id and folder; the builders run side by side.
	outcome, err := e.run(st, files, builderSystemFile, prompt, []map[string]any{TestsTool.Def()}, onCall, builderModelTurns)
	if err != nil {
		return builderRun{err: err, status: omprpc.StatusError}
	}
	return builderRun{tests: tests, usage: usageOf(KindBuilder, st.Config.promptOf(builderSystemFile), st.Turns, outcome, began), status: outcome.Status, detail: outcome.Detail}
}

// ready ends gate 4 in agreement: the held handover message reaches the person and the conversation waits
// for the opener to confirm.
func (e *Engine) ready(st *State, res *Result) error {
	st.Gates.Gate4 = Agree
	st.BuilderGaps = nil
	st.Status, st.PausedFor, st.Next = StatusReady, PausedReady, ""
	st.Pending = nil
	if st.Handover != nil {
		st.Handover.Message = problemPrefix(st) + st.Handover.Message
	}
	handover := st.Handover
	if err := e.releaseHandover(st, false); err != nil {
		return err
	}
	_ = e.logEvent(st, LogEvent{Type: LogGateResult, Gate: "4", Passed: new(true), Detail: st.Gates.Detail}, e.Now())
	_ = e.logEvent(st, LogEvent{Type: LogReady}, e.Now())
	if err := e.store.Save(st, e.Now()); err != nil {
		return err
	}
	if handover != nil {
		res.Outputs = append(res.Outputs, Output{Handover: true,
			Contact: &Contact{Move: handover.Move, Turn: handover.N, Message: strings.TrimRight(handover.Message, "\n")}})
	}
	folder, err := e.readDraft(st)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("\nReady: the change folder passes the four gates")
	if st.Gates.Builders > 0 {
		fmt.Fprintf(&b, " (%d builders agree on all %d requirements)", st.Gates.Builders, st.Gates.Requirements)
	}
	b.WriteString(".\n")
	if caps := change.Capabilities(folder.Files["proposal.md"]); len(caps) > 0 {
		fmt.Fprintf(&b, "Capabilities: %s\n", strings.Join(caps, ", "))
	}
	if n := len(st.Gates.Warnings); n > 0 {
		fmt.Fprintf(&b, "Warnings: %d vague word(s) in scenarios (t12-cc show --id %s lists them)\n", n, st.ID)
	}
	res.Outputs = append(res.Outputs, Output{Note: b.String()})
	var local strings.Builder
	fmt.Fprintf(&local, "Cost so far: %s over %d sessions\n", dollars(st.Cost()), len(st.Usage))
	fmt.Fprintf(&local, "Only %s can confirm. To hand it to the factory:\n  t12-cc confirm --home %s --id %s\n", st.Opener, e.Home, st.ID)
	res.Outputs = append(res.Outputs, Output{Note: local.String(), Local: true})
	return nil
}
