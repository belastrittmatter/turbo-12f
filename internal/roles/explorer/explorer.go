package explorer

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/schema"
	"github.com/huyle-gradion/turbo-12f/internal/served"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	PromptFile = "prompts/qc-explorer.md"
	Tool       = "explore_report"
	Timeout    = 15 * time.Minute
)

type Input struct {
	Home          record.Home
	Request, Lane string
	Worktree      string
	Serve         []string
	ServeURL      string
	Image         string
	Scenarios     []spec.Scenario
	Agent         *readonlysession.Options
	TestCommands  [][]string
	Exec          func(runner.Spec) (runner.Observation, error)
	CageExec      func(script string) (string, error)
}

type Result struct {
	Verdict  record.Verdict
	Findings []record.Finding
	Report   record.Ref
}

type finding struct {
	Title    string   `json:"title"`
	Scenario string   `json:"scenario"`
	Steps    []string `json:"steps"`
	Recipe   string   `json:"recipe"`
	Expect   string   `json:"expect"`
	Shot     string   `json:"shot"`
	Severity string   `json:"severity"`
}

type answer struct {
	Findings []finding `json:"findings"`
	Explored []string  `json:"explored"`
}

var shotRe = regexp.MustCompile(`^[a-z0-9-]+\.png$`)

func args() schema.S {
	return schema.Object(map[string]any{
		"findings": schema.Array(schema.Object(map[string]any{
			"title":    schema.Text(),
			"scenario": schema.Described(schema.Text(), "the SRS scenario id the app breaks, or none"),
			"steps":    schema.Described(schema.NonEmptyArray(schema.Text()), "what a person does to see it, one step each"),
			"recipe":   schema.Described(schema.Text(), `a sh script against "$APP" that shows the problem from a fresh start and saves a screen shot as "$SHOTS/<shot>"`),
			"expect":   schema.Described(schema.Text(), "text the recipe prints only when the problem is there"),
			"shot":     schema.Described(schema.Text(), "the screen shot's file name, like broken-form.png"),
			"severity": schema.Enum("blocking", "should-fix"),
		}, "title", "scenario", "steps", "recipe", "expect", "shot", "severity"), 0),
		"explored": schema.Described(schema.Array(schema.Text(), 0), "the journeys walked that worked, one line each"),
	}, "findings", "explored")
}

func check(a answer) string {
	for _, f := range a.Findings {
		switch {
		case !strings.Contains(f.Recipe, "$APP") && !strings.Contains(f.Recipe, "${APP}"):
			return "every recipe reaches the build through \"$APP\", never a fixed host: " + f.Title
		case !shotRe.MatchString(f.Shot):
			return "shot is a file name of lowercase letters, digits and hyphens ending in .png: " + f.Title
		case !strings.Contains(f.Recipe, "$SHOTS") && !strings.Contains(f.Recipe, "${SHOTS}"):
			return "every recipe saves its screen shot under \"$SHOTS\": " + f.Title
		case strings.TrimSpace(f.Expect) == "":
			return "every finding needs an expect string: " + f.Title
		case len(f.Steps) == 0:
			return "every finding needs the steps a person takes: " + f.Title
		}
	}
	return ""
}

func Run(in Input) (Result, error) {
	started := time.Now()
	if in.Agent == nil {
		return Result{}, fmt.Errorf("explorer: no agent: the explorer is an agent role")
	}
	commit, err := gitio.Run(in.Worktree, "rev-parse", "HEAD")
	if err != nil {
		return Result{}, err
	}
	rep := record.RoleReport{Role: "qc-explorer", Request: in.Request, Lane: in.Lane, Step: "explore", Started: started, Next: "The release gate"}
	if len(in.Serve) == 0 {
		rep.Did = []string{"Did not explore: the product has no serve command."}
		rep.Verdict, rep.Ended = record.Blocked, time.Now()
		f := record.Finding{ID: "explorer-no-serve", Severity: record.Blocking, Rule: "explorer", Message: "the explorer is on, but the product has no serve command to explore"}
		rep.Findings = []record.Finding{f}
		ref, err := in.Home.WriteReport(rep)
		return Result{Verdict: record.Blocked, Findings: rep.Findings, Report: ref}, err
	}
	role, err := fs.ReadFile(factory.Files, PromptFile)
	if err != nil {
		return Result{}, err
	}
	ctx, err := store.Canonical(map[string]any{"app": in.ServeURL, "scenarios": in.Scenarios})
	if err != nil {
		return Result{}, err
	}
	app := served.App{Home: in.Home, Worktree: in.Worktree, Serve: in.Serve, URL: in.ServeURL, Image: in.Image, Exec: in.Exec}
	cageRun := in.CageExec
	if cageRun == nil {
		if in.Agent.Cage == nil {
			return Result{}, fmt.Errorf("explorer: the agent needs its cage")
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
	if out, err := cageRun(app.StartScript()); err != nil {
		return Result{}, fmt.Errorf("explorer: the build did not start in the cage: %v: %s", err, out)
	}
	defer cageRun(served.StopScript)

	o := *in.Agent
	if o.Timeout == 0 || o.Timeout > Timeout {
		o.Timeout = Timeout
	}
	o = o.WithDefaults()
	var got answer
	outcome, accepted, info, err := readonlysession.Run(readonlysession.Spec{
		Home: in.Home, Request: in.Request, Lane: in.Lane, Worktree: in.Worktree, Role: "qc-explorer", Step: "explore", ID: commit[:12],
		Prompt: string(role) + "\n--- context (JSON) ---\n" + string(ctx) + "\n\nIn your shell: export APP=" + in.ServeURL + " SHOTS=/tmp/shots; mkdir -p /tmp/shots\n",
		Tool:   Tool, Args: args(), TestCommands: in.TestCommands,
		Description: "Hand back the problems you proved, each with its steps, recipe, expect string and screen shot, and the journeys that worked. Call it once.",
		Check: func(raw map[string]any) string {
			data, _ := json.Marshal(raw)
			var a answer
			if err := json.Unmarshal(data, &a); err != nil {
				return "wrong field type: " + err.Error()
			}
			if msg := check(a); msg != "" {
				return msg
			}
			got = a
			return ""
		},
	}, o)
	if err != nil {
		return Result{}, err
	}
	rep.Cost, rep.Context = readonlysession.Cost(o, outcome, started), info.Context
	res := Result{Verdict: record.Pass}
	if !accepted {
		rep.Did = append(rep.Did, fmt.Sprintf("Started exploring %.12s; the session ended %s without an answer.", commit, outcome.Status))
		res.Verdict = record.Blocked
		res.Findings = []record.Finding{{ID: "explorer-no-answer", Severity: record.Blocking, Rule: "explorer",
			Message: "the explorer's session ended " + outcome.Status + " without an answer (no report is never \"no findings\")"}}
	} else {
		res.Findings, err = replay(in, app, commit, got.Findings, &rep)
		if err != nil {
			return Result{}, err
		}
		rep.Did = append(rep.Did, fmt.Sprintf("Explored %.12s for at most %s from %d scenario(s): %d finding(s), %d proved on a fresh app; %d journey(s) worked.",
			commit, Timeout, len(in.Scenarios), len(got.Findings), countProved(res.Findings), len(got.Explored)))
		rep.Done = append(rep.Done, got.Explored...)
		if slices.ContainsFunc(res.Findings, func(f record.Finding) bool { return f.Severity == record.Blocking }) {
			res.Verdict = record.Fail
			rep.Next = "A lane fixes what the proved findings show, while the release gate stays red."
		}
	}
	rep.Findings, rep.Verdict, rep.Ended = res.Findings, res.Verdict, time.Now()
	res.Report, err = in.Home.WriteReport(rep)
	return res, err
}

func countProved(fs []record.Finding) int {
	n := 0
	for _, f := range fs {
		if f.Severity != record.Note {
			n++
		}
	}
	return n
}

func replay(in Input, app served.App, commit string, fs []finding, rep *record.RoleReport) ([]record.Finding, error) {
	if len(fs) == 0 {
		return nil, nil
	}
	task := "explorer-" + in.Request
	proofs := make([]served.Proof, len(fs))
	for i, f := range fs {
		proofs[i] = served.Proof{ID: "explorer-" + store.SHA256([]byte(f.Scenario + "\n" + f.Title))[:8], Title: f.Title, Recipe: f.Recipe, Expect: f.Expect}
	}
	shown, output, err := app.Replay(task, proofs)
	ev, everr := in.Home.Evidence(in.Request, in.Lane, "qc-explorer", fmt.Sprintf("explorer-%.12s.txt", commit), []byte(output))
	if everr != nil {
		return nil, everr
	}
	rep.Evidence = append(rep.Evidence, ev)
	if err != nil {
		return nil, fmt.Errorf("explorer: replaying the recipes: %w", err)
	}
	var out []record.Finding
	var kept []served.Proof
	for i, f := range fs {
		id := proofs[i].ID
		steps := "Steps: " + strings.Join(f.Steps, " → ")
		if !shown[i] {
			out = append(out, record.Finding{ID: id, Severity: record.Note, Rule: "explorer",
				Message: fmt.Sprintf("%s: the explorer reported it, but its recipe did not print %q on a fresh app, so it does not count. %s", f.Title, f.Expect, steps)})
			continue
		}
		shot := ""
		if data, err := os.ReadFile(filepath.Join(app.ShotsDir(task), fmt.Sprint(i), f.Shot)); err == nil {
			ref, err := in.Home.Evidence(in.Request, in.Lane, "qc-explorer", "explorer-"+id[len("explorer-"):]+"-"+f.Shot, data)
			if err != nil {
				return nil, err
			}
			rep.Evidence = append(rep.Evidence, ref)
			shot = " Screen shot: " + ref.Path + "."
		}
		sev := record.Blocking
		if f.Severity == "should-fix" {
			sev = record.ShouldFix
		} else {
			kept = append(kept, proofs[i])
		}
		scenario := ""
		if f.Scenario != "" && f.Scenario != "none" {
			scenario = " (breaks " + f.Scenario + ")"
		}
		out = append(out, record.Finding{ID: id, Severity: sev, Rule: "explorer",
			Message: fmt.Sprintf("%s%s, replayed on a fresh app. %s.%s Recipe (APP=%s):\n%s", f.Title, scenario, steps, shot, in.ServeURL, f.Recipe)})
	}
	if len(kept) > 0 {
		ref, err := served.KeepProofs(in.Home, in.Request, in.Lane, "qc-explorer", commit, kept)
		if err != nil {
			return nil, err
		}
		rep.Evidence = append(rep.Evidence, ref)
	}
	return out, nil
}
