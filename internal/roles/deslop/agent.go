package deslop

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/manifesto"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/schema"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	AgentPromptFile = "prompts/deslop-agent.md"
	AgentTool       = "deslop_review"
	AgentTimeout    = 5 * time.Minute
	literalRule     = "DS-B6-test-literal"
)

var agentPatterns = []string{"fake-success", "additive-workaround", "over-built", "doc-narration"}

type AgentFinding struct {
	Pattern   string   `json:"pattern"`
	Path      string   `json:"path"`
	Lines     [2]int   `json:"lines"`
	What      string   `json:"what"`
	Why       string   `json:"why"`
	Fix       string   `json:"fix"`
	Manifesto []string `json:"manifesto,omitempty"`
}

type HitVerdict struct {
	ID      string `json:"id"`
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
}

type LiteralVerdict = HitVerdict

type agentAnswer struct {
	Findings []AgentFinding `json:"findings"`
	Verdicts []HitVerdict   `json:"verdicts"`
	Literals []HitVerdict   `json:"literals"`
}

func agentArgs() schema.S {
	verdictItem := schema.Object(map[string]any{
		"id":      schema.Described(schema.Text(), "the hit's id from script_hits"),
		"verdict": schema.Enum("confirm", "dismiss"),
		"reason":  schema.Text(),
	}, "id", "verdict", "reason")
	return schema.Object(map[string]any{
		"findings": schema.Array(schema.Object(map[string]any{
			"pattern":   schema.Enum(agentPatterns...),
			"path":      schema.Text(),
			"lines":     schema.Described(schema.Array(schema.Int(1), 2), "first and last line"),
			"what":      schema.Described(schema.Text(), "what the code does"),
			"why":       schema.Described(schema.Text(), "why it is this pattern, with the concrete case"),
			"fix":       schema.Described(schema.Text(), "the smaller or honest shape"),
			"manifesto": schema.Described(schema.Array(schema.Text(), 0), "optional offline manifesto principle ids (e.g. #6)"),
		}, "pattern", "path", "lines", "what", "why", "fix"), 0),
		"verdicts": schema.Array(verdictItem, 0),
		"literals": schema.Array(verdictItem, 0),
	}, "findings")
}

type AgentResult struct {
	Ran       bool
	Findings  []record.Finding
	Dismissed []string
	Cost      record.Cost
	Status    string
	Detail    string
	Context   []record.ContextItem
}

func collectVerdicts(a agentAnswer, scriptRuleByID map[string]string) (map[string]HitVerdict, string) {
	out := map[string]HitVerdict{}
	for _, list := range [][]HitVerdict{a.Literals, a.Verdicts} {
		for _, v := range list {
			if scriptRuleByID[v.ID] == "" {
				return nil, "unknown script hit id: " + v.ID
			}
			out[v.ID] = v
		}
	}
	return out, ""
}

func agentPass(in Input, commit string, scripted []record.Finding, escapedGuards []GuardrailProposal) (AgentResult, error) {
	if in.Agent == nil {
		return AgentResult{Status: "unconfigured"}, nil
	}
	started := time.Now()
	role, err := fs.ReadFile(factory.Files, AgentPromptFile)
	if err != nil {
		return AgentResult{}, err
	}
	diff, err := gitio.Run(in.Worktree, "diff", "--no-color", "--no-renames", in.Base, commit)
	if err != nil {
		return AgentResult{}, err
	}
	if r := []rune(diff); len(r) > 60000 {
		diff = string(r[:60000])
	}
	var literals []string
	scriptRuleByID := map[string]string{}
	hits := []map[string]any{}
	for _, f := range scripted {
		hits = append(hits, map[string]any{"id": f.ID, "rule": f.Rule, "path": f.Path, "line": f.Line, "hit": f.Message})
		scriptRuleByID[f.ID] = f.Rule
		if f.Rule == literalRule {
			literals = append(literals, f.ID)
		}
	}
	payload := map[string]any{"base": in.Base, "commit": commit, "diff": diff, "script_hits": hits}
	if len(escapedGuards) > 0 {
		var guards []map[string]any
		for _, g := range escapedGuards {
			guards = append(guards, map[string]any{"rule": g.Rule, "propose": g.Propose, "why": g.Why})
		}
		payload["active_guardrails"] = guards
	}
	ctx, err := store.Canonical(payload)
	if err != nil {
		return AgentResult{}, err
	}
	o := *in.Agent
	if o.Timeout == 0 || o.Timeout > AgentTimeout {
		o.Timeout = AgentTimeout
	}
	o = o.WithDefaults()
	var got agentAnswer
	var verdictByID map[string]HitVerdict
	outcome, accepted, info, err := readonlysession.Run(readonlysession.Spec{
		Home: in.Home, Request: in.Request, Lane: in.Lane, Worktree: in.Worktree, Role: "deslop", Step: "deslop", ID: commit[:12],
		Prompt: string(role) + "\n--- context (JSON) ---\n" + string(ctx) + "\n",
		Tool:   AgentTool, Args: agentArgs(), TestCommands: in.TestCommands, Skills: "deslop",
		Description: "Hand back the judgment findings and confirm or dismiss verdicts for script_hits. Call it once.",
		Check: func(args map[string]any) string {
			raw, _ := json.Marshal(args)
			var a agentAnswer
			if err := json.Unmarshal(raw, &a); err != nil {
				return "wrong field type: " + err.Error()
			}
			vMap, errMsg := collectVerdicts(a, scriptRuleByID)
			if errMsg != "" {
				return errMsg
			}
			var missing []string
			for _, id := range literals {
				if _, ok := vMap[id]; !ok {
					missing = append(missing, id)
				}
			}
			if len(missing) > 0 {
				return "confirm or dismiss every DS-B6 hit: " + strings.Join(missing, ", ")
			}
			got = a
			verdictByID = vMap
			return ""
		},
	}, o)
	if err != nil {
		return AgentResult{
			Ran:    true,
			Status: "failed",
			Detail: err.Error(),
			Cost:   record.Cost{Seconds: time.Since(started).Seconds()},
		}, nil
	}
	res := AgentResult{Ran: true, Cost: readonlysession.Cost(o, outcome, started), Status: outcome.Status, Detail: outcome.Detail, Context: info.Context}
	if !accepted {
		return res, nil
	}
	for _, f := range got.Findings {
		ids := manifesto.NormalizeIDs(f.Manifesto)
		if len(ids) == 0 {
			ids = manifesto.ForDeslopPattern(f.Pattern)
		}
		tagPart := manifesto.FormatTags(ids)
		detail := f.Pattern
		if tagPart != "" {
			detail += "; " + tagPart
		}
		res.Findings = append(res.Findings, record.Finding{
			ID:       "ds-agent-" + f.Pattern + "-" + store.SHA256([]byte(f.Path + "\n" + f.What))[:8],
			Severity: record.ShouldFix, Rule: "DS-agent-" + f.Pattern, Path: f.Path, Line: f.Lines[0],
			Message: fmt.Sprintf("%s (%s, lines %d-%d): %s Fix: %s", f.What, detail, f.Lines[0], f.Lines[1], f.Why, f.Fix)})
	}
	judged := make([]string, 0, len(verdictByID))
	for id := range verdictByID {
		judged = append(judged, id)
	}
	slices.Sort(judged)
	fresh, err := firstTime(in.Home, in.Request, in.Lane, "judged", judged)
	if err != nil {
		return res, err
	}
	for _, id := range judged {
		v := verdictByID[id]
		rule := scriptRuleByID[id]
		if slices.Contains(fresh, id) && rule != "" {
			if err := Judge(in.Home, rule, v.Verdict == "confirm"); err != nil {
				return res, err
			}
		}
		if v.Verdict == "dismiss" {
			res.Dismissed = append(res.Dismissed, id)
		}
	}
	return res, nil
}
