package tdd

import (
	"fmt"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/mutate"
)

// A mutant that survived the mutation check of final sends the run back to red in mutant mode
// (model.RepairFromMutation). The core made the mutant by changing one span of one production
// file of the candidate; red writes one new test that fails with the mutant in and passes without
// it. Green is never visited: no production code changes, so the step after red is final.

// MutantMode is the tdd mode a surviving mutant puts red in.
const MutantMode = "mutant"

// The mutation check's caps: at most this many mutants run, and no new one starts once this much CPU
// was spent, whichever comes first. A candidate that reaches a cap is not failed; the share of
// mutants killed is recorded.
const (
	MutationMaxMutants = 30
	MutationCPU        = 60 * time.Second
)

// Outcomes of the mutation check, as the record of final names them.
const (
	MutationAllKilled    = "all-killed"
	MutationCapped       = "capped"
	MutationNoChanges    = "no-changes"
	MutationNoMutants    = "no-mutants"
	MutationNotSupported = "not-supported"
	MutationSurvived     = "survived"
)

// MutationResult is what the mutation check of one tip found. Record is kept in the run's final
// record; Survivor is the mutant record red is given when a mutant survived, nil otherwise.
type MutationResult struct {
	Record   map[string]any
	Survivor map[string]any
	// Ref is the evidence the check was stored as.
	Ref map[string]any
}

// MutationHost is a Host that can mutate the Go lines a candidate changed and run the unit tier
// against each mutant. A Host that is not one skips the check.
type MutationHost interface {
	// Mutate makes mutants of the production lines the run changed since its base commit up to tip,
	// tries the mutants named in first before the rest, leaves out the ones named in skip (claimed
	// equivalent), and stops at the first survivor or the caps.
	Mutate(repo Repo, tip string, first, skip []string) (MutationResult, error)
}

// MutantHost is a Host that can run a tier on a commit with one mutant in.
type MutantHost interface {
	// RunTierMutated is RunTier on a checkout of the commit in which one file has a span replaced.
	RunTierMutated(commit, tier string, argv []string, name string, m Mutation) (Outcome, error)
}

// Mutation is one span of one file of a commit, replaced: bytes [Start, End) of File, which read
// Original, become Repl. A file that reads otherwise is not the file the mutant was made from.
type Mutation struct {
	File       string
	Start, End int
	Original   string
	Repl       string
}

// Apply is src with the span replaced; it refuses a src the span does not fit.
func (m Mutation) Apply(src []byte) ([]byte, error) {
	if m.Start < 0 || m.End < m.Start || m.End > len(src) || string(src[m.Start:m.End]) != m.Original {
		return nil, fmt.Errorf("%s does not hold %q at bytes %d-%d: it is not the file the mutant was made from", m.File, m.Original, m.Start, m.End)
	}
	out := make([]byte, 0, len(src)-(m.End-m.Start)+len(m.Repl))
	out = append(out, src[:m.Start]...)
	out = append(out, m.Repl...)
	return append(out, src[m.End:]...), nil
}

// MutantRecord is the tdd record's `mutant`: what red is told about a survivor, and what the core
// needs to make the mutant again. span is the bytes of the file the mutant replaces.
func MutantRecord(m mutate.Mutant, span, candidate string) map[string]any {
	return map[string]any{
		"description": m.Describe(), "file": m.File, "function": m.Function, "operator": m.Kind,
		"line": m.Line, "original": m.Original, "mutated": m.Mutated, "fingerprint": m.Fingerprint(),
		"start": m.Start, "end": m.End, "span": span, "repl": m.Repl, "candidate": candidate,
	}
}

// MutationOf is the mutation a mutant record stands for.
func MutationOf(record map[string]any) Mutation {
	return Mutation{File: model.Str(record["file"]), Start: model.Int(record["start"]), End: model.Int(record["end"]),
		Original: model.Str(record["span"]), Repl: model.Str(record["repl"])}
}

// mutantContext is what red sees of the mutant: where it is and what it changes, nothing of how
// the core runs it.
func mutantContext(record map[string]any) any {
	if record == nil {
		return nil
	}
	return pick(record, "description", "file", "line", "function", "operator", "original", "mutated")
}

// mutantKilled records the test that killed the mutant: it failed with the mutant in (out) and passed
// on the candidate without it (clean). The test is an item of its own, done; no production code
// changed, so the next step is the final run, which pins the new candidate.
func (e Engine) mutantKilled(l lane, target map[string]any, testFile, snapshot string, out, clean Outcome) (string, error) {
	tdd := l.tdd
	id := target["id"]
	target["status"] = "done"
	fingerprint := model.Str(model.Obj(tdd["mutant"])["fingerprint"])
	cycle := model.Int(tdd["cycle"]) + 1
	tdd["cycle"], tdd["red"], tdd["current"], tdd["last_item"] = cycle, nil, nil, id
	tdd["no_cheat"], tdd["step"], tdd["mode"], tdd["mutant"] = true, "final", "initial", nil
	tdd["history"] = append(model.List(tdd["history"]), map[string]any{
		"kind": "mutation-kill", "cycle": cycle, "item_id": id, "open": false, "mutant": fingerprint,
		"red": out.Ref, "green_tests": clean.Ref, "green_lint": nil, "refactor_tests": nil, "refactor_lint": nil,
		"commits": map[string]any{"red": snapshot, "green": nil, "refactor": nil}})
	accepted(tdd, "red")
	if err := e.Host.Save("tdd-red", map[string]any{"commit": snapshot, "item": id, "evidence": out.Ref, "mutant": fingerprint}); err != nil {
		return "", err
	}
	return fmt.Sprintf("mutant killed by %s: commit %.12s; the final run is next", testFile, snapshot), nil
}

// MaxEquivalentClaims is how many surviving mutants one run may have claimed equivalent. A claim
// takes the mutant out of the check; the cap keeps it from becoming a way round the check.
const MaxEquivalentClaims = 3

// EquivalentClaims are the mutants the run's workers claimed equivalent, in order: each
// {fingerprint, mutant, reason, role}.
func EquivalentClaims(tdd map[string]any) []any { return model.List(tdd["mutation_equivalent"]) }

// ClaimedFingerprints are the fingerprints of the claims, which the mutation check skips.
func ClaimedFingerprints(tdd map[string]any) []string {
	claims := EquivalentClaims(tdd)
	out := make([]string, len(claims))
	for i, c := range claims {
		out[i] = model.Str(model.Obj(c)["fingerprint"])
	}
	return out
}

// MutantEquivalent is the worker's answer to a surviving mutant that no input can tell from the
// original: red's in a tdd run, the engineer's in a deep one. The claim is recorded with its reason
// (the reviewers judge it), the mutant is cleared, and the run goes back to final, whose mutation
// check skips the claimed mutant. The send-back that put the worker here is refunded: a claim is
// not a repair, and repairs the claims cost would pause a run that did nothing wrong. A worktree the
// worker left dirty from attempts at a killing test is reset to the last good commit.
func (e Engine) MutantEquivalent(args map[string]any) (string, error) {
	if e.Lane != nil {
		return "", fmt.Errorf("mutant_equivalent is not available to a lane: a mutant survives the merged candidate, not a unit")
	}
	step, event := "red", "red-failed"
	if model.IsDeep(e.Run) {
		step, event = EngineerStep, "tdd-engineer-failed"
	}
	l, err := e.enter(step)
	if err != nil {
		return "", err
	}
	if err := e.atLastGood(l, false); err != nil {
		return "", err
	}
	tdd := l.tdd
	refuse := func(check, message string) (string, error) {
		return e.refuse(l, step, event, check, message, refusal{tail: []string{message}})
	}
	mutant := model.Obj(tdd["mutant"])
	if model.Str(tdd["mode"]) != MutantMode || mutant == nil {
		return refuse("mutant-equivalent", "no mutant is pending: mutant_equivalent answers a mutant that survived the final check")
	}
	claims := EquivalentClaims(tdd)
	if len(claims) >= MaxEquivalentClaims {
		return refuse("mutant-equivalent-cap", fmt.Sprintf("this run already claimed %d mutants equivalent, the most it may; "+
			"write a test that kills this one (%s), or escalate", len(claims), model.Str(mutant["description"])))
	}
	claim := map[string]any{"fingerprint": mutant["fingerprint"], "mutant": mutant["description"],
		"reason": strings.TrimSpace(model.Str(args["reason"])), "role": step}
	if err := l.repo.ResetHard(model.Str(tdd["last_good_commit"])); err != nil {
		return "", err
	}
	b := model.Obj(e.Run["budgets"])
	b["repairs_used"] = max(model.Int(b["repairs_used"])-1, 0)
	tdd["mutation_equivalent"] = append(claims, claim)
	tdd["mutant"], tdd["findings"] = nil, nil
	tdd["no_cheat"], tdd["step"], tdd["mode"] = true, "final", "initial"
	accepted(tdd, step)
	if err := e.Host.Save("mutant-equivalent", map[string]any{"fingerprint": claim["fingerprint"], "mutant": claim["mutant"],
		"reason": claim["reason"], "role": step, "claims": len(claims) + 1, "repairs_used": model.Int(b["repairs_used"])}); err != nil {
		return "", err
	}
	return fmt.Sprintf("mutant claimed equivalent (%d of %d claims): the final run is next", len(claims)+1, MaxEquivalentClaims), nil
}
