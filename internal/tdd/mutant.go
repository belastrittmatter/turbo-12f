package tdd

import (
	"fmt"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/mutate"
)

const MutantMode = "mutant"

const (
	MutationMaxMutants = 30
	MutationCPU        = 60 * time.Second
)

const (
	MutationAllKilled    = "all-killed"
	MutationCapped       = "capped"
	MutationNoChanges    = "no-changes"
	MutationNoMutants    = "no-mutants"
	MutationNotSupported = "not-supported"
	MutationSurvived     = "survived"
)

type MutationResult struct {
	Record   map[string]any
	Survivor map[string]any
	Ref      map[string]any
}

type MutationHost interface {
	Mutate(repo Repo, tip string, first, skip []string) (MutationResult, error)
}

type MutantHost interface {
	RunTierMutated(commit, tier string, argv []string, name string, m Mutation) (Outcome, error)
}

type Mutation struct {
	File       string
	Start, End int
	Original   string
	Repl       string
}

func (m Mutation) Apply(src []byte) ([]byte, error) {
	if m.Start < 0 || m.End < m.Start || m.End > len(src) || string(src[m.Start:m.End]) != m.Original {
		return nil, fmt.Errorf("%s does not hold %q at bytes %d-%d: it is not the file the mutant was made from", m.File, m.Original, m.Start, m.End)
	}
	out := make([]byte, 0, len(src)-(m.End-m.Start)+len(m.Repl))
	out = append(out, src[:m.Start]...)
	out = append(out, m.Repl...)
	return append(out, src[m.End:]...), nil
}

func MutantRecord(m mutate.Mutant, span, candidate string) map[string]any {
	return map[string]any{
		"description": m.Describe(), "file": m.File, "function": m.Function, "operator": m.Kind,
		"line": m.Line, "original": m.Original, "mutated": m.Mutated, "fingerprint": m.Fingerprint(),
		"start": m.Start, "end": m.End, "span": span, "repl": m.Repl, "candidate": candidate,
	}
}

func MutationOf(record map[string]any) Mutation {
	return Mutation{File: model.Str(record["file"]), Start: model.Int(record["start"]), End: model.Int(record["end"]),
		Original: model.Str(record["span"]), Repl: model.Str(record["repl"])}
}

func mutantContext(record map[string]any) any {
	if record == nil {
		return nil
	}
	return pick(record, "description", "file", "line", "function", "operator", "original", "mutated")
}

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

const MaxEquivalentClaims = 3

func EquivalentClaims(tdd map[string]any) []any { return model.List(tdd["mutation_equivalent"]) }

func ClaimedFingerprints(tdd map[string]any) []string {
	claims := EquivalentClaims(tdd)
	out := make([]string, len(claims))
	for i, c := range claims {
		out[i] = model.Str(model.Obj(c)["fingerprint"])
	}
	return out
}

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
