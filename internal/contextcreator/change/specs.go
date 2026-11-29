package change

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Capabilities are the capabilities proposal.md lists under `## Capabilities`, in the order written: a
// bullet whose first word is the name in kebab-case (`- chat-picker: ...`; a name may have `/` for a nested
// capability). A bullet that does not start with such a name is not a capability.
func Capabilities(proposal string) []string {
	body, ok := lookup(sections(proposal, 2), "Capabilities")
	if !ok {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for line := range strings.SplitSeq(body, "\n") {
		t := strings.TrimRight(line, " \t\r")
		if !strings.HasPrefix(t, "- ") && !strings.HasPrefix(t, "* ") {
			continue
		}
		name := bulletName(strings.TrimLeft(t[2:], " \t`*"))
		if name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

var nameRe = regexp.MustCompile("^([a-z0-9][a-z0-9/_-]*)([ :`*(]|$)")

func bulletName(s string) string {
	m := nameRe.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	return strings.TrimRight(m[1], "/")
}

// CapabilityLine is the text of the bullet that lists the capability in proposal.md, after its name, or "".
func CapabilityLine(proposal, capability string) string {
	body, _ := lookup(sections(proposal, 2), "Capabilities")
	for line := range strings.SplitSeq(body, "\n") {
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, "- ") && !strings.HasPrefix(t, "* ") {
			continue
		}
		rest := strings.TrimLeft(t[2:], " \t`*")
		if bulletName(rest) != capability {
			continue
		}
		rest = strings.TrimPrefix(rest, capability)
		return oneLine(strings.TrimLeft(rest, " \t`*:-"))
	}
	return ""
}

// WhatChanges are the bullets of proposal.md's `## What Changes`, or its whole text when it has none.
func WhatChanges(proposal string) []string {
	body, _ := lookup(sections(proposal, 2), "What Changes")
	var out []string
	for line := range strings.SplitSeq(body, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* ") {
			if s := oneLine(t[2:]); s != "" {
				out = append(out, s)
			}
		}
	}
	if len(out) == 0 {
		if s := oneLine(body); s != "" {
			out = append(out, s)
		}
	}
	return out
}

var spaceRe = regexp.MustCompile(`\s+`)

func oneLine(s string) string {
	return strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
}

func clause(s string) string {
	return strings.TrimRight(oneLine(s), ". ")
}

// Criteria are the acceptance criteria of the requirements of one capability, in order: each scenario of an
// ADDED or MODIFIED requirement as one sentence `Given ..., when ..., then ..., and ...` (a scenario with no
// GIVEN line starts `Given the requirement "<name>"`), and a REMOVED requirement as one criterion from its
// `Effect on existing data`.
func Criteria(reqs []Requirement) []string {
	var out []string
	for _, r := range reqs {
		if r.Section == "REMOVED" {
			effect := clause(r.Fields["effect on existing data"])
			if effect == "" {
				continue
			}
			out = append(out, fmt.Sprintf(`Given the requirement "%s" is removed, when existing data from before the removal is used, then %s`, r.Name, effect))
			continue
		}
		for _, s := range r.Scenarios {
			if c := scenarioSentence(r, s); c != "" {
				out = append(out, c)
			}
		}
	}
	return out
}

func scenarioSentence(r Requirement, s Scenario) string {
	var parts []string
	hasGiven := false
	for _, st := range s.Steps {
		text := clause(st.Text)
		if text == "" {
			continue
		}
		switch st.Kind {
		case "GIVEN":
			hasGiven = true
			parts = append(parts, "Given "+text)
		case "WHEN":
			parts = append(parts, "when "+text)
		case "THEN":
			parts = append(parts, "then "+text)
		default:
			parts = append(parts, "and "+text)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	if !hasGiven {
		parts = append([]string{fmt.Sprintf(`Given the requirement "%s"`, r.Name)}, parts...)
	} else {
		// A GIVEN written after its WHEN still opens the sentence.
		sort.SliceStable(parts, func(i, j int) bool {
			return strings.HasPrefix(parts[i], "Given ") && !strings.HasPrefix(parts[j], "Given ")
		})
	}
	return strings.Join(parts, ", ")
}

// SkipSpecsCriteria are the criteria of a change with no spec delta (`skip_specs: true`): one per bullet of
// proposal.md's `## What Changes`, each saying that the change is built and the bullet holds.
func SkipSpecsCriteria(id, proposal string) []string {
	var out []string
	for _, w := range WhatChanges(proposal) {
		out = append(out, fmt.Sprintf("Given the change %q, when it is built, then %s", id, clause(w)))
	}
	if len(out) == 0 {
		out = append(out, fmt.Sprintf("Given the change %q, when it is built, then the project behaves as before and its tests pass", id))
	}
	return out
}

// NewLivingSpec is the text of a living spec that has no requirement yet.
func NewLivingSpec(capability string) string {
	return "# " + capability + "\n\n## Requirements\n"
}

const requirementsHeading = "## Requirements"

func normName(s string) string { return strings.ToLower(oneLine(s)) }

// Fold applies a capability's spec delta to its living spec and returns the new text. living is "" when the
// capability is new. REMOVED requirements are deleted, MODIFIED ones replace the requirement of the same name,
// ADDED ones are appended to `## Requirements`; names compare without regard to case or spacing. A MODIFIED or
// REMOVED name the living spec does not have, and an ADDED name it already has, are errors; every one is listed.
func Fold(living, capability string, delta []Requirement) (string, error) {
	if strings.TrimSpace(living) == "" {
		living = NewLivingSpec(capability)
	}
	lines := strings.Split(strings.TrimRight(living, "\n"), "\n")
	start := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == requirementsHeading {
			start = i
			break
		}
	}
	if start < 0 {
		lines = append(lines, "", requirementsHeading)
		start = len(lines) - 1
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(lines[i], "## ") {
			end = i
			break
		}
	}
	var intro []string
	var blocks []specBlock
	for _, l := range lines[start+1 : end] {
		t := strings.TrimRight(l, " \t\r")
		if m := reqRe.FindStringSubmatch(t); m != nil {
			blocks = append(blocks, specBlock{name: m[1]})
		} else if len(blocks) > 0 && blocks[len(blocks)-1].name != "" && headingRe.MatchString(t) {
			// Another heading ends the requirement before it; its text stays where it is (a block with no name).
			blocks = append(blocks, specBlock{})
		}
		if len(blocks) == 0 {
			intro = append(intro, l)
		} else {
			blocks[len(blocks)-1].lines = append(blocks[len(blocks)-1].lines, l)
		}
	}
	var problems []string
	find := func(name string) int {
		for i, b := range blocks {
			if b.name != "" && normName(b.name) == normName(name) {
				return i
			}
		}
		return -1
	}
	seen := map[string]bool{}
	for _, r := range delta {
		key := r.Section + "/" + normName(r.Name)
		if seen[key] {
			problems = append(problems, fmt.Sprintf("requirement %q appears twice in the delta", r.Name))
		}
		seen[key] = true
	}
	if len(problems) > 0 {
		return "", fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	for _, r := range delta {
		if r.Section != "REMOVED" {
			continue
		}
		i := find(r.Name)
		if i < 0 {
			problems = append(problems, fmt.Sprintf("REMOVED requirement %q is not in the living spec of %s", r.Name, capability))
			continue
		}
		blocks = append(blocks[:i], blocks[i+1:]...)
	}
	for _, r := range delta {
		if r.Section != "MODIFIED" {
			continue
		}
		i := find(r.Name)
		if i < 0 {
			problems = append(problems, fmt.Sprintf("MODIFIED requirement %q is not in the living spec of %s", r.Name, capability))
			continue
		}
		blocks[i] = specBlock{name: r.Name, lines: strings.Split(r.Block, "\n")}
	}
	for _, r := range delta {
		if r.Section != "ADDED" {
			continue
		}
		if find(r.Name) >= 0 {
			problems = append(problems, fmt.Sprintf("ADDED requirement %q is already in the living spec of %s", r.Name, capability))
			continue
		}
		blocks = append(blocks, specBlock{name: r.Name, lines: strings.Split(r.Block, "\n")})
	}
	if len(problems) > 0 {
		return "", fmt.Errorf("%s", strings.Join(problems, "; "))
	}
	out := append([]string{}, lines[:start+1]...)
	if t := strings.TrimSpace(strings.Join(intro, "\n")); t != "" {
		out = append(out, "", t)
	}
	for _, b := range blocks {
		out = append(out, "", strings.TrimRight(strings.Join(b.lines, "\n"), "\n"))
	}
	if end < len(lines) {
		out = append(out, "")
		out = append(out, lines[end:]...)
	}
	return strings.Join(out, "\n") + "\n", nil
}

type specBlock struct {
	name  string
	lines []string
}
