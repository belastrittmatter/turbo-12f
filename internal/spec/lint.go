package spec

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/dag"
	"github.com/huyle-gradion/turbo-12f/internal/integrations"
	"github.com/huyle-gradion/turbo-12f/internal/manifesto"
)

const (
	RuleChange        = "change"
	RuleCapability    = "capability"
	RuleStory         = "story"
	RuleID            = "id"
	RuleDuplicateID   = "duplicate-id"
	RuleTitle         = "title"
	RuleShall         = "shall"
	RulePriority      = "priority"
	RuleSource        = "source"
	RuleDecision      = "decision"
	RuleScenario      = "scenario"
	RuleGWT           = "gwt"
	RuleQuality       = "quality"
	RuleQualityNumber = "quality-number"
	RuleGlossary      = "glossary"
	RuleGlossaryUsed  = "glossary-used"
	RuleScreen        = "screen"
	RuleTask          = "task"
	RuleReadOnly      = "readonly"
	RuleKeeps         = "keeps"
	RuleVague         = "vague"
	RuleTBD           = "tbd"
	RuleFiller        = "prose-filler"
	RuleSourceTurn    = "source-turn"
	RuleErrorScenario = "error-scenario"
	RuleIntegration   = "integration"
	RuleScraping      = "no-scraping"
)

var (
	reqIDRe    = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}-REQ-\d{3}$`)
	scenIDRe   = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,9}-SC-\d{3}$`)
	shallRe    = regexp.MustCompile(`\bSHALL\b`)
	scrapeRe   = regexp.MustCompile(`(?i)\bscrap(?:e|es|ed|er|ers|ing)\b|\b(?:linkedin|facebook|instagram|tiktok)\b[^.\n]{0,60}\b(?:crawl\w*|harvest\w*|headless)\b|\b(?:crawl\w*|harvest\w*|headless)\b[^.\n]{0,60}\b(?:linkedin|facebook|instagram|tiktok)\b`)
	digitRe    = regexp.MustCompile(`\d`)
	writeRe    = regexp.MustCompile(`(?i)\b(sign(s|ed)? in|log(s|ged)? in|submit\w*|creat\w*|delet\w*|edit\w*|publish\w*|sav(e|es|ed|ing)|upload\w*|writ(e|es|ing|ten)|add(s|ed)?|remov\w*|updat\w*|comment(s|ed)? on|post(s|ed)? (a|an|the|new|comment))\b`)
	storyOpen  = regexp.MustCompile(`(?i)^as (a|an|the|someone|one)\b.*\bI want\b`)
	vagueRe    = regexp.MustCompile(`(?i)\b(properly|appropriate(ly)?|as needed|quickly|fast|user[- ]friendly|easy|easily|intuitive(ly)?|seamless(ly)?|robust|efficient(ly)?|reasonabl[ey]|adequate(ly)?|several|a few|etc|and so on|and/or)\b`)
	tbdRe      = regexp.MustCompile(`(?i)\b(tbd|tbc|todo|to be (decided|defined|confirmed))\b|\?\?`)
	screenIDRe = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
)

func Lint(c Change) []Problem {
	var out []Problem
	add := func(rule, where, format string, args ...any) {
		out = append(out, Problem{Rule: rule, Where: where, Message: fmt.Sprintf(format, args...)})
	}

	if !ValidID(c.ID) {
		add(RuleChange, c.ID, "the change id must be lower-case words joined by dashes")
	}
	if strings.TrimSpace(c.Title) == "" {
		add(RuleChange, c.ID, "the change has no title")
	}
	if strings.TrimSpace(c.Why) == "" {
		add(RuleChange, c.ID, "the change has no why")
	}
	if len(c.Capabilities) == 0 {
		add(RuleCapability, c.ID, "the change has no capability")
	}

	decisions := map[string]Source{}
	for _, d := range c.Decisions {
		if d.ID == "" {
			add(RuleDecision, "", "a decision has no id")
			continue
		}
		if _, dup := decisions[d.ID]; dup {
			add(RuleDuplicateID, d.ID, "two decisions have the id %s", d.ID)
		}
		decisions[d.ID] = d.Source
		if !validSource(d.Source) {
			add(RuleSource, d.ID, "the decision's source must be said, accepted or decided for you")
		}
		if strings.TrimSpace(d.Question) == "" || strings.TrimSpace(d.Choice) == "" || strings.TrimSpace(d.Reason) == "" {
			add(RuleDecision, d.ID, "a decision needs a question, a choice and a reason")
		}
	}

	seen := map[string]string{}
	claim := func(id, where string) {
		if first, dup := seen[id]; dup {
			add(RuleDuplicateID, where, "the id %s is already used by %s", id, first)
			return
		}
		seen[id] = where
	}
	var corpus strings.Builder
	capNames := map[string]bool{}
	for _, cp := range c.Capabilities {
		where := "capability " + cp.Name
		if !capRe.MatchString(cp.Name) {
			add(RuleCapability, where, "the capability name must be lower-case words joined by dashes")
		}
		if capNames[cp.Name] {
			add(RuleCapability, where, "two capabilities are named %s", cp.Name)
		}
		capNames[cp.Name] = true
		if !storyOpen.MatchString(oneLine(cp.Story)) {
			add(RuleStory, where, "the capability must open with a user story: \"As a <user>, I want <goal>, so that <reason>\"")
		}
		corpus.WriteString(cp.Story + "\n")
		if len(cp.Requirements) == 0 {
			add(RuleCapability, where, "the capability has no requirement")
		}
		titles := map[string]bool{}
		for _, r := range cp.Requirements {
			rw := r.ID
			if rw == "" {
				rw = where
			}
			if !reqIDRe.MatchString(r.ID) {
				add(RuleID, rw, "the requirement id %q must look like BLOG-REQ-001", r.ID)
			} else {
				claim(r.ID, "the requirement "+r.ID)
			}
			if t := oneLine(r.Title); t == "" {
				add(RuleTitle, rw, "the requirement has no title")
			} else if titles[strings.ToLower(t)] {
				add(RuleTitle, rw, "two requirements of %s are titled %q", cp.Name, t)
			} else {
				titles[strings.ToLower(t)] = true
			}
			if !shallRe.MatchString(r.Text) {
				add(RuleShall, rw, "the requirement text must say SHALL (upper case)")
			}
			if !validPriority(r.Priority) {
				add(RulePriority, rw, "the priority must be must, should or could, not %q", r.Priority)
			}
			if !validSource(r.Source) {
				add(RuleSource, rw, "the source must be said, accepted or decided for you, not %q", r.Source)
			}
			if r.Source == DecidedForYou {
				if got, ok := decisions[r.Decision]; !ok || got != DecidedForYou {
					add(RuleDecision, rw, "a requirement decided for the person must name a decided-for-you decision, not %q", r.Decision)
				}
			} else if r.Decision != "" {
				if _, ok := decisions[r.Decision]; !ok {
					add(RuleDecision, rw, "the requirement names the decision %q, which does not exist", r.Decision)
				}
			}
			if r.Priority == Must && len(r.Scenarios) == 0 {
				add(RuleScenario, rw, "a must requirement needs at least one scenario")
			}
			if r.Source == Said && r.Turn < 1 {
				add(RuleSourceTurn, rw, "a requirement the person said must name the turn in which they said it")
			}
			wordProblems(add, rw, r.Text)
			if w := tbdRe.FindString(r.Title); w != "" {
				add(RuleTBD, rw, "%q leaves it undecided: decide it or ask the person (%q)", w, oneLine(r.Title))
			}
			if cp.Name == QualityCapability && !digitRe.MatchString(r.Text) {
				add(RuleQualityNumber, rw, "every quality requirement must carry a number")
			}
			corpus.WriteString(r.Title + "\n" + r.Text + "\n")
			for _, s := range r.Scenarios {
				sw := s.ID
				if sw == "" {
					sw = rw
				}
				if !scenIDRe.MatchString(s.ID) {
					add(RuleID, sw, "the scenario id %q must look like BLOG-SC-001", s.ID)
				} else {
					claim(s.ID, "the scenario "+s.ID)
				}
				if oneLine(s.Name) == "" {
					add(RuleGWT, sw, "the scenario has no name")
				}
				for _, part := range []struct {
					name  string
					lines []string
				}{{"Given", s.Given}, {"When", s.When}, {"Then", s.Then}} {
					if !anyText(part.lines) {
						add(RuleGWT, sw, "the scenario has no %s", part.name)
					}
					for _, l := range part.lines {
						if strings.TrimSpace(l) == "" {
							add(RuleGWT, sw, "the scenario has an empty %s line", part.name)
						}
						corpus.WriteString(l + "\n")
						wordProblems(add, sw, l)
					}
				}
				if s.ReadOnly {
					for _, l := range append(slices.Clone(s.Given), s.When...) {
						if w := writeRe.FindString(l); w != "" {
							add(RuleReadOnly, sw, "the scenario is read-only but %q signs in or writes (%q); a read-only scenario only reads pages", l, w)
							break
						}
					}
				}
			}
		}
	}

	for _, cp := range c.Capabilities {
		where := "capability " + cp.Name
		if t := cp.TaskType(); (t == "feature" || t == "change") && cp.Name != QualityCapability {
			scenarios, errors := 0, 0
			for _, r := range cp.Requirements {
				for _, s := range r.Scenarios {
					scenarios++
					if s.Error {
						errors++
					}
				}
			}
			if scenarios > 0 && errors == 0 {
				add(RuleErrorScenario, where, "the journey needs an error scenario: what the person sees when something goes wrong (a wrong input, a missing post, a refusal)")
			}
		}
		if cp.Type != "" && !slices.Contains(TaskTypes, cp.Type) {
			add(RuleTask, where, "the task type %q is not one of %s", cp.Type, strings.Join(TaskTypes, ", "))
		}
		switch {
		case cp.TaskType() == "bug" && !slices.Contains(Severities, cp.Severity):
			add(RuleTask, where, "a bug needs a severity: %s", strings.Join(Severities, ", "))
		case cp.TaskType() != "bug" && cp.Severity != "":
			add(RuleTask, where, "only a bug has a severity")
		}
		for _, d := range cp.DependsOn {
			if d == cp.Name || !capNames[d] {
				add(RuleTask, where, "depends on %q, which is not another capability of this change", d)
			}
		}
	}
	capIdx := map[string]int{}
	for i, cp := range c.Capabilities {
		if _, exists := capIdx[cp.Name]; !exists {
			capIdx[cp.Name] = i
		}
	}
	capDeps := make([][]int, len(c.Capabilities))
	for i, cp := range c.Capabilities {
		if capIdx[cp.Name] != i {
			continue
		}
		for _, d := range cp.DependsOn {
			if d == cp.Name || !capNames[d] {
				continue
			}
			j := capIdx[d]
			if !slices.Contains(capDeps[i], j) {
				capDeps[i] = append(capDeps[i], j)
			}
		}
	}
	if _, cyclic := dag.Order(capDeps); len(cyclic) > 0 {
		names := make([]string, len(cyclic))
		for k, i := range cyclic {
			names[k] = c.Capabilities[i].Name
		}
		add(RuleTask, c.ID, "capabilities depend on each other in a cycle: %s", strings.Join(names, ", "))
	}
	existing := len(c.BuildsOn) > 0 || c.ExistingProject || strings.TrimSpace(c.Repository) != ""
	if q := c.Capability(QualityCapability); !existing && (q == nil || len(q.Requirements) == 0) {
		add(RuleQuality, c.ID, "the change needs a %s capability with numbered requirements", QualityCapability)
	}
	if !existing {
		for _, cp := range c.Capabilities {
			for _, r := range cp.Requirements {
				if r.Keeps {
					add(RuleKeeps, r.ID, "the requirement keeps existing behavior, but the project is new: a first change has nothing to keep")
				}
			}
		}
	}

	if len(c.Glossary) == 0 {
		add(RuleGlossary, c.ID, "the change has no glossary")
	}
	text := strings.ToLower(corpus.String())
	var steps strings.Builder
	for _, cp := range c.Capabilities {
		for _, r := range cp.Requirements {
			for _, s := range r.Scenarios {
				for _, clause := range slices.Concat(s.Given, s.When, s.Then) {
					steps.WriteString(strings.ToLower(oneLine(clause)) + "\n")
				}
			}
		}
	}
	terms, screens := map[string]bool{}, map[string]bool{}
	for _, t := range c.Glossary {
		name := strings.ToLower(oneLine(t.Term))
		if name == "" || oneLine(t.Meaning) == "" {
			add(RuleGlossary, t.Term, "a glossary entry needs a term and a meaning")
			continue
		}
		if terms[name] {
			add(RuleGlossary, t.Term, "the term %q is defined twice", t.Term)
		}
		terms[name] = true
		if !strings.Contains(text, name) {
			add(RuleGlossaryUsed, t.Term, "the glossary term %q is not used by any requirement or scenario", t.Term)
		}
		if t.Screen == "" {
			continue
		}
		switch {
		case !screenIDRe.MatchString(t.Screen):
			add(RuleScreen, t.Term, "the screen id %q is not lower-case words joined by dashes", t.Screen)
		case screens[t.Screen]:
			add(RuleScreen, t.Term, "the screen id %q names two terms", t.Screen)
		case !strings.Contains(steps.String(), name):
			add(RuleScreen, t.Term, "no scenario step names the screen %q, so nothing captures it", t.Term)
		}
		screens[t.Screen] = true
	}
	for _, in := range c.Integrations {
		wordProblems(add, "integration "+in.Provider, in.Use)
	}
	for _, p := range integrations.Check(c.Integrations) {
		add(RuleIntegration, "", "%s", p)
	}
	return out
}

func wordProblems(add func(rule, where, format string, args ...any), where, text string) {
	if w := vagueRe.FindString(text); w != "" {
		add(RuleVague, where, "%q cannot be tested: say it with a number, a name or what is seen (%q)", w, oneLine(text))
	}
	if w := tbdRe.FindString(text); w != "" {
		add(RuleTBD, where, "%q leaves it undecided: decide it or ask the person (%q)", w, oneLine(text))
	}
	if w := manifesto.FindProseFiller(text); w != "" {
		add(RuleFiller, where, "%q is low-value filler (Manifesto #2, #5, #8): state the requirement plainly (%q)", w, oneLine(text))
	}
	if w := scrapeRe.FindString(text); w != "" {
		add(RuleScraping, where, "%q asks for scraping, which the sites it would read forbid in their terms and the factory does not build: use the provider's official API as an integration, a file the person uploads, or links they paste (%q)", w, oneLine(text))
	}
}

func anyText(lines []string) bool {
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			return true
		}
	}
	return false
}

func validPriority(p Priority) bool {
	return slices.Contains(Priorities, p)
}

func validSource(s Source) bool {
	return slices.Contains(Sources, s)
}
