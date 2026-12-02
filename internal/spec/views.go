package spec

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/huyle-gradion/turbo-12f/internal/manifesto"
)

func humanize(name string) string {
	s := strings.ReplaceAll(name, "-", " ")
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func given(m MustHave) string {
	if !m.Given() {
		return "_not given yet_"
	}
	return oneLine(m.Text)
}

func clauseText(lines []string) string {
	parts := make([]string, 0, len(lines))
	for _, l := range lines {
		if t := oneLine(l); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " and ")
}

func scenarioIDs(r Requirement) string {
	if len(r.Scenarios) == 0 {
		return "none"
	}
	ids := make([]string, len(r.Scenarios))
	for i, s := range r.Scenarios {
		ids[i] = s.ID
	}
	return strings.Join(ids, ", ")
}

func checkedBy(capability string) string {
	if capability == QualityCapability {
		return "QC static, QC E2E"
	}
	return "QC E2E"
}

func SRS(c Change) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Software requirements specification: %s\n\n", oneLine(c.Title))
	b.WriteString("Generated from the OpenSpec files of this change; do not edit by hand. Tailored ISO/IEC/IEEE 29148:2018, declared subset: stakeholder requirements, system requirements by capability, quality requirements, verification, constraints and decisions. Interface and data-dictionary clauses are left out; the Analyzer reads the code for those.\n\n")
	fmt.Fprintf(&b, "Change: `%s`\n\n", c.ID)

	b.WriteString("## 1. Purpose\n\n")
	fmt.Fprintf(&b, "%s\n\n", given(c.MustHaves.Goal))
	if strings.TrimSpace(c.Why) != "" {
		fmt.Fprintf(&b, "Why: %s\n\n", oneLine(c.Why))
	}

	b.WriteString("## 2. Scope\n\n")
	fmt.Fprintf(&b, "- **In scope:** the capabilities in section 5")
	if c.Project != "" {
		fmt.Fprintf(&b, " for %s", oneLine(c.Project))
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "- **Explicitly out:** %s\n", given(c.MustHaves.OutOfScope))
	b.WriteString("- **Accepted by:** the person who opened the request\n\n")

	b.WriteString("## 3. Definitions\n\n")
	if len(c.Glossary) == 0 {
		b.WriteString("_No terms defined._\n")
	}
	for _, t := range c.Glossary {
		fmt.Fprintf(&b, "- **%s**: %s\n", oneLine(t.Term), oneLine(t.Meaning))
	}

	b.WriteString("\n## 4. Overall description\n\n")
	fmt.Fprintf(&b, "- **Users:** %s\n", given(c.MustHaves.Users))
	fmt.Fprintf(&b, "- **Pages:** %s\n", given(c.MustHaves.Pages))
	fmt.Fprintf(&b, "- **Core journey:** %s\n", given(c.MustHaves.CoreJourney))
	fmt.Fprintf(&b, "- **Look:** %s\n", given(c.MustHaves.Look))
	if missing := c.MustHaves.Missing(); len(missing) > 0 {
		names := make([]string, len(missing))
		for i, k := range missing {
			names[i] = MustHaveLabels[k]
		}
		fmt.Fprintf(&b, "- **Readiness:** not ready; still needed from the person: %s\n", strings.Join(names, ", "))
	} else {
		b.WriteString("- **Readiness:** everything only the person can give is in\n")
	}
	if c.Request != "" {
		b.WriteString("- **The request, in the person's words:**\n\n")
		for line := range strings.SplitSeq(strings.TrimSpace(c.Request), "\n") {
			b.WriteString(strings.TrimRight("  > "+line, " ") + "\n")
		}
	}

	b.WriteString("\n## 5. Specific requirements by capability\n")
	for _, cp := range c.Capabilities {
		if cp.Name == QualityCapability {
			continue
		}
		writeSRSCapability(&b, cp)
	}

	b.WriteString("\n## 6. Quality requirements\n")
	if q := c.Capability(QualityCapability); q != nil {
		writeSRSCapability(&b, *q)
	} else {
		b.WriteString("\n_None._\n")
	}

	b.WriteString("\n## 7. Verification by scenario\n\n")
	b.WriteString("| Requirement | Priority | Scenarios | Checked by |\n|---|---|---|---|\n")
	for _, l := range c.Requirements() {
		r := l.Requirement
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", r.ID, r.Priority, scenarioIDs(r), checkedBy(l.Capability))
	}
	b.WriteString("\n")
	for _, l := range c.Requirements() {
		for _, s := range l.Requirement.Scenarios {
			fmt.Fprintf(&b, "- **%s** (%s) %s: given %s; when %s; then %s\n", s.ID, l.Requirement.ID, oneLine(s.Name), clauseText(s.Given), clauseText(s.When), clauseText(s.Then))
		}
	}

	b.WriteString("\n## 8. Decisions\n\n")
	if len(c.Decisions) == 0 {
		b.WriteString("_No decisions._\n")
	}
	for _, d := range c.Decisions {
		fmt.Fprintf(&b, "- **%s** (%s%s): %s Chosen: %s. %s\n", d.ID, d.Source, changeNote(d), oneLine(d.Question), oneLine(d.Choice), oneLine(d.Reason))
	}
	writeDeliverables(&b, c)
	return b.String()
}

func writeDeliverables(b *strings.Builder, c Change) {
	dir := "openspec/changes/" + c.ID
	reqs := c.Requirements()
	scenarios := 0
	for _, l := range reqs {
		scenarios += len(l.Requirement.Scenarios)
	}
	b.WriteString("\n## 9. Deliverables\n\n")
	b.WriteString("Where a mentor finds each layer of the Intern Evaluation Guide for this change. Files are in the project repository; views are the request's tabs in `t12 ui`.\n\n")
	b.WriteString("| Layer | What this change delivers | Where it lives |\n|---|---|---|\n")
	rows := [][3]string{
		{"G1 Acceptance criteria", fmt.Sprintf("%d requirements with %d scenarios, each traced to its test and live result", len(reqs), scenarios),
			"Sections 5 to 7 here; `" + dir + "/uat.md` to try by hand; the Acceptance view; `e2e/features/` for the browser scenarios"},
		{"G2 Factory delivered", "Every role's report and the hash-chained event log of the request",
			"The Loop trace view; the request report; `t12 request verify`"},
		{"G3 Slop test", "Mutation results on the changed lines, the Deslop and dependency checks, the release pull request",
			"QC's report (`reports/mutation/mutation.json`); the Report view"},
		{"G4 Escaped bugs", "The catch rate and the bugs people reported, with severity and cause class",
			"The Quality view (Operators)"},
		{"B1 Acceptance criteria", "This specification. Who accepts it: the person who opened the request",
			"`" + dir + "/srs.md`; the confirm decision in the Decisions view"},
		{"B2 Factory-ready spec", "The spec lint and readiness checks, and the questions asked after confirm (at most 3)",
			"The Context creator's turn reports; the Quality view's question count"},
		{"B3 Requirement gaps found by users", "Bugs from the bug bash whose cause class is a requirement gap",
			"The Quality view's reported bugs"},
	}
	for _, r := range rows {
		fmt.Fprintf(b, "| %s | %s | %s |\n", r[0], r[1], r[2])
	}
}

type UATStep struct {
	N                      int
	Journey                int
	JourneyName, Story     string
	Name, Scenario, Checks string
	Start, Do, Expect      string
	WhenSomethingGoesWrong bool
}

func UATSteps(c Change) []UATStep {
	var out []UATStep
	journey := 0
	for _, cp := range c.Capabilities {
		if cp.Name == QualityCapability {
			continue
		}
		journey++
		for _, errorCases := range []bool{false, true} {
			for _, r := range cp.Requirements {
				for _, s := range r.Scenarios {
					if s.Error != errorCases {
						continue
					}
					out = append(out, UATStep{N: len(out) + 1, Journey: journey, JourneyName: humanize(cp.Name), Story: oneLine(cp.Story),
						Name: oneLine(s.Name), Scenario: s.ID, Checks: r.ID, Start: clauseText(s.Given), Do: clauseText(s.When), Expect: clauseText(s.Then),
						WhenSomethingGoesWrong: errorCases})
				}
			}
		}
	}
	return out
}

func UAT(c Change) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Acceptance test script: %s\n\n", oneLine(c.Title))
	b.WriteString("Generated from this change's scenarios; do not edit by hand. Try each step on the test site, tick pass or fail, and for a fail write down what you saw.\n")
	steps := UATSteps(c)
	journey := 0
	for i, s := range steps {
		if s.Journey != journey {
			journey = s.Journey
			fmt.Fprintf(&b, "\n## Journey %d: %s\n\n%s\n", s.Journey, s.JourneyName, s.Story)
		}
		if s.WhenSomethingGoesWrong && (i == 0 || !steps[i-1].WhenSomethingGoesWrong || steps[i-1].Journey != s.Journey) {
			b.WriteString("\nWhen something goes wrong:\n")
		}
		fmt.Fprintf(&b, "\n%d. **%s** (`%s`, checks `%s`)\n", s.N, s.Name, s.Scenario, s.Checks)
		fmt.Fprintf(&b, "   - Start: %s\n   - Do: %s\n   - Expect: %s\n   - Result: [ ] pass  [ ] fail\n", s.Start, s.Do, s.Expect)
	}
	if len(steps) == 0 {
		b.WriteString("\n_No scenarios yet._\n")
	}
	return b.String()
}

func changeNote(d Decision) string {
	if d.Changeable {
		return ", changeable"
	}
	return ""
}

func writeSRSCapability(b *strings.Builder, cp Capability) {
	fmt.Fprintf(b, "\n### %s\n\n%s\n\n", humanize(cp.Name), oneLine(cp.Story))
	for _, r := range cp.Requirements {
		keeps := ""
		if r.Keeps {
			keeps = ", keeps existing behavior"
		}
		fmt.Fprintf(b, "- **%s** [%s, %s%s] %s\n", r.ID, r.Priority, r.Source, keeps, oneLine(r.Text))
	}
}

func priorityWords(p Priority) string {
	switch p {
	case Must:
		return "Must have"
	case Should:
		return "Should have"
	case Could:
		return "Nice to have"
	}
	return string(p)
}

var shallPlain = strings.NewReplacer("SHALL NOT", "will not", "SHALL", "will")

func Plain(c Change) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# What we will build: %s\n\n", oneLine(c.Title))
	if strings.TrimSpace(c.Request) != "" {
		b.WriteString("## What you asked for\n\n")
		for line := range strings.SplitSeq(strings.TrimSpace(c.Request), "\n") {
			b.WriteString(strings.TrimRight("> "+line, " ") + "\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("## Pages\n\n")
	fmt.Fprintf(&b, "%s\n\n", plainGiven(c.MustHaves.Pages))
	b.WriteString("## How it looks\n\n")
	fmt.Fprintf(&b, "%s\n\n", plainGiven(c.MustHaves.Look))

	b.WriteString("## What you get\n")
	for _, cp := range c.Capabilities {
		name := humanize(cp.Name)
		if cp.Name == QualityCapability {
			name = "How well it works"
		}
		fmt.Fprintf(&b, "\n### %s\n\n%s\n\n", name, oneLine(cp.Story))
		for _, r := range cp.Requirements {
			keeps := ""
			if r.Keeps {
				keeps = "; this keeps working as it does today"
			}
			fmt.Fprintf(&b, "- %s (%s%s)\n", oneLine(shallPlain.Replace(r.Text)), priorityWords(r.Priority), keeps)
			if len(r.Scenarios) > 0 && cp.Name != QualityCapability {
				s := r.Scenarios[0]
				fmt.Fprintf(&b, "  - Example: %s\n", exampleLine(s))
			}
		}
	}

	var chosen []Decision
	if len(c.Integrations) > 0 {
		b.WriteString("\n## What it connects to\n\nYou add each key in the project's settings before the project goes live.\n\n")
		for _, in := range c.Integrations {
			fmt.Fprintf(&b, "- %s: %s\n", in.Label(), oneLine(in.Use))
		}
	}
	for _, d := range c.Decisions {
		if d.Source == DecidedForYou {
			chosen = append(chosen, d)
		}
	}
	if len(chosen) > 0 {
		b.WriteString("\n## Chosen for you\n\nYou did not say these, so we picked them. Tell us if you want any changed.\n\n")
		for _, d := range chosen {
			fmt.Fprintf(&b, "- %s We chose: %s. %s [change this]\n", oneLine(d.Question), oneLine(d.Choice), oneLine(d.Reason))
		}
	}

	b.WriteString("\n## Left out for now\n\n")
	fmt.Fprintf(&b, "%s\n\n", plainGiven(c.MustHaves.OutOfScope))

	if missing := c.MustHaves.Missing(); len(missing) > 0 {
		b.WriteString("\n## Still needed from you\n\nWe cannot start until you tell us each of these.\n\n")
		for _, k := range missing {
			fmt.Fprintf(&b, "- %s\n", MustHaveLabels[k])
		}
	}

	if len(c.Glossary) > 0 {
		b.WriteString("\n## Words we use\n\n")
		for _, t := range c.Glossary {
			fmt.Fprintf(&b, "- %s: %s\n", oneLine(t.Term), oneLine(t.Meaning))
		}
	}
	return b.String()
}

func plainGiven(m MustHave) string {
	if !m.Given() {
		return "You have not told us yet."
	}
	return oneLine(m.Text)
}

func softClauses(lines []string) string {
	parts := make([]string, 0, len(lines))
	for _, l := range lines {
		t := strings.TrimRight(oneLine(l), ".!? ")
		if t == "" {
			continue
		}
		r := []rune(t)
		if len(r) > 1 && unicode.IsUpper(r[0]) && !unicode.IsUpper(r[1]) {
			r[0] = unicode.ToLower(r[0])
		}
		parts = append(parts, string(r))
	}
	return strings.Join(parts, " and ")
}

func exampleLine(s Scenario) string {
	return fmt.Sprintf("when %s, then %s.", softClauses(s.When), softClauses(s.Then))
}

var plainBanned = []struct {
	re    *regexp.Regexp
	word  string
	plain map[string]string
}{
	{regexp.MustCompile(`(?i)\blanes?\b`), "lane", map[string]string{"lane": "part", "lanes": "parts"}},
	{regexp.MustCompile(`(?i)\bbranch(es)?\b`), "branch", map[string]string{"branch": "version", "branches": "versions"}},
	{regexp.MustCompile(`(?i)\bcommits?\b`), "commit", map[string]string{"commit": "change", "commits": "changes"}},
	{regexp.MustCompile(`\bCI\b`), "CI", map[string]string{"ci": "automated checks"}},
	{regexp.MustCompile(`(?i)\btokens?\b`), "token", map[string]string{"token": "unit of text", "tokens": "units of text"}},
	{regexp.MustCompile(`(?i)\bhash(es)?\b`), "hash", map[string]string{"hash": "fingerprint", "hashes": "fingerprints"}},
	{regexp.MustCompile(`(?i)\b(strategist|orchestrator|engineer|analyzer|deslop|devops|context creator|red team|code review)\b|\bQC\b|\bSRE\b`), "a role name",
		map[string]string{"strategist": "planner", "orchestrator": "factory", "engineer": "builder", "analyzer": "planner", "deslop": "tidy check",
			"devops": "setup step", "context creator": "question step", "red team": "security check", "code review": "review", "qc": "tests", "sre": "operations"}},
}

var designTokens = regexp.MustCompile(`(?i)\bdesign tokens?\b`)

func PlainFit(s string) string {
	s = designTokens.ReplaceAllString(s, "design settings")
	for _, ban := range plainBanned {
		s = ban.re.ReplaceAllStringFunc(s, func(m string) string {
			plain := ban.plain[strings.ToLower(m)]
			if r := []rune(m); len(r) > 1 && unicode.IsUpper(r[0]) && !unicode.IsUpper(r[1]) {
				return strings.ToUpper(plain[:1]) + plain[1:]
			}
			return plain
		})
	}
	s = strings.ReplaceAll(strings.ReplaceAll(s, " — ", ", "), "—", ", ")
	var b strings.Builder
	last := 0
	for _, m := range sentenceSplit.FindAllStringIndex(s, -1) {
		b.WriteString(clipSentence(s[last:m[0]]))
		b.WriteString(s[m[0]:m[1]])
		last = m[1]
	}
	b.WriteString(clipSentence(s[last:]))
	return b.String()
}

func clipSentence(sentence string) string {
	words := strings.Fields(sentence)
	if len(words) <= PlainSentenceWords {
		return sentence
	}
	return strings.Join(words[:PlainSentenceWords], " ") + "..."
}

const (
	RulePlainWord   = "plain-word"
	RulePlainLength = "plain-length"
	RulePlainFiller = "plain-filler"
)

const PlainSentenceWords = 25

var (
	sentenceSplit = regexp.MustCompile(`[.!?]+\s+|\n`)
	mdNoise       = strings.NewReplacer("**", "", "`", "", "[change this]", "")
)

func LintPlain(text string) []Problem {
	var out []Problem
	for line := range strings.SplitSeq(text, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, ">") || trim == "" {
			continue
		}
		clean := mdNoise.Replace(strings.TrimLeft(trim, "#-* "))
		for _, ban := range plainBanned {
			if ban.re.MatchString(clean) {
				out = append(out, Problem{Rule: RulePlainWord, Where: snippet(clean), Word: ban.re.FindString(clean), Message: fmt.Sprintf("the plain view must not use %s", ban.word)})
			}
		}
		if w := manifesto.FindProseFiller(clean); w != "" {
			out = append(out, Problem{Rule: RulePlainFiller, Where: snippet(clean), Word: w, Message: fmt.Sprintf("the plain view must drop %q (Manifesto #2, #5, #8)", w)})
		}
		for _, sentence := range sentenceSplit.Split(clean, -1) {
			if n := len(strings.Fields(sentence)); n > PlainSentenceWords {
				out = append(out, Problem{Rule: RulePlainLength, Where: snippet(sentence), Message: fmt.Sprintf("the sentence has %d words; the limit is %d", n, PlainSentenceWords)})
			}
		}
	}
	return out
}

func snippet(s string) string {
	r := []rune(oneLine(s))
	if len(r) > 60 {
		return string(r[:60]) + "..."
	}
	return string(r)
}

func Brief(c Change) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Task brief: %s\n\nChange `%s`. Build exactly this and nothing more.\n\n", oneLine(c.Title), c.ID)
	b.WriteString("## Goal\n\n")
	fmt.Fprintf(&b, "%s\n\n", given(c.MustHaves.Goal))
	fmt.Fprintf(&b, "- **Users:** %s\n- **Pages:** %s\n- **Core journey:** %s\n", given(c.MustHaves.Users), given(c.MustHaves.Pages), given(c.MustHaves.CoreJourney))
	fmt.Fprintf(&b, "\n## Look\n\n%s\n\nBuild every screen in this look; no screen ships unstyled.\n", given(c.MustHaves.Look))
	fmt.Fprintf(&b, "\n## Out of scope\n\n%s\n", given(c.MustHaves.OutOfScope))

	for _, p := range Priorities {
		var section strings.Builder
		for _, cp := range c.Capabilities {
			for _, r := range cp.Requirements {
				if r.Priority != p {
					continue
				}
				fmt.Fprintf(&section, "### %s: %s (%s)\n\n%s\n\n", r.ID, oneLine(r.Title), cp.Name, oneLine(r.Text))
				for _, s := range r.Scenarios {
					fmt.Fprintf(&section, "- Scenario %s, %s:\n", s.ID, oneLine(s.Name))
					for _, part := range []struct {
						kw    string
						lines []string
					}{{"Given", s.Given}, {"When", s.When}, {"Then", s.Then}} {
						fmt.Fprintf(&section, "  - %s %s\n", part.kw, clauseText(part.lines))
					}
				}
				if len(r.Scenarios) > 0 {
					section.WriteString("\n")
				}
			}
		}
		if section.Len() == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n## %s requirements\n\n%s", humanize(string(p)), section.String())
	}

	if len(c.Decisions) > 0 {
		b.WriteString("\n## Decisions already made\n\nUse these; do not reopen them.\n\n")
		for _, d := range c.Decisions {
			fmt.Fprintf(&b, "- **%s** (%s): %s Chosen: %s.\n", d.ID, d.Source, oneLine(d.Question), oneLine(d.Choice))
		}
	}
	if len(c.Glossary) > 0 {
		b.WriteString("\n## Glossary\n\n")
		for _, t := range c.Glossary {
			fmt.Fprintf(&b, "- **%s**: %s\n", oneLine(t.Term), oneLine(t.Meaning))
		}
	}
	if strings.TrimSpace(c.Design) != "" {
		fmt.Fprintf(&b, "\n## Design notes\n\n%s\n", strings.TrimSpace(c.Design))
	}
	if len(c.Attachments) > 0 {
		b.WriteString("\n## Attached images\n\n")
		for _, a := range c.Attachments {
			fmt.Fprintf(&b, "- `%s` (%s, turn %d, artifact `%s`, sha256 `%s`)\n", oneLine(a.Name), a.MIMEType, a.Turn, a.Path, a.SHA256)
		}
	}
	if len(c.Integrations) > 0 {
		b.WriteString("\n## Integrations\n\nThe project connects to these services. Read their keys only through the environment variables named here; no key is ever in the code, the tests or the repository. Follow the `integrations` skill: one client module per provider behind an interface, a fake for every test, no network in tests.\n\n")
		for _, in := range c.Integrations {
			fmt.Fprintf(&b, "- **%s** (`%s`, %s): %s. Variables: %s", in.Label(), in.Provider, in.Auth, oneLine(in.Use), "`"+strings.Join(in.EnvVars, "`, `")+"`")
			if p := in.Path(); p != "" {
				fmt.Fprintf(&b, ". Route: `%s`", p)
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("\n## How it is judged\n\nEvery scenario above becomes a test that fails before your change and passes after it. Quality numbers are checked by script. Write no code comments.\n")
	return b.String()
}
