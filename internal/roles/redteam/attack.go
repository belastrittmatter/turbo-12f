package redteam

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os/exec"
	"slices"
	"strings"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/schema"
	"github.com/huyle-gradion/turbo-12f/internal/served"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	AttackerPromptFile = "prompts/redteam-attacker.md"
	AttackerTool       = "security_check"
	AttackerTimeout    = 10 * time.Minute
)

var AttackTags = []string{"auth", "input", "data"}

type attackFinding struct {
	Title  string `json:"title"`
	Risk   string `json:"risk"`
	Rule   string `json:"rule"`
	Recipe string `json:"recipe"`
	Expect string `json:"expect"`
	Impact string `json:"impact"`
}

var Baselines = []string{"baseline: text is shown as text", "baseline: signed-in pages and actions refuse visitors",
	"baseline: responses carry no private data"}

func ruleOK(rule string, criteria []string) bool {
	if slices.Contains(Baselines, strings.TrimSpace(rule)) {
		return true
	}
	for _, c := range criteria {
		id, _, _ := strings.Cut(c, ":")
		if id = strings.TrimSpace(id); id != "" && strings.Contains(rule, id) {
			return true
		}
	}
	return false
}

type attackAnswer struct {
	Findings []attackFinding `json:"findings"`
	Checked  []string        `json:"checked"`
}

type attackResult struct {
	Ran      bool
	Accepted bool
	Tags     []string
	Findings []record.Finding
	Checked  []string
	Cost     record.Cost
	Status   string
	Detail   string
	Evidence string
	Context  []record.ContextItem
	Proofs   []served.Proof
}

func attackTags(tags []string) []string {
	var out []string
	for _, t := range tags {
		if slices.Contains(AttackTags, t) {
			out = append(out, t)
		}
	}
	return out
}

func attackArgs(tags []string) schema.S {
	return schema.Object(map[string]any{
		"findings": schema.Array(schema.Object(map[string]any{
			"title":  schema.Text(),
			"risk":   schema.Enum(tags...),
			"rule":   schema.Described(schema.Text(), "the rule it breaks: one of the lane's requirement ids with its words, or exactly one of: "+strings.Join(Baselines, "; ")),
			"recipe": schema.Described(schema.Text(), `a sh script of curl commands against "$APP" that shows the problem from a fresh start`),
			"expect": schema.Described(schema.Text(), "text the recipe prints only when the rule is broken"),
			"impact": schema.Described(schema.Text(), "what a visitor could do because of it, in one sentence"),
		}, "title", "risk", "rule", "recipe", "expect", "impact"), 0),
		"checked": schema.Described(schema.Array(schema.Text(), 0), "checks that held, one line each"),
	}, "findings", "checked")
}

func attack(in Input, commit string) (attackResult, error) {
	tags := attackTags(in.RiskTags)
	if in.Agent == nil || len(tags) == 0 || len(in.Serve) == 0 {
		return attackResult{Tags: tags}, nil
	}
	started := time.Now()
	role, err := fs.ReadFile(factory.Files, AttackerPromptFile)
	if err != nil {
		return attackResult{}, err
	}
	rs, err := routes(in, commit)
	if err != nil {
		return attackResult{}, err
	}
	var routeList []string
	for _, r := range rs {
		routeList = append(routeList, r.method+" "+r.path)
	}
	ctx, err := store.Canonical(map[string]any{"app": in.ServeURL, "risk_tags": tags, "routes": routeList, "requirements": in.Criteria})
	if err != nil {
		return attackResult{}, err
	}
	cageRun := in.CageExec
	if cageRun == nil {
		if in.Agent.Cage == nil {
			return attackResult{}, fmt.Errorf("redteam: the visitor-side check needs the lane cage")
		}
		cageRun = func(script string) (string, error) {
			argv := slices.Clone(in.Agent.Cage.Exec())
			for i, a := range argv {
				argv[i] = strings.ReplaceAll(a, "{cwd}", in.Worktree)
			}
			out, err := exec.Command(argv[0], append(argv[1:], script)...).CombinedOutput()
			return string(out), err
		}
	}
	if out, err := cageRun(in.app().StartScript()); err != nil {
		return attackResult{}, fmt.Errorf("redteam: the build did not start in the lane cage: %v: %s", err, tailText(out, 400))
	}
	defer cageRun(served.StopScript)

	o := *in.Agent
	if o.Timeout == 0 || o.Timeout > AttackerTimeout {
		o.Timeout = AttackerTimeout
	}
	o = o.WithDefaults()
	var got attackAnswer
	outcome, accepted, info, err := readonlysession.Run(readonlysession.Spec{
		Home: in.Home, Request: in.Request, Lane: in.Lane, Worktree: in.Worktree, Role: "red-team", Step: "red-team", ID: commit[:12],
		Prompt: string(role) + "\n--- context (JSON) ---\n" + string(ctx) + "\n\nIn your shell: export APP=" + in.ServeURL + "\n",
		Tool:   AttackerTool, Args: attackArgs(tags), TestCommands: in.TestCommands, Skills: "red-team",
		Description: "Hand back the rules the build breaks, each with a recipe and its expect string, and the checks that held. Call it once.",
		Check: func(args map[string]any) string {
			raw, _ := json.Marshal(args)
			var a attackAnswer
			if err := json.Unmarshal(raw, &a); err != nil {
				return "wrong field type: " + err.Error()
			}
			for _, f := range a.Findings {
				if !strings.Contains(f.Recipe, "$APP") && !strings.Contains(f.Recipe, "${APP}") {
					return "every recipe reaches the build through \"$APP\", never a fixed host: " + f.Title
				}
				if strings.TrimSpace(f.Expect) == "" {
					return "every finding needs an expect string: " + f.Title
				}
				if !ruleOK(f.Rule, in.Criteria) {
					return "a finding breaks one of the lane's requirements (name its id) or one of the baselines (quote it exactly). " +
						"Something the spec does not ask for, such as a length limit it does not set, goes in checked as advice: " + f.Title
				}
			}
			got = a
			return ""
		},
	}, o)
	if err != nil {
		return attackResult{}, err
	}
	res := attackResult{Ran: true, Accepted: accepted, Tags: tags, Cost: readonlysession.Cost(o, outcome, started),
		Status: outcome.Status, Detail: outcome.Detail, Checked: got.Checked, Context: info.Context}
	if !accepted || len(got.Findings) == 0 {
		return res, nil
	}
	proofs := make([]served.Proof, len(got.Findings))
	for i, f := range got.Findings {
		proofs[i] = served.Proof{ID: "red-team-visitor-" + store.SHA256([]byte(f.Risk + "\n" + f.Title))[:8], Title: f.Title, Recipe: f.Recipe, Expect: f.Expect}
	}
	confirmed, evidence, err := in.app().Replay("red-team-"+in.Request+"-"+in.Lane, proofs)
	res.Evidence = evidence
	if err != nil {
		return res, fmt.Errorf("redteam: replaying the visitor-side check's recipes: %w", err)
	}
	for i, f := range got.Findings {
		id := proofs[i].ID
		if confirmed[i] {
			res.Proofs = append(res.Proofs, proofs[i])
			res.Findings = append(res.Findings, record.Finding{ID: id, Severity: record.Blocking, Rule: "visitor-" + f.Risk,
				Message: fmt.Sprintf("%s (%s), breaks %q, replayed on a fresh app: %s Recipe (APP=%s):\n%s", f.Title, f.Risk, f.Rule, f.Impact, in.ServeURL, f.Recipe)})
			continue
		}
		res.Findings = append(res.Findings, record.Finding{ID: id, Severity: record.Note, Rule: "visitor-" + f.Risk,
			Message: fmt.Sprintf("%s (%s): the visitor-side check reported it, but its recipe did not print %q on a fresh app, so it does not count.", f.Title, f.Risk, f.Expect)})
	}
	return res, nil
}
