package rollup

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type EventSummary struct {
	Request    string
	Title      string
	State      string
	Now        string
	Opener     string
	BoundRepo  string
	Repository map[string]any
	Source     map[string]any
	Sources    []map[string]any
	Inputs     []string
	Tasks      []Task
	Updated    int64
	Delivered  bool
	// RepoName is the name of the project this conversation would create: the person's, once confirmed, else
	// the factory's first suggestion. "" when none was recorded.
	RepoName          string
	RepoNameConfirmed bool
}

// FirstInput is the first thing a person wrote in a conversation: the request that started it.
func FirstInput(events []record.Event) string {
	for _, e := range events {
		if e.Type != record.EvInput {
			continue
		}
		if text, _ := e.Detail["text"].(string); strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

// RepoName reads the name a conversation proposes for its new project from its events: the last name a person
// confirmed wins over the last one the factory suggested. The placeholder the factory writes when it could slug
// nothing is not a suggestion.
func RepoName(events []record.Event) (name string, confirmed bool) {
	var suggested string
	for _, e := range events {
		n, _ := e.Detail["name"].(string)
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		switch e.Type {
		case record.EvRepoNameSuggested:
			if n != record.FallbackRepoName {
				suggested = n
			}
		case record.EvRepoNameConfirmed:
			name, confirmed = n, true
		}
	}
	if confirmed {
		return name, true
	}
	return suggested, false
}

// RepoOwner is the GitHub account a person chose to create the conversation's repository in, "" while they have not
// chosen (the repository then goes to their own account).
func RepoOwner(events []record.Event) string {
	var owner string
	for _, e := range events {
		if e.Type != record.EvRepoNameConfirmed {
			continue
		}
		owner, _ = e.Detail["owner"].(string)
		owner = strings.TrimSpace(owner)
	}
	return owner
}

func extractSources(raw any) []map[string]any {
	switch v := raw.(type) {
	case []map[string]any:
		return slices.Clone(v)
	case []any:
		out := make([]map[string]any, 0, len(v))
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	default:
		return nil
	}
}

func Summarize(h record.Home, req string) (EventSummary, error) {
	events, err := h.Events(req)
	if err != nil {
		return EventSummary{}, err
	}
	return SummarizeEvents(req, events), nil
}

func SummarizeEvents(req string, events []record.Event) EventSummary {
	st := record.NewStatusTracker(req, false)
	lr := newLaneReducer(orchestrator.FlowOf(events))
	confirmed := false
	sum := EventSummary{Request: req}
	for i, e := range events {
		if i == 0 {
			sum.Opener, _ = e.Detail["opened_by"].(string)
			if e.Type == record.EvRequestOpened {
				if src, ok := e.Detail["source"].(map[string]any); ok {
					sum.Source = src
				}
				if sources := extractSources(e.Detail["sources"]); len(sources) > 0 {
					sum.Sources = sources
					if sum.Source == nil {
						sum.Source = sources[0]
					}
				} else if sum.Source != nil {
					sum.Sources = []map[string]any{sum.Source}
				}
				if repo, ok := e.Detail["repository"].(map[string]any); ok {
					sum.Repository = repo
				}
			}
		}
		st.Step(e)
		lr.step(e)
		switch e.Type {
		case record.EvConfirmed:
			confirmed = true
		case record.EvProjectBound:
			sum.BoundRepo, _ = e.Detail["repo"].(string)
		case record.EvInput:
			if text, _ := e.Detail["text"].(string); text != "" {
				sum.Inputs = append(sum.Inputs, text)
			}
			if rawSources, hasKey := e.Detail["sources"]; hasKey {
				sources := extractSources(rawSources)
				sum.Sources = sources
				if len(sources) > 0 {
					sum.Source = sources[0]
				} else {
					sum.Source = nil
				}
			}
		case record.EvDelivered:
			sum.Delivered = true
		}
	}
	sum.RepoName, sum.RepoNameConfirmed = RepoName(events)
	sum.Title = st.Status.Title
	sum.State = st.Status.State
	sum.Updated = int64(st.Status.LastEvent.TS)
	sum.Tasks = lr.tasks()
	sum.Now = nowFrom(confirmed, sum.Tasks)
	return sum
}

func Now(h record.Home, req string) (string, error) {
	events, err := h.Events(req)
	if err != nil {
		return "", err
	}
	return NowFromEvents(events), nil
}

func NowFromEvents(events []record.Event) string {
	confirmed := slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == record.EvConfirmed })
	return nowFrom(confirmed, TasksFromEvents(events))
}

func nowFrom(confirmed bool, tasks []Task) string {
	if !confirmed {
		return "We are writing down what you asked for; answer the open questions so we can start."
	}
	if len(tasks) == 0 {
		return "We are planning the work."
	}
	by := map[string][]string{}
	for _, t := range tasks {
		by[t.State] = append(by[t.State], t.Title)
	}
	list := func(titles []string) string {
		if len(titles) == 1 {
			return titles[0]
		}
		return fmt.Sprintf("%s and %d more", titles[0], len(titles)-1)
	}
	switch {
	case len(by[StateStuck]) > 0:
		return list(by[StateStuck]) + " is stuck and needs you."
	case len(by[StateYourOK]) > 0:
		return list(by[StateYourOK]) + " waits for your OK."
	case len(by[StateFixing]) > 0:
		return "We are fixing a problem we found in " + list(by[StateFixing]) + "."
	case len(by[StateChecking]) > 0:
		return "We are checking " + list(by[StateChecking]) + "."
	case len(by[StateBuilding]) > 0:
		return "We are building " + list(by[StateBuilding]) + "."
	case len(by[StateWaiting]) > 0:
		return list(by[StateWaiting]) + " waits its turn."
	}
	return "Everything you asked for is ready to try on the test site."
}

func Status(h record.Home, req string, detailed bool) (string, error) {
	d, err := load(h, req)
	if err != nil {
		return "", err
	}
	lr := reduceLanes(d.events)
	tasks := lr.tasks()
	confirmed := slices.ContainsFunc(d.events, func(e record.Event) bool { return e.Type == record.EvConfirmed })
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n\nNow: %s\n\n", cmp.Or(d.status.Title, "Your request"), nowFrom(confirmed, tasks))
	used, _ := d.tries()
	if !detailed {
		for _, t := range tasks {
			fmt.Fprintf(&b, "- %s: %s.\n", t.Title, strings.ToLower(t.State[:1])+t.State[1:])
		}
		fmt.Fprintf(&b, "\nExtra tries used: %d.\n", used)
		return b.String(), nil
	}

	fmt.Fprintf(&b, "Request `%s`, state %s. Retry tokens used: %d.\n\n", req, d.status.State, used)
	steps := lr.flow.Steps
	b.WriteString("| Lane | " + strings.Join(steps, " | ") + " |\n|---|" + strings.Repeat("---|", len(steps)) + "\n")
	for _, t := range tasks {
		cells := lr.grid(t.Lane, steps)
		fmt.Fprintf(&b, "| %s | %s |\n", t.Lane, strings.Join(cells, " | "))
	}
	b.WriteString("\nKey: ok done, .. running, x sent back, ! stopped.\n")

	var open []string
	for _, f := range d.openFindings() {
		open = append(open, fmt.Sprintf("- %s %s: %s", f.Lane, f.Role, f.Message))
	}
	slices.Sort(open)
	b.WriteString("\n### Open blocking findings\n\n")
	if len(open) == 0 {
		b.WriteString("None.\n")
	}
	b.WriteString(strings.Join(open, "\n"))
	if len(open) > 0 {
		b.WriteString("\n")
	}

	b.WriteString("\n### Last events\n\n")
	var tail []record.Event
	for _, e := range d.events {
		if e.Type != record.EvEvidence {
			tail = append(tail, e)
		}
	}
	for _, e := range tail[max(0, len(tail)-10):] {
		fmt.Fprintf(&b, "- %d %s %s %s %s\n", e.Seq, time.Unix(int64(e.TS), 0).Format("15:04:05"), e.Type, e.Lane, e.Step)
	}
	usd, tokens, secs := d.totals()
	fmt.Fprintf(&b, "\nSpend: %d tokens, $%.2f, %s of work.\n", tokens, usd, plainDuration(secs))
	return b.String(), nil
}

func Lines(h record.Home, req string, after int) ([]string, int, error) {
	d, err := load(h, req)
	if err != nil {
		return nil, after, err
	}
	titles := map[string]string{}
	for _, t := range d.tasks() {
		titles[t.Lane] = t.Title
	}
	last := after
	var out []string
	for _, e := range d.events {
		if e.Seq <= after {
			continue
		}
		last = e.Seq
		line := eventLine(titles[e.Lane], e)
		if line != "" {
			out = append(out, line)
		}
	}
	return out, last, nil
}

var plainStep = map[string]string{
	orchestrator.Analyze:    "planning the work",
	orchestrator.Engineer:   "building it",
	orchestrator.QC:         "running the tests",
	orchestrator.QA:         "testing and reviewing it",
	orchestrator.UICheck:    "comparing the screens with the test site",
	orchestrator.Deslop:     "tidying the code",
	orchestrator.RedTeam:    "checking its security",
	orchestrator.CodeReview: "a reviewer is reading the change",
	orchestrator.Merge:      "putting it on the test site",
}
