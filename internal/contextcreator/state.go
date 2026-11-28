package contextcreator

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Version is the shape of state.json. A change to the shape bumps it; older conversations are then refused.
const Version = 3

// Conversation states. drafting: the conversation is going on (or sent back by the builders); ready: the
// folder passed the four gates and waits for the opener's confirmation; confirmed: branch and task files are
// written; archived: the change folded into the living specs. Why a drafting or ready conversation is not
// running is state.paused_for, and the step it runs next is state.next (model.go).
const (
	StatusDrafting  = "drafting"
	StatusReady     = "ready"
	StatusConfirmed = "confirmed"
	StatusArchived  = "archived"
)

// Session kinds in Usage.
const (
	KindTurn       = "turn"
	KindBuilder    = "builder"
	KindComparison = "comparison"
	KindSpec       = "spec-writer"
)

// Input is one file the person handed over: the name it had, the text it was converted to (kept in inputs/).
// A binary file the benchmark names but cannot show has Binary and Bytes, and no text.
type Input struct {
	Name   string `json:"name"`
	Stored string `json:"stored"`
	Source string `json:"source"`
	Chars  int    `json:"chars"`
	Binary bool   `json:"binary,omitempty"`
	Bytes  int    `json:"bytes,omitempty"`
}

// ModelCost is what one model billed in a session.
type ModelCost struct {
	Model      string  `json:"model"`
	Input      int     `json:"input"`
	Output     int     `json:"output"`
	CacheRead  int     `json:"cache_read"`
	CacheWrite int     `json:"cache_write"`
	Reasoning  int     `json:"reasoning"`
	CostUSD    float64 `json:"cost_usd"`
}

// SessionUsage is one omp session of the conversation and what it cost.
type SessionUsage struct {
	Kind    string      `json:"kind"`
	Turn    int         `json:"turn"`
	Status  string      `json:"status"`
	Detail  string      `json:"detail,omitempty"`
	Models  []ModelCost `json:"models"`
	CostUSD float64     `json:"cost_usd"`
	At      string      `json:"at"`
	// Prompt is the system prompt of the session: file, version and hash.
	Prompt PromptInfo `json:"prompt"`
}

func usageOf(kind string, prompt PromptInfo, turn int, out omprpc.Outcome, at time.Time) SessionUsage {
	u := SessionUsage{Kind: kind, Turn: turn, Status: out.Status, Detail: out.Detail, Models: []ModelCost{},
		At: at.UTC().Format(time.RFC3339), Prompt: prompt}
	for _, m := range out.Usage {
		u.Models = append(u.Models, ModelCost{Model: m.Model, Input: m.Input, Output: m.Output, CacheRead: m.CacheRead,
			CacheWrite: m.CacheWrite, Reasoning: m.Reasoning, CostUSD: m.CostUSD})
		u.CostUSD += m.CostUSD
	}
	return u
}

// BuilderGap is one requirement the builders disagree on.
type BuilderGap struct {
	Requirement string `json:"requirement"`
	Spec        string `json:"spec"`
	Name        string `json:"name"`
	Reason      string `json:"reason"`
}

// GateResult is the last check of the draft: gates 1 to 3 by script, gate 4 by builders. Gate4 is "" before it
// ran, then agree, disagree or error (a builder or the comparison could not finish).
type GateResult struct {
	Gate1        bool     `json:"gate1"`
	Gate2        bool     `json:"gate2"`
	Gate3        bool     `json:"gate3"`
	Requirements int      `json:"requirements"`
	Warnings     []string `json:"warnings"`
	Notes        []string `json:"notes"`
	Gate4        string   `json:"gate4"`
	Builders     int      `json:"builders"`
	Detail       string   `json:"detail,omitempty"`
	At           string   `json:"at"`
}

// Confirmation is what `confirm` made: the branch with the change folder and the task files.
type Confirmation struct {
	Branch string   `json:"branch"`
	Commit string   `json:"commit"`
	Base   string   `json:"base"`
	Queue  string   `json:"queue,omitempty"`
	Tasks  []string `json:"tasks,omitempty"`
	Done   bool     `json:"done"`
	At     string   `json:"at"`
}

// Archival is what `archive` made: the branch that folds the change into the living specs.
type Archival struct {
	Branch string `json:"branch"`
	Commit string `json:"commit"`
	Path   string `json:"path"`
	At     string `json:"at"`
}

// Source is where a conversation came from when it did not start at the terminal: a GitHub issue, or the
// benchmark (whose state folder holds the whole conversation). For an issue it keeps the opener's login and what
// has been read and posted, so a poll reads only the opener's new comments.
type Source struct {
	Kind string `json:"kind"`
	// GitHub: the repo, the issue number, the id of the last comment read and the ids of the comments t12-cc
	// posted itself (a poll skips them even when the opener and the token are the same account).
	Repo        string  `json:"repo,omitempty"`
	Issue       int     `json:"issue,omitempty"`
	LastComment int64   `json:"last_comment,omitempty"`
	Own         []int64 `json:"own_comments,omitempty"`
	// PostedTurn is the Context creator turn whose message was last posted to the issue.
	PostedTurn int `json:"posted_turn,omitempty"`
	// BenchTurn is the benchmark's number of the last turn it was given: a send-back runs two of the conversation's
	// turns in one of the benchmark's, so Turns cannot tell which one comes next.
	BenchTurn int `json:"bench_turn,omitempty"`
}

// Kinds of Source.
const (
	SourceGitHub = "github"
	SourceBench  = "bench"
)

// Contact is what the Context creator says to a person, whatever the channel: a message, the answer it
// recommends and the options the person may pick. Pending (in the state) is the contact the person has not
// answered, so a number or an option picked on any channel can be resolved.
type Contact struct {
	Move        string   `json:"move"`
	Turn        int      `json:"turn"`
	Message     string   `json:"message"`
	Recommended string   `json:"recommended,omitempty"`
	Options     []string `json:"options,omitempty"`
}

// State is state.json of one conversation.
type State struct {
	Version int     `json:"version"`
	ID      string  `json:"id"`
	Product string  `json:"product"`
	Named   bool    `json:"named"`
	Repo    string  `json:"repo"`
	Root    string  `json:"root"`
	Trunk   string  `json:"trunk"`
	Opener  string  `json:"opener"`
	Source  *Source `json:"source,omitempty"`
	Status  string  `json:"status"`
	// PausedFor says why the conversation is not running; Next is the step a resume runs.
	PausedFor string  `json:"paused_for"`
	Next      string  `json:"next"`
	FirstRun  bool    `json:"first_run"`
	Request   string  `json:"request"`
	Inputs    []Input `json:"inputs"`
	MaxTurns  int     `json:"max_turns"`
	Turns     int     `json:"turns"`
	// Stage is where the agent says the conversation stands.
	Stage string `json:"stage"`
	// Map is the product map, Gaps what is not yet settled; MapSeq and GapSeq number their ids.
	Map    []Bullet `json:"map"`
	MapSeq int      `json:"map_seq"`
	Gaps   []Gap    `json:"gaps"`
	GapSeq int      `json:"gap_seq"`
	// BuilderGaps are the requirements the builders disagreed on.
	BuilderGaps []BuilderGap `json:"builder_gaps"`
	// Errors are the last gate failures and refused calls, given to the next session.
	Errors []GateError `json:"errors"`
	// Problems are what the agent could not solve; RetryTokens is the budget of retries and RetryTokensLeft what
	// is left of it.
	Problems        []Problem `json:"problems"`
	RetryTokens     int       `json:"retry_tokens"`
	RetryTokensLeft int       `json:"retry_tokens_left"`
	// Accepted: the person accepted the confirm of the hand-over in progress, and AcceptedBy is who. Forced: the
	// hand-over is made because no turns are left, not because the person accepted.
	Accepted   bool   `json:"confirm_accepted"`
	AcceptedBy string `json:"accepted_by,omitempty"`
	Forced     bool   `json:"forced,omitempty"`
	// LastAuthor is who said the person's latest words.
	LastAuthor   string         `json:"last_author,omitempty"`
	Pending      *Contact       `json:"pending,omitempty"`
	Handover     *Turn          `json:"handover,omitempty"`
	Gates        *GateResult    `json:"gates,omitempty"`
	Usage        []SessionUsage `json:"usage"`
	Confirmation *Confirmation  `json:"confirmation,omitempty"`
	Archival     *Archival      `json:"archival,omitempty"`
	Sessions     int            `json:"sessions"`
	Config       Config         `json:"config"`
	CreatedAt    string         `json:"created_at"`
	UpdatedAt    string         `json:"updated_at"`
}

// addUsage keeps a session's usage and the model its role ran on.
func (s *State) addUsage(u SessionUsage) {
	s.Usage = append(s.Usage, u)
	if len(u.Models) > 0 && u.Models[0].Model != "" {
		if s.Config.Models == nil {
			s.Config.Models = map[string]string{}
		}
		s.Config.Models[u.Kind] = u.Models[0].Model
	}
}

// Cost is the sum of every session's cost in USD.
func (s *State) Cost() float64 {
	var total float64
	for _, u := range s.Usage {
		total += u.CostUSD
	}
	return total
}

// Turn is one line of transcript.jsonl. Turn 0 is the person's opening request; every other turn is one
// Context creator message (N counts them) and the person's answer to it, with the same N. A message the
// builders sent back before the person saw it is Withheld.
type Turn struct {
	N       int    `json:"n"`
	Speaker string `json:"speaker"`
	Move    string `json:"move,omitempty"`
	Message string `json:"message"`
	// Recommended and Options are what the message offered the person.
	Recommended string   `json:"recommended,omitempty"`
	Options     []string `json:"options,omitempty"`
	Done        bool     `json:"done,omitempty"`
	Withheld    bool     `json:"withheld,omitempty"`
	At          string   `json:"at"`
}

// Speakers in the transcript.
const (
	SpeakerPerson  = "person"
	SpeakerCreator = "creator"
)

// Store is the conversations under <home>/context. A store with Root set holds exactly one conversation, whose
// whole state is that folder (the benchmark's `--state DIR`).
type Store struct{ Home, Root string }

// Dir is the private state folder of a conversation.
func (s Store) Dir(id string) string {
	if s.Root != "" {
		return s.Root
	}
	return filepath.Join(s.Home, "context", id)
}

func (s Store) statePath(id string) string { return filepath.Join(s.Dir(id), "state.json") }

func (s Store) transcriptPath(id string) string { return filepath.Join(s.Dir(id), "transcript.jsonl") }

// Load reads state.json of a conversation.
func (s Store) Load(id string) (*State, error) {
	if err := checkConversationID(id); err != nil {
		return nil, err
	}
	var st State
	if err := store.LoadJSON(s.statePath(id), &st); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("no conversation %s in %s", id, filepath.Dir(s.Dir(id)))
		}
		return nil, fmt.Errorf("conversation %s: %v", id, err)
	}
	if st.Version != Version {
		return nil, fmt.Errorf("conversation %s has state version %d, this t12-cc reads version %d", id, st.Version, Version)
	}
	return &st, nil
}

func checkConversationID(id string) error {
	if id == "" || strings.ContainsAny(id, "/\\") || id == "." || id == ".." || strings.HasPrefix(id, "-") {
		return fmt.Errorf("invalid conversation id %q", id)
	}
	return nil
}

// Save writes state.json.
func (s Store) Save(st *State, now time.Time) error {
	st.UpdatedAt = now.UTC().Format(time.RFC3339)
	if st.Gaps == nil {
		st.Gaps = []Gap{}
	}
	if st.Map == nil {
		st.Map = []Bullet{}
	}
	if st.BuilderGaps == nil {
		st.BuilderGaps = []BuilderGap{}
	}
	if st.Errors == nil {
		st.Errors = []GateError{}
	}
	if st.Problems == nil {
		st.Problems = []Problem{}
	}
	if st.Usage == nil {
		st.Usage = []SessionUsage{}
	}
	if st.Inputs == nil {
		st.Inputs = []Input{}
	}
	return store.SaveJSON(s.statePath(st.ID), st)
}

// List reads every conversation, oldest first; a folder that does not read is reported by name.
func (s Store) List() ([]*State, []error) {
	entries, err := os.ReadDir(filepath.Join(s.Home, "context"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, []error{err}
	}
	var out []*State
	var errs []error
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		st, err := s.Load(e.Name())
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, st)
	}
	slices.SortFunc(out, func(a, b *State) int { return cmp.Compare(a.ID, b.ID) })
	return out, errs
}

// Append adds one line to the transcript.
func (s Store) Append(id string, t Turn) error {
	line, err := json.Marshal(t)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.transcriptPath(id), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Transcript reads the whole transcript.
func (s Store) Transcript(id string) ([]Turn, error) {
	f, err := os.Open(s.transcriptPath(id))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var out []Turn
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var t Turn
		if err := json.Unmarshal(sc.Bytes(), &t); err != nil {
			return nil, fmt.Errorf("transcript of %s: %v", id, err)
		}
		out = append(out, t)
	}
	return out, sc.Err()
}

// errBusy is a conversation that another t12-cc command is working on.
var errBusy = errors.New("another t12-cc command is working on this conversation")

// Lock takes the conversation's lock; the returned function releases it.
func (s Store) Lock(id string) (func(), error) {
	if err := checkConversationID(id); err != nil {
		return nil, err
	}
	dir := s.Dir(id)
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_WRONLY|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no conversation %s in %s", id, filepath.Dir(dir))
	}
	if err != nil {
		return nil, err
	}
	// A child that git or omp forked a moment ago still holds a copy of the descriptor until it execs, so a
	// lock just released may take a few milliseconds to free: wait a little before calling the conversation busy.
	deadline := time.Now().Add(lockWait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, err
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, errBusy
		}
		time.Sleep(10 * time.Millisecond)
	}
	return func() { f.Close() }, nil
}

// lockWait is how long Lock waits for a busy conversation before it gives up.
const lockWait = 2 * time.Second
