package contextcreator

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/change"
	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/inputs"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type StartArgs struct {
	Repo    string
	Project string
	Request string
	Files   []string
	Trunk   string
	GitHub  string
}

func homeTrunk(h record.Home) (string, error) {
	config, ok, err := h.Config()
	if err != nil {
		return "", err
	}
	if t, _ := config["trunk"].(string); ok && t != "" {
		return t, nil
	}
	return "main", nil
}

const (
	EventStart       = "start"
	EventPersonReply = "person_reply"
	EventResume      = "resume"
)

type Event struct {
	Type    string
	Channel string
	Author  string
	Text    string
	Option  int
	At      time.Time
	Cursor  int64
}

type Output struct {
	Note     string
	Contact  *Contact
	Handover bool
	Local    bool
}

type Result struct {
	ID        string
	Outputs   []Output
	PausedFor string
	Status    string
	MaxTurns  int
	Cost      float64
	Usage     []SessionUsage
}

func (r *Result) Contact() *Contact {
	for _, v := range slices.Backward(r.Outputs) {
		if c := v.Contact; c != nil {
			return c
		}
	}
	return nil
}

func (r *Result) note(format string, a ...any) {
	r.Outputs = append(r.Outputs, Output{Note: fmt.Sprintf(format, a...), Local: true})
}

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
		if trunk, err = homeTrunk(record.Home{DB: e.DB, Dir: e.Home}); err != nil {
			return "", nil, err
		}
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
		taken, err := e.store.Exists(id)
		if err != nil {
			return "", nil, err
		}
		if !taken {
			break
		}
		id = fmt.Sprintf("%s-%d", NewID(now, a.Request), n)
	}
	unlock, err := e.store.Lock(id)
	if err != nil {
		return "", nil, err
	}
	defer unlock()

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
		if err := e.store.PutFile(id, "inputs/"+stored[i]+".txt", []byte(converted[i])); err != nil {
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
	st.PausedFor = PausedInterrupted
	if err := e.store.Save(st, now); err != nil {
		return err
	}
	return e.advance(ctx, st, res)
}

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
	text := strings.TrimSpace(ev.Text)
	if text == "" {
		return fmt.Errorf("conversation %s waits for the person's answer: give one with --text, or on stdin", st.ID)
	}
	if st.Turns >= st.MaxTurns && st.Gates != nil && st.Gates.Gate4 == Disagree {
		return fmt.Errorf("conversation %s: no turns are left (%d of %d): raise --max-turns on `reply` to go on", st.ID, st.Turns, st.MaxTurns)
	}
	pending := st.Pending
	if ev.Option == 0 && channelHasOptions(ev.Channel) && pending != nil {
		if n, err := strconv.Atoi(text); err == nil && n >= 1 && n <= len(pending.Options) {
			ev.Option, text = n, pending.Options[n-1]
		}
	}
	if st.Next != NextTurn || st.Status == StatusReady || st.Handover != nil {
		if err := e.releaseHandover(st, true); err != nil {
			return err
		}
		st.Accepted, st.AcceptedBy, st.Forced = false, "", false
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
		st.Turns++
		held := Turn{N: st.Turns, Speaker: SpeakerCreator, Move: "confirm", Message: HandoverMessage, Done: true, At: now.UTC().Format(time.RFC3339)}
		st.Handover = &held
		st.Accepted, st.AcceptedBy, st.Forced, st.Next = true, ev.Author, false, NextSpec
	}
	return nil
}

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

func (e *Engine) releaseHandover(st *State, withheld bool) error {
	if st.Handover == nil {
		return nil
	}
	t := *st.Handover
	t.Withheld = withheld
	st.Handover = nil
	return e.store.Append(st.ID, t)
}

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
	return e.store.ReplaceFiles(st.ID, "draft", change.FromFiles(files).Files)
}

func (e *Engine) readDraft(st *State) (*change.Folder, error) {
	files, err := e.store.Files(st.ID, "draft")
	if err != nil {
		return nil, err
	}
	folder := change.New()
	for p, text := range files {
		folder.Set(p, text)
	}
	return folder, nil
}

func dollars(v float64) string { return fmt.Sprintf("$%.4f", v) }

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
