package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

// planView is the draft plan the person confirms, split into the parts the page presents side by side: a summary,
// a scope table, a timeline of who does what, the risks and assumptions, and the acceptance checklist.
type planView struct {
	Title       string            `json:"title"`
	Summary     string            `json:"summary"`
	Scope       []planScopeRow    `json:"scope"`
	Steps       []planStep        `json:"steps"`
	Risks       []string          `json:"risks"`
	Assumptions []planAssumption  `json:"assumptions"`
	Acceptance  []planAcceptGroup `json:"acceptance"`
}

type planScopeRow struct {
	In     bool   `json:"in"`
	Name   string `json:"name"`
	Detail string `json:"detail"`
}

// planStep is one stage of the timeline. Owner is who acts (the person or the factory), Role the factory role that
// does it; stages of the same wave run side by side.
type planStep struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Owner  string `json:"owner"`
	Role   string `json:"role"`
}

type planAssumption struct {
	Question   string `json:"question"`
	Choice     string `json:"choice"`
	Reason     string `json:"reason"`
	Changeable bool   `json:"changeable"`
}

type planAcceptGroup struct {
	Name  string           `json:"name"`
	Items []planAcceptItem `json:"items"`
}

type planAcceptItem struct {
	ID        string   `json:"id"`
	Text      string   `json:"text"`
	Priority  string   `json:"priority"`
	Keeps     bool     `json:"keeps,omitempty"`
	Scenarios []string `json:"scenarios"`
}

func planViewOf(c spec.Change) *planView {
	p := &planView{
		Title:       strings.TrimSpace(c.Title),
		Summary:     strings.TrimSpace(c.Why),
		Scope:       []planScopeRow{},
		Steps:       []planStep{},
		Risks:       []string{},
		Assumptions: []planAssumption{},
		Acceptance:  []planAcceptGroup{},
	}
	for _, cp := range c.Capabilities {
		if cp.Name == spec.QualityCapability {
			continue
		}
		p.Scope = append(p.Scope, planScopeRow{In: true, Name: planName(cp.Name), Detail: strings.TrimSpace(cp.Story)})
	}
	for _, line := range splitOutOfScope(c.MustHaves.OutOfScope.Text) {
		p.Scope = append(p.Scope, planScopeRow{Name: line})
	}
	p.Steps = planSteps(c)
	p.Risks = planRisks(c)
	for _, d := range c.Decisions {
		if d.Source != spec.DecidedForYou {
			continue
		}
		p.Assumptions = append(p.Assumptions, planAssumption{
			Question: strings.TrimSpace(d.Question), Choice: strings.TrimSpace(d.Choice),
			Reason: strings.TrimSpace(d.Reason), Changeable: d.Changeable,
		})
	}
	for _, cp := range c.Capabilities {
		g := planAcceptGroup{Name: planName(cp.Name), Items: []planAcceptItem{}}
		if cp.Name == spec.QualityCapability {
			g.Name = "How well it works"
		}
		for _, r := range cp.Requirements {
			if r.Priority != spec.Must && cp.Name != spec.QualityCapability {
				continue
			}
			item := planAcceptItem{ID: r.ID, Text: planSentence(r.Text), Priority: string(r.Priority), Keeps: r.Keeps, Scenarios: []string{}}
			for _, s := range r.Scenarios {
				item.Scenarios = append(item.Scenarios, strings.TrimSpace(s.Name))
			}
			g.Items = append(g.Items, item)
		}
		if len(g.Items) > 0 {
			p.Acceptance = append(p.Acceptance, g)
		}
	}
	return p
}

func planName(capability string) string {
	words := strings.ReplaceAll(strings.ReplaceAll(capability, "-", " "), "_", " ")
	if words == "" {
		return words
	}
	return strings.ToUpper(words[:1]) + words[1:]
}

func planSentence(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	return strings.NewReplacer(" SHALL NOT ", " will not ", " SHALL ", " will ").Replace(text)
}

func splitOutOfScope(text string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(text, func(r rune) bool { return r == ';' || r == '\n' }) {
		if part = strings.Trim(strings.TrimSpace(part), "-•*. "); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// planWaves orders the capabilities by what they depend on: wave 0 has none, wave n depends on something in an earlier
// wave. A dependency on a name that is not a capability, or a cycle, leaves the capability in the last wave.
func planWaves(caps []spec.Capability) [][]spec.Capability {
	level := map[string]int{}
	var depth func(name string, seen map[string]bool) int
	depth = func(name string, seen map[string]bool) int {
		if l, ok := level[name]; ok {
			return l
		}
		if seen[name] {
			return 0
		}
		seen[name] = true
		l := 0
		for _, cp := range caps {
			if cp.Name != name {
				continue
			}
			for _, dep := range cp.DependsOn {
				if slices.ContainsFunc(caps, func(o spec.Capability) bool { return o.Name == dep }) {
					l = max(l, depth(dep, seen)+1)
				}
			}
		}
		level[name] = l
		return l
	}
	var waves [][]spec.Capability
	for _, cp := range caps {
		l := depth(cp.Name, map[string]bool{})
		for len(waves) <= l {
			waves = append(waves, nil)
		}
		waves[l] = append(waves[l], cp)
	}
	return waves
}

func planSteps(c spec.Change) []planStep {
	steps := []planStep{
		{Title: "Confirm the plan", Detail: "You read this plan and confirm it, or ask for a change.", Owner: "You", Role: "Acceptor"},
		{Title: "Set up the project", Detail: "Creates the project folder and repository and checks that its baseline builds.", Owner: "The factory", Role: "DevOps"},
	}
	var buildable []spec.Capability
	for _, cp := range c.Capabilities {
		if cp.Name != spec.QualityCapability {
			buildable = append(buildable, cp)
		}
	}
	steps = append(steps, planStep{
		Title: "Split into parts", Detail: fmt.Sprintf("Cuts the plan into %d %s and orders them.", len(buildable), plural(len(buildable), "part", "parts")),
		Owner: "The factory", Role: "Strategy",
	})
	for i, wave := range planWaves(buildable) {
		var names []string
		for _, cp := range wave {
			names = append(names, planName(cp.Name))
		}
		title := "Build " + strings.Join(names, ", ")
		detail := "Each part is written and tested on its own."
		if len(wave) > 1 {
			detail = "These parts are built at the same time."
		}
		if i > 0 {
			detail += " Starts once the earlier parts have landed."
		}
		steps = append(steps, planStep{Title: title, Detail: detail, Owner: "The factory", Role: "Engineer"})
	}
	steps = append(steps,
		planStep{Title: "Check everything", Detail: "Runs every automatic test, looks at each screen, scans for security problems and has a separate reviewer read each change.", Owner: "The factory", Role: "QC, Review & Security"},
		planStep{Title: "Try it on the test site", Detail: "You open the test site, try it, and sign off or ask for a change.", Owner: "You", Role: "Acceptor"},
		planStep{Title: "Release", Detail: "The signed-off version goes live.", Owner: "You and the factory", Role: "Release"},
	)
	return steps
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func planRisks(c spec.Change) []string {
	risks := []string{}
	byName := map[string]spec.Capability{}
	for _, cp := range c.Capabilities {
		byName[cp.Name] = cp
	}
	for _, cp := range c.Capabilities {
		switch cp.TaskType() {
		case "bug":
			sev := cp.Severity
			if sev == "" {
				sev = "severity not set"
			}
			risks = append(risks, fmt.Sprintf("%s is a bug fix (%s): it has to reproduce the exact steps that go wrong before it counts as fixed.", planName(cp.Name), sev))
		case "security":
			risks = append(risks, fmt.Sprintf("%s is a security change: it gets an extra review before it joins the test site.", planName(cp.Name)))
		}
		for _, dep := range cp.DependsOn {
			if _, ok := byName[dep]; ok {
				risks = append(risks, fmt.Sprintf("%s cannot start until %s has landed, so a delay there delays it.", planName(cp.Name), planName(dep)))
			}
		}
		for _, r := range cp.Requirements {
			if r.Keeps {
				risks = append(risks, fmt.Sprintf("Existing behavior must keep working: %s", planSentence(r.Text)))
			}
		}
	}
	return risks
}
