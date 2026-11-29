package contextcreator

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/change"
	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/inputs"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// StartArgs are the arguments of `start`.
type StartArgs struct {
	Repo    string
	Project string
	// Request is the person's first message.
	Request string
	// Files are the documents the person hands over.
	Files []string
	// Trunk is the branch whose profile and living specs the conversation uses; "" is the state home's trunk
	// (config.json), else main.
	Trunk string
	// GitHub starts the conversation from an issue, `owner/repo#N`: its title and text are the request and its
	// author is the opener.
	GitHub string
}

// homeTrunk is the trunk the state home follows (`t12 init --trunk`), "main" when it has no config.
func homeTrunk(home string) string {
	var config map[string]any
	if err := store.LoadJSON(filepath.Join(home, "config.json"), &config); err == nil {
		if t, ok := config["trunk"].(string); ok && t != "" {
			return t
		}
	}
	return "main"
}

// Event kinds: what happens to a conversation.
const (
	// EventStart opens a conversation; EventPersonReply is the person's words on a channel; EventResume runs the
	// step that was cut off.
	EventStart       = "start"
	EventPersonReply = "person_reply"
	EventResume      = "resume"
)

// Event is something that happens to a conversation. Every caller (the CLI, the GitHub poll, the benchmark)
// turns what it hears into an Event and gives it to Step.
type Event struct {
	Type    string
	Channel string
	// Author is who said it: a git identity at the terminal, a GitHub login, `person` in the benchmark.
	Author string
	Text   string
	// Option is the 1-based option the person picked from the pending contact; Step sets it when the channel has
	// options and the text is a number in range.
	Option int
	At     time.Time
	// Cursor is the id of the last GitHub comment this event covers; Step keeps it so a poll never reads a
	// comment twice.
	Cursor int64
}

// Output is one thing a step has for the person, in order: a remark of the factory (Note), a message of the
// Context creator (Contact), or the hand-over message that reaches the person once gate 4 agrees (Handover). A
// Local note is for whoever runs t12-cc (a cost, a command with a path): a channel that posts to the person leaves
// it out.
type Output struct {
	Note     string
	Contact  *Contact
	Handover bool
	Local    bool
}

// Result is what a step produced.
type Result struct {
	ID      string
	Outputs []Output
	// PausedFor and Status are the conversation's, after the step.
	PausedFor string
	Status    string
	// MaxTurns, Cost and Usage are the conversation's: its turns, its cost so far and the sessions this step ran.
	MaxTurns int
	Cost     float64
	Usage    []SessionUsage
}

// Contact is the last message of the Context creator to the person in this step, or nil.
func (r *Result) Contact() *Contact {
	for _, v := range slices.Backward(r.Outputs) {
		if c := v.Contact; c != nil {
			return c
		}
	}
	return nil
}

// note is a remark of the factory for whoever runs t12-cc; a channel that posts to the person leaves it out.
func (r *Result) note(format string, a ...any) {
	r.Outputs = append(r.Outputs, Output{Note: fmt.Sprintf(format, a...), Local: true})
}

// Start opens a conversation and runs the Context creator's first turn. It returns the conversation's id; the
// conversation exists, and `resume` runs the turn again, when the turn could not run.
func (e *Engine) Start(a StartArgs) (string, error) {
	id, res, err := e.start(context.Background(), a)
	if res != nil {
		e.printResult(res)
	}
	if a.GitHub != "" && res != nil && err == nil {
		err = e.deliverGitHub(id, res)
	}
	return id, err
}

func (e *Engine) start(ctx context.Context, a StartArgs) (string, *Result, error) {
	if err := e.checkOptions(); err != nil {
		return "", nil, err
	}
	var issue *githubIssue
	if a.GitHub != "" {
		if strings.TrimSpace(a.Request) != "" {
			return "", nil, errors.New("give --github or a request, not both: the issue is the request")
		}
		var err error
		if issue, err = e.readIssue(a.GitHub); err != nil {
			return "", nil, err
		}
		a.Request = issue.request()
	}
	if strings.TrimSpace(a.Request) == "" {
		return "", nil, errors.New("the request is empty: say what you want built with --request or --request-file")
	}
	if a.Project == "" {
		return "", nil, errors.New("--project is required")
	}
	g, err := resolveRepo(e.git(""), a.Repo)
	if err != nil {
		return "", nil, err
	}
	trunk := a.Trunk
	if trunk == "" {
		trunk = homeTrunk(e.Home)
	}
	trunkCommit, err := g.revParse("refs/heads/" + trunk)
	if err != nil {
		return "", nil, err
	}
	p, err := projectOf(g, trunkCommit, a.Project)
	if err != nil {
		return "", nil, err
	}
	fr, err := frameAt(g, trunkCommit, p)
	if err != nil {
		return "", nil, err
	}
	converted := make([]string, len(a.Files))
	for i, f := range a.Files {
		if converted[i], err = e.Inputs.Convert(f); err != nil {
			return "", nil, err
		}
	}

	now := e.Now()
	id := NewID(now, a.Request)
	for n := 2; ; n++ {
		if _, err := os.Stat(e.store.Dir(id)); errors.Is(err, fs.ErrNotExist) {
			break
		}
		id = fmt.Sprintf("%s-%d", NewID(now, a.Request), n)
	}
	if err := os.MkdirAll(e.store.Dir(id), 0o700); err != nil {
		return "", nil, err
	}
	unlock, err := e.store.Lock(id)
	if err != nil {
		return "", nil, err
	}
	defer unlock()

	dir := e.store.Dir(id)
	for _, sub := range []string{"inputs", "draft"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return "", nil, err
		}
	}
	cfg, err := CurrentConfig(e.Model)
	if err != nil {
		return "", nil, err
	}
	st := &State{
		Config: cfg, Version: Version, ID: id, Project: p.Name, Named: p.Named, Repo: g.dir, Root: p.Root, Trunk: trunk,
		Opener: g.identity(e.getenv), Status: StatusDrafting, Next: NextTurn, FirstRun: !fr.Has,
		Request: a.Request, MaxTurns: e.MaxTurns, CreatedAt: now.UTC().Format(time.RFC3339), Stage: StageExplore,
		RetryTokens: e.retryTokens(), RetryTokensLeft: e.retryTokens(),
	}
	if st.MaxTurns == 0 {
		st.MaxTurns = DefaultMaxTurns
	}
	channel := ChannelTerminal
	if issue != nil {
		st.Source, st.Opener, channel = &Source{Kind: SourceGitHub, Repo: issue.repo, Issue: issue.number}, issue.author, ChannelGitHub
	}
	stored := inputs.Names(a.Files)
	var names []string
	for i, f := range a.Files {
		abs, err := filepath.Abs(f)
		if err != nil {
			return "", nil, err
		}
		if err := os.WriteFile(filepath.Join(dir, "inputs", stored[i]+".txt"), []byte(converted[i]), 0o600); err != nil {
			return "", nil, err
		}
		st.Inputs = append(st.Inputs, Input{Name: stored[i], Stored: stored[i] + ".txt", Source: abs, Chars: len([]rune(converted[i]))})
		names = append(names, stored[i])
	}
	opening := strings.TrimRight(a.Request, "\n")
	if len(names) > 0 {
		opening += "\n\nAttachments: " + strings.Join(names, ", ")
	}
	if err := e.store.Append(id, Turn{N: 0, Speaker: SpeakerPerson, Message: opening, At: now.UTC().Format(time.RFC3339)}); err != nil {
		return "", nil, err
	}
	if err := e.store.Save(st, now); err != nil {
		return "", nil, err
	}
	res := &Result{ID: id}
	res.note("conversation %s\n", id)
	err = e.stepLocked(ctx, st, Event{Type: EventStart, Channel: channel, Author: st.Opener, Text: opening}, res)
	return id, res, err
}

// Reply adds the person's answer and runs the next turn. With no text it runs again the step that failed or
// was cut off (a turn, the spec writer, or gate 4 on the saved draft). A conversation that is ready goes back to
// drafting when the person answers.
func (e *Engine) Reply(id, text string) error {
	if err := e.checkOptions(); err != nil {
		return err
	}
	ev := Event{Type: EventPersonReply, Channel: ChannelTerminal, Text: strings.TrimSpace(text)}
	if ev.Text == "" {
		ev.Type = EventResume
	}
	return e.stepAndPrint(id, ev)
}

// Resume runs again the step a conversation was paused in (rate limit, a failed session, gate 4, a problem).
func (e *Engine) Resume(id string) error {
	if err := e.checkOptions(); err != nil {
		return err
	}
	return e.stepAndPrint(id, Event{Type: EventResume, Channel: ChannelTerminal})
}

func (e *Engine) stepAndPrint(id string, ev Event) error {
	if ev.Type == EventPersonReply {
		author, err := e.terminalAuthor(id)
		if err != nil {
			return err
		}
		ev.Author = author
	}
	res, err := e.Step(context.Background(), id, ev)
	if res != nil {
		e.printResult(res)
	}
	return err
}

// terminalAuthor is who speaks at this terminal: the identity git has in the conversation's repo.
func (e *Engine) terminalAuthor(id string) (string, error) {
	st, err := e.store.Load(id)
	if err != nil {
		return "", err
	}
	if st.Repo == "" {
		return "person", nil
	}
	return e.git(st.Repo).identity(e.getenv), nil
}

// Step is the one entry point every caller uses: it applies an event to a conversation and runs what follows
// until the conversation waits for the person, is ready, is paused for a problem, or a step fails. A turn is
// (state, reply) -> (state, message): the state is saved after every step, and the Result holds what the person
// is to hear. The error is non-nil when a step could not finish; the state is saved and says why
// (paused_for).
func (e *Engine) Step(ctx context.Context, id string, ev Event) (*Result, error) {
	if err := e.checkOptions(); err != nil {
		return nil, err
	}
	unlock, err := e.store.Lock(id)
	if err != nil {
		return nil, err
	}
	defer unlock()
	st, err := e.store.Load(id)
	if err != nil {
		return nil, err
	}
	res := &Result{ID: id}
	if st.Status != StatusDrafting && st.Status != StatusReady {
		return nil, fmt.Errorf("conversation %s is %s: it takes no more replies", id, st.Status)
	}
	return res, e.stepLocked(ctx, st, ev, res)
}

// stepLocked is Step on a conversation that is loaded and locked.
func (e *Engine) stepLocked(ctx context.Context, st *State, ev Event, res *Result) error {
	start := len(st.Usage)
	defer func() {
		res.PausedFor, res.Status, res.MaxTurns, res.Cost = st.PausedFor, st.Status, st.MaxTurns, st.Cost()
		if start <= len(st.Usage) {
			res.Usage = st.Usage[start:]
		}
	}()
	if e.MaxTurns > 0 {
		st.MaxTurns = e.MaxTurns
	}
	if n := e.RetryTokens; n > 0 && n != st.RetryTokens {
		st.RetryTokens, st.RetryTokensLeft = n, n
	}
	if err := e.refreshConfig(st); err != nil {
		return err
	}
	now := e.Now()
	if ev.At.IsZero() {
		ev.At = now
	}
	if err := e.applyEvent(st, &ev, now); err != nil {
		return err
	}
	// A kill from here on leaves a state that `resume` runs again; the steps below overwrite this when they end.
	st.PausedFor = PausedInterrupted
	if err := e.store.Save(st, now); err != nil {
		return err
	}
	return e.advance(ctx, st, res)
}

// applyEvent records the event and makes the state ready to run the step it asks for.
func (e *Engine) applyEvent(st *State, ev *Event, now time.Time) error {
	if err := validateEvent(*ev); err != nil {
		return err
	}
	if st.Source != nil && st.Source.Kind == SourceGitHub && ev.Cursor > st.Source.LastComment {
		st.Source.LastComment = ev.Cursor
	}
	switch ev.Type {
	case EventStart:
		return e.logEvent(st, LogEvent{Type: EventStart, Channel: ev.Channel, Author: ev.Author}, now)
	case EventResume:
		if !resumable(st) {
			return fmt.Errorf("conversation %s waits for the person's answer: give one with --text, or on stdin", st.ID)
		}
		if st.PausedFor == PausedProblem {
			st.RetryTokensLeft = st.RetryTokens
		}
		st.PausedFor = ""
		return e.logEvent(st, LogEvent{Type: EventResume, Channel: ev.Channel, Author: ev.Author}, now)
	}
	// A person's reply.
	text := strings.TrimSpace(ev.Text)
	if text == "" {
		return fmt.Errorf("conversation %s waits for the person's answer: give one with --text, or on stdin", st.ID)
	}
	if st.Turns >= st.MaxTurns && st.Gates != nil && st.Gates.Gate4 == Disagree {
		return fmt.Errorf("conversation %s: no turns are left (%d of %d): raise --max-turns on `reply` to go on", st.ID, st.Turns, st.MaxTurns)
	}
	pending := st.Pending
	if ev.Option == 0 && channelHasOptions(ev.Channel) && pending != nil {
		// At a terminal a bare number picks the option of that number; the person's words are then the option.
		if n, err := strconv.Atoi(text); err == nil && n >= 1 && n <= len(pending.Options) {
			ev.Option, text = n, pending.Options[n-1]
		}
	}
	if st.Next != NextTurn || st.Status == StatusReady || st.Handover != nil {
		// The person spoke while a hand-over was on its way: it is not handed over.
		if err := e.releaseHandover(st, true); err != nil {
			return err
		}
		st.Accepted, st.AcceptedBy, st.Forced = false, "", false
		// A confirm that stopped half way made a branch of the old draft: it is not this conversation's any more.
		st.Confirmation = nil
	}
	if st.PausedFor == PausedProblem {
		st.RetryTokensLeft = st.RetryTokens
	}
	if err := e.store.Append(st.ID, Turn{N: st.Turns, Speaker: SpeakerPerson, Message: text, At: now.UTC().Format(time.RFC3339)}); err != nil {
		return err
	}
	if st.Turns == 0 {
		st.Request += "\n\n" + text
	}
	if err := e.logEvent(st, LogEvent{Type: EventPersonReply, Channel: ev.Channel, Author: ev.Author, Text: text, Option: ev.Option}, now); err != nil {
		return err
	}
	st.Status, st.PausedFor, st.Next = StatusDrafting, "", NextTurn
	st.LastAuthor = ev.Author
	st.Pending = nil
	if ev.Option == confirmYes && pending != nil && pending.Move == "confirm" {
		// The person picked "yes" on a confirm: the factory knows it without asking the model, and has the spec written.
		st.Turns++
		held := Turn{N: st.Turns, Speaker: SpeakerCreator, Move: "confirm", Message: HandoverMessage, Done: true, At: now.UTC().Format(time.RFC3339)}
		st.Handover = &held
		st.Accepted, st.AcceptedBy, st.Forced, st.Next = true, ev.Author, false, NextSpec
	}
	return nil
}

// resumable is true when a paused conversation has a step to run that does not wait for the person.
func resumable(st *State) bool {
	if st.Status != StatusDrafting {
		return false
	}
	switch st.PausedFor {
	case PausedRateLimit, PausedGate4, PausedInterrupted, PausedProblem:
		return true
	}
	return false
}

// releaseHandover moves the held handover message into the transcript, hidden from the model when withheld.
func (e *Engine) releaseHandover(st *State, withheld bool) error {
	if st.Handover == nil {
		return nil
	}
	t := *st.Handover
	t.Withheld = withheld
	st.Handover = nil
	return e.store.Append(st.ID, t)
}

// advance runs the step the conversation is at until it waits for the person (or is ready, or paused, or a
// step fails). A hand-over the builders send back is followed by a turn at once, and only while turns are
// left, so a conversation never takes more than one step for each of its turns and one gate 4 for each
// hand-over; the bound below turns a bug in that rule into an error instead of a loop that spends money.
func (e *Engine) advance(ctx context.Context, st *State, res *Result) error {
	limit := 4 * (st.MaxTurns + st.RetryTokens + 3)
	for range limit {
		if err := ctx.Err(); err != nil {
			return e.failed(st, err)
		}
		switch st.Next {
		case NextTurn:
			reply, fail, err := e.runTurn(st)
			if err != nil {
				return e.failed(st, err)
			}
			if fail != nil {
				if stop, err := e.sessionFailed(st, res, fail, PausedInterrupted); stop {
					return err
				}
				continue
			}
			now := e.Now()
			contact, err := e.applyTurn(st, reply, now)
			if err != nil {
				return err
			}
			if err := e.store.Save(st, now); err != nil {
				return err
			}
			if contact != nil {
				res.Outputs = append(res.Outputs, Output{Contact: contact})
				return nil
			}
		case NextSpec:
			reply, fail, err := e.runSpec(st)
			if err != nil {
				return e.failed(st, err)
			}
			if fail != nil {
				if stop, err := e.sessionFailed(st, res, fail, PausedInterrupted); stop {
					return err
				}
				continue
			}
			now := e.Now()
			if err := e.applySpec(st, reply, now); err != nil {
				return err
			}
			if err := e.store.Save(st, now); err != nil {
				return err
			}
		case NextGate4:
			sentBack, err := e.runGates(st, res)
			if err != nil {
				return e.gateFailed(st, err)
			}
			if !sentBack {
				return nil
			}
			if stop := e.spendToken(st, res, "4", sentBackProblem(st)); stop {
				return e.store.Save(st, e.Now())
			}
			if st.PausedFor != "" {
				return e.store.Save(st, e.Now())
			}
		default:
			return nil
		}
	}
	return fmt.Errorf("conversation %s: stopped after %d steps in one command; its state is saved", st.ID, limit)
}

// failed saves what the failed step left in the state (its usage) and returns the error with the way on.
func (e *Engine) failed(st *State, err error) error {
	if st.PausedFor == "" {
		st.PausedFor = PausedInterrupted
	}
	if serr := e.store.Save(st, e.Now()); serr != nil {
		return errors.Join(err, serr)
	}
	return fmt.Errorf("%v\nconversation %s keeps its state: run `t12-cc resume --home %s --id %s` to try again",
		err, st.ID, e.Home, st.ID)
}

func (e *Engine) writeDraft(st *State, files []change.File) error {
	dir := filepath.Join(e.store.Dir(st.ID), "draft")
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return change.FromFiles(files).WriteDir(dir)
}

func (e *Engine) readDraft(st *State) (*change.Folder, error) {
	return change.ReadDir(filepath.Join(e.store.Dir(st.ID), "draft"))
}

func dollars(v float64) string { return fmt.Sprintf("$%.4f", v) }

// refreshConfig makes the state's config this build's: the prompts and schemas may have changed since the last
// command. The models each role ran on are kept.
func (e *Engine) refreshConfig(st *State) error {
	cfg, err := CurrentConfig(e.Model)
	if err != nil {
		return err
	}
	cfg.Models = st.Config.Models
	if cfg.Models == nil {
		cfg.Models = map[string]string{}
	}
	st.Config = cfg
	return nil
}
