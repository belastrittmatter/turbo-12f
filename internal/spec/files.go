package spec

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type File struct {
	Path    string
	Content string
}

func ChangeDir(id string) string { return path.Join("openspec", "changes", id) }

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,60}$`)

func ValidID(id string) bool { return idRe.MatchString(id) }

func IsView(base string) bool { return base == "srs.md" || base == "plain.md" || base == "uat.md" }

func Files(c Change) []File {
	files := []File{
		{"proposal.md", renderProposal(c)},
		{"glossary.md", renderGlossary(c.Glossary)},
		{"decisions.md", renderDecisions(c.Decisions)},
		{"srs.md", SRS(c)},
		{"plain.md", Plain(c)},
		{"uat.md", UAT(c)},
	}
	for _, cp := range c.Capabilities {
		files = append(files, File{path.Join("specs", cp.Name, "spec.md"), renderCapability(cp)})
	}
	if strings.TrimSpace(c.Design) != "" {
		files = append(files, File{"design.md", strings.TrimSpace(c.Design) + "\n"})
	}
	if len(c.Attachments) > 0 {
		raw, _ := json.MarshalIndent(c.Attachments, "", "  ")
		files = append(files, File{"attachments.json", string(raw) + "\n"})
	}
	if len(c.Integrations) > 0 {
		raw, _ := json.MarshalIndent(c.Integrations, "", "  ")
		files = append(files, File{"integrations.json", string(raw) + "\n"})
	}
	slices.SortFunc(files, func(a, b File) int { return cmp.Compare(a.Path, b.Path) })
	return files
}

func Write(repoDir string, c Change) ([]string, error) {
	if !ValidID(c.ID) {
		return nil, fmt.Errorf("change id %q is not lower-case words joined by dashes", c.ID)
	}
	for _, cp := range c.Capabilities {
		if !capRe.MatchString(cp.Name) {
			return nil, fmt.Errorf("capability name %q is not lower-case words joined by dashes", cp.Name)
		}
	}
	dir := filepath.Join(repoDir, filepath.FromSlash(ChangeDir(c.ID)))
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	var written []string
	for _, f := range Files(c) {
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(p, []byte(f.Content), 0o644); err != nil {
			return nil, err
		}
		written = append(written, path.Join(ChangeDir(c.ID), f.Path))
	}
	return written, nil
}

var capRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

func renderProposal(c Change) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n- **Change:** %s\n", oneLine(c.Title), c.ID)
	if c.Project != "" {
		fmt.Fprintf(&b, "- **Project:** %s\n", oneLine(c.Project))
	}
	if c.Repository != "" {
		fmt.Fprintf(&b, "- **Repository:** %s\n", oneLine(c.Repository))
	}
	if c.ExistingProject {
		b.WriteString("- **Existing project:** yes\n")
	}
	if len(c.BuildsOn) > 0 {
		fmt.Fprintf(&b, "- **Builds on:** %s\n", strings.Join(c.BuildsOn, ", "))
	}
	b.WriteString("\n## Request\n\n")
	for line := range strings.SplitSeq(strings.TrimSpace(c.Request), "\n") {
		b.WriteString(strings.TrimRight("> "+line, " ") + "\n")
	}
	fmt.Fprintf(&b, "\n## Why\n\n%s\n\n## What Changes\n\n", strings.TrimSpace(c.Why))
	for _, cp := range c.Capabilities {
		must := 0
		for _, r := range cp.Requirements {
			if r.Priority == Must {
				must++
			}
		}
		fmt.Fprintf(&b, "- `%s`: %d requirements, %d must\n", cp.Name, len(cp.Requirements), must)
	}
	b.WriteString("\n## Capabilities\n\n")
	for _, cp := range c.Capabilities {
		fmt.Fprintf(&b, "- `%s`\n", cp.Name)
	}
	b.WriteString("\n## " + mustHavesHeading + "\n\n")
	for _, k := range MustHaveKeys {
		m := c.MustHaves.Get(k)
		if !m.Given() {
			fmt.Fprintf(&b, "- **%s:** %s\n", MustHaveLabels[k], notGiven)
			continue
		}
		fmt.Fprintf(&b, "- **%s:** %s\n", MustHaveLabels[k], oneLine(m.Text))
		if m.Quote != "" {
			fmt.Fprintf(&b, "  - Your words: %s\n", quoteMark+oneLine(m.Quote)+quoteMark)
		}
	}
	return b.String()
}

const (
	notGiven             = "_not given yet_"
	quoteMark            = "\""
	mustHavesHeading     = "What only the person can give"
	fiveMustHavesHeading = "The five things only the person can give"
)

func renderCapability(cp Capability) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n**User story:** %s\n", cp.Name, oneLine(cp.Story))
	if cp.Type != "" || len(cp.DependsOn) > 0 {
		fmt.Fprintf(&b, "\n**Task:** %s", cp.TaskType())
		if cp.Severity != "" {
			fmt.Fprintf(&b, " | **Severity:** %s", cp.Severity)
		}
		if len(cp.DependsOn) > 0 {
			fmt.Fprintf(&b, " | **Depends on:** %s", strings.Join(cp.DependsOn, ", "))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n## ADDED Requirements\n")
	for _, r := range cp.Requirements {
		fmt.Fprintf(&b, "\n### Requirement: %s\n%s\n\n**Id:** %s | **Priority:** %s | **Source:** %s", oneLine(r.Title), oneLine(r.Text), r.ID, r.Priority, r.Source)
		if r.Decision != "" {
			fmt.Fprintf(&b, " | **Decision:** %s", r.Decision)
		}
		if r.Turn > 0 {
			fmt.Fprintf(&b, " | **Turn:** %d", r.Turn)
		}
		if r.Keeps {
			b.WriteString(" | **Keeps:** existing behavior")
		}
		b.WriteString("\n")
		for _, s := range r.Scenarios {
			fmt.Fprintf(&b, "\n#### Scenario: %s\n**Id:** %s", oneLine(s.Name), s.ID)
			if s.ReadOnly {
				b.WriteString(" | **Read-only:** yes")
			}
			if s.Error {
				b.WriteString(" | **Error case:** yes")
			}
			b.WriteString("\n\n")
			writeClauses(&b, "GIVEN", s.Given)
			writeClauses(&b, "WHEN", s.When)
			writeClauses(&b, "THEN", s.Then)
		}
	}
	return b.String()
}

func writeClauses(b *strings.Builder, keyword string, clauses []string) {
	for i, c := range clauses {
		kw := keyword
		if i > 0 {
			kw = "AND"
		}
		fmt.Fprintf(b, "- **%s** %s\n", kw, oneLine(c))
	}
}

func renderGlossary(terms []Term) string {
	var b strings.Builder
	b.WriteString("# Glossary\n\n")
	for _, t := range terms {
		if t.Screen != "" {
			fmt.Fprintf(&b, "- **%s** (screen `%s`): %s\n", oneLine(t.Term), t.Screen, oneLine(t.Meaning))
			continue
		}
		fmt.Fprintf(&b, "- **%s**: %s\n", oneLine(t.Term), oneLine(t.Meaning))
	}
	return b.String()
}

func renderDecisions(ds []Decision) string {
	var b strings.Builder
	b.WriteString("# Decisions\n")
	for _, d := range ds {
		fmt.Fprintf(&b, "\n## %s: %s\n\n- **Source:** %s\n- **Choice:** %s\n", d.ID, oneLine(d.Question), d.Source, oneLine(d.Choice))
		if len(d.Options) > 0 {
			b.WriteString("- **Options:**\n")
			for _, o := range d.Options {
				fmt.Fprintf(&b, "  - %s\n", oneLine(o))
			}
		}
		fmt.Fprintf(&b, "- **Reason:** %s\n- **Changeable:** %s\n", oneLine(d.Reason), yesNo(d.Changeable))
	}
	return b.String()
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}
