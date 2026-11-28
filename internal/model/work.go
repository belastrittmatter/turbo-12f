package model

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

// Under says whether path is one of roots or inside one.
func Under(path string, roots []string) bool {
	return slices.ContainsFunc(roots, func(r string) bool { return path == r || strings.HasPrefix(path, r+"/") })
}

// OutsideTouches are the paths a run may not change: those outside its declared touches
// and, when it works on a product, those outside the product's paths (a globs match, as
// the profile wrote them). A run with neither is not limited. touches limit the production
// change: a file that matches a tier's test globs is part of every task and never outside them.
func OutsideTouches(run Run, paths []string) []string {
	touches := run["touches"]
	productPaths := StringList(run["product_paths"])
	if touches == nil && len(productPaths) == 0 {
		return nil
	}
	roots := StringList(touches)
	tests := testGlobs(run)
	var out []string
	for _, p := range paths {
		if touches != nil && !Under(p, roots) && !globs.Match(p, tests) || len(productPaths) > 0 && !globs.Match(p, productPaths) {
			out = append(out, p)
		}
	}
	return out
}

// testGlobs are the test globs of every tier of the run's tdd record.
func testGlobs(run Run) []string {
	var all []string
	for _, tier := range Obj(Obj(run["tdd"])["tiers"]) {
		all = append(all, StringList(Obj(tier)["globs"])...)
	}
	return all
}

// NewItem appends a test-list item with the next id ("T1", "T2", ...). Ids are
// never reused: items are never removed. spec has text, kind, tier, source, needed, criteria.
func NewItem(tdd map[string]any, spec map[string]any) map[string]any {
	items := List(tdd["items"])
	prefix := ""
	if unit := Str(tdd["unit"]); unit != "" {
		prefix = unit + "-"
	}
	item := map[string]any{
		"id": fmt.Sprintf("%sT%d", prefix, len(items)+1), "text": spec["text"], "kind": spec["kind"],
		"tier": spec["tier"], "source": spec["source"], "needed": spec["needed"],
		"criteria": spec["criteria"], "status": "todo",
		"test_file": nil, "test_name": nil, "defeats": nil,
	}
	tdd["items"] = append(items, item)
	return item
}

// BumpAttempt counts one failed try of a worker step since its last accept and
// returns the count; the caller compares it with budgets.attempt_limit.
func BumpAttempt(tdd map[string]any, step string) int {
	attempts := Obj(tdd["attempts"])
	attempts[step] = Int(attempts[step]) + 1
	if n := Int(attempts[step]); n > Int(tdd["attempts_peak"]) {
		tdd["attempts_peak"] = n
	}
	return Int(attempts[step])
}

// OpenEscalation is the question the run is waiting on, nil when none is open.
func OpenEscalation(run Run) map[string]any {
	escalations := List(run["escalations"])
	if len(escalations) == 0 {
		return nil
	}
	last := Obj(escalations[len(escalations)-1])
	if last["answer"] == nil {
		return last
	}
	return nil
}

// Pause moves the run to `paused` with an open question. kind "" leaves the
// question without a kind, as `escalate` does; the others name why the core paused.
func Pause(run Run, question, kind string) error {
	entry := map[string]any{"question": question, "asked_at": nowS(), "answer": nil, "answered_at": nil}
	if kind != "" {
		entry["kind"] = kind
	}
	phase := run["phase"]
	if err := Transition(run, "paused"); err != nil {
		return err
	}
	run["prior_phase"] = phase
	run["escalations"] = append(List(run["escalations"]), entry)
	return nil
}

// RoleMap is the run's frozen role map: the roles a project names mapped to the kinds the core enforces.
func RoleMap(run Run) (map[string]profile.Role, error) {
	raw, ok := run["role_map"]
	if !ok || raw == nil {
		return nil, fmt.Errorf("this run was prepared before named roles; stop it and prepare it again with --supersede")
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var roles map[string]profile.Role
	return roles, json.Unmarshal(data, &roles)
}

// RoleKind is the kind of a role in the run's frozen role map.
func RoleKind(run Run, role string) (string, error) {
	roles, err := RoleMap(run)
	if err != nil {
		return "", err
	}
	spec, ok := roles[role]
	if !ok {
		names := make([]string, 0, len(roles))
		for name := range roles {
			names = append(names, name)
		}
		slices.Sort(names)
		return "", fmt.Errorf("role %s is not in this run; roles are %s", profile.Repr(role), profile.Repr(Anys(names)))
	}
	return spec.Kind, nil
}

// boundSessions are all session ids bound so far, as {session: role}.
func boundSessions(run Run) map[string]string {
	bound := map[string]string{}
	for role, rec := range Obj(run["roles"]) {
		bound[Str(Obj(rec)["session"])] = role
	}
	for _, r := range List(run["reviews"]) {
		review := Obj(r)
		bound[Str(review["session"])] = Str(review["role"])
	}
	for _, b := range List(run["bindings"]) {
		binding := Obj(b)
		bound[Str(binding["session"])] = Str(binding["role"])
	}
	return bound
}

// CheckSession allows one session per role per run. A session already bound to a
// different role cannot take this one: that would collapse the separation the
// roles exist to enforce (the same worker cannot write the tests and the
// implementation, or review its own code).
func CheckSession(run Run, role, session string) error {
	if _, err := RoleKind(run, role); err != nil {
		return err
	}
	if strings.TrimSpace(session) == "" {
		return fmt.Errorf("--session is required for the %s role", role)
	}
	if other, ok := boundSessions(run)[session]; ok && other != role {
		return fmt.Errorf("session %s is already bound to the %s role; a separate worker session is required for %s",
			profile.Repr(session), other, role)
	}
	return nil
}

// BindSession records the session as the role's after checking it.
func BindSession(run Run, role, session string) error {
	if err := CheckSession(run, role, session); err != nil {
		return err
	}
	roles := Obj(run["roles"])
	if roles == nil {
		roles = map[string]any{}
		run["roles"] = roles
	}
	roles[role] = map[string]any{"session": session, "at": nowS()}
	run["bindings"] = append(List(run["bindings"]), map[string]any{"role": role, "session": session})
	return nil
}

// LatestReview is the latest non-voided review for a role, optionally on one commit.
func LatestReview(run Run, role, commit string) map[string]any {
	reviews := List(run["reviews"])
	for _, review := range slices.Backward(reviews) {
		review := Obj(review)
		if review["role"] != role || review["voided"] == true {
			continue
		}
		if commit != "" && review["commit"] != commit {
			continue
		}
		return review
	}
	return nil
}

// ChangesRequested is the changes-requested review that stands on the current
// candidate (the latest non-voided review of a required role), nil when none does.
func ChangesRequested(run Run) map[string]any {
	candidate := Str(Obj(run["candidate"])["commit"])
	if candidate == "" {
		return nil
	}
	for _, role := range StringList(run["required_reviews"]) {
		if review := LatestReview(run, role, candidate); review != nil && review["verdict"] == "changes-requested" {
			return review
		}
	}
	return nil
}

// VoidReviews: a newly pinned candidate voids the reviews bound to the old one.
// They stay in the record (audit trail) and the next review starts from the voided one.
func VoidReviews(run Run, reason string) {
	for _, r := range List(run["reviews"]) {
		if review := Obj(r); review["voided"] != true {
			review["voided"] = true
			review["voided_reason"] = reason
		}
	}
}

// TDDSummary is the tdd loop in a few numbers, for review context and the manifest.
func TDDSummary(run Run) map[string]any {
	tdd := Obj(run["tdd"])
	final := Obj(tdd["final"])
	done := 0
	items := List(tdd["items"])
	for _, i := range items {
		if Obj(i)["status"] == "done" {
			done++
		}
	}
	return map[string]any{
		"step": tdd["step"], "mode": tdd["mode"], "cycles": Int(tdd["cycle"]),
		"items_done": done, "items_total": len(items),
		"final": final["tests"], "final_commit": final["commit"], "final_lint": final["lint"],
	}
}
