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

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/ccstate"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const Version = 3

const (
	StatusDrafting  = "drafting"
	StatusReady     = "ready"
	StatusConfirmed = "confirmed"
	StatusArchived  = "archived"
)

const (
	KindTurn       = "turn"
	KindBuilder    = "builder"
	KindComparison = "comparison"
	KindSpec       = "spec-writer"
)

type Input struct {
	Name   string `json:"name"`
	Stored string `json:"stored"`
	Source string `json:"source"`
	Chars  int    `json:"chars"`
	Binary bool   `json:"binary,omitempty"`
	Bytes  int    `json:"bytes,omitempty"`
}

type ModelCost struct {
	Model      string  `json:"model"`
	Input      int     `json:"input"`
	Output     int     `json:"output"`
	CacheRead  int     `json:"cache_read"`
	CacheWrite int     `json:"cache_write"`
	Reasoning  int     `json:"reasoning"`
	CostUSD    float64 `json:"cost_usd"`
}

type SessionUsage struct {
	Kind    string      `json:"kind"`
	Turn    int         `json:"turn"`
	Status  string      `json:"status"`
	Detail  string      `json:"detail,omitempty"`
	Models  []ModelCost `json:"models"`
	CostUSD float64     `json:"cost_usd"`
	At      string      `json:"at"`
	Prompt  PromptInfo  `json:"prompt"`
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

type BuilderGap struct {
	Requirement string `json:"requirement"`
	Spec        string `json:"spec"`
	Name        string `json:"name"`
	Reason      string `json:"reason"`
}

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

type Confirmation struct {
	Branch string   `json:"branch"`
	Commit string   `json:"commit"`
	Base   string   `json:"base"`
	Queue  string   `json:"queue,omitempty"`
	Tasks  []string `json:"tasks,omitempty"`
	Done   bool     `json:"done"`
	At     string   `json:"at"`
}

type Archival struct {
	Branch string `json:"branch"`
	Commit string `json:"commit"`
	Path   string `json:"path"`
	At     string `json:"at"`
}

type Source struct {
	Kind        string  `json:"kind"`
	Repo        string  `json:"repo,omitempty"`
	Issue       int     `json:"issue,omitempty"`
	LastComment int64   `json:"last_comment,omitempty"`
	Own         []int64 `json:"own_comments,omitempty"`
	PostedTurn  int     `json:"posted_turn,omitempty"`
}

const (
	SourceGitHub = "github"
)

type Contact struct {
	Move        string   `json:"move"`
	Turn        int      `json:"turn"`
	Message     string   `json:"message"`
	Recommended string   `json:"recommended,omitempty"`
	Options     []string `json:"options,omitempty"`
}

type State struct {
	Version         int            `json:"version"`
	ID              string         `json:"id"`
	Project         string         `json:"project"`
	Named           bool           `json:"named"`
	Repo            string         `json:"repo"`
	Root            string         `json:"root"`
	Trunk           string         `json:"trunk"`
	Opener          string         `json:"opener"`
	Source          *Source        `json:"source,omitempty"`
	Status          string         `json:"status"`
	PausedFor       string         `json:"paused_for"`
	Next            string         `json:"next"`
	FirstRun        bool           `json:"first_run"`
	Request         string         `json:"request"`
	Inputs          []Input        `json:"inputs"`
	MaxTurns        int            `json:"max_turns"`
	Turns           int            `json:"turns"`
	Stage           string         `json:"stage"`
	Map             []Bullet       `json:"map"`
	MapSeq          int            `json:"map_seq"`
	Gaps            []Gap          `json:"gaps"`
	GapSeq          int            `json:"gap_seq"`
	BuilderGaps     []BuilderGap   `json:"builder_gaps"`
	Errors          []GateError    `json:"errors"`
	Problems        []Problem      `json:"problems"`
	RetryTokens     int            `json:"retry_tokens"`
	RetryTokensLeft int            `json:"retry_tokens_left"`
	Accepted        bool           `json:"confirm_accepted"`
	AcceptedBy      string         `json:"accepted_by,omitempty"`
	Forced          bool           `json:"forced,omitempty"`
	LastAuthor      string         `json:"last_author,omitempty"`
	Pending         *Contact       `json:"pending,omitempty"`
	Handover        *Turn          `json:"handover,omitempty"`
	Gates           *GateResult    `json:"gates,omitempty"`
	Usage           []SessionUsage `json:"usage"`
	Confirmation    *Confirmation  `json:"confirmation,omitempty"`
	Archival        *Archival      `json:"archival,omitempty"`
	Sessions        int            `json:"sessions"`
	Config          Config         `json:"config"`
	CreatedAt       string         `json:"created_at"`
	UpdatedAt       string         `json:"updated_at"`
}

func (s *State) addUsage(u SessionUsage) {
	s.Usage = append(s.Usage, u)
	if len(u.Models) > 0 && u.Models[0].Model != "" {
		if s.Config.Models == nil {
			s.Config.Models = map[string]string{}
		}
		s.Config.Models[u.Kind] = u.Models[0].Model
	}
}

func (s *State) Cost() float64 {
	var total float64
	for _, u := range s.Usage {
		total += u.CostUSD
	}
	return total
}

type Turn struct {
	N           int      `json:"n"`
	Speaker     string   `json:"speaker"`
	Move        string   `json:"move,omitempty"`
	Message     string   `json:"message"`
	Recommended string   `json:"recommended,omitempty"`
	Options     []string `json:"options,omitempty"`
	Done        bool     `json:"done,omitempty"`
	Withheld    bool     `json:"withheld,omitempty"`
	At          string   `json:"at"`
}

const (
	SpeakerPerson  = "person"
	SpeakerCreator = "creator"
)

type Store struct {
	DB   *db.Client
	Home string
}

func (s Store) home() record.Home { return record.Home{DB: s.DB, Dir: s.Home} }

func (s Store) Dir(id string) string {
	return filepath.Join(s.Home, "context", id)
}

func (s Store) Exists(id string) (bool, error) {
	_, err := s.DB.GetDoc(context.Background(), ccstate.StateKind, id)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (s Store) Load(id string) (*State, error) {
	if err := ccstate.CheckID(id); err != nil {
		return nil, err
	}
	doc, err := s.DB.GetDoc(context.Background(), ccstate.StateKind, id)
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
	_, err := s.DB.PutDoc(context.Background(), ccstate.StateKind, st.ID, st, db.Any)
	return err
}

func (s Store) List() ([]*State, []error) {
	docs, err := s.DB.ListDocs(context.Background(), ccstate.StateKind, "")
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

func (s Store) Append(id string, t Turn) error {
	_, err := s.DB.AppendLog(context.Background(), ccstate.TranscriptStream(id), t)
	return err
}

func (s Store) Transcript(id string) ([]Turn, error) {
	lines, err := s.DB.ReadLog(context.Background(), ccstate.TranscriptStream(id), 0, 0)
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

func (s Store) PutFile(id, name string, data []byte) error {
	_, err := s.home().WriteFile(ccstate.Scope(id), name, data)
	return err
}

func (s Store) File(id, name string) (data []byte, ok bool, err error) {
	data, err = s.home().ReadFile(ccstate.Scope(id), name)
	if errors.Is(err, record.ErrNoFile) {
		return nil, false, nil
	}
	return data, err == nil, err
}

func (s Store) Files(id, prefix string) (map[string]string, error) {
	h := s.home()
	names, err := h.ListFiles(ccstate.Scope(id), prefix)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if len(names) == 0 {
		return out, nil
	}
	data, err := h.ReadFiles(ccstate.Scope(id), names)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		out[strings.TrimPrefix(n, strings.TrimSuffix(prefix, "/")+"/")] = string(data[n])
	}
	return out, nil
}

func (s Store) ReplaceFiles(id, prefix string, files map[string]string) error {
	h := s.home()
	if err := h.DeleteFiles(ccstate.Scope(id), prefix); err != nil {
		return err
	}
	for p, text := range files {
		if err := s.PutFile(id, strings.TrimSuffix(prefix, "/")+"/"+p, []byte(text)); err != nil {
			return err
		}
	}
	return nil
}

var errBusy = errors.New("another t12-cc command is working on this conversation")

func leaseName(id string) string { return "context:" + id }

func (s Store) Lock(id string) (func(), error) {
	if err := ccstate.CheckID(id); err != nil {
		return nil, err
	}
	release, err := s.home().HoldLease(leaseName(id), leaseTTL, lockWait)
	if errors.Is(err, record.ErrBusy) {
		return nil, errBusy
	}
	return release, err
}

const lockWait = 2 * time.Second

const leaseTTL = 60 * time.Second
