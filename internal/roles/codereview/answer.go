package codereview

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/schema"
)

const ToolName = "code_review"

type Rule struct {
	ID            string   `json:"id"`
	Severity      string   `json:"severity"`
	Check         string   `json:"check"`
	Stacks        []string `json:"stacks,omitempty"`
	ExcludeStacks []string `json:"exclude_stacks,omitempty"`
}

type Pack struct {
	ID      string   `json:"id"`
	Version int      `json:"version"`
	Title   string   `json:"title"`
	Applies []string `json:"applies"`
	Stacks  []string `json:"stacks,omitempty"`
	Rules   []Rule   `json:"rules"`
}

func validateStackTags(packName string, tags ...string) error {
	for _, tok := range tags {
		if !project.ValidStackTag(tok) {
			return fmt.Errorf("%s: unknown stack tag %q", packName, tok)
		}
	}
	return nil
}

func Packs() ([]Pack, error) {
	names, err := fs.Glob(factory.Files, "codereview/packs/*.json")
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var out []Pack
	for _, name := range names {
		raw, err := fs.ReadFile(factory.Files, name)
		if err != nil {
			return nil, err
		}
		var p Pack
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if err := validateStackTags(name, p.Stacks...); err != nil {
			return nil, err
		}
		for _, r := range p.Rules {
			if err := validateStackTags(name, r.Stacks...); err != nil {
				return nil, err
			}
			if err := validateStackTags(name, r.ExcludeStacks...); err != nil {
				return nil, err
			}
		}
		out = append(out, p)
	}
	return out, nil
}

func stackAllows(tags map[string]bool, include, exclude []string) bool {
	if len(include) > 0 && !slices.ContainsFunc(include, func(tok string) bool {
		return tags[tok]
	}) {
		return false
	}
	if slices.ContainsFunc(exclude, func(tok string) bool {
		return tags[tok]
	}) {
		return false
	}
	return true
}

func packsFor(packs []Pack, changed []string, stack, worktree string) []Pack {
	unscoped := strings.TrimSpace(stack) == ""
	var tags map[string]bool
	if !unscoped {
		tags = project.StackTagsIn(stack, worktree)
	}
	var out []Pack
	for _, p := range packs {
		if !unscoped && !stackAllows(tags, p.Stacks, nil) {
			continue
		}
		if !slices.ContainsFunc(changed, func(f string) bool { return globs.Match(f, p.Applies) }) {
			continue
		}
		var rules []Rule
		for _, r := range p.Rules {
			if unscoped || stackAllows(tags, r.Stacks, r.ExcludeStacks) {
				r.Stacks = nil
				r.ExcludeStacks = nil
				rules = append(rules, r)
			}
		}
		if len(rules) == 0 {
			continue
		}
		cp := p
		cp.Stacks = nil
		cp.Rules = rules
		out = append(out, cp)
	}
	return out
}

// BlockingBrief is the part of the Engineer's brief that names the blocking rules code review applies to files
// like planned, so the Engineer writes to them instead of learning them from a send-back after the whole lane ran.
func BlockingBrief(planned []string, stack, worktree string) (string, error) {
	all, err := Packs()
	if err != nil {
		return "", err
	}
	var lines []string
	for _, p := range packsFor(all, planned, stack, worktree) {
		for _, r := range p.Rules {
			if r.Severity == "blocking" {
				lines = append(lines, fmt.Sprintf("- %s: %s", r.ID, r.Check))
			}
		}
	}
	if len(lines) == 0 {
		return "", nil
	}
	return "## Code review refuses\n\nCode review reads the finished lane and sends it back for any of these; write the change so none applies:\n" +
		strings.Join(lines, "\n"), nil
}

func ruleIDs(packs []Pack) []string {
	ids := []string{"spec", "unrequested"}
	for _, p := range packs {
		for _, r := range p.Rules {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

type Prior struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Evidence string `json:"evidence"`
}

var findingSeverities = []string{record.Blocking, record.ShouldFix, record.Note}

func argsSchema(rules []string) schema.S {
	finding := schema.Object(map[string]any{
		"id":       schema.Described(schema.Text(), "a stable id; an earlier finding keeps its id"),
		"axis":     schema.Enum("spec", "standards"),
		"rule":     schema.Described(schema.Enum(rules...), "a rule id of the packs, or spec"),
		"severity": schema.Enum(findingSeverities...),
		"path":     schema.Text(),
		"lines":    schema.Described(schema.Array(schema.Int(1), 2), "the first and last line in the candidate"),
		"what":     schema.Described(schema.Text(), "what this code is"),
		"problem":  schema.Described(schema.Text(), "the concrete case that goes wrong and what happens then"),
		"fix":      schema.Described(schema.Text(), "the smallest change that fixes it"),
		"skip":     schema.Described(schema.Text(), "what happens if we merge without the fix"),
	}, "id", "axis", "rule", "severity", "path", "lines", "what", "problem", "fix", "skip")
	return schema.Object(map[string]any{
		"hypotheses": schema.Described(schema.NonEmptyArray(schema.Text()), "two to four, from the requirements and the raw diff, before anything else"),
		"prior": schema.Array(schema.Object(map[string]any{
			"id":       schema.Text(),
			"status":   schema.Enum("fixed", "not-fixed", "no-longer-applies"),
			"evidence": schema.Described(schema.Text(), "the file and line that show it"),
		}, "id", "status", "evidence"), 0),
		"findings": schema.Array(finding, 0),
		"verdict":  schema.Enum(string(Approve), string(ChangesRequested)),
	}, "hypotheses", "prior", "findings", "verdict")
}

type answer struct {
	Hypotheses []string  `json:"hypotheses"`
	Prior      []Prior   `json:"prior"`
	Findings   []Finding `json:"findings"`
	Verdict    Verdict   `json:"verdict"`
}

func checkAnswer(tool string, args map[string]any, rules []string, prior []record.Finding) (*answer, string) {
	if tool != ToolName {
		return nil, fmt.Sprintf("the only answer is %s, not %q", ToolName, tool)
	}
	if vs := schema.Validate(argsSchema(rules), args); len(vs) > 0 {
		return nil, "the call does not match the schema:\n" + schema.Message(vs)
	}
	raw, _ := json.Marshal(args)
	var a answer
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, "wrong field type: " + err.Error()
	}
	if n := len(a.Hypotheses); n < 2 || n > 4 {
		return nil, fmt.Sprintf("write two to four hypotheses, not %d", n)
	}
	var problems []string
	for _, p := range prior {
		i := slices.IndexFunc(a.Prior, func(q Prior) bool { return q.ID == p.ID })
		switch {
		case i < 0:
			problems = append(problems, fmt.Sprintf("earlier finding %s has no status: say fixed, not-fixed or no-longer-applies with the file and line", p.ID))
		case a.Prior[i].Status == "not-fixed" && !slices.ContainsFunc(a.Findings, func(f Finding) bool { return f.ID == p.ID }):
			problems = append(problems, fmt.Sprintf("earlier finding %s is not fixed: it comes back as a finding with its id", p.ID))
		}
	}
	blocking := false
	for _, f := range a.Findings {
		if f.Axis == "spec" && f.Severity != record.Blocking {
			problems = append(problems, fmt.Sprintf("finding %s is on the spec axis: a contradiction with a requirement blocks", f.ID))
		}
		if f.Lines[0] > f.Lines[1] {
			problems = append(problems, fmt.Sprintf("finding %s: lines must be first then last", f.ID))
		}
		blocking = blocking || f.Severity == record.Blocking
	}
	switch {
	case blocking && a.Verdict == Approve:
		problems = append(problems, "a blocking finding means changes-requested")
	case !blocking && a.Verdict == ChangesRequested:
		problems = append(problems, "changes-requested needs a blocking finding")
	}
	if len(problems) > 0 {
		return nil, strings.Join(problems, "\n")
	}
	return &a, ""
}
