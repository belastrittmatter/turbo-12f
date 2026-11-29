package contextcreator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/change"
)

// FactoryBench measures t12-cc through its `cmd:` subject (docs/context-bench.md, "`cmd:` subjects"): before an
// attempt it runs `t12-cc bench-version`, and each turn it runs `t12-cc bench-turn --state DIR` with one JSON
// object on stdin and reads one JSON object from stdout. The state folder holds the whole conversation, so the
// program keeps nothing anywhere else. This file is the factory's side of that contract.

// benchMoves are the moves the benchmark accepts; the factory's moves are a subset of them.
var benchMoves = []string{"capture", "mirror", "show", "suggest", "expand", "sharpen", "challenge", "narrow", "ask", "confirm"}

// BenchID is the id of the one conversation a bench state folder holds.
const BenchID = "bench"

// benchProtocolVersion is the version of the input the benchmark writes.
const benchProtocolVersion = 1

// maxProblemResumes is how many times a bench turn resumes a conversation paused for a problem: nobody reads the
// problem in a benchmark run, so the next run begins at once, but a conversation that cannot get past it fails the
// turn instead of spending without end.
const maxProblemResumes = 1

type benchFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Binary  bool   `json:"binary,omitempty"`
	Bytes   int    `json:"bytes,omitempty"`
}

// BenchInput is what the benchmark writes to stdin each turn.
type BenchInput struct {
	Version     int         `json:"version"`
	Turn        int         `json:"turn"`
	TurnsLeft   int         `json:"turns_left"`
	Final       bool        `json:"final"`
	Brief       string      `json:"brief"`
	Attachments []benchFile `json:"attachments"`
	Project     string      `json:"project"`
	LivingSpecs []benchFile `json:"living_specs"`
	PersonReply string      `json:"person_reply"`
}

// BenchUsage is what a turn cost, summed over every omp session it ran.
type BenchUsage struct {
	InputTokens  int     `json:"input_tokens"`
	OutputTokens int     `json:"output_tokens"`
	CostUSD      float64 `json:"cost_usd"`
}

// BenchReply is what t12-cc writes to stdout each turn: a subject reply of the benchmark, and its usage.
type BenchReply struct {
	Move    string       `json:"move"`
	Message string       `json:"message"`
	Done    bool         `json:"done"`
	Change  *BenchChange `json:"change,omitempty"`
	Usage   BenchUsage   `json:"usage"`
}

// BenchChange is the change folder of a done reply.
type BenchChange struct {
	Files []change.File `json:"files"`
}

// ParseBenchInput reads and checks the benchmark's input. Anything wrong is a refusal of the protocol (exit 2),
// said precisely.
func ParseBenchInput(data []byte) (BenchInput, error) {
	var in BenchInput
	if err := json.Unmarshal(data, &in); err != nil {
		return in, &usageError{"the input is not the benchmark's JSON object: " + err.Error()}
	}
	var bad []string
	if in.Version != benchProtocolVersion {
		bad = append(bad, fmt.Sprintf("version is %d: this t12-cc reads version %d", in.Version, benchProtocolVersion))
	}
	if in.Turn < 1 {
		bad = append(bad, "turn must be 1 or more")
	}
	if in.TurnsLeft < 0 {
		bad = append(bad, "turns_left must not be negative")
	}
	if strings.TrimSpace(in.Brief) == "" {
		bad = append(bad, "brief is empty")
	}
	if strings.TrimSpace(in.PersonReply) == "" {
		bad = append(bad, "person_reply is empty")
	}
	check := func(what string, files []benchFile, binaryOK bool) {
		seen := map[string]bool{}
		for i, f := range files {
			if err := change.SafePath(f.Path); err != nil {
				bad = append(bad, fmt.Sprintf("%s[%d]: %v", what, i, err))
			}
			if seen[f.Path] {
				bad = append(bad, fmt.Sprintf("%s[%d]: %q appears twice", what, i, f.Path))
			}
			seen[f.Path] = true
			if f.Binary && (!binaryOK || f.Content != "" || f.Bytes < 0) {
				bad = append(bad, fmt.Sprintf("%s[%d]: %q is binary: it has bytes and no content", what, i, f.Path))
			}
		}
	}
	check("attachments", in.Attachments, true)
	check("living_specs", in.LivingSpecs, false)
	if len(bad) > 0 {
		return in, &usageError{"the input is refused: " + strings.Join(bad, "; ")}
	}
	return in, nil
}

// benchStoredName is the file attachment i is kept in: its path with the slashes taken out, behind its index so
// that `a/b.md` and `a__b.md` are two files.
func benchStoredName(i int, path string) string {
	return strconv.Itoa(i) + "-" + strings.ReplaceAll(path, "/", "__") + ".txt"
}

// initBench makes the conversation in an empty state folder from the first turn's input.
func (e *Engine) initBench(in BenchInput) error {
	dir := e.store.Dir(BenchID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	unlock, err := e.store.Lock(BenchID)
	if err != nil {
		return err
	}
	defer unlock()
	for _, sub := range []string{"inputs", "draft", "frame"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			return err
		}
	}
	cfg, err := CurrentConfig(e.Model)
	if err != nil {
		return err
	}
	now := e.Now()
	st := &State{Config: cfg, Version: Version, ID: BenchID, Project: "bench", Opener: "person", Status: StatusDrafting, Next: NextTurn,
		FirstRun: strings.TrimSpace(in.Project) == "", Request: in.Brief, MaxTurns: in.Turn + in.TurnsLeft, Stage: StageExplore,
		CreatedAt: now.UTC().Format(time.RFC3339), RetryTokens: e.retryTokens(), RetryTokensLeft: e.retryTokens(),
		Source: &Source{Kind: SourceBench}}
	var names []string
	for i, a := range in.Attachments {
		names = append(names, a.Path)
		if a.Binary {
			st.Inputs = append(st.Inputs, Input{Name: a.Path, Source: "benchmark", Binary: true, Bytes: a.Bytes})
			continue
		}
		stored := benchStoredName(i, a.Path)
		if err := os.WriteFile(filepath.Join(dir, "inputs", stored), []byte(a.Content), 0o600); err != nil {
			return err
		}
		st.Inputs = append(st.Inputs, Input{Name: a.Path, Stored: stored, Source: "benchmark", Chars: len([]rune(a.Content))})
	}
	if !st.FirstRun {
		if err := os.WriteFile(filepath.Join(dir, "frame", "project.md"), []byte(in.Project), 0o600); err != nil {
			return err
		}
	}
	for _, s := range in.LivingSpecs {
		p := filepath.Join(dir, "frame", "specs", filepath.FromSlash(s.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(s.Content), 0o600); err != nil {
			return err
		}
	}
	opening := strings.TrimRight(in.Brief, "\n")
	if len(names) > 0 {
		opening += "\n\nAttachments: " + strings.Join(names, ", ")
	}
	if err := e.store.Append(BenchID, Turn{N: 0, Speaker: SpeakerPerson, Message: opening, At: now.UTC().Format(time.RFC3339)}); err != nil {
		return err
	}
	return e.store.Save(st, now)
}

// benchFrame is the project frame and the living specs the benchmark gave, kept in the state folder.
func (e *Engine) benchFrame(st *State) (frame, project, error) {
	dir := filepath.Join(e.store.Dir(st.ID), "frame")
	p := project{Name: st.Project}
	var f frame
	if b, err := os.ReadFile(filepath.Join(dir, "project.md")); err == nil {
		f.Project, f.Has = string(b), true
	} else if !os.IsNotExist(err) {
		return f, p, err
	}
	root := filepath.Join(dir, "specs")
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		f.Specs = append(f.Specs, spec{Capability: strings.TrimSuffix(rel, "/spec.md"), Path: rel, Text: string(b)})
		return nil
	})
	return f, p, err
}

// BenchTurn runs one turn of the benchmark: the person's words go to Step as an event, and the reply is the
// Context creator's message, or, when the conversation is ready (or the benchmark's last turn is spent), `done`
// with the change folder. The error is a *usageError (exit 2) when the input is refused.
func (e *Engine) BenchTurn(ctx context.Context, input []byte) (*BenchReply, error) {
	in, err := ParseBenchInput(input)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(e.store.Dir(BenchID), "state.json")); os.IsNotExist(err) {
		if in.Turn != 1 {
			return nil, &usageError{fmt.Sprintf("the state folder is new but this is turn %d: a conversation starts at turn 1", in.Turn)}
		}
		if err := e.initBench(in); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	st, err := e.store.Load(BenchID)
	if err != nil {
		return nil, err
	}
	if st.Source == nil || st.Source.Kind != SourceBench {
		return nil, fmt.Errorf("%s holds a conversation that did not come from the benchmark", e.store.Dir(BenchID))
	}
	if in.Turn != st.Source.BenchTurn+1 {
		return nil, &usageError{fmt.Sprintf("turn %d is out of sequence: the last turn was %d, so the next is %d", in.Turn, st.Source.BenchTurn, st.Source.BenchTurn+1)}
	}
	if st.Status != StatusDrafting {
		return nil, fmt.Errorf("the conversation is %s: a done reply ends the attempt", st.Status)
	}
	// A send-back runs two of the conversation's turns in one benchmark turn, so the turns it has had are not the
	// benchmark's: this turn is the next of them, and turns_left more follow it (none when the benchmark says it is final).
	e.MaxTurns = st.Turns + 1 + in.TurnsLeft
	if in.Final {
		e.MaxTurns = st.Turns + 1
	}
	var results []*Result
	var ev Event
	if in.Turn == 1 {
		// The brief is the person's first message: the conversation was opened with it.
		ev = Event{Type: EventStart, Channel: ChannelBench, Author: "person", Text: in.Brief}
	} else {
		ev = Event{Type: EventPersonReply, Channel: ChannelBench, Author: "person", Text: in.PersonReply}
	}
	for try := 0; ; try++ {
		res, err := e.Step(ctx, BenchID, ev)
		if res != nil {
			results = append(results, res)
		}
		if err != nil {
			return nil, err
		}
		if res.PausedFor == PausedProblem && try < maxProblemResumes {
			ev = Event{Type: EventResume, Channel: ChannelBench, Author: "person"}
			continue
		}
		break
	}
	if err := e.mutate(BenchID, func(st *State) { st.Source.BenchTurn = in.Turn }); err != nil {
		return nil, err
	}
	return e.benchReply(in, results)
}

// benchReply turns the last step's outcome into the benchmark's reply, with the usage of every session run.
func (e *Engine) benchReply(in BenchInput, results []*Result) (*BenchReply, error) {
	last := results[len(results)-1]
	st, err := e.store.Load(BenchID)
	if err != nil {
		return nil, err
	}
	reply := &BenchReply{}
	for _, r := range results {
		for _, u := range r.Usage {
			for _, m := range u.Models {
				reply.Usage.InputTokens += m.Input + m.CacheRead + m.CacheWrite
				reply.Usage.OutputTokens += m.Output
			}
			reply.Usage.CostUSD += u.CostUSD
		}
	}
	var handover *Contact
	for _, r := range results {
		for _, o := range r.Outputs {
			if o.Handover && o.Contact != nil {
				handover = o.Contact
			}
		}
	}
	switch {
	case st.Status == StatusReady || (in.Final && st.Gates != nil && st.Handover == nil && st.Next == NextTurn && last.PausedFor == PausedPerson):
		// The conversation handed over; or the benchmark's turns are spent after a send-back, and the draft the
		// builders disagreed on is the hand-over (what the benchmark scores).
		folder, err := e.readDraft(st)
		if err != nil {
			return nil, err
		}
		if len(folder.Files) == 0 {
			return nil, fmt.Errorf("the conversation has no change folder to hand over")
		}
		reply.Move, reply.Message, reply.Done = "confirm", HandoverMessage, true
		if handover != nil {
			reply.Move, reply.Message = handover.Move, handover.Message
		}
		reply.Change = &BenchChange{}
		for _, p := range folder.Paths() {
			reply.Change.Files = append(reply.Change.Files, change.File{Path: p, Content: folder.Files[p]})
		}
	case last.Contact() != nil && last.PausedFor == PausedPerson && !in.Final:
		c := last.Contact()
		reply.Move, reply.Message = c.Move, ContactText(*c, false)
	default:
		return nil, fmt.Errorf("the conversation did not reach a message or a hand-over (paused for %q, status %s, final %t): `t12-cc show --home %s --id %s` says why",
			last.PausedFor, st.Status, in.Final, e.store.Dir(BenchID), BenchID)
	}
	if !slices.Contains(benchMoves, reply.Move) {
		return nil, fmt.Errorf("the move %q is not one of the benchmark's moves", reply.Move)
	}
	return reply, nil
}

// BenchTurnMain is `t12-cc bench-turn --state DIR`: the input from stdin, one JSON reply to stdout, the log to
// stderr (the benchmark keeps it as the attempt's subject log).
func BenchTurnMain(o Options, env Env, state string) error {
	stdout := env.Stdout
	env.Stdout = env.Stderr
	engine := NewEngine(o, env)
	engine.store.Root = state
	input, err := io.ReadAll(env.Stdin)
	if err != nil {
		return err
	}
	reply, err := engine.BenchTurn(context.Background(), input)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stderr, "bench turn: move %s, done %t, %d input and %d output tokens, $%.4f\n", reply.Move, reply.Done,
		reply.Usage.InputTokens, reply.Usage.OutputTokens, reply.Usage.CostUSD)
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(reply); err != nil {
		return err
	}
	_, err = stdout.Write(out.Bytes())
	return err
}
