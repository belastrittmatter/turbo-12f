package board

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Automation keys.
const (
	AutoListen    = "listen"
	AutoReady     = "ready"
	AutoPlan      = "plan"
	AutoImplement = "implement"
	AutoComments  = "address-comments"
	AutoChecks    = "fix-checks"
	AutoClose     = "close-on-merge"
)

// Limits that stop a Verify automation from looping on a card it cannot fix.
const (
	MaxFixAttempts   = 3
	MaxCommentRounds = 5
)

// AutomationDef describes one column automation.
type AutomationDef struct {
	Key     string
	Column  Column
	Label   string
	Icon    string
	Default bool
	// NeedsGitHub: the automation reads or writes GitHub, so it only works for a project with a repository.
	NeedsGitHub bool
}

// Automations is every automation, in column order. Defaults: what a person dragging a card expects to happen
// is on (the Implement agent runs, merged pull requests close tasks, GitHub issues arrive, tasks a person marked ready
// are collected); what spends agent time
// on its own is off until someone turns it on.
var Automations = []AutomationDef{
	{Key: AutoReady, Column: Backlog, Label: "Collects ready tasks", Icon: "agent", Default: true},
	{Key: AutoListen, Column: Backlog, Label: "Listens to GitHub issues", Icon: "github", Default: true, NeedsGitHub: true},
	{Key: AutoPlan, Column: Backlog, Label: "Plans new tasks", Icon: "plan"},
	{Key: AutoImplement, Column: Implement, Label: "Runs the Implement agent", Icon: "agent", Default: true},
	{Key: AutoComments, Column: Verify, Label: "Addresses pull request comments", Icon: "comments", NeedsGitHub: true},
	{Key: AutoChecks, Column: Verify, Label: "Fixes failing status checks", Icon: "checks", NeedsGitHub: true},
	{Key: AutoClose, Column: Done, Label: "Closes tasks when pull requests merge", Icon: "merge", Default: true, NeedsGitHub: true},
}

func automationDef(key string) (AutomationDef, bool) {
	for _, d := range Automations {
		if d.Key == key {
			return d, true
		}
	}
	return AutomationDef{}, false
}

// AutomationState is an automation as the project has it configured.
type AutomationState struct {
	AutomationDef
	Enabled   bool
	Available bool
	Reason    string
	UpdatedBy string
	LastRun   time.Time
	LastNote  string
}

func resolveAutomation(d AutomationDef, p Project, set map[string]AutomationSetting) AutomationState {
	cur := set[d.Key]
	st := AutomationState{AutomationDef: d, Enabled: d.Default, Available: true, UpdatedBy: cur.UpdatedBy, LastRun: cur.LastRun, LastNote: cur.LastNote}
	if cur.Enabled != nil {
		st.Enabled = *cur.Enabled
	}
	if d.NeedsGitHub && strings.TrimSpace(p.Repository) == "" {
		st.Available, st.Enabled = false, false
		st.Reason = "This project has no GitHub repository, so there is nothing to " + map[string]string{
			AutoListen: "listen to.", AutoComments: "read comments from.", AutoChecks: "read checks from.", AutoClose: "watch for merges.",
		}[d.Key]
	}
	return st
}

// Automations lists the project's automations with their state.
func (s *Service) Automations(ctx context.Context, p Project) ([]AutomationState, error) {
	set, err := s.Store.Settings(ctx, p.Name)
	if err != nil {
		return nil, err
	}
	out := make([]AutomationState, len(Automations))
	for i, d := range Automations {
		out[i] = resolveAutomation(d, p, set)
	}
	return out, nil
}

func (s *Service) enabled(ctx context.Context, p Project, key string) bool {
	d, ok := automationDef(key)
	if !ok {
		return false
	}
	set, err := s.Store.Settings(ctx, p.Name)
	if err != nil {
		return false
	}
	return resolveAutomation(d, p, set).Enabled
}

// SetAutomation turns an automation on or off for the project.
func (s *Service) SetAutomation(ctx context.Context, p Project, key string, on bool, by string) error {
	d, ok := automationDef(key)
	if !ok {
		return invalid("no automation %q", key)
	}
	if on && d.NeedsGitHub && strings.TrimSpace(p.Repository) == "" {
		return invalid("%s needs a GitHub repository, and this project has none", strings.ToLower(d.Label))
	}
	now := s.now()
	if err := s.Store.UpdateSetting(ctx, p.Name, key, func(cur AutomationSetting) AutomationSetting {
		cur.Enabled, cur.UpdatedBy, cur.UpdatedAt = &on, by, now
		return cur
	}); err != nil {
		return err
	}
	state := "off"
	if on {
		state = "on"
	}
	s.audit(ctx, p, Audit{At: now, By: by, Action: "automation-toggled", Detail: map[string]any{"automation": key, "state": state}})
	return nil
}

// noteRun remembers what an automation last did, so the column can show that it is alive.
func (s *Service) noteRun(ctx context.Context, p Project, key, note string) {
	now := s.now()
	_ = s.Store.UpdateSetting(ctx, p.Name, key, func(cur AutomationSetting) AutomationSetting {
		cur.LastRun, cur.LastNote = now, note
		return cur
	})
}

// Actor is who triggers an operation. CanRun is true when they may start and steer the factory.
type Actor struct {
	Email  string
	CanRun bool
}

// ConvSignals are the facts about a card's conversation the board reads.
type ConvSignals struct {
	Title            string
	State            string
	Running          bool
	Confirmed        bool
	Tasks            int
	TasksDone        int
	CriteriaMet      int
	CriteriaTotal    int
	AdvisoryFindings int
	// PRURL is the pull request the conversation opened for the card, once it has.
	PRURL string
}

// Factory is the board's seam to the software factory.
type Factory interface {
	// Start opens a conversation about the card through the factory's normal start path and returns its id.
	Start(ctx context.Context, actor Actor, p Project, iss Issue) (string, error)
	// Steer sends the conversation an instruction (the factory's build/run action with a hint).
	Steer(ctx context.Context, actor Actor, requestID, hint string) error
	// Signals reads the conversation; ok is false when it no longer exists.
	Signals(ctx context.Context, requestID string) (sig ConvSignals, ok bool, err error)
}

// StartText is what the factory is told when it starts a conversation for a card.
func StartText(iss Issue) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(iss.Title))
	if body := strings.TrimSpace(iss.Body); body != "" {
		b.WriteString("\n\n")
		b.WriteString(body)
	}
	return b.String()
}

func checksHint(failed []GHCheck, pr GHPull) string {
	var b strings.Builder
	fmt.Fprintf(&b, "The status checks of pull request #%d are failing. Fix the code so they pass, and push the fix to the same branch:\n", pr.Number)
	for _, c := range failed {
		fmt.Fprintf(&b, "- %s", c.Name)
		if c.URL != "" {
			fmt.Fprintf(&b, " (%s)", c.URL)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func commentsHint(comments []GHComment, pr GHPull) string {
	var b strings.Builder
	fmt.Fprintf(&b, "People left comments on pull request #%d. Address each one, and push the changes to the same branch:\n", pr.Number)
	for _, c := range comments {
		where := ""
		if c.Path != "" {
			where = " on " + c.Path
		}
		fmt.Fprintf(&b, "- %s%s: %s\n", c.Author, where, strings.TrimSpace(c.Body))
	}
	return b.String()
}
