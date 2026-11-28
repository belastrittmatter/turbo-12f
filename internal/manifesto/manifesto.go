package manifesto

import (
	"regexp"
	"slices"
	"strings"
)

var (
	narrationFillerRe = regexp.MustCompile(`(?i)(?:\b(?:it is (?:important|worth) (?:to )?not(?:e|ing)|it should be noted that|let'?s (?:delve|explore|dive) into|this (?:document|section|guide|summary) (?:describes|outlines|explains|covers)|in (?:summary|conclusion),? (?:we|this)|as mentioned (?:above|earlier)|please note that|in order to|due to the fact that|for the purpose of|with regard to|at this point in time)\b|\b(?:certainly|great question)!)`)
	promoWordRe       = regexp.MustCompile(`(?i)\b(?:seamless(?:ly)?|robust|leverag(?:e|es|ing)|delve|cutting-edge|game-?changer|world-class|revolutioni[sz]e|effortless(?:ly)?|elevate|unlock|supercharge|streamline)\b`)
)

func FindProseFiller(text string) string {
	if m := narrationFillerRe.FindString(text); m != "" {
		return m
	}
	if m := promoWordRe.FindString(text); m != "" {
		return m
	}
	if strings.Contains(text, "—") {
		return "—"
	}
	return ""
}

type Principle struct {
	ID      string `json:"id"`
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
}

var catalog = []Principle{
	{ID: "#2", Slug: "asymmetric-effort", Title: "Asymmetric review effort", Summary: "Generation is cheap while human attention is scarce; keep generated artifacts compact and pre-checked."},
	{ID: "#5", Slug: "signal-over-noise", Title: "Signal over noise", Summary: "Trim low-value narration, dead weight, and filler so maintainers spend attention on real risks and decisions."},
	{ID: "#6", Slug: "root-cause-over-workarounds", Title: "Root cause over workarounds", Summary: "Fix underlying causes and subtract complexity instead of layering additive workarounds, empty catches, or casts."},
	{ID: "#8", Slug: "non-compounding-bloat", Title: "Non-compounding bloat", Summary: "Keep code, specs, and living docs crisp because leftover prose and duplication compound across future runs."},
	{ID: "#14", Slug: "ai-authorship-disclosure", Title: "AI authorship disclosure", Summary: "Disclose factory and model authorship clearly wherever generated changes and releases are reviewed."},
	{ID: "#15", Slug: "verified-gate-reporting", Title: "Verified gate reporting", Summary: "List automated gates passed and record unrun, failed, or timed-out checks explicitly instead of assuming clean."},
	{ID: "#17", Slug: "human-review-focus", Title: "Bounded human review focus", Summary: "Surface a bounded, deduplicated list of decisions, risky changes, and advisory findings for review."},
	{ID: "#18", Slug: "calibrated-scrutiny", Title: "Stakes-calibrated scrutiny", Summary: "Prioritize novel changes, unpredicted behavior, and security or policy boundaries ahead of routine output."},
	{ID: "#19", Slug: "outcomes-over-volume", Title: "Outcomes over output volume", Summary: "Foreground shipped acceptance criteria, catch rate, escaped defects, and review effort ahead of raw output."},
	{ID: "#21", Slug: "guardrail-promotion", Title: "Guardrail promotion", Summary: "Turn recurring slop patterns and escaped defects into concrete guardrail proposals for Operator approval."},
}

var byID = func() map[string]Principle {
	m := make(map[string]Principle, len(catalog))
	for _, p := range catalog {
		m[p.ID] = p
	}
	return m
}()

func Principles() []Principle {
	return slices.Clone(catalog)
}

func Lookup(id string) (Principle, bool) {
	p, ok := byID[id]
	return p, ok
}

func NormalizeIDs(ids []string) []string {
	var out []string
	for _, id := range ids {
		if _, ok := byID[id]; ok && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func FormatTags(ids []string) string {
	ids = NormalizeIDs(ids)
	if len(ids) == 0 {
		return ""
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		p := byID[id]
		parts = append(parts, p.ID+" "+p.Title)
	}
	return "Manifesto " + strings.Join(parts, "; ")
}

func ForDeslopPattern(pattern string) []string {
	switch pattern {
	case "fake-success":
		return []string{"#6", "#15"}
	case "over-built":
		return []string{"#5", "#8"}
	case "doc-narration":
		return []string{"#2", "#5", "#8"}
	case "additive-workaround":
		return []string{"#6"}
	default:
		return nil
	}
}

func ForCodeReviewRule(rule string) []string {
	switch rule {
	case "spec":
		return []string{"#19"}
	case "lean-speculative", "lean-forwarder", "lean-new-dependency", "lean-config", "lean-state":
		return []string{"#5", "#8"}
	case "unrequested":
		return []string{"#17", "#18"}
	case "invented-dependency":
		return []string{"#15", "#18"}
	case "review-session":
		return []string{"#15"}
	default:
		return []string{"#6"}
	}
}
