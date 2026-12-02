package omprpc

import (
	"bytes"
	"io"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const (
	StatusAccepted    = "accepted"
	StatusRejected    = "rejected"
	StatusTurnCap     = "turn-cap"
	StatusCostCap     = "cost-cap"
	StatusTimeout     = "timeout"
	StatusNoCall      = "no-call"
	StatusError       = "error"
	StatusRateLimited = "rate-limited"
)

const (
	DefaultMaxRejections = 3
	DefaultNudge         = "Finish by calling exactly one of your tools."
	MaxTranscriptBytes   = 8 << 20
)

type Call struct {
	Tool    string         `json:"tool"`
	Args    map[string]any `json:"args"`
	OK      bool           `json:"ok"`
	Message string         `json:"message"`
}

type ModelUsage struct {
	Model                                           string
	Input, Output, CacheRead, CacheWrite, Reasoning int
	CostUSD                                         float64
}

type Outcome struct {
	Status       string
	Detail       string
	Turns        int
	Calls        []Call
	SystemPrompt []any
	Tools        []string
	Usage        []ModelUsage
	ToolCalls    []ToolCall
}

type ToolCall struct {
	Name     string
	Failed   bool
	Started  time.Time
	Duration time.Duration
}

type OnCall func(name string, arguments map[string]any) (ok bool, message string, final bool)

type Proc interface {
	Stdin() io.WriteCloser
	Stdout() io.Reader
	Stderr() io.Reader
	Wait() int
	Kill()
}

type Starter interface {
	Start(argv []string, dir string, env []string) (Proc, error)
}

type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

type Image struct {
	Name     string
	MIMEType string
	Data     []byte
}

type Spec struct {
	Argv           []string
	Dir            string
	Env            []string
	SystemPrompt   string
	Prompt         string
	Images         []Image
	HostTools      []map[string]any
	OnCall         OnCall
	MaxTurns       int
	Timeout        time.Duration
	MaxCost        *float64
	MaxTokens      int
	Transcript     string
	MaxRejections  int
	Nudge          string
	Starter        Starter
	Clock          Clock
	Label          string
	Progress       func(string)
	StartupTimeout time.Duration
}

type Options struct {
	Profile       string
	Model         string
	Thinking      string
	SystemPrompt  string
	SessionDir    string
	MaxTime       string
	Tools         []string
	Extensions    []string
	Overlay       string
	SkillsEnabled bool
}

// SessionOf is the record.Session (the session event detail) of a harness session that ran from started to ended. model is the
// model the role asked for; "" takes the first model the session billed. A cost of 0, and any cost of agy, is
// unknown (nil).
func SessionOf(id, harness, model string, started, ended time.Time, out Outcome) record.Session {
	s := record.Session{ID: id, Harness: harness, Model: model, Started: record.Unix(started), Ended: record.Unix(ended), Status: out.Status, Turns: out.Turns}
	for _, u := range out.Usage {
		if s.Model == "" {
			s.Model = u.Model
		}
		su := record.SessionUsage{Model: u.Model, Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite, Reasoning: u.Reasoning}
		if harness != "agy" && u.CostUSD != 0 {
			cost := u.CostUSD
			su.CostUSD = &cost
		}
		s.Usage = append(s.Usage, su)
	}
	if out.ToolCalls != nil {
		s.Tools = make([]record.SessionTool, 0, len(out.ToolCalls))
		for _, c := range out.ToolCalls {
			s.Tools = append(s.Tools, record.SessionTool{Name: c.Name, Failed: c.Failed, At: record.Unix(c.Started), MS: c.Duration.Milliseconds()})
		}
	}
	return s
}

func ToolNames(tools []map[string]any) []string {
	names := make([]string, 0, len(tools))
	for _, t := range tools {
		if name, ok := t["name"].(string); ok && name != "" {
			names = append(names, name)
		}
	}
	return names
}

func TrimTranscript(raw []byte, limit int) []byte {
	if limit <= 0 || len(raw) <= limit {
		return raw
	}
	cut := len(raw) - limit
	tail := raw[cut:]
	if raw[cut-1] != '\n' {
		if nl := bytes.IndexByte(tail, '\n'); nl >= 0 {
			tail = tail[nl+1:]
		} else {
			tail = nil
		}
	}
	header := []byte(`{"dir":"meta","note":"transcript cut to its last 8 MiB"}` + "\n")
	out := make([]byte, 0, len(header)+len(tail))
	out = append(out, header...)
	out = append(out, tail...)
	return out
}
