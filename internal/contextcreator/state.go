package contextcreator

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Version is the shape of the state document. A change to the shape bumps it; older conversations are then refused.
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

// State is the stored state of one conversation.
type State struct {
	Version int     `json:"version"`
	ID      string  `json:"id"`
	Project string  `json:"project"`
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
	// Map is the project map, Gaps what is not yet settled; MapSeq and GapSeq number their ids.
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

// Turn is one line of the transcript. Turn 0 is the person's opening request; every other turn is one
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

// The conversations live in the database: the state is a document (kind StateKind, key the conversation id), the
// transcript and the event log are log streams, and the converted inputs, the draft and the benchmark's frame are
// files of the scope "context:<id>". Only the scratch folder of a conversation (omp sessions, the working
// directory) is on disk.
const (
	// StateKind is the documents kind of a conversation's state.
	StateKind = "context-creator"
)

func scopeOf(id string) string { return "context:" + id }

func transcriptStream(id string) string { return "context:" + id + ":transcript" }

func eventsStream(id string) string { return "context:" + id + ":events" }

// Store is the conversations of a state home. Home is the state home's scratch folder; a store with Root set
// uses that folder as the scratch of its conversation (the benchmark's `--state DIR`).
type Store struct {
	DB         *db.Client
	Home, Root string
}

func (s Store) home() record.Home { return record.Home{DB: s.DB, Dir: s.Home} }

// Dir is the scratch folder of a conversation: omp sessions and the working directory. Nothing in it is state.
func (s Store) Dir(id string) string {
	if s.Root != "" {
		return s.Root
	}
	return filepath.Join(s.Home, "context", id)
}

// Exists says the conversation has a state.
func (s Store) Exists(id string) (bool, error) {
	_, err := s.DB.GetDoc(context.Background(), StateKind, id)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// Load reads the state of a conversation.
func (s Store) Load(id string) (*State, error) {
	if err := checkConversationID(id); err != nil {
		return nil, err
	}
	doc, err := s.DB.GetDoc(context.Background(), StateKind, id)
	if errors.Is(err, db.ErrNotFound) {
		return nil, fmt.Errorf("no conversation %s", id)
	}
	if err != nil {
		return nil, err
	}
	return decodeState(id, doc.Data)
}

func decodeState(id string, raw []byte) (*State, error) {
	var st State
	if err := store.Decode(raw, &st); err != nil {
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

// Save writes the state. The conversation's lease keeps two commands from saving at once.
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
	_, err := s.DB.PutDoc(context.Background(), StateKind, st.ID, st, db.Any)
	return err
}

// List reads every conversation, oldest first; a state that does not read is reported by name.
func (s Store) List() ([]*State, []error) {
	docs, err := s.DB.ListDocs(context.Background(), StateKind, "")
	if err != nil {
		return nil, []error{err}
	}
	var out []*State
	var errs []error
	for _, d := range docs {
		st, err := decodeState(d.Key, d.Data)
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
	_, err := s.DB.AppendLog(context.Background(), transcriptStream(id), t)
	return err
}

// Transcript reads the whole transcript.
func (s Store) Transcript(id string) ([]Turn, error) {
	lines, err := s.DB.ReadLog(context.Background(), transcriptStream(id), 0, 0)
	if err != nil {
		return nil, err
	}
	var out []Turn
	for _, l := range lines {
		var t Turn
		if err := json.Unmarshal(l.Line, &t); err != nil {
			return nil, fmt.Errorf("transcript of %s: %v", id, err)
		}
		out = append(out, t)
	}
	return out, nil
}

// PutFile keeps data as the conversation's file name (inputs/<name>, draft/<path>, frame/<path>).
func (s Store) PutFile(id, name string, data []byte) error {
	_, err := s.home().WriteFile(scopeOf(id), name, data)
	return err
}

// File reads one of the conversation's files; ok is false when it does not exist.
func (s Store) File(id, name string) (data []byte, ok bool, err error) {
	data, err = s.home().ReadFile(scopeOf(id), name)
	if errors.Is(err, record.ErrNoFile) {
		return nil, false, nil
	}
	return data, err == nil, err
}

// Files reads every file of the conversation under the folder prefix, by path relative to it.
func (s Store) Files(id, prefix string) (map[string]string, error) {
	h := s.home()
	names, err := h.ListFiles(scopeOf(id), prefix)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if len(names) == 0 {
		return out, nil
	}
	data, err := h.ReadFiles(scopeOf(id), names)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		out[strings.TrimPrefix(n, strings.TrimSuffix(prefix, "/")+"/")] = string(data[n])
	}
	return out, nil
}

// ReplaceFiles makes the files under the folder prefix exactly files.
func (s Store) ReplaceFiles(id, prefix string, files map[string]string) error {
	h := s.home()
	if err := h.DeleteFiles(scopeOf(id), prefix); err != nil {
		return err
	}
	for p, text := range files {
		if err := s.PutFile(id, strings.TrimSuffix(prefix, "/")+"/"+p, []byte(text)); err != nil {
			return err
		}
	}
	return nil
}

// errBusy is a conversation that another t12-cc command is working on.
var errBusy = errors.New("another t12-cc command is working on this conversation")

// leaseName is the lease that serializes the commands on a conversation.
func leaseName(id string) string { return "context:" + id }

// Lock takes the conversation's lease; the returned function releases it. A busy conversation is waited for a
// moment (a command that just ended may not have released yet) before it is called busy.
func (s Store) Lock(id string) (func(), error) {
	if err := checkConversationID(id); err != nil {
		return nil, err
	}
	release, err := s.home().HoldLease(leaseName(id), leaseTTL, lockWait)
	if errors.Is(err, record.ErrBusy) {
		return nil, errBusy
	}
	return release, err
}

// lockWait is how long Lock waits for a busy conversation before it gives up.
const lockWait = 2 * time.Second

// leaseTTL is how long a conversation's lease lives without renewal (a command that died frees it by itself).
const leaseTTL = 60 * time.Second
