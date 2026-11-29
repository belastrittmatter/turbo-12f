// Package retro reads the event logs of every run in a state home and proposes, for each lesson
// that keeps recurring, the check that would catch it. Like `calibrate` it measures and proposes;
// a human decides what changes. It reads and never writes.
package retro

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/limits"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	// MinCount is how often a lesson must recur to be proposed.
	MinCount = 3
	// IntegrationRate is the lane merge failure rate from which a project gets a proposal.
	IntegrationRate = 0.3
)

// StaticCheck is one static check across runs: in how many runs it ran and failed, and how long each run took.
type StaticCheck struct {
	Runs       int       `json:"runs"`
	FailedRuns int       `json:"failed_runs"`
	Failures   int       `json:"failures"`
	DurationsS []float64 `json:"durations_s"`
}

type Rejected struct {
	Role  string `json:"role"`
	Error string `json:"error"`
	Count int    `json:"count"`
}

type Refusal struct {
	Step  string `json:"step"`
	Check string `json:"check"`
	Count int    `json:"count"`
}

type Escalation struct {
	Question string   `json:"question"`
	Runs     []string `json:"runs"`
}

// Data is what the event logs say. Lists are ordered by how often, most first; a tie goes by name.
type Data struct {
	Runs              int                        `json:"runs"`
	Static            map[string]StaticCheck     `json:"static"`
	Stops             map[string]int             `json:"stops"`
	Rejected          []Rejected                 `json:"rejected"`
	Refusals          []Refusal                  `json:"refusals"`
	Reviews           int                        `json:"reviews"`
	UnreadableReviews int                        `json:"unreadable_reviews"`
	ReviewedRuns      int                        `json:"reviewed_runs"`
	RunsWithFinding   map[string]int             `json:"runs_with_finding"`
	Escalations       []Escalation               `json:"escalations"`
	Integration       map[string]*limits.Project `json:"integration"`
	limits.TierReport
}

// Proposal is one lesson that recurred and the check that would catch it.
type Proposal struct {
	Kind     string `json:"kind"`
	Evidence string `json:"evidence"`
	Proposal string `json:"proposal"`
}

func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }

func text(v any) string { s, _ := v.(string); return s }

func seconds(v any) (float64, bool) {
	switch t := v.(type) {
	case interface{ Float64() (float64, error) }:
		f, err := t.Float64()
		return f, err == nil
	case float64:
		return t, true
	}
	return 0, false
}

// reviewFindings are the classes of the findings of one submitted review, "unclassified" for a
// finding without a class; nil when the stored output cannot be read or does not match its hash.
func reviewFindings(h record.Home, runName string, event map[string]any) []string {
	ref := obj(obj(event["detail"])["output"])
	data, err := evidence.Read(h, runName, ref)
	if err != nil {
		return nil
	}
	var output map[string]any
	if err := store.Decode(data, &output); err != nil {
		return nil
	}
	findings, _ := obj(output["args"])["findings"].([]any)
	classes := []string{}
	for _, f := range findings {
		if finding := obj(f); finding != nil {
			class := text(finding["class"])
			if class == "" {
				class = "unclassified"
			}
			classes = append(classes, class)
		}
	}
	return classes
}

// project is the repository the home is bound to, or the scratch directory's path when it never was.
func project(h record.Home) (string, error) {
	config, ok, err := h.Config()
	if err != nil {
		return "", err
	}
	if ok {
		if repo := text(config["repo"]); repo != "" {
			return repo, nil
		}
	}
	return h.Dir, nil
}

type merges struct {
	clean, failed, conflict int
	routes                  map[string]int
}

func (m merges) project() *limits.Project {
	attempts := m.clean + m.failed + m.conflict
	if attempts == 0 {
		return nil
	}
	failures := m.failed + m.conflict
	routes := map[string]int{}
	for route, n := range m.routes {
		if n > 0 {
			routes[route] = n
		}
	}
	return &limits.Project{Attempts: attempts, Failures: failures, Rate: float64(failures) / float64(attempts), Routes: routes}
}

// byCount orders keys most frequent first, ties by key.
func byCount[K comparable](counts map[K]int, less func(a, b K) bool) []K {
	keys := make([]K, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return less(keys[i], keys[j])
	})
	return keys
}

type pair struct{ a, b string }

func lessPair(x, y pair) bool { return x.a < y.a || (x.a == y.a && x.b < y.b) }

// Collect reads every run event log in the database. A log that cannot be read is skipped.
func Collect(h record.Home) (Data, error) {
	type staticCount struct {
		runs, failed map[string]bool
		failures     int
		durations    []float64
	}
	statics := map[string]*staticCount{}
	stops := map[string]int{}
	rejected := map[pair]int{}
	refusals := map[pair]int{}
	findings := map[string]int{}
	escalations := map[string]map[string]bool{}
	m := merges{routes: map[string]int{}}
	reviews, unreadable, runs := 0, 0, 0
	reviewedRuns := map[string]bool{}
	logs, err := model.LogNames(h)
	if err != nil {
		return Data{}, err
	}
	for _, runName := range logs {
		runs++
		classesSeen := map[string]bool{}
		var submitted []string
		haveSubmitted := false
		events, _ := model.ReadEvents(h, runName)
		for _, event := range events {
			kind, detail := text(event["type"]), obj(event["detail"])
			if kind == "reviewed" && haveSubmitted {
				reviews++
				reviewedRuns[runName] = true
				for _, class := range submitted {
					classesSeen[class] = true
				}
			}
			submitted, haveSubmitted = nil, false
			switch {
			case kind == "static-passed" || kind == "static-failed":
				name := text(detail["static"])
				if name == "" {
					name = text(detail["step"])
				}
				g := statics[name]
				if g == nil {
					g = &staticCount{runs: map[string]bool{}, failed: map[string]bool{}}
					statics[name] = g
				}
				g.runs[runName] = true
				if s, ok := seconds(detail["duration_s"]); ok {
					g.durations = append(g.durations, s)
				}
				if kind == "static-failed" {
					g.failed[runName] = true
					g.failures++
				}
			case kind == "stopped":
				stops[text(detail["reason"])]++
			case isRefusal(kind):
				refusals[pair{text(detail["step"]), text(detail["check"])}]++
			case kind == "worker-output-rejected":
				rejected[pair{text(detail["role"]), text(detail["error"])}]++
			case kind == "human-contact":
				question := strings.TrimSpace(text(detail["question"]))
				if escalations[question] == nil {
					escalations[question] = map[string]bool{}
				}
				escalations[question][runName] = true
			case kind == "tdd-integrated" && detail["via"] == "merge":
				m.clean++
			case kind == "tdd-integration-failed":
				m.failed++
				m.routes[text(detail["route"])]++
			case kind == "tdd-integration-conflict":
				m.conflict++
				m.routes["conflict"]++
			case kind == "tdd-integration-rerouted":
				m.routes["own-tests"]--
				m.routes["scope-refused"]++
			case kind == "worker-output" && detail["tool"] == "review":
				if submitted = reviewFindings(h, runName, event); submitted == nil {
					unreadable++
				} else {
					haveSubmitted = true
				}
			}
		}
		for class := range classesSeen {
			findings[class]++
		}
	}
	tiers, err := limits.Tiers(h)
	if err != nil {
		return Data{}, err
	}
	data := Data{Runs: runs, Static: map[string]StaticCheck{}, Stops: stops, Rejected: []Rejected{}, Refusals: []Refusal{},
		Reviews: reviews, UnreadableReviews: unreadable, ReviewedRuns: len(reviewedRuns), RunsWithFinding: findings,
		Escalations: []Escalation{}, Integration: map[string]*limits.Project{}, TierReport: tiers}
	for name, g := range statics {
		durations := g.durations
		if durations == nil {
			durations = []float64{}
		}
		data.Static[name] = StaticCheck{Runs: len(g.runs), FailedRuns: len(g.failed), Failures: g.failures, DurationsS: durations}
	}
	for _, k := range byCount(rejected, lessPair) {
		data.Rejected = append(data.Rejected, Rejected{k.a, k.b, rejected[k]})
	}
	for _, k := range byCount(refusals, lessPair) {
		data.Refusals = append(data.Refusals, Refusal{k.a, k.b, refusals[k]})
	}
	byRuns := map[string]int{}
	for question, set := range escalations {
		byRuns[question] = len(set)
	}
	for _, question := range byCount(byRuns, func(a, b string) bool { return a < b }) {
		var names []string
		for name := range escalations[question] {
			names = append(names, name)
		}
		slices.Sort(names)
		data.Escalations = append(data.Escalations, Escalation{question, names})
	}
	if p := m.project(); p != nil {
		repo, err := project(h)
		if err != nil {
			return Data{}, err
		}
		data.Integration[repo] = p
	}
	return data, nil
}

func isRefusal(kind string) bool {
	switch kind {
	case "tdd-list-failed", "red-failed", "tdd-green-failed", "tdd-refactor-failed", "tdd-engineer-failed", "tdd-final-failed":
		return true
	}
	return false
}

// FindingClasses are the classes of finding that recurred, most runs first.
func (d Data) FindingClasses() []string {
	return byCount(d.RunsWithFinding, func(a, b string) bool { return a < b })
}

// Proposals are the lessons that recurred at least minCount times, each with a check that would catch it.
func Proposals(d Data, minCount int) []Proposal {
	var out []Proposal
	names := make([]string, 0, len(d.Static))
	for name := range d.Static {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if g := d.Static[name]; g.FailedRuns >= minCount {
			out = append(out, Proposal{"static",
				fmt.Sprintf("static check %s failed in %d of %d runs (%d failures)", name, g.FailedRuns, g.Runs, g.Failures),
				fmt.Sprintf("find what the tdd loop keeps missing and catch it before %s: a refusal in `tdd-step`, or a cheaper static check ordered first", name)})
		}
	}
	for _, r := range d.Refusals {
		if r.Count >= minCount {
			out = append(out, Proposal{"tdd-refusal",
				fmt.Sprintf("the core refused %s %d times on check %s", r.Step, r.Count, r.Check),
				fmt.Sprintf("name the %s check and its fix in the %s prompt, or catch it earlier in the loop", r.Check, r.Step)})
		}
	}
	for _, r := range d.Rejected {
		if r.Count >= minCount {
			out = append(out, Proposal{"rejected-output",
				fmt.Sprintf("%s output rejected %d times: %s", r.Role, r.Count, r.Error),
				fmt.Sprintf("make the error in tools.go name the fix, and show the field in the %s prompt's example", r.Role)})
		}
	}
	for _, class := range d.FindingClasses() {
		if n := d.RunsWithFinding[class]; n >= minCount {
			out = append(out, Proposal{"finding", fmt.Sprintf("%s in %d of %d reviewed runs", class, n, d.ReviewedRuns),
				"add a static check, probe, or state-machine refusal that catches this before review"})
		}
	}
	for _, e := range d.Escalations {
		if len(e.Runs) >= minCount {
			out = append(out, Proposal{"escalation",
				fmt.Sprintf("asked in %d runs (%s): %s", len(e.Runs), strings.Join(e.Runs, ", "), e.Question),
				"put the answer in the task template or the acceptance criteria"})
		}
	}
	projects := make([]string, 0, len(d.Integration))
	for p := range d.Integration {
		projects = append(projects, p)
	}
	slices.Sort(projects)
	for _, name := range projects {
		if p := d.Integration[name]; p.Attempts >= minCount && p.Rate >= IntegrationRate {
			out = append(out, Proposal{"integration",
				fmt.Sprintf("%d of %d merges of lanes failed in %s (%s); routes: %s", p.Failures, p.Attempts, name, limits.Percent(p.Rate), limits.RouteText(p.Routes)),
				"the analyzer's units are not independent enough: lower max_lanes (`calibrate --apply` sets it from this rate) or tighten the unit rules in the analyzer prompt"})
		}
	}
	return out
}

// ReportText is the retro for a person: static checks, stops, tier times, lane merges, reviews, proposals.
func ReportText(home string, d Data, found []Proposal) string {
	lines := []string{"turbo-12f retro — " + home, fmt.Sprintf("runs read: %d", d.Runs), "", "Static checks:"}
	names := make([]string, 0, len(d.Static))
	for name := range d.Static {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		g := d.Static[name]
		timing := ""
		if len(g.DurationsS) > 0 {
			timing = fmt.Sprintf("  median %.1fs, max %.1fs", limits.Median(g.DurationsS), slices.Max(g.DurationsS))
		}
		lines = append(lines, fmt.Sprintf("  %s: failed in %d of %d runs%s", name, g.FailedRuns, g.Runs, timing))
	}
	lines = append(lines, "", "Tiers:")
	for _, line := range limits.TierLines(d.TierReport) {
		lines = append(lines, "  "+line)
	}
	lines = append(lines, "")
	var stops []string
	for _, reason := range byCount(d.Stops, func(a, b string) bool { return a < b }) {
		stops = append(stops, fmt.Sprintf("%s %d", reason, d.Stops[reason]))
	}
	if len(stops) == 0 {
		stops = []string{"none"}
	}
	lines = append(lines, "Stops: "+strings.Join(stops, ", "))
	projects := make([]string, 0, len(d.Integration))
	for p := range d.Integration {
		projects = append(projects, p)
	}
	slices.Sort(projects)
	for _, name := range projects {
		p := d.Integration[name]
		routes := limits.RouteText(p.Routes)
		if routes != "" {
			routes = "; routes: " + routes
		}
		lines = append(lines, fmt.Sprintf("Lane merges in %s: %d of %d failed (%s)%s", name, p.Failures, p.Attempts, limits.Percent(p.Rate), routes))
	}
	reviews := fmt.Sprintf("Structured reviews read: %d", d.Reviews)
	if d.UnreadableReviews > 0 {
		reviews += fmt.Sprintf(" (%d unreadable)", d.UnreadableReviews)
	}
	lines = append(lines, reviews, "")
	if len(found) > 0 {
		lines = append(lines, "Proposals:")
	} else {
		lines = append(lines, "Proposals: none above the threshold")
	}
	for _, p := range found {
		lines = append(lines, fmt.Sprintf("  [%s] %s", p.Kind, p.Evidence), "      -> "+p.Proposal)
	}
	lines = append(lines, "", "retro changes nothing; turn a proposal into a task to act on it.")
	return strings.Join(lines, "\n") + "\n"
}
