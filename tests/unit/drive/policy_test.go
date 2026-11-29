package drive_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/drive"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/skills"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// golden is what the Python runner's policy table produced (testdata/guard-policies.json).
type golden struct {
	Context            obj            `json:"context"`
	EmptyContextGuards map[string]obj `json:"empty_context_guards"`
	Kinds              map[string]struct {
		Guard           obj      `json:"guard"`
		GuardWithSkills obj      `json:"guard_with_skills"`
		MaxTurns        int      `json:"max_turns"`
		PatchTool       *string  `json:"patch_tool"`
		Tools           []string `json:"tools"`
	} `json:"kinds"`
	Mounts []string `json:"mounts"`
}

func loadGolden(t *testing.T) golden {
	t.Helper()
	data, err := os.ReadFile("testdata/guard-policies.json")
	if err != nil {
		t.Fatal(err)
	}
	var g golden
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

// decoded is v as JSON read back, so a guard built in Go compares with one read from a file.
func decoded(t *testing.T, v any) obj {
	t.Helper()
	data, err := store.Canonical(v)
	if err != nil {
		t.Fatal(err)
	}
	var out obj
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEachRoleKindHasItsToolsAndTurnCap(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	expected := map[string]struct {
		tools []string
		turns int
	}{
		"analyzer": {[]string{}, 4},
		"red":      {[]string{"read", "grep", "glob", "edit", "write", "bash"}, 20},
		"green":    {[]string{"read", "grep", "glob", "edit", "write"}, 20},
		"refactor": {[]string{"read", "grep", "glob", "edit", "write"}, 15},
		"review":   {[]string{"read", "grep", "glob", "bash"}, 30},
		// the verifier and the engineer are newer than the Python runner's golden: their policies are tested on their own
		"verifier": {[]string{"read", "grep", "glob", "edit", "write", "bash"}, 40},
		"engineer": {[]string{"read", "grep", "glob", "edit", "write", "bash"}, 60},
	}
	if len(drive.RolePolicy) != len(expected) {
		t.Errorf("%d role kinds, want %d", len(drive.RolePolicy), len(expected))
	}
	for kind, want := range expected {
		p := drive.RolePolicy[kind]
		if kind == "verifier" || kind == "engineer" {
			if !reflect.DeepEqual(p.Tools, want.tools) || p.MaxTurns != want.turns {
				t.Errorf("%s: tools %v turns %d, want %v %d", kind, p.Tools, p.MaxTurns, want.tools, want.turns)
			}
			continue
		}
		if !reflect.DeepEqual(p.Tools, want.tools) || p.MaxTurns != want.turns {
			t.Errorf("%s: tools %v turns %d, want %v %d", kind, p.Tools, p.MaxTurns, want.tools, want.turns)
		}
		k := g.Kinds[kind]
		if !reflect.DeepEqual(p.Tools, k.Tools) || p.MaxTurns != k.MaxTurns {
			t.Errorf("%s: policy differs from the Python runner's: tools %v turns %d, golden %v %d",
				kind, p.Tools, p.MaxTurns, k.Tools, k.MaxTurns)
		}
	}
}

func TestOnlyGreenAndRefactorAreBlindAndEachHasOnePatchCall(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	want := map[string]string{"analyzer": "", "red": "", "green": "green_ready", "refactor": "refactor_done", "review": ""}
	for kind, patch := range want {
		if got := drive.RolePolicy[kind].PatchTool; got != patch {
			t.Errorf("%s patch tool = %q, want %q", kind, got, patch)
		}
		if golden := g.Kinds[kind].PatchTool; (golden == nil) != (patch == "") || golden != nil && *golden != patch {
			t.Errorf("%s: golden patch tool %v disagrees with %q", kind, golden, patch)
		}
	}
}

func TestEachRoleKindRunsUnderItsGuardPolicy(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	for kind, p := range drive.RolePolicy {
		if kind == "verifier" || kind == "engineer" {
			continue
		}
		if got := decoded(t, p.Guard(g.Context)); !reflect.DeepEqual(got, g.Kinds[kind].Guard) {
			t.Errorf("%s guard = %v, want %v", kind, got, g.Kinds[kind].Guard)
		}
		got := decoded(t, p.Guard(drive.Context{}))
		if !reflect.DeepEqual(got, g.EmptyContextGuards[kind]) {
			t.Errorf("%s guard for an empty context = %v, want %v", kind, got, g.EmptyContextGuards[kind])
		}
		if bytes, _ := store.Canonical(p.Guard(drive.Context{})); strings.Contains(string(bytes), "null") {
			t.Errorf("%s: an empty list is written as null: %s", kind, bytes)
		}
	}
	ctx := drive.Context{"protected_paths": []any{".t12", "ci.yml/", "docs"}}
	if got := decoded(t, drive.RolePolicy["red"].Guard(ctx))["read_only"]; !reflect.DeepEqual(got,
		[]any{".t12", ".t12/**", "ci.yml/", "ci.yml/**", "docs", "docs/**"}) {
		t.Errorf("protected paths: %v", got)
	}
}

func TestRedAndTheReviewerMayNotRunTheTestSuiteAndTheGuardNamesEachTiersCommand(t *testing.T) {
	t.Parallel()
	ctx := drive.Context{"tiers": obj{
		"unit": obj{"command": []any{"make", "unit"}, "globs": []any{"t/**"}},
		"e2e":  obj{"command": []any{"./e2e.sh", "-v"}, "globs": []any{"e/**"}},
	}}
	for _, kind := range []string{"red", "review"} {
		guard := decoded(t, drive.RolePolicy[kind].Guard(ctx))
		if guard["no_tests"] != true {
			t.Errorf("%s guard = %v, want no_tests true", kind, guard)
		}
		want := []any{[]any{"./e2e.sh", "-v"}, []any{"make", "unit"}}
		if !reflect.DeepEqual(guard["test_commands"], want) {
			t.Errorf("%s test_commands = %v, want %v (a tier with no command would add none)", kind, guard["test_commands"], want)
		}
		if _, has := guard["bash"]; has {
			t.Errorf("%s guard = %v: it keeps its shell, the rule only refuses test runs", kind, guard)
		}
		empty := decoded(t, drive.RolePolicy[kind].Guard(drive.Context{}))
		if empty["no_tests"] != true || !reflect.DeepEqual(empty["test_commands"], []any{}) {
			t.Errorf("%s guard for an empty context = %v, want no_tests true and an empty test_commands", kind, empty)
		}
	}
}

func TestTheVerifierWritesOnlyTheSkillFoldersInAScratchWorktreeThatShowsEveryFile(t *testing.T) {
	t.Parallel()
	p := drive.RolePolicy["verifier"]
	if p.PatchTool != "verification_done" || p.Blind {
		t.Errorf("patch tool %q, blind %v: the verifier hands back a patch from a worktree with every file visible", p.PatchTool, p.Blind)
	}
	ctx := drive.Context{"skill_folders": []any{"factory/.claude/skills/verify", "factory/.claude/skills/engine-model"}}
	guard := decoded(t, p.Guard(ctx))
	if want := []any{"factory/.claude/skills/verify/**", "factory/.claude/skills/engine-model/**"}; !reflect.DeepEqual(guard["writable"], want) {
		t.Errorf("writable = %v, want %v", guard["writable"], want)
	}
	if guard["confine"] != true || guard["no_tests"] != true {
		t.Errorf("guard = %v, want confine and no_tests", guard)
	}
}

func TestEveryRoleWithAShellCarriesTheNoTestsRule(t *testing.T) {
	t.Parallel()
	ctx := drive.Context{"tiers": obj{"unit": obj{"command": []any{"make", "unit"}}}}
	for kind, p := range drive.RolePolicy {
		guard := decoded(t, p.Guard(ctx))
		_, noTests := guard["no_tests"]
		_, commands := guard["test_commands"]
		// the core runs and records every tier, so no role with a shell runs the suite itself; the deep
		// engineer is the exception: it runs the project's tests as part of its work
		want := guard["bash"] != "deny" && contains(p.Tools, "bash") && kind != "engineer"
		if noTests != want || commands != want {
			t.Errorf("%s: no_tests %v, test_commands %v, want both %v", kind, noTests, commands, want)
		}
	}
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// makeSkill puts a skill in a cache the way the sync does and returns its pin.
func makeSkill(t *testing.T, cache string) obj {
	t.Helper()
	rev := strings.Repeat("1", 40)
	dir := filepath.Join(cache, "ponytail@"+rev, "ponytail")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: ponytail\n---\n# Ponytail\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sha, err := skills.TreeSHA256(dir)
	if err != nil {
		t.Fatal(err)
	}
	return obj{"name": "ponytail", "rev": rev, "sha256": sha}
}

// guardWritten runs one step of role under the rig and returns the guard policy file bytes the
// session was pointed at.
func guardWritten(t *testing.T, r *rig, role string) []byte {
	t.Helper()
	r.session = func(spec omprpc.Spec) omprpc.Outcome {
		return omprpc.Outcome{Status: omprpc.StatusRejected, Detail: "stop"}
	}
	r.d.Step(row(role + ": go"))
	spec := r.onlySpec()
	data, err := os.ReadFile(envOf(spec)["T12_GUARD_POLICY"])
	if err != nil {
		t.Fatal(err)
	}
	return data
}

var roleKinds = map[string]string{"analyzer": "analyzer", "red": "red", "green": "green", "refactor": "refactor",
	"reviewer-bugs": "review", "reviewer-quality": "review"}

func roleMap() obj {
	m := obj{}
	for role, kind := range roleKinds {
		m[role] = obj{"kind": kind}
	}
	return m
}

func withApprovals(t *testing.T, r *rig, role string, guard, got obj) obj {
	t.Helper()
	out := maps.Clone(guard)
	out["allowed_tools"] = []any{"tool"}
	if guard["bash"] == "deny" {
		return out
	}
	written, _ := got["approvals"].(map[string]any)
	session, _ := written["session"].(string)
	timeoutS, _ := written["timeout_s"].(float64)
	expiresAt, _ := written["expires_at"].(string)
	ends, err := time.Parse(time.RFC3339, expiresAt)
	if session == "" || timeoutS < 1 || timeoutS > approvals.WaitTimeout.Seconds() || err != nil {
		t.Fatalf("%s: the written approvals %v name no session, wait, or end", role, written)
	}
	ask0, err := approvals.GuardFor(r.h, "", "demo-1", role, ends)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = approvals.EndSession(r.h, ask0) })
	data, err := json.Marshal(ask0)
	var ask obj
	if err == nil {
		err = json.Unmarshal(data, &ask)
	}
	if err != nil {
		t.Fatal(err)
	}
	ask["session"], ask["timeout_s"] = session, timeoutS
	out["approvals"] = ask
	return out
}

func TestTheGuardFilePopulatesAllowedToolsFromHostToolsAndOmitsWhenNone(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.writeRun("demo-1", obj{"role_map": roleMap()})
	r.ctx = obj{"worktree": r.worktree, "test_globs": []any{"tests/**"}}
	inner := r.cmd.handle
	r.cmd.handle = func(argv []string, dir string) (drive.Result, error) {
		if argv[1] == "tool-schema" {
			return drive.Result{Stdout: `[{"name":"green_ready"},{"name":"escalate"}]`}, nil
		}
		return inner(argv, dir)
	}
	var got obj
	if err := json.Unmarshal(guardWritten(t, r, "green"), &got); err != nil {
		t.Fatal(err)
	}
	if want := []any{"green_ready", "escalate"}; !reflect.DeepEqual(got["allowed_tools"], want) {
		t.Fatalf("allowed_tools = %v, want %v", got["allowed_tools"], want)
	}
}

func TestTheGuardFileTheRunnerWritesIsTheGoldenPolicyOfEachRoleKind(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	for role, kind := range roleKinds {
		for _, withSkills := range []bool{false, true} {
			r := newRig(t)
			r.writeRun("demo-1", obj{"role_map": roleMap()})
			r.ctx = obj{"worktree": r.worktree, "test_globs": g.Context["test_globs"],
				"protected_paths": g.Context["protected_paths"], "tiers": g.Context["tiers"]}
			want := g.Kinds[kind].Guard
			if withSkills {
				cache := r.d.Omp.SkillsCache
				r.ctx["skills"] = []any{makeSkill(t, cache)}
				want = obj{}
				for k, v := range g.Kinds[kind].GuardWithSkills {
					want[k] = v
				}
				want["allow_read"] = []any{filepath.Join(cache, "ponytail@"+strings.Repeat("1", 40))}
				if golden := g.Kinds[kind].GuardWithSkills["allow_read"]; golden == nil || len(g.Mounts) != 1 {
					t.Fatalf("golden has no mount for %s", kind)
				}
			}
			bytes := guardWritten(t, r, role)
			var got obj
			if err := json.Unmarshal(bytes, &got); err != nil {
				t.Fatalf("%s: %v", role, err)
			}
			want = withApprovals(t, r, role, want, got)
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s (skills %v): guard file %s, want %v", role, withSkills, bytes, want)
			}
			wantBytes, _ := store.Canonical(want)
			if string(bytes) != string(wantBytes) {
				t.Errorf("%s (skills %v): bytes %s, want %s", role, withSkills, bytes, wantBytes)
			}
		}
	}
}

func TestAnEmptyContextGivesTheGoldenEmptyGuardsAndBlindRolesRefuseIt(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	for role, kind := range roleKinds {
		r := newRig(t)
		r.writeRun("demo-1", obj{"role_map": roleMap()})
		if kind == "green" || kind == "refactor" {
			line := r.d.Step(row(role + ": go")).Line
			if !strings.Contains(line, "the context names no test_globs to hide") || len(r.specs) != 0 {
				t.Errorf("%s: line %q, %d sessions", role, line, len(r.specs))
			}
			continue
		}
		var got obj
		if err := json.Unmarshal(guardWritten(t, r, role), &got); err != nil {
			t.Fatal(err)
		}
		if want := withApprovals(t, r, role, g.EmptyContextGuards[kind], got); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: empty-context guard %v, want %v", role, got, want)
		}
	}
}

func TestARoleKindComesFromTheRunsRoleMapThenTheContextThenTheRoleName(t *testing.T) {
	t.Parallel()
	record := obj{"role_map": obj{"reviewer": obj{"kind": "review"}, "docs": obj{}}}
	ctx := drive.Context{"roles": obj{"docs": obj{"kind": "red"}, "reviewer": obj{"kind": "red"}}}
	for role, want := range map[string]string{"reviewer": "review", "docs": "red", "green": "green"} {
		if got := drive.RoleKind(record, ctx, role); got != want {
			t.Errorf("RoleKind(%s) = %q, want %q", role, got, want)
		}
	}
}

func TestTheEngineerWorksInTheRunWorktreeAndMayRunTheProjectsTests(t *testing.T) {
	t.Parallel()
	p := drive.RolePolicy["engineer"]
	if p.PatchTool != "" || p.Blind {
		t.Errorf("patch tool %q, blind %v: the engineer edits the run's own worktree with every file visible", p.PatchTool, p.Blind)
	}
	ctx := drive.Context{"protected_paths": []any{".t12", "ci.yml"}}
	guard := decoded(t, p.Guard(ctx))
	if want := []any{".t12", ".t12/**", "ci.yml", "ci.yml/**"}; !reflect.DeepEqual(guard["read_only"], want) {
		t.Errorf("read_only = %v, want %v", guard["read_only"], want)
	}
	if guard["confine"] != true {
		t.Errorf("guard = %v, want confine: writes stay in the worktree", guard)
	}
	if _, has := guard["no_tests"]; has {
		t.Errorf("guard = %v: the engineer runs the project's tests itself", guard)
	}
	if _, has := guard["hidden"]; has {
		t.Errorf("guard = %v: the engineer reads the tests", guard)
	}
}
