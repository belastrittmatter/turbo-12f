package strategist

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/schema"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	AgentPromptFile = "prompts/strategist-agent.md"
	AgentTool       = "strategist_route"
	AgentTimeout    = 3 * time.Minute
	DecisionKind    = "strategist-route"
	ProposalWindow  = 30 * 24 * time.Hour
	ProposalRepeats = 2
)

type AgentInput struct {
	Home          record.Home
	Request, Lane string
	Worktree      string
	TaskTitle     string
	Step          string
	Findings      []record.Finding
	Repeat        bool
	Earlier       []string
	Rules         Rules
	Agent         readonlysession.Options
	Now           time.Time
}

type AgentDecision struct {
	Route, Guidance, Reason string
	Decision                record.Ref
	Proposal                *RuleProposal
}

type agentAnswer struct {
	Route    string `json:"route"`
	Guidance string `json:"guidance"`
	Reason   string `json:"reason"`
}

func Decide(in AgentInput) (AgentDecision, error) {
	started := time.Now()
	role, err := fs.ReadFile(factory.Files, AgentPromptFile)
	if err != nil {
		return AgentDecision{}, err
	}
	findings := []map[string]any{}
	for _, f := range in.Findings {
		findings = append(findings, map[string]any{"id": f.ID, "rule": f.Rule, "severity": f.Severity, "path": f.Path, "message": f.Message})
	}
	var table []string
	for _, r := range in.Rules.Rules {
		table = append(table, fmt.Sprintf("%s/%s -> %s", r.FoundBy, r.Severity, r.Route))
	}
	ctx, err := store.Canonical(map[string]any{"task": in.TaskTitle, "step": in.Step, "repeat": in.Repeat, "findings": findings,
		"earlier": in.Earlier, "rules": table})
	if err != nil {
		return AgentDecision{}, err
	}
	o := in.Agent
	if o.Timeout == 0 || o.Timeout > AgentTimeout {
		o.Timeout = AgentTimeout
	}
	o = o.WithDefaults()
	var got agentAnswer
	outcome, accepted, info, err := readonlysession.Run(readonlysession.Spec{
		Home: in.Home, Request: in.Request, Lane: in.Lane, Worktree: in.Worktree, Role: "strategist", Step: "route-finding", ID: fmt.Sprintf("%s-%d", in.Step, started.Unix()),
		Prompt: string(role) + "\n--- context (JSON) ---\n" + string(ctx) + "\n",
		Tool:   AgentTool, Description: "Route the lane: engineer or analyzer, with guidance and a reason. Call it once.",
		Args: schema.Object(map[string]any{
			"route":    schema.Enum(ToEngineer, ToAnalyzer),
			"guidance": schema.Described(schema.Text(), "what the lane does differently, in one or two sentences"),
			"reason":   schema.Described(schema.Text(), "why this route and not the other, in one sentence"),
		}, "route", "guidance", "reason"),
		Check: func(args map[string]any) string {
			raw, _ := json.Marshal(args)
			var a agentAnswer
			if err := json.Unmarshal(raw, &a); err != nil {
				return "wrong field type: " + err.Error()
			}
			got = a
			return ""
		},
	}, o)
	if err != nil {
		return AgentDecision{}, err
	}
	rep := record.RoleReport{Role: Role, Request: in.Request, Lane: in.Lane, Step: "route-finding", Started: started.UTC(),
		Cost: readonlysession.Cost(o, outcome, started), Context: info.Context, Cage: cageName(o)}
	if !accepted {
		rep.Verdict, rep.Ended = record.Blocked, time.Now().UTC()
		rep.Did = []string{fmt.Sprintf("Asked the agent where the %s findings go; the session ended %s without an answer.", in.Step, outcome.Status)}
		rep.Next = "The default route (a rethink at the Analyzer)."
		if _, err := in.Home.WriteReport(rep); err != nil {
			return AgentDecision{}, err
		}
		return AgentDecision{}, fmt.Errorf("strategist: the agent ended %s: %s", outcome.Status, outcome.Detail)
	}
	question := questionFor(in.Step, in.Repeat)
	ref, err := in.Home.WriteDecision(record.Decision{Request: in.Request, Lane: in.Lane, Kind: DecisionKind, Question: question,
		Options: []string{ToEngineer + ": a fix attempt on the same plan", ToAnalyzer + ": a rethink with a new plan"},
		Choice:  got.Route, Reason: got.Reason, By: "factory:" + Role})
	if err != nil {
		return AgentDecision{}, err
	}
	rep.Verdict, rep.Ended = record.Pass, time.Now().UTC()
	rep.Did = []string{fmt.Sprintf("Routed the %s findings no rule covers%s to %s: %s", in.Step, map[bool]string{true: " (they came back)"}[in.Repeat], got.Route, got.Reason)}
	rep.Done = []string{"Guidance for the lane: " + got.Guidance}
	rep.Next = map[string]string{ToEngineer: "Engineer (fix attempt)", ToAnalyzer: "Analyzer (rethink)"}[got.Route]
	if _, err := in.Home.WriteReport(rep); err != nil {
		return AgentDecision{}, err
	}
	d := AgentDecision{Route: got.Route, Guidance: got.Guidance, Reason: got.Reason, Decision: ref}
	if !in.Repeat {
		now := in.Now
		if now.IsZero() {
			now = time.Now()
		}
		if d.Proposal, err = propose(in.Home, in.Step, got.Route, in.Rules, now); err != nil {
			return d, err
		}
	}
	return d, nil
}

func questionFor(step string, repeat bool) string {
	if repeat {
		return fmt.Sprintf("Where does a %s finding that came back after a rethink go?", step)
	}
	return fmt.Sprintf("Where does a blocking %s finding go, when no rule covers it?", step)
}

func cageName(o readonlysession.Options) string {
	if o.Cage == nil {
		return ""
	}
	return o.Cage.String()
}

type RuleProposal struct {
	Kind       string    `json:"kind"`
	Rule       string    `json:"rule"`
	Window     string    `json:"window"`
	Count      int       `json:"count"`
	Propose    string    `json:"propose"`
	Status     string    `json:"status"`
	Written    time.Time `json:"written"`
	Evidence   []string  `json:"evidence"`
	ApprovedBy string    `json:"approved_by,omitempty"`
	Commit     string    `json:"commit,omitempty"`
}

func ProposalDir(home record.Home) string { return filepath.Join(home.Dir, "proposals") }

func ProposalName(rule string) string {
	return "strategist-rule-" + strings.NewReplacer("/", "-", "=", "-").Replace(rule) + ".json"
}

func propose(h record.Home, step, route string, rules Rules, now time.Time) (*RuleProposal, error) {
	if r, ok := rules.Match(step, record.Blocking); ok && r.FoundBy == step {
		return nil, nil
	}
	ids, err := h.Requests()
	if err != nil {
		return nil, err
	}
	question := questionFor(step, false)
	var evidence []string
	for _, id := range ids {
		ds, err := h.Decisions(id)
		if err != nil {
			return nil, err
		}
		for _, d := range ds {
			if d.Kind == DecisionKind && d.Question == question && d.Choice == route && !d.Time.Before(now.Add(-ProposalWindow)) {
				evidence = append(evidence, id+"/"+d.ID)
			}
		}
	}
	if len(evidence) < ProposalRepeats {
		return nil, nil
	}
	rule := RuleText(step, record.Blocking, route)
	window := now.Add(-ProposalWindow).UTC().Format("2006-01-02")
	path := filepath.Join(ProposalDir(h), ProposalName(rule))
	if _, err := os.Stat(path); err == nil {
		return nil, nil
	}
	p := RuleProposal{Kind: "strategist-rule", Rule: rule, Window: window, Count: len(evidence), Status: "proposed", Written: now, Evidence: evidence,
		Propose: fmt.Sprintf("Route a blocking %s finding to the %s by rule: the agent chose that %d times in 30 days.", step, route, len(evidence))}
	if err := store.MkdirPrivate(ProposalDir(h)); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, err
	}
	return &p, store.AtomicWrite(path, append(data, '\n'), 0o600)
}

func Proposals(h record.Home) (map[string]RuleProposal, error) {
	entries, err := os.ReadDir(ProposalDir(h))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]RuleProposal{}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "strategist-rule-") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(ProposalDir(h), e.Name()))
		if err != nil {
			return nil, err
		}
		var p RuleProposal
		if err := json.Unmarshal(data, &p); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		out[e.Name()] = p
	}
	return out, nil
}

func SaveProposal(h record.Home, name string, p RuleProposal) error {
	if !slices.Contains([]string{"proposed", "approved", "rejected"}, p.Status) {
		return fmt.Errorf("proposal status %q", p.Status)
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return store.AtomicWrite(filepath.Join(ProposalDir(h), name), append(data, '\n'), 0o600)
}
