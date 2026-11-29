package contextcreator

import (
	"fmt"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/change"
)

// Status prints one conversation in full, or one line for each when id is "".
func (e *Engine) Status(id string) error {
	if e.Home == "" {
		return fmt.Errorf("--home is required")
	}
	if id == "" {
		states, errs := e.store.List()
		if len(states) == 0 && len(errs) == 0 {
			e.printf("no conversations in %s\n", e.store.Home+"/context")
		}
		for _, st := range states {
			e.printf("%s  %s  turn %d of %d  %s  %s  %s\n", st.ID, st.Status, st.Turns, st.MaxTurns, st.Project, st.Opener, dollars(st.Cost()))
		}
		for _, err := range errs {
			fmt.Fprintf(e.Stderr, "unreadable: %v\n", err)
		}
		return nil
	}
	st, err := e.store.Load(id)
	if err != nil {
		return err
	}
	e.summary(st)
	return nil
}

// summary is the state of one conversation: where it stands, the gates, the gaps, the cost.
func (e *Engine) summary(st *State) {
	e.printf("conversation %s\n", st.ID)
	e.printf("  status:    %s%s\n", st.Status, waiting(st))
	e.printf("  project:   %s (root %q, trunk %s, repo %s)\n", st.Project, st.Root, st.Trunk, st.Repo)
	e.printf("  opener:    %s\n", st.Opener)
	e.printf("  turns:     %d of %d; first run: %t; stage: %s\n", st.Turns, st.MaxTurns, st.FirstRun, stageText(st))
	e.printf("  retry:     %d of %d tokens left; %d problems\n", st.RetryTokensLeft, st.RetryTokens, len(st.Problems))
	if s := st.Source; s != nil && s.Kind == SourceGitHub {
		e.printf("  source:    github %s#%d (comments read up to %d)\n", s.Repo, s.Issue, s.LastComment)
	}
	e.config(st)
	for _, in := range st.Inputs {
		e.printf("  input:     %s (%d characters, from %s)\n", in.Name, in.Chars, in.Source)
	}
	if g := st.Gates; g != nil {
		e.printf("  gates:     1 %s, 2 %s, 3 %s, 4 %s; %d requirements, %d warnings\n", passed(g.Gate1), passed(g.Gate2), passed(g.Gate3),
			gate4Text(g), g.Requirements, len(g.Warnings))
		if g.Detail != "" {
			e.printf("             %s\n", g.Detail)
		}
	}
	if len(st.BuilderGaps) > 0 {
		e.printf("  builder gaps:\n")
		for _, gap := range st.BuilderGaps {
			e.printf("    %s %q: %s\n", gap.Requirement, gap.Name, gap.Reason)
		}
	}
	if open := GapsText(st.Gaps); open != "" {
		e.printf("  open gaps:\n")
		for line := range strings.SplitSeq(open, "\n") {
			e.printf("    %s\n", line)
		}
	}
	for _, p := range st.Problems {
		told := "not told yet"
		if p.Shown {
			told = "told"
		}
		e.printf("  problem:   %d (gate %s, %s): %s\n", p.ID, p.Gate, told, p.Text)
	}
	if len(st.Errors) > 0 {
		e.printf("  last errors:\n")
		for _, f := range st.Errors {
			e.printf("    %s\n", f)
		}
	}
	if c := st.Confirmation; c != nil {
		e.printf("  branch:    %s at %s (from %s)\n", c.Branch, short(c.Commit), c.Base)
		for _, t := range c.Tasks {
			e.printf("  task:      %s\n", t)
		}
	}
	if a := st.Archival; a != nil {
		e.printf("  archive:   %s at %s, folder %s\n", a.Branch, short(a.Commit), a.Path)
	}
	e.usage(st)
}

func stageText(st *State) string {
	if st.Stage == "" {
		return "-"
	}
	return st.Stage
}

func waiting(st *State) string {
	switch st.PausedFor {
	case PausedPerson:
		return " (paused for: person-reply; waits for the person's answer)"
	case PausedRateLimit:
		return " (paused for: rate-limit; `resume` runs the step again)"
	case PausedGate4:
		return " (paused for: gate4; gate 4 did not finish, `resume` runs it again)"
	case PausedProblem:
		return " (paused for: problem; `resume` shows it to the person and goes on)"
	case PausedReady:
		return " (paused for: ready; waits for the opener's confirm)"
	case PausedInterrupted:
		return " (paused for: interrupted; a session did not finish, `resume` runs it again)"
	}
	return ""
}

func passed(ok bool) string {
	if ok {
		return "pass"
	}
	return "FAIL"
}

func gate4Text(g *GateResult) string {
	switch g.Gate4 {
	case "":
		return "not run"
	case Agree:
		return "pass"
	}
	return g.Gate4
}

// usage prints what each omp session cost, and the total.
func (e *Engine) usage(st *State) {
	if len(st.Usage) == 0 {
		e.printf("  usage:     no session yet\n")
		return
	}
	e.printf("  usage:     %d sessions, %s\n", len(st.Usage), dollars(st.Cost()))
	var in, out, cacheRead, cacheWrite int
	for _, u := range st.Usage {
		var tokens []string
		for _, m := range u.Models {
			tokens = append(tokens, fmt.Sprintf("%s in %d out %d", m.Model, m.Input, m.Output))
			in += m.Input
			out += m.Output
			cacheRead += m.CacheRead
			cacheWrite += m.CacheWrite
		}
		e.printf("    %-10s turn %-3d %-12s %s  %s\n", u.Kind, u.Turn, u.Status, dollars(u.CostUSD), strings.Join(tokens, ", "))
	}
	e.printf("  tokens:    input %d, output %d, cache read %d, cache write %d\n", in, out, cacheRead, cacheWrite)
}

// Show prints the whole conversation: the transcript, the state with the gate results, and the draft change
// folder.
func (e *Engine) Show(id string) error {
	if e.Home == "" {
		return fmt.Errorf("--home is required")
	}
	st, err := e.store.Load(id)
	if err != nil {
		return err
	}
	turns, err := e.store.Transcript(id)
	if err != nil {
		return err
	}
	e.printf("== transcript ==\n")
	for _, t := range turns {
		who := "PERSON"
		if t.Speaker == SpeakerCreator {
			who = "CONTEXT CREATOR (" + t.Move + ")"
			if t.Done {
				who += ", handover"
			}
			if t.Withheld {
				who += ", sent back by the builders before the person saw it"
			}
		}
		e.printf("[turn %d] %s: %s\n", t.N, who, t.Message)
	}
	if st.Handover != nil {
		e.printf("[turn %d] CONTEXT CREATOR (%s), handover held until gate 4 decides: %s\n", st.Handover.N, st.Handover.Move, st.Handover.Message)
	}
	e.printf("\n== state ==\n")
	e.summary(st)
	if g := st.Gates; g != nil && len(g.Warnings) > 0 {
		e.printf("  warnings:\n")
		for _, w := range g.Warnings {
			e.printf("    %s\n", w)
		}
	}
	e.printf("\n== project map (stage: %s) ==\n%s\n", stageText(st), MapText(st.Map))
	if len(st.Gaps) > 0 {
		e.printf("\n== gaps ==\n%s\n", DecisionsText(st.Gaps))
	}
	folder, err := e.readDraft(st)
	if err != nil {
		return err
	}
	e.printf("\n== draft change folder ==\n")
	if len(folder.Files) == 0 {
		e.printf("(no draft yet)\n")
		return nil
	}
	g := change.Check(folder, st.FirstRun)
	e.printf("gates 1 to 3 on the draft: 1 %s, 2 %s, 3 %s\n", passed(g.Gate1), passed(g.Gate2), passed(g.Gate3))
	for _, f := range g.Failures {
		e.printf("  %s\n", f)
	}
	e.printf("\n%s", folder.Render())
	return nil
}

// config prints what produced the conversation: the factory_config_version, each prompt's version and hash,
// each tool schema's version, and the model each role ran on.
func (e *Engine) config(st *State) {
	c := st.Config
	e.printf("  config:    %s\n", c.Version)
	for _, p := range c.Prompts {
		e.printf("    prompt   %-36s v%d  %s\n", p.File, p.Version, p.SHA256[:12])
	}
	for _, sc := range c.Schemas {
		e.printf("    schema   %-36s v%d  %s\n", sc.Tool, sc.Version, sc.SHA256[:12])
	}
	var roles []string
	for r := range c.Models {
		roles = append(roles, r)
	}
	slices.Sort(roles)
	for _, r := range roles {
		e.printf("    model    %-36s %s\n", r, c.Models[r])
	}
}
