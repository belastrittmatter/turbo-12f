// Package profile parses `.t12/project.json`, the rules every task in a
// project shares, and merges a task file under them. Pure: bytes in, data out.
//
// `prepare` reads the profile from the trunk the state home names, never the
// task's base or the worktree, so a run cannot choose or change the rules it is
// checked by. A task may tighten what the profile sets but never loosen it:
// task files can come from an issue tracker, written by anyone who can file an
// issue, so the profile is the floor (see Apply).
//
// Keys that belong to later steps are refused as unknown until the step that enforces
// them adds them. Step 8 added intake, skills, delivery and jobs (adapters.go): the
// profile checks their shape, the host-side adapters act on them. Version 3 added projects
// (projects.go): one repo, several projects, each with its own paths and test settings; a
// task names its project and ForTask hands the rest of the core that project's view of the
// profile.
package profile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	Path       = ".t12/project.json"
	LegacyPath = ".t12/policy.json"
	Version    = 3

	DefaultAssertionPattern     = "AssertionError"
	DefaultBuildTimeoutS        = 300
	DefaultQCTimeoutS           = 1800
	DefaultRedStubMaxLines      = 10
	DefaultRefactorSkipMaxLines = 5
)

// GatesRenamed is the refusal for a profile or task that still declares `gates`.
const GatesRenamed = "`gates` was renamed `static`: rename the key (entries are {name, command}; reruns, advisory, when, tier and base_check are gone)"

var (
	nameRe      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	tierNames   = []string{"unit", "e2e"}
	testReports = []string{"text", "go-json", "vitest-json"}
	// BudgetKeys are the run budgets a task or a profile may set, in the order a run records them.
	BudgetKeys = []string{"time_limit_s", "op_limit", "repair_cap", "cycle_limit", "attempt_limit"}
	// Kinds are the role kinds the core enforces (one tool set each).
	Kinds = []string{"analyzer", "red", "green", "refactor", "review", "verifier", "engineer"}
	// BuiltinRoles are always present; a project may add roles but not change a built-in's kind.
	BuiltinRoles = map[string]string{"analyzer": "analyzer", "red": "red", "green": "green",
		"refactor": "refactor", "reviewer-bugs": "review", "reviewer-quality": "review", "verifier": "verifier",
		"engineer": "engineer"}
	// EngineerModes are the values of the `engineer` key: tdd (analyzer, red, green, refactor) or deep
	// (one engineer session that writes the code and its tests).
	EngineerModes = []string{"tdd", "deep"}
)

type Tier struct {
	Command []string `json:"command"`
	Globs   []string `json:"globs"`
}

// Role is a name a project picks, mapped to a kind the core enforces.
type Role struct {
	Kind   string   `json:"kind"`
	Prompt string   `json:"prompt,omitempty"`
	Skills []string `json:"skills"`
}

type Profile struct {
	Name                string          `json:"name,omitempty"`
	Tiers               map[string]Tier `json:"tiers,omitempty"`
	TestBuildCommand    []string        `json:"test_build_command,omitempty"`
	BuildTimeoutS       int             `json:"build_timeout_s"`
	QCTimeoutS          int             `json:"qc_timeout_s"`
	TestReport          string          `json:"test_report"`
	AssertionPattern    string          `json:"assertion_pattern"`
	FailureCountPattern string          `json:"failure_count_pattern,omitempty"`
	NotRedPattern       string          `json:"not_red_pattern,omitempty"`

	Static               []map[string]any `json:"static,omitempty"`
	RequiredReviews      []string         `json:"required_reviews,omitempty"`
	RequireProbes        bool             `json:"require_probes,omitempty"`
	SandboxAdapter       string           `json:"sandbox_adapter,omitempty"`
	SandboxImage         string           `json:"sandbox_image,omitempty"`
	LintCommand          []string         `json:"lint_command,omitempty"`
	RedStubMaxLines      int              `json:"red_stub_max_lines"`
	RefactorSkipMaxLines int              `json:"refactor_skip_max_lines"`
	// VerifyDeps is nil when the repo has no profile (a task may then name any
	// deps) and an empty list when the profile lists none (a task may name none).
	VerifyDeps []string `json:"verify_deps"`
	// Budgets holds the budget keys the profile sets; MaxLanes is 0 when it does not set it.
	Budgets             map[string]int  `json:"budgets,omitempty"`
	MaxLanes            int             `json:"max_lanes,omitempty"`
	ProtectedPaths      []string        `json:"protected_paths"`
	SecurityReviewPaths []string        `json:"security_review_paths"`
	Roles               map[string]Role `json:"roles"`
	// Engineer is the Engineer mode: "" when the profile does not set it (tdd), else one of EngineerModes.
	Engineer string `json:"engineer,omitempty"`
	// VerifySkill is the folder of the project's verify skill, relative to the project's root
	// (the repo root when the profile declares no projects); see VerifySkillDir.
	VerifySkill string `json:"verify_skill,omitempty"`

	// Projects are the projects the profile declares, empty when it declares none. A profile
	// with projects keeps each project's test settings inside the project (see Project); the
	// top-level Tiers, Static, TestBuildCommand and the rest of those keys then stay empty.
	Projects map[string]Project `json:"projects,omitempty"`
	// Project and ProjectPaths are set by ForTask: the project a task works on and its paths.
	Project      string   `json:"-"`
	ProjectPaths []string `json:"-"`

	// Intake, Skills, Delivery and Jobs are profile only and nil when the profile has no such key.
	Intake   *Intake          `json:"intake,omitempty"`
	Skills   map[string]Skill `json:"skills,omitempty"`
	Delivery *Delivery        `json:"delivery,omitempty"`
	// Jobs are kept as written (numbers as json.Number): t12-job passes a job to its adapter as JSON.
	Jobs []map[string]any `json:"jobs,omitempty"`

	// Present names the keys the profile file sets; a task is merged only under those.
	Present map[string]bool `json:"-"`
}

// Parse reads the profile as stored on the trunk; nil means the repo has none.
func Parse(data []byte) (Profile, error) {
	p := Profile{
		BuildTimeoutS:        DefaultBuildTimeoutS,
		QCTimeoutS:           DefaultQCTimeoutS,
		TestReport:           "text",
		AssertionPattern:     DefaultAssertionPattern,
		RedStubMaxLines:      DefaultRedStubMaxLines,
		RefactorSkipMaxLines: DefaultRefactorSkipMaxLines,
		Budgets:              map[string]int{},
		ProtectedPaths:       []string{},
		SecurityReviewPaths:  []string{},
		Present:              map[string]bool{},
		VerifySkill:          DefaultVerifySkill,
	}
	p.Roles, _ = roles(nil)
	if data == nil {
		return p, nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return p, fmt.Errorf("%s is not a valid JSON object: %v", Path, err)
	}
	if _, old := raw["gates"]; old {
		return p, fmt.Errorf("%s: %s", Path, GatesRenamed)
	}
	if legacy, ok := raw["products"]; ok { // the key before the project rename; profiles live in git and are not rewritten
		if _, both := raw["projects"]; both {
			return p, fmt.Errorf("%s: set `projects` or its old name `products`, not both", Path)
		}
		raw["projects"] = legacy
		delete(raw, "products")
	}
	var unknown []string
	for key := range raw {
		if !slices.Contains(keys, key) {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return p, fmt.Errorf("%s: unknown keys %v", Path, unknown)
	}
	var version int
	if err := json.Unmarshal(raw["version"], &version); err != nil || version != Version {
		if err == nil && version == 2 {
			return p, fmt.Errorf("%s: version 2 is no longer read; set \"version\" to %d (version 3 adds `projects`: "+
				"a profile that declares them keeps tiers, static, test_build_command, test_report, the three "+
				"patterns and the two timeouts inside each project)", Path, Version)
		}
		return p, fmt.Errorf("%s: version must be %d, got %s", Path, Version, raw["version"])
	}
	projects, err := parseProjects(raw)
	if err != nil {
		return p, err
	}
	p.Projects = projects
	for _, f := range fields(&p) {
		if v, ok := raw[f.key]; ok {
			if err := checkShape(f.key, v); err != nil {
				return p, fmt.Errorf("%s: %s must be %s", Path, f.key, f.kind)
			}
			dec := json.NewDecoder(bytes.NewReader(v))
			dec.DisallowUnknownFields()
			dec.UseNumber()
			if err := dec.Decode(f.dst); err != nil {
				return p, fmt.Errorf("%s: %s must be %s", Path, f.key, f.kind)
			}
			p.Present[f.key] = true
		}
	}
	for _, key := range BudgetKeys {
		if v, ok := raw[key]; ok {
			n, err := integer(key, v)
			if err != nil {
				return p, err
			}
			p.Budgets[key] = n
			p.Present[key] = true
		}
	}
	if v, ok := raw["max_lanes"]; ok {
		n, err := integer("max_lanes", v)
		if err != nil {
			return p, err
		}
		p.MaxLanes, p.Present["max_lanes"] = n, true
	}
	if _, ok := raw["verify_deps"]; !ok {
		p.VerifyDeps = []string{}
	}
	p.Present["verify_deps"] = true
	if p.ProtectedPaths, err = scopePaths("protected_paths", p.ProtectedPaths); err != nil {
		return p, err
	}
	if p.SecurityReviewPaths, err = scopePaths("security_review_paths", p.SecurityReviewPaths); err != nil {
		return p, err
	}
	if v, ok := raw["roles"]; ok {
		var spec map[string]json.RawMessage
		if err := json.Unmarshal(v, &spec); err != nil || spec == nil {
			return p, fmt.Errorf("%s: roles must be an object of role name to role", Path)
		}
		if p.Roles, err = roles(spec); err != nil {
			return p, err
		}
	}
	if err := p.parseAdapterKeys(raw); err != nil {
		return p, err
	}
	return p, p.check()
}

func integer(key string, raw json.RawMessage) (int, error) {
	var n int
	if err := json.Unmarshal(raw, &n); err != nil || isNull(raw) {
		return 0, fmt.Errorf("%s: %s must be an integer", Path, key)
	}
	return n, nil
}

func isNull(raw json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(raw), []byte("null")) }

// nullKeys are the keys whose value may be null (meaning unset); every other key must be present with its type.
var nullKeys = []string{"lint_command", "failure_count_pattern"}

// stringLists are the keys holding a list of plain strings: Go would read a null entry as "".
var stringLists = []string{"test_build_command", "lint_command", "required_reviews", "verify_deps",
	"protected_paths", "security_review_paths"}

// checkShape refuses what decoding into a typed field would silently accept: null for a
// key that cannot be null, and null entries in a list of strings.
func checkShape(key string, raw json.RawMessage) error {
	if isNull(raw) {
		if slices.Contains(nullKeys, key) {
			return nil
		}
		return fmt.Errorf("%s is null", key)
	}
	if !slices.Contains(stringLists, key) {
		return nil
	}
	var list []any
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil
	}
	for _, e := range list {
		if _, ok := e.(string); !ok {
			return fmt.Errorf("%s has a non-string entry", key)
		}
	}
	return nil
}

var keys = append([]string{"version", "name", "projects", "tiers", "test_build_command", "build_timeout_s",
	"qc_timeout_s", "test_report", "assertion_pattern", "failure_count_pattern", "not_red_pattern",
	"static", "required_reviews", "require_probes", "sandbox_adapter", "sandbox_image",
	"lint_command", "red_stub_max_lines", "refactor_skip_max_lines", "verify_deps",
	"max_lanes", "protected_paths", "security_review_paths", "roles", "intake", "skills", "delivery",
	"jobs", "verify_skill", "engineer"}, BudgetKeys...)

type field struct {
	key, kind string
	dst       any
}

func fields(p *Profile) []field {
	return []field{
		{"name", "a string", &p.Name},
		{"tiers", "an object of tiers, each with a command and globs", &p.Tiers},
		{"test_build_command", "a list of strings", &p.TestBuildCommand},
		{"build_timeout_s", "an integer", &p.BuildTimeoutS},
		{"qc_timeout_s", "an integer", &p.QCTimeoutS},
		{"test_report", "a string", &p.TestReport},
		{"assertion_pattern", "a string", &p.AssertionPattern},
		{"failure_count_pattern", "a string", &p.FailureCountPattern},
		{"not_red_pattern", "a string", &p.NotRedPattern},
		{"static", "a list of static check objects", &p.Static},
		{"required_reviews", "a list of strings", &p.RequiredReviews},
		{"require_probes", "a boolean", &p.RequireProbes},
		{"sandbox_adapter", "a string", &p.SandboxAdapter},
		{"sandbox_image", "a string", &p.SandboxImage},
		{"lint_command", "a list of strings or null", &p.LintCommand},
		{"red_stub_max_lines", "an integer", &p.RedStubMaxLines},
		{"refactor_skip_max_lines", "an integer", &p.RefactorSkipMaxLines},
		{"verify_deps", "a list of strings", &p.VerifyDeps},
		{"protected_paths", "a list of relative paths", &p.ProtectedPaths},
		{"security_review_paths", "a list of relative paths", &p.SecurityReviewPaths},
		{"verify_skill", "a relative path", &p.VerifySkill},
		{"engineer", "a string", &p.Engineer},
	}
}

func (p Profile) check() error {
	if p.Name != "" && !nameRe.MatchString(p.Name) {
		return fmt.Errorf("%s: name must match %s", Path, nameRe)
	}
	if err := checkTiers(Path, p.Tiers); err != nil {
		return err
	}
	if p.TestBuildCommand != nil {
		if err := checkArgv(Path+": test_build_command", p.TestBuildCommand); err != nil {
			return err
		}
	}
	if p.BuildTimeoutS <= 0 || p.QCTimeoutS <= 0 {
		return fmt.Errorf("%s: build_timeout_s and qc_timeout_s must be > 0", Path)
	}
	if !slices.Contains(testReports, p.TestReport) {
		return fmt.Errorf("%s: test_report must be one of %v", Path, testReports)
	}
	if err := CheckPatterns(Path, p.AssertionPattern, p.FailureCountPattern, p.NotRedPattern); err != nil {
		return err
	}
	for _, g := range p.Static {
		if name, _ := g["name"].(string); name == "" {
			return fmt.Errorf("%s: every static check needs a non-empty string name", Path)
		}
	}
	if p.LintCommand != nil {
		if err := checkArgv(Path+": lint_command", p.LintCommand); err != nil {
			return err
		}
	}
	if p.RedStubMaxLines < 0 {
		return fmt.Errorf("%s: red_stub_max_lines must be >= 0", Path)
	}
	if p.RefactorSkipMaxLines < 0 {
		return fmt.Errorf("%s: refactor_skip_max_lines must be >= 0", Path)
	}
	for _, key := range []string{"cycle_limit", "attempt_limit"} {
		if n, ok := p.Budgets[key]; ok && n <= 0 {
			return fmt.Errorf("%s: %s must be > 0", Path, key)
		}
	}
	if p.Present["max_lanes"] && p.MaxLanes <= 0 {
		return fmt.Errorf("%s: max_lanes must be > 0", Path)
	}
	if err := CheckEngineer(Path, p.Engineer); err != nil {
		return err
	}
	if !IsRelative(p.VerifySkill) {
		return fmt.Errorf("%s: verify_skill must be a relative path inside the project: %q", Path, p.VerifySkill)
	}
	if err := p.checkProjects(); err != nil {
		return err
	}
	reviewers := ReviewRoles(p.Roles)
	var notReviewers []string
	for _, r := range p.RequiredReviews {
		if !slices.Contains(reviewers, r) {
			notReviewers = append(notReviewers, r)
		}
	}
	if len(notReviewers) > 0 {
		return fmt.Errorf("%s: required_reviews %v are not review roles; review roles are %v", Path, notReviewers, reviewers)
	}
	return nil
}

// CheckEngineer refuses an engineer mode that is not one of EngineerModes ("" is unset); where prefixes the error.
func CheckEngineer(where, mode string) error {
	if mode != "" && !slices.Contains(EngineerModes, mode) {
		return fmt.Errorf("%s: engineer must be one of %v, got %q", where, EngineerModes, mode)
	}
	return nil
}

// CheckPatterns validates the red-check patterns; where prefixes the error.
func CheckPatterns(where, assertion, failureCount, notRed string) error {
	for _, pat := range []struct {
		key, value string
		groups     int
	}{{"assertion_pattern", assertion, 0}, {"failure_count_pattern", failureCount, 1}, {"not_red_pattern", notRed, 0}} {
		if pat.value == "" && pat.key != "assertion_pattern" {
			continue
		}
		re, err := regexp.Compile(pat.value)
		if err != nil {
			return fmt.Errorf("%s: %s is not a valid regular expression: %v", where, pat.key, err)
		}
		if re.NumSubexp() < pat.groups {
			return fmt.Errorf("%s: %s needs a capture group for the count", where, pat.key)
		}
	}
	return nil
}

func checkTiers(where string, tiers map[string]Tier) error {
	if tiers == nil {
		return nil
	}
	if _, ok := tiers["unit"]; !ok {
		return fmt.Errorf("%s: tiers needs a unit tier", where)
	}
	names := make([]string, 0, len(tiers))
	for name := range tiers {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		tier := tiers[name]
		at := fmt.Sprintf("%s: tiers.%s", where, name)
		if !slices.Contains(tierNames, name) {
			return fmt.Errorf("%s: tiers are %v, not %q", where, tierNames, name)
		}
		if err := checkArgv(at+".command", tier.Command); err != nil {
			return err
		}
		if err := checkGlobs(at+".globs", tier.Globs); err != nil {
			return err
		}
	}
	return nil
}

func checkArgv(where string, argv []string) error {
	if len(argv) == 0 || slices.ContainsFunc(argv, func(a string) bool { return strings.TrimSpace(a) == "" }) {
		return fmt.Errorf("%s must be a non-empty argv of non-empty strings", where)
	}
	return nil
}

func checkGlobs(where string, globs []string) error {
	bad := len(globs) == 0 || slices.ContainsFunc(globs, func(g string) bool {
		return strings.TrimSpace(g) == "" || path.IsAbs(g) || slices.Contains(strings.Split(g, "/"), "..")
	})
	if bad {
		return fmt.Errorf("%s must be a non-empty list of relative globs: %q", where, globs)
	}
	return nil
}

// IsRelative says a path stays inside the worktree: relative, not `.`, not `..`, not under `.git`.
func IsRelative(p string) bool {
	if p == "" || filepath.IsAbs(p) {
		return false
	}
	first, _, _ := strings.Cut(filepath.Clean(p), string(filepath.Separator))
	return first != ".." && first != "." && first != ".git"
}

func scopePaths(key string, paths []string) ([]string, error) {
	seen := map[string]bool{}
	for _, p := range paths {
		if !IsRelative(p) {
			return nil, fmt.Errorf("%s: %s must be a list of relative paths: %q", Path, key, paths)
		}
		seen[filepath.Clean(p)] = true
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	slices.Sort(out)
	return out, nil
}

func roles(spec map[string]json.RawMessage) (map[string]Role, error) {
	out := map[string]Role{}
	for name, kind := range BuiltinRoles {
		out[name] = Role{Kind: kind, Skills: []string{}}
	}
	names := make([]string, 0, len(spec))
	for name := range spec {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		where := fmt.Sprintf("%s: role %q", Path, name)
		if !nameRe.MatchString(name) {
			return nil, fmt.Errorf("%s: a role name must match %s", where, nameRe.String())
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(spec[name], &obj); err != nil || obj == nil {
			return nil, fmt.Errorf("%s must be an object of kind, prompt and skills", where)
		}
		for key := range obj {
			if key != "kind" && key != "prompt" && key != "skills" {
				return nil, fmt.Errorf("%s must be an object of kind, prompt and skills", where)
			}
		}
		var kind any = BuiltinRoles[name]
		if raw, ok := obj["kind"]; ok {
			if err := json.Unmarshal(raw, &kind); err != nil {
				return nil, err
			}
		}
		if k, ok := kind.(string); !ok || !slices.Contains(Kinds, k) {
			return nil, fmt.Errorf("%s: kind must be one of %v, got %v", where, Kinds, kind)
		}
		if builtin, ok := BuiltinRoles[name]; ok && kind != builtin {
			return nil, fmt.Errorf("%s is built in as kind %q; a project cannot change its kind", where, builtin)
		}
		role := Role{Kind: kind.(string), Skills: []string{}}
		var prompt *string
		if raw, ok := obj["prompt"]; ok {
			if err := json.Unmarshal(raw, &prompt); err != nil || prompt != nil && !IsRelative(*prompt) {
				return nil, fmt.Errorf("%s: prompt must be a relative path under .t12/prompts/", where)
			}
		}
		if prompt != nil {
			role.Prompt = filepath.Clean(*prompt)
		}
		var skills []string
		if raw, ok := obj["skills"]; ok {
			if err := json.Unmarshal(raw, &skills); err != nil {
				return nil, fmt.Errorf("%s: skills must be a list of names matching %s", where, nameRe.String())
			}
		}
		for _, skill := range skills {
			if !nameRe.MatchString(skill) {
				return nil, fmt.Errorf("%s: skills must be a list of names matching %s", where, nameRe.String())
			}
		}
		role.Skills = append(role.Skills, skills...)
		out[name] = role
	}
	return out, nil
}

// ReviewRoles are the names of the roles whose kind is review, sorted.
func ReviewRoles(roles map[string]Role) []string {
	var out []string
	for name, r := range roles {
		if r.Kind == "review" {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// SecurityRoots are the paths whose change the reviewer is told about. `.t12/` is
// always one, so a candidate that loosens the profile or adds the first security
// path is flagged to the review.
func (p Profile) SecurityRoots() []string {
	return append(append([]string{}, p.SecurityReviewPaths...), filepath.Dir(Path))
}
