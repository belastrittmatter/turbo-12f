package rolecontext

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	// StateKind is the documents kind of a conversation's state; the key is the request id.
	StateKind = "context-state"
	// DraftPrefix is where the draft's files (plain.md, srs.md, specs/...) are stored, as files of the request.
	DraftPrefix = "context/draft"
	factoryBy   = "factory:" + Role
)

type ImageAttachment struct {
	Name     string     `json:"name"`
	MIMEType string     `json:"mime_type"`
	Ref      record.Ref `json:"ref"`
}

type message struct {
	From   string            `json:"from"`
	Text   string            `json:"text"`
	Turn   int               `json:"turn"`
	Images []ImageAttachment `json:"images,omitempty"`
	// Questions is the batch a factory message asked, kept with it so the history shows each question with its options.
	Questions []Question `json:"questions,omitempty"`
}

type state struct {
	// rev is the document revision this state was read at (0: not stored yet); a save is refused if the
	// stored document moved on.
	rev int64

	Version          int             `json:"version"`
	ProjectType      string          `json:"project_type"`
	TypeGiven        bool            `json:"type_given,omitempty"`
	CatalogueVersion int             `json:"catalogue_version"`
	CatalogueSHA256  string          `json:"catalogue_sha256,omitempty"`
	Turns            int             `json:"turns"`
	Pending          bool            `json:"pending"`
	ChangeID         string          `json:"change_id,omitempty"`
	MustHaves        spec.MustHaves  `json:"must_haves"`
	Used             []string        `json:"used,omitempty"`
	Refused          []string        `json:"refused,omitempty"`
	Questions        []Question      `json:"questions,omitempty"`
	Messages         []message       `json:"messages"`
	Draft            *spec.Change    `json:"draft,omitempty"`
	MockUI           *MockUISpec     `json:"mock_ui,omitempty"`
	MockRev          int             `json:"mock_rev,omitempty"`
	Confirmed        *confirmation   `json:"confirmed,omitempty"`
	Project          *projectContext `json:"project,omitempty"`
	Issues           []AttachedIssue `json:"issues,omitempty"`
	MaxIssues        int             `json:"max_issues,omitempty"`
}

type confirmation struct {
	Acceptor         string `json:"acceptor"`
	Commit           string `json:"commit"`
	Decision         string `json:"decision"`
	CatalogueVersion int    `json:"catalogue_version"`
	ChangeID         string `json:"change_id"`
}

// stateDocs holds the last state document read of each conversation, so that a read asks the database for the
// document's revision (a few bytes) and fetches the document (59 KB on a long conversation) only when it changed.
// The conversation's pages read it several times each and are polled.
type stateDocs struct {
	mu sync.Mutex
	m  map[string]db.Doc
}

const stateDocsMax = 64

// readState is GetDoc of the conversation's state, served from memory while the stored revision and write time are
// the ones held. A document that was deleted and written again has another write time, whatever its revision.
func readState(home record.Home, req string) (db.Doc, error) {
	memo := home.DB.Memo("context.state", func() any { return &stateDocs{m: map[string]db.Doc{}} }).(*stateDocs)
	row, err := home.DB.QueryRow(context.Background(), `SELECT rev, updated_at FROM documents WHERE kind = $1 AND key = $2`, StateKind, req)
	if err != nil {
		return db.Doc{}, err
	}
	var rev int64
	var at time.Time
	if err := row.Scan(&rev, &at); err != nil {
		return db.Doc{}, err
	}
	memo.mu.Lock()
	held, ok := memo.m[req]
	memo.mu.Unlock()
	if ok && held.Rev == rev && held.UpdatedAt.Equal(at) {
		return held, nil
	}
	doc, err := home.DB.GetDoc(context.Background(), StateKind, req)
	if err != nil {
		return db.Doc{}, err
	}
	memo.mu.Lock()
	if len(memo.m) >= stateDocsMax {
		clear(memo.m)
	}
	memo.m[req] = doc
	memo.mu.Unlock()
	return doc, nil
}

func loadState(home record.Home, req string) (*state, error) {
	doc, err := readState(home, req)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var st state
	if err := store.Decode(doc.Data, &st); err != nil {
		return nil, fmt.Errorf("request %s: the conversation state is unreadable: %v", req, err)
	}
	st.rev = doc.Rev
	return &st, nil
}

// saveState stores the state if no one saved it since it was read. The request's context and ask leases keep
// two commands from working on one conversation, so a refusal means a command ran without them.
func saveState(home record.Home, req string, st *state) error {
	doc, err := home.DB.PutDoc(context.Background(), StateKind, req, st, st.rev)
	if errors.Is(err, db.ErrRevMismatch) {
		return fmt.Errorf("request %s: its conversation changed while this command worked; run the command again", req)
	}
	if err != nil {
		return err
	}
	st.rev = doc.Rev
	if st.Project != nil {
		return home.SetProject(req, st.Project.Name)
	}
	return nil
}

func locked(home record.Home, req string, fn func() (Result, error)) (Result, error) {
	var res Result
	err := home.LockRequest(record.LockContext, req, func() error {
		return home.LockRequest(record.LockAsk, req, func() error {
			var err error
			res, err = fn()
			return err
		})
	})
	return res, err
}

func resultOf(home record.Home, req string, st *state, message string, report record.Ref) Result {
	r := Result{
		Request: req, Turn: st.Turns, Message: message, Questions: st.Questions, Missing: st.MustHaves.Missing(),
		Refused: st.Refused, ChangeID: st.ChangeID, Report: report,
	}
	if st.Draft != nil {
		r.Plain, r.SRS = draftText(*st.Draft, "plain.md"), draftText(*st.Draft, "srs.md")
	}
	g := gateOf(st)
	r.Ready, r.Waiting = !g.Open, g.Reason
	for _, id := range st.Used {
		r.Decisions = append(r.Decisions, decisionID(id))
	}
	return r
}

func Gate(home record.Home, req string) (GateStatus, error) {
	st, err := loadState(home, req)
	if err != nil {
		return GateStatus{}, err
	}
	if st == nil {
		return GateStatus{}, fmt.Errorf("request %s has no conversation", req)
	}
	return gateOf(st), nil
}

func gateOf(st *state) GateStatus {
	g := GateStatus{Missing: st.MustHaves.Missing(), ProjectType: st.ProjectType}
	if st.Draft == nil {
		g.Open, g.Reason = true, "there is no draft yet"
		return g
	}
	for _, p := range spec.Lint(*st.Draft) {
		g.Problems = append(g.Problems, p.String())
	}
	switch {
	case len(g.Missing) > 0:
		names := make([]string, len(g.Missing))
		for i, k := range g.Missing {
			names[i] = strings.ToLower(spec.MustHaveLabels[k])
		}
		g.Open, g.Reason = true, "still needed from the person: "+strings.Join(names, ", ")
	case len(openPoints(st.Questions)) > 0:
		g.Open, g.Reason = true, "still open with the person: "+openPoints(st.Questions)[0].Text
	case len(g.Problems) > 0:
		g.Open, g.Reason = true, "the draft breaks the spec contract: "+g.Problems[0]
	}
	return g
}

type Message struct {
	From, Text string
	Turn       int
	Images     []ImageAttachment
	// Questions is the batch a factory message asked. Answers is, for a person message, the answer to each of
	// those questions when the message is a batch answer; both are also derived for messages written before they
	// were recorded.
	Questions []Question
	Answers   []GivenAnswer
}

type Conversation struct {
	Messages       []Message
	Pending        bool
	Gate           GateStatus
	CanDecide      bool
	HasSuggestions bool
	Confirmed      string
	// Plain is the draft's plain-words view (plain.md); empty while there is no draft.
	Plain               string
	Project, ProjectDir string
	Repository          string
	DefaultBranch       string
	StagingBranch       string
	Issues              []AttachedIssue
	MaxIssues           int
	ProjectType         string
	ChangeID            string
	MustHaves           spec.MustHaves
	Questions           []Question
	Draft               *spec.Change
	MockUI              *MockUISpec
	MockRev             int
}

func conversationActions(st *state) (canDecide, hasSuggestions bool) {
	if len(st.Questions) == 0 {
		return false, false
	}
	cat, err := loadCatalogue(Options{ProjectType: st.ProjectType})
	for _, q := range st.Questions {
		if q.MustHave != OpenPoint && st.MustHaves.Get(q.MustHave).Given() {
			continue
		}
		delegable := q.MustHave == OpenPoint
		if !delegable {
			if err == nil {
				delegable = cat.suggested(q.MustHave)
			} else {
				delegable = slices.Contains(project.SuggestedMustHaveIDs, catalogueMustHaveID(q.MustHave))
			}
		}
		if delegable {
			canDecide = true
		}
		if strings.TrimSpace(q.Recommended) != "" {
			hasSuggestions = true
		}
	}
	return canDecide, hasSuggestions
}

func View(home record.Home, req string) (Conversation, error) {
	st, err := loadState(home, req)
	if err != nil || st == nil {
		return Conversation{}, err
	}
	c := Conversation{
		Pending:     st.Pending,
		Gate:        gateOf(st),
		ProjectType: st.ProjectType,
		ChangeID:    st.ChangeID,
		MustHaves:   st.MustHaves,
		Questions:   slices.Clone(st.Questions),
		Draft:       st.Draft,
		MockUI:      st.MockUI,
		MockRev:     st.MockRev,
	}
	c.CanDecide, c.HasSuggestions = conversationActions(st)
	c.Messages = historyOf(st.Messages)
	if st.Confirmed != nil {
		c.Confirmed = st.Confirmed.Acceptor
	}
	if st.Draft != nil {
		c.Plain = draftText(*st.Draft, "plain.md")
	}
	c.Issues = slices.Clone(st.Issues)
	c.MaxIssues = st.MaxIssues
	if st.Project != nil {
		c.Project, c.ProjectDir = st.Project.Name, st.Project.Dir
		c.Repository = st.Project.Repository
		c.DefaultBranch = st.Project.DefaultBranch
		c.StagingBranch = st.Project.StagingBranch
		if liveCap := resolveMaxIssues(0, st.Project.Dir); liveCap > 0 {
			c.MaxIssues = liveCap
		}
	}
	if c.MaxIssues <= 0 {
		c.MaxIssues = ghissue.MaxIssues(0)
	}
	return c, nil
}

type StateSummary struct {
	DraftTitle    string
	ChangeID      string
	Project       string
	ProjectDir    string
	Repository    string
	DefaultBranch string
	Issues        []AttachedIssue
}

func HomeSummary(home record.Home, req string) (StateSummary, error) {
	doc, err := readState(home, req)
	if errors.Is(err, db.ErrNotFound) {
		return StateSummary{}, nil
	}
	if err != nil {
		return StateSummary{}, err
	}
	var raw struct {
		ChangeID string `json:"change_id"`
		Draft    *struct {
			Title string `json:"title"`
		} `json:"draft"`
		Project *struct {
			Name          string `json:"name"`
			Dir           string `json:"dir"`
			Repository    string `json:"repository"`
			DefaultBranch string `json:"default_branch"`
		} `json:"project"`
		Issues []AttachedIssue `json:"issues"`
	}
	if err := store.Decode(doc.Data, &raw); err != nil {
		return StateSummary{}, fmt.Errorf("request %s: the conversation state is unreadable: %v", req, err)
	}
	out := StateSummary{ChangeID: raw.ChangeID}
	if raw.Draft != nil {
		out.DraftTitle = raw.Draft.Title
	}
	if raw.Project != nil {
		out.Project = raw.Project.Name
		out.ProjectDir = raw.Project.Dir
		out.Repository = raw.Project.Repository
		out.DefaultBranch = raw.Project.DefaultBranch
	}
	out.Issues = raw.Issues
	return out, nil
}

func DraftTitle(home record.Home, req string) (string, error) {
	s, err := HomeSummary(home, req)
	return s.DraftTitle, err
}

// draftText is the text of one of the draft's files, "" when the draft has no such file.
func draftText(c spec.Change, name string) string {
	for _, f := range spec.Files(c) {
		if f.Path == name {
			return f.Content
		}
	}
	return ""
}
