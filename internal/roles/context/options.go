package rolecontext

import (
	"io/fs"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const Role = "context-creator"

const (
	HarnessAgy    = "agy"
	HarnessOmp    = "omp"
	HarnessClaude = "claude"
)

const (
	DefaultProjectType = "web-blog"
	DefaultTimeout     = 10 * time.Minute
	DefaultModelTurns  = 8
	PromptFile         = "prompts/context-creator-v2.md"
)

type IssueInput struct {
	Ref       string
	URL       string
	Title     string
	State     string
	Author    string
	InputText string
	Snapshot  []byte
}

type AttachedIssue struct {
	Ref       string   `json:"ref"`
	URL       string   `json:"url,omitempty"`
	Title     string   `json:"title,omitempty"`
	State     string   `json:"state,omitempty"`
	Author    string   `json:"author,omitempty"`
	Labels    []string `json:"labels,omitempty"`
	Evidence  string   `json:"evidence,omitempty"`
	AddedTurn int      `json:"added_turn,omitempty"`
	AddedAt   string   `json:"added_at,omitempty"`
}

type Options struct {
	Harness         string
	Cmd             []string
	Model, Thinking string
	Profile         string
	ProjectType     string
	ProjectDir      string
	Repository      string
	DefaultBranch   string
	Source          string
	Issue           *IssueInput
	Issues          []ghissue.Issue
	MaxIssues       int
	Person          string
	Images          []string
	Catalogue       fs.FS
	Files           fs.FS
	MaxCost         *float64
	Timeout         time.Duration
	ModelTurns      int
	RealHome        string
	BunBin          string
	Environ         []string
	DirectSession   bool
	Session         func(omprpc.Spec) omprpc.Outcome
	// Progress receives a line for each notable step of a turn's session (see omprpc.Spec.Progress); nil is silent.
	Progress func(string)
	Now      func() time.Time
}

type QuestionOption struct {
	Label       string   `json:"label"`
	Value       string   `json:"value,omitempty"`
	Description string   `json:"description,omitempty"`
	Recommended bool     `json:"recommended,omitempty"`
	Colors      []string `json:"colors,omitempty"`
}

type Question struct {
	ID          string           `json:"id,omitempty"`
	MustHave    string           `json:"must_have"`
	Text        string           `json:"text"`
	Why         string           `json:"why,omitempty"`
	Recommended string           `json:"recommended,omitempty"`
	Kind        string           `json:"kind,omitempty"`
	Options     []QuestionOption `json:"options,omitempty"`
	AllowCustom *bool            `json:"allow_custom,omitempty"`
}

type Result struct {
	Request   string
	Turn      int
	Message   string
	Questions []Question
	Missing   []string
	Refused   []string
	Ready     bool
	Waiting   string
	ChangeID  string
	// Plain and SRS are the draft's plain-words view and requirements document; both are also stored as files of
	// the request under DraftPrefix.
	Plain     string
	SRS       string
	Decisions []string
	Report    record.Ref
}

type ConfirmResult struct {
	Request          string
	ChangeID         string
	Commit           string
	Decision         string
	CatalogueVersion int
	Files            []string
	Already          bool
}

type GateStatus struct {
	Open        bool
	Missing     []string
	Problems    []string
	Reason      string
	ProjectType string
}

func (o Options) person() string {
	p := strings.TrimSpace(o.Person)
	switch {
	case p == "":
		return "person"
	case strings.HasPrefix(p, "factory:"), p == "observer":
		return p
	}
	return "person:" + p
}
