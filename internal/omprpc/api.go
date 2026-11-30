// Package omprpc drives one `omp --mode rpc` worker session over JSONL on stdin/stdout.
//
// The factory owns the prompt and the tools (the 12 factors): the worker's final answer is a
// host tool call whose arguments OnCall checks; text alone is never an answer. Every frame in
// both directions goes to a transcript. This driver, not the model, counts turns, rejections,
// spend and wall time, sends `abort` and ends the session as soon as one call is accepted. A call
// OnCall refuses is answered with isError, so the model sees why and retries in the same
// session. When the provider refuses for load (429, 529, overloaded) the session ends as
// "rate-limited" so the caller can run it again later; nothing was judged.
package omprpc

import (
	"bytes"
	"io"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// Session end states (Outcome.Status).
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
	// DefaultMaxRejections is how many refused calls a session forgives.
	DefaultMaxRejections = 3
	// DefaultNudge is the one follow-up prompt a silent turn gets.
	DefaultNudge       = "Finish by calling exactly one of your tools."
	MaxTranscriptBytes = 8 << 20
)

// Call is one host tool call and how it was answered. It encodes as
// {"tool", "args", "ok", "message"}.
type Call struct {
	Tool    string         `json:"tool"`
	Args    map[string]any `json:"args"`
	OK      bool           `json:"ok"`
	Message string         `json:"message"`
}

// ModelUsage is what one model billed in a session, summed over its calls. The token classes
// do not overlap: Input is the non-cached input, CacheRead and CacheWrite are separate, and
// Reasoning is part of Output. CostUSD is the cost omp computed for those calls, 0 when it
// reported none.
type ModelUsage struct {
	Model                                           string
	Input, Output, CacheRead, CacheWrite, Reasoning int
	CostUSD                                         float64
}

// Outcome is how a worker session ended. A rate-limited session is worth running again later and
// no work of the model was judged. SystemPrompt and Tools are what omp reported from `get_state`
// (nil if it did not). Usage is each model the session billed, in the order of its first call,
// from the message and cache-refresh frames omp sent; nil when it sent none.
type Outcome struct {
	Status       string
	Detail       string
	Turns        int
	Calls        []Call
	SystemPrompt []any
	Tools        []string
	Usage        []ModelUsage
	// ToolCalls is every tool the model ran in the session (built-in and host tools), in start order;
	// nil when the harness client does not read them from its stream.
	ToolCalls []ToolCall
}

// ToolCall is one tool the model ran, as the harness streamed it. Duration is 0 when the call never ended.
type ToolCall struct {
	Name     string
	Failed   bool
	Started  time.Time
	Duration time.Duration
}

// OnCall judges one host tool call. message is shown to the model; ok false answers the call
// with isError; an ok final call ends the session as accepted; a refused final call (nothing the
// model can fix) ends it as rejected at once.
type OnCall func(name string, arguments map[string]any) (ok bool, message string, final bool)

// Proc is a started omp process.
type Proc interface {
	// Stdin is the pipe the driver writes JSONL frames to; closing it tells omp no more come.
	Stdin() io.WriteCloser
	// Stdout and Stderr are read to the end by the driver.
	Stdout() io.Reader
	Stderr() io.Reader
	// Wait blocks until the process has exited and returns its exit code.
	Wait() int
	// Kill kills the process and everything it started.
	Kill()
}

// Starter starts omp. The real one runs a process in its own process group.
type Starter interface {
	Start(argv []string, dir string, env []string) (Proc, error)
}

// Clock is the driver's time. A test passes a clock it advances by hand.
type Clock interface {
	Now() time.Time
	// After sends once, d from now.
	After(d time.Duration) <-chan time.Time
}

type Image struct {
	Name     string
	MIMEType string
	Data     []byte
}

// Spec is one worker session.
type Spec struct {
	Argv []string
	// Dir and Env are the process's working directory and environment ("K=V").
	Dir string
	Env []string
	// SystemPrompt is used by direct HTTP LLM sessions when no harness subprocess runs.
	SystemPrompt string
	// Prompt is the first user message.
	Prompt string
	Images []Image
	// HostTools are the tool definitions to mount; the driver sets loadMode "essential" on each.
	HostTools []map[string]any
	OnCall    OnCall
	MaxTurns  int
	// Timeout is the wall clock of the whole session.
	Timeout time.Duration
	// MaxCost caps the session's spend in USD; nil means no cap. The driver sums the cost omp
	// reports for each assistant message and each cache-warming refresh, and aborts the session
	// as StatusCostCap once the sum is over the cap.
	MaxCost *float64
	// MaxTokens caps cumulative session tokens; when 0 and MaxCost is set, drivers without native
	// USD billing derive a fallback token limit proportional to MaxCost.
	MaxTokens int
	// Transcript is appended to, one {"dir": "in"|"out", "frame": ...} line per frame.
	Transcript string
	// MaxRejections is used as given; DefaultMaxRejections is the usual value.
	MaxRejections int
	// Nudge is the follow-up prompt; "" means DefaultNudge.
	Nudge string
	// Starter and Clock default to the real process starter and the wall clock.
	Starter Starter
	Clock   Clock
	// Label names the harness and how it signs in ("agy (Gemini API key)"); "" means the harness name. Progress
	// lines and error details use it.
	Label string
	// Progress receives one human-readable line per notable event of the session, from its start: the process
	// starting, its first output, each step, each failed model request. nil falls back to stdout when
	// T12_UI_PROGRESS=1 (a t12 run the cloud worker captures) and to nothing otherwise.
	Progress func(string)
	// StartupTimeout is how long the process may print nothing at all after it started before the session fails
	// as stuck (a sign-in or other prompt, a network that does not answer). 0 disables the check.
	StartupTimeout time.Duration
}

// Options are the optional flags of the omp command line; "" means not set.
type Options struct {
	Profile      string
	Model        string
	Thinking     string
	SystemPrompt string
	SessionDir   string
	MaxTime      string
	// Tools restricts the built-in tools; empty means --no-tools (host tools are added either way).
	Tools []string
	// Extensions are loaded with -e.
	Extensions []string
	// Overlay is the one --config file of the session (see Overlay); a session always has it.
	Overlay string
	// SkillsEnabled drops --no-skills. A session that mounts skills must also write them into
	// the Overlay.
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
