package observer

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type Kind string

const (
	Answer      Kind = "answer"
	Confirm     Kind = "confirm"
	Build       Kind = "build"
	ApprovePart Kind = "approve-part"
	Command     Kind = "command"
	Stuck       Kind = "stuck"
	SignOff     Kind = "signoff"
	Hold        Kind = "hold"
	Release     Kind = "release"
)

type Action string

const (
	ActAnswer      Action = "answer"
	ActDecideForMe Action = "decide-for-me"
	ActConfirm     Action = "confirm"
	ActApprove     Action = "approve"
	ActSendBack    Action = "send-back"
	ActAllow       Action = "allow"
	ActDeny        Action = "deny"
	ActRetry       Action = "retry"
	ActBuild       Action = "build"
	ActSignOff     Action = "signoff"
	ActHold        Action = "hold"
	ActRelease     Action = "release"
	ActWait        Action = "wait"
)

type Rights struct {
	Editor, Acceptor, Run bool
}

type Busy struct {
	Action, Build bool
}

type Hands interface {
	Answer(req, text string) error
	DecideForMe(req string) error
	Confirm(req, name string) error
	Approve(req, lane, sendBack string) error
	Retry(req, hint string) error
	Build(req string) error
	SignOff(req string) error
	Hold(req, why string) error
	Release(req string) error
	Command(id string, allow bool, reason string) error
}

type Actor interface {
	Hands
	By() string
	Rights(req string) (Rights, bool)
	Busy(req string) Busy
}

type Item struct {
	Kind           Kind
	Request        string
	Project        string
	Lane           string
	Source         string
	Question       string
	Facts          map[string]any
	Evidence       []string
	NeedsName      bool
	For            string
	EnabledBy      string
	UserProfile    map[string]any
	UserProfileFor string
	// Extra is evidence that has no record of its own, by name (see stage.go). Root is the scratch folder the
	// evidence is staged in while the decider reads it; both are not stored.
	Extra map[string]string `json:"-"`
	Root  string            `json:"-"`
}

func (it Item) Key() string { return key(it.Kind, it.Request, it.Source) }

func key(k Kind, req, source string) string { return string(k) + " " + req + " " + source }

type textRule int

const (
	noText textRule = iota
	needsText
	mayText
)

func (t textRule) String() string {
	return [...]string{"none", "required", "optional"}[t]
}

type actionSpec struct {
	text  textRule
	means string
	do    func(Hands, Item, Choice) error
}

var actions = map[Action]actionSpec{
	ActAnswer: {needsText, "send the text as the person's answer in Chat",
		func(h Hands, it Item, c Choice) error { return h.Answer(it.Request, c.Text) }},
	ActDecideForMe: {noText, "press Decide for me: the factory chooses the open points itself",
		func(h Hands, it Item, c Choice) error { return h.DecideForMe(it.Request) }},
	ActConfirm: {mayText, "confirm the plan so the work starts; the text is the project name when the request has none",
		func(h Hands, it Item, c Choice) error { return h.Confirm(it.Request, c.Text) }},
	ActApprove: {noText, "give the OK for the part, then build on",
		func(h Hands, it Item, c Choice) error { return h.Approve(it.Request, it.Lane, "") }},
	ActSendBack: {needsText, "send the part back for another try; the text says what should change",
		func(h Hands, it Item, c Choice) error { return h.Approve(it.Request, it.Lane, c.Text) }},
	ActAllow: {noText, "let the command run",
		func(h Hands, it Item, c Choice) error { return h.Command(it.Source, true, c.Reason) }},
	ActDeny: {noText, "block the command; the reason goes back to the agent",
		func(h Hands, it Item, c Choice) error { return h.Command(it.Source, false, c.Reason) }},
	ActRetry: {mayText, "press Try again; the text is an optional hint for the factory",
		func(h Hands, it Item, c Choice) error { return h.Retry(it.Request, c.Text) }},
	ActBuild: {noText, "press Build it: the factory starts building the confirmed plan",
		func(h Hands, it Item, c Choice) error { return h.Build(it.Request) }},
	ActSignOff: {noText, "sign off the request for the release",
		func(h Hands, it Item, c Choice) error { return h.SignOff(it.Request) }},
	ActHold: {needsText, "hold the request back from the release; the text says why",
		func(h Hands, it Item, c Choice) error { return h.Hold(it.Request, c.Text) }},
	ActRelease: {noText, "release to everyone",
		func(h Hands, it Item, c Choice) error { return h.Release(it.Request) }},
	ActWait: {noText, "do nothing now and leave it to a person", nil},
}

type kindSpec struct {
	actions   []Action
	may       func(Rights) bool
	blockedBy func(Busy) bool
	detect    func(*scan) ([]Item, error)
}

func editor(r Rights) bool   { return r.Editor }
func acceptor(r Rights) bool { return r.Acceptor }
func runner(r Rights) bool   { return r.Run }

func never(Busy) bool       { return false }
func actionJob(b Busy) bool { return b.Action }
func anyJob(b Busy) bool    { return b.Action || b.Build }

var Kinds = []Kind{Command, ApprovePart, Stuck, Answer, Confirm, Build, SignOff, Hold, Release}

var kinds = map[Kind]kindSpec{
	Command:     {[]Action{ActAllow, ActDeny}, acceptor, never, detectCommands},
	ApprovePart: {[]Action{ActApprove, ActSendBack}, acceptor, actionJob, detectParked},
	Stuck:       {[]Action{ActRetry, ActWait}, runner, anyJob, detectStuck},
	Build:       {[]Action{ActBuild, ActWait}, acceptor, anyJob, detectBuild},
	Answer:      {[]Action{ActAnswer, ActDecideForMe}, editor, actionJob, detectQuestions},
	Confirm:     {[]Action{ActConfirm, ActAnswer, ActWait}, acceptor, actionJob, detectPlan},
	SignOff:     {[]Action{ActSignOff, ActHold, ActWait}, acceptor, actionJob, detectSignOff},
	Hold:        {[]Action{ActHold, ActWait}, acceptor, actionJob, detectRedGate},
	Release:     {[]Action{ActRelease, ActWait}, acceptor, anyJob, detectRelease},
}

func (k Kind) Actions() []Action { return kinds[k].actions }

type scan struct {
	home    record.Home
	req     string
	project string
	by      string
	pending []approvals.Approval
	events  []record.Event
	tasks   []rollup.Task
	conv    rolecontext.Conversation
	gate    *gateView
}

type gateView struct {
	gate      release.GateResult
	checks    release.Checks
	ran       bool
	inRelease bool
	signOffs  []release.SignOff
	holds     []release.Hold
	err       error
}

func (g *gateView) failedChecks() []string {
	var out []string
	for _, c := range g.checks.Checks {
		if c.Verdict != string(record.Pass) {
			out = append(out, c.Name+": "+c.Verdict)
		}
	}
	return out
}

func newScan(home record.Home, req, by string, pending []approvals.Approval) (*scan, error) {
	s := &scan{home: home, req: req, by: by}
	for _, a := range pending {
		if a.Request == req && a.Decision == nil {
			s.pending = append(s.pending, a)
		}
	}
	var err error
	if s.events, err = home.Events(req); err != nil {
		return nil, err
	}
	if s.tasks, err = rollup.Tasks(home, req); err != nil {
		return nil, err
	}
	if s.conv, err = rolecontext.View(home, req); err != nil {
		return nil, err
	}
	if prod, perr := access.ProjectOf(home, req); perr == nil && prod != "" {
		s.project = prod
	} else {
		s.project = s.conv.Project
	}
	return s, nil
}

func (s *scan) releaseGate() *gateView {
	if s.gate != nil {
		return s.gate
	}
	s.gate = &gateView{}
	if !slices.ContainsFunc(s.tasks, func(t rollup.Task) bool { return t.State == rollup.StateOnTest }) {
		s.gate.err = fmt.Errorf("no part is on the test site")
		return s.gate
	}
	g, carried, b, err := release.GateFor(s.home, s.req)
	if err != nil {
		s.gate.err = err
		return s.gate
	}
	ledger := release.LedgerOf(s.home, b.Project.Name)
	checks, ran, err := ledger.LoadChecks(g.Tree)
	if err != nil {
		s.gate.err = err
		return s.gate
	}
	signOffs, err := ledger.SignOffs()
	if err != nil {
		s.gate.err = err
		return s.gate
	}
	holds, err := ledger.Holds()
	if err != nil {
		s.gate.err = err
		return s.gate
	}
	s.gate.gate, s.gate.checks, s.gate.ran, s.gate.signOffs, s.gate.holds = g, checks, ran, signOffs, holds
	s.gate.inRelease = slices.ContainsFunc(carried, func(c release.Carried) bool { return c.Request == s.req })
	return s.gate
}

// ledgerEvidence stands for the release ledger's files in an item's evidence.
const ledgerEvidence = "release"

// ledgerFiles are the release ledger as files: the checks of the tree, the sign-offs and the holds.
func (g *gateView) ledgerFiles() map[string]string {
	lines := func(items any) string {
		var b strings.Builder
		switch v := items.(type) {
		case []release.SignOff:
			for _, x := range v {
				raw, _ := json.Marshal(x)
				b.Write(raw)
				b.WriteByte('\n')
			}
		case []release.Hold:
			for _, x := range v {
				raw, _ := json.Marshal(x)
				b.Write(raw)
				b.WriteByte('\n')
			}
		}
		return b.String()
	}
	checks, _ := json.MarshalIndent(g.checks, "", "  ")
	return map[string]string{
		ledgerEvidence + "/checks.json":    string(checks) + "\n",
		ledgerEvidence + "/signoffs.jsonl": lines(g.signOffs),
		ledgerEvidence + "/holds.jsonl":    lines(g.holds),
	}
}

// item makes an item whose evidence names the request's records (see stage.go). extra may hold ledgerEvidence.
func (s *scan) item(k Kind, lane, source, question string, facts map[string]any, extra ...string) Item {
	it := Item{Kind: k, Request: s.req, Project: s.project, Lane: lane, Source: source, Question: question, Facts: facts}
	var candidates []string
	if s.conv.Plain != "" {
		candidates = append(candidates, rolecontext.DraftPrefix+"/plain.md", rolecontext.DraftPrefix)
	}
	for _, name := range extra {
		if name == ledgerEvidence && s.gate != nil {
			it.Extra = s.gate.ledgerFiles()
			for _, n := range slices.Sorted(maps.Keys(it.Extra)) {
				candidates = append(candidates, n)
			}
			continue
		}
		candidates = append(candidates, name)
	}
	candidates = append(candidates, eventsFile, "reports", "evidence")
	if lane != "" {
		candidates = append(candidates, "lanes/"+lane+".json")
	}
	for _, p := range candidates {
		if p != "" && !slices.Contains(it.Evidence, p) {
			it.Evidence = append(it.Evidence, p)
		}
	}
	return it
}

func lastEvent(events []record.Event, lane string, types ...string) (record.Event, bool) {
	for i := len(events) - 1; i >= 0; i-- {
		if e := events[i]; e.Lane == lane && slices.Contains(types, e.Type) {
			return e, true
		}
	}
	return record.Event{}, false
}

func detectCommands(s *scan) ([]Item, error) {
	var out []Item
	for _, a := range s.pending {
		out = append(out, s.item(Command, a.Lane, a.ID,
			fmt.Sprintf("The %s agent wants to run a shell command. Does it run?", a.Role),
			map[string]any{"command": a.Command, "cwd": a.Cwd, "role": a.Role, "harness": a.Harness, "lane": a.Lane, "asked_at": a.AskedAt}))
	}
	return out, nil
}

func detectParked(s *scan) ([]Item, error) {
	var out []Item
	for _, t := range s.tasks {
		if t.State != rollup.StateYourOK {
			continue
		}
		e, ok := lastEvent(s.events, t.Lane, orchestrator.EvParked)
		if !ok {
			continue
		}
		out = append(out, s.item(ApprovePart, t.Lane, fmt.Sprintf("%s@%d", t.Lane, e.Seq),
			fmt.Sprintf("The part %q waits for an OK before it goes on. Approve it or send it back?", t.Title),
			map[string]any{"part": t.Title, "waiting_for": t.Reason}))
	}
	return out, nil
}

func detectStuck(s *scan) ([]Item, error) {
	var out []Item
	for _, t := range s.tasks {
		if t.State != rollup.StateStuck || !t.Resumable {
			continue
		}
		e, ok := lastEvent(s.events, t.Lane, record.EvProblem, record.EvRequestBlocked)
		if !ok {
			continue
		}
		out = append(out, s.item(Stuck, t.Lane, fmt.Sprintf("%s@%d", t.Lane, e.Seq),
			fmt.Sprintf("The part %q is stuck and needs a person. Try again, with a hint, or leave it?", t.Title),
			map[string]any{"part": t.Title, "reason": t.Reason}))
	}
	return out, nil
}

var runEvents = []string{record.EvStepStarted, record.EvStepDone, record.EvLaneDone, record.EvProblem, record.EvRequestBlocked,
	orchestrator.EvTaskAdded, orchestrator.EvLaneOpen, orchestrator.EvLaneSplit, orchestrator.EvParked}

func detectBuild(s *scan) ([]Item, error) {
	confirmed, ok := lastEvent(s.events, "", record.EvConfirmed)
	if !ok || !slices.ContainsFunc(s.events, func(e record.Event) bool { return e.Type == record.EvProjectBound }) ||
		slices.ContainsFunc(s.events, func(e record.Event) bool { return e.Seq > confirmed.Seq && slices.Contains(runEvents, e.Type) }) {
		return nil, nil
	}
	return []Item{s.item(Build, "", fmt.Sprintf("confirmed@%d", confirmed.Seq),
		"The plan is confirmed and the work has not started. Start the build, or leave it?",
		map[string]any{"conversation": s.conversation()})}, nil
}

func (s *scan) talking() bool {
	c := s.conv
	return len(c.Messages) > 0 && c.Confirmed == "" && !c.Pending && c.Messages[len(c.Messages)-1].From != "person"
}

func (s *scan) conversation() []map[string]any {
	var out []map[string]any
	for _, m := range s.conv.Messages {
		out = append(out, map[string]any{"from": m.From, "turn": m.Turn, "text": m.Text})
	}
	return out
}

func detectQuestions(s *scan) ([]Item, error) {
	if !s.talking() || !s.conv.Gate.Open {
		return nil, nil
	}
	return []Item{s.item(Answer, "", fmt.Sprintf("message-%d", len(s.conv.Messages)),
		"The factory asked questions in Chat. What is the answer?",
		map[string]any{"conversation": s.conversation(), "still_open": s.conv.Gate.Reason})}, nil
}

func detectPlan(s *scan) ([]Item, error) {
	if !s.talking() || s.conv.Gate.Open || s.conv.Plain == "" {
		return nil, nil
	}
	sum := store.SHA256([]byte(s.conv.Plain))
	question := "The plan is ready. Confirm it so the work starts, ask for a change, or leave it?"
	if s.conv.ProjectDir == "" {
		question += " The request has no project yet: confirming needs a project name in lower-case letters, digits and dashes."
	}
	it := s.item(Confirm, "", "plan-"+sum[:12], question, map[string]any{"conversation": s.conversation()})
	it.NeedsName = s.conv.ProjectDir == ""
	return []Item{it}, nil
}

func detectSignOff(s *scan) ([]Item, error) {
	g := s.releaseGate()
	if g.err != nil || !g.inRelease || !g.ran || !g.checks.Pass() {
		return nil, nil
	}
	standing := g.gate.States[s.req]
	if strings.HasPrefix(standing, "signed off") || standing == "held back" {
		return nil, nil
	}
	return []Item{s.item(SignOff, "", "tree-"+short(g.gate.Tree),
		"The request is on the test site and the release checks pass. Sign it off for the release, hold it back, or leave it?",
		map[string]any{"standing": standing, "checks_pass": true}, ledgerEvidence)}, nil
}

func detectRedGate(s *scan) ([]Item, error) {
	g := s.releaseGate()
	failed := g.failedChecks()
	if g.err != nil || !g.inRelease || !g.ran || len(failed) == 0 || g.gate.States[s.req] == "held back" {
		return nil, nil
	}
	return []Item{s.item(Hold, "", "tree-"+short(g.gate.Tree)+"-"+short(store.SHA256([]byte(strings.Join(failed, "\n")))),
		"The release checks fail while this request is in the release. Hold it back, or leave it?",
		map[string]any{"standing": g.gate.States[s.req], "failed_checks": failed, "gate_reasons": g.gate.Reasons}, ledgerEvidence)}, nil
}

func detectRelease(s *scan) ([]Item, error) {
	g := s.releaseGate()
	if g.err != nil || !g.gate.Green || !strings.HasPrefix(g.gate.States[s.req], "signed off") ||
		len(g.signOffs) == 0 || g.signOffs[len(g.signOffs)-1].By != s.by {
		return nil, nil
	}
	return []Item{s.item(Release, "", "tree-"+short(g.gate.Tree),
		"Every request in the release is signed off and the gate is green. Release to everyone, or leave it?",
		map[string]any{"standing": g.gate.States[s.req]}, ledgerEvidence)}, nil
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
