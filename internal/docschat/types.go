package docschat

import "time"

const (
	DefaultModel             = "gemini-4-hydrogen"
	DefaultThinking          = "medium"
	MaxBodyBytes             = 32 << 10
	MaxQuestionRunes         = 2000
	MaxHistoryTurns          = 6
	MaxTurnRunes             = 1000
	DefaultMaxContextBytes   = 70_000
	DefaultTimeout           = 90 * time.Second
	DefaultKeepaliveInterval = 15 * time.Second
)

type Status string

const (
	StatusAnswered   Status = "answered"
	StatusOutOfScope Status = "out_of_scope"
	StatusNotInDocs  Status = "not_in_docs"
)

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

type Stage string

const (
	StageSearching Stage = "searching"
	StageThinking  Stage = "thinking"
	StageVerifying Stage = "verifying"
)

type Turn struct {
	Role    Role   `json:"role"`
	Content string `json:"content"`
}

type Request struct {
	Question    string `json:"question"`
	CurrentPage string `json:"currentPage,omitempty"`
	History     []Turn `json:"history,omitempty"`
}

type Citation struct {
	URL     string `json:"url"`
	Heading string `json:"heading"`
	Quote   string `json:"quote"`
}

type Reply struct {
	Status     Status     `json:"status"`
	Answer     string     `json:"answer"`
	Citations  []Citation `json:"citations"`
	Model      string     `json:"model"`
	Thinking   string     `json:"thinking"`
	DurationMs int64      `json:"durationMs"`
}

type StatusInfo struct {
	Enabled  bool   `json:"enabled"`
	Model    string `json:"model"`
	Thinking string `json:"thinking"`
	Pages    int    `json:"pages"`
	Provider string `json:"provider"`
}
