package model

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

func Under(path string, roots []string) bool {
	return slices.ContainsFunc(roots, func(r string) bool { return path == r || strings.HasPrefix(path, r+"/") })
}

func OutsideTouches(run Run, paths []string) []string {
	touches := run["touches"]
	projectPaths := StringList(run["project_paths"])
	if touches == nil && len(projectPaths) == 0 {
		return nil
	}
	roots := StringList(touches)
	tests := testGlobs(run)
	var out []string
	for _, p := range paths {
		if touches != nil && !Under(p, roots) && !globs.Match(p, tests) || len(projectPaths) > 0 && !globs.Match(p, projectPaths) {
			out = append(out, p)
		}
	}
	return out
}

func testGlobs(run Run) []string {
	var all []string
	for _, tier := range Obj(Obj(run["tdd"])["tiers"]) {
		all = append(all, StringList(Obj(tier)["globs"])...)
	}
	return all
}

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

func BumpAttempt(tdd map[string]any, step string) int {
	attempts := Obj(tdd["attempts"])
	attempts[step] = Int(attempts[step]) + 1
	if n := Int(attempts[step]); n > Int(tdd["attempts_peak"]) {
		tdd["attempts_peak"] = n
	}
	return Int(attempts[step])
}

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

func VoidReviews(run Run, reason string) {
	for _, r := range List(run["reviews"]) {
		if review := Obj(r); review["voided"] != true {
			review["voided"] = true
			review["voided_reason"] = reason
		}
	}
}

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
