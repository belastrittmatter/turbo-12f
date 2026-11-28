package contextcreator

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/schema"
)

// LogEvent is one line of events.jsonl: what happened to the conversation, in order. A person's reply carries
// its channel and author; a gate result its gate and whether it passed; a rate limit and a retry say what ran.
type LogEvent struct {
	At         string `json:"at"`
	Type       string `json:"type"`
	Channel    string `json:"channel,omitempty"`
	Author     string `json:"author,omitempty"`
	Text       string `json:"text,omitempty"`
	Option     int    `json:"option,omitempty"`
	Gate       string `json:"gate,omitempty"`
	Passed     *bool  `json:"passed,omitempty"`
	Detail     string `json:"detail,omitempty"`
	TokensLeft *int   `json:"retry_tokens_left,omitempty"`
}

// Kinds of LogEvent besides the Event kinds.
const (
	LogGateResult = "gate_result"
	LogRateLimit  = "rate_limit"
	LogRetry      = "retry"
	LogProblem    = "problem"
	LogReady      = "ready"
)

// eventSchema is what an Event must look like: a known type and channel, and a non-negative option.
var eventSchema = schema.Object(map[string]any{
	"type":    schema.Enum(EventStart, EventPersonReply, EventResume),
	"channel": schema.Enum(Channels...),
	"author":  schema.String(),
	"text":    schema.String(),
	"option":  schema.Int(0),
}, "type", "channel")

func validateEvent(ev Event) error {
	data, err := json.Marshal(map[string]any{"type": ev.Type, "channel": ev.Channel, "author": ev.Author, "text": ev.Text, "option": ev.Option})
	if err != nil {
		return err
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if vs := schema.Validate(eventSchema, v); len(vs) > 0 {
		return fmt.Errorf("the event is refused:\n%s", schema.Message(vs))
	}
	if ev.Type == EventPersonReply && ev.Author == "" {
		return fmt.Errorf("the event is refused: a person's reply names its author")
	}
	return nil
}

func (e *Engine) logEvent(st *State, ev LogEvent, at time.Time) error {
	ev.At = at.UTC().Format(time.RFC3339)
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(e.store.Dir(st.ID), "events.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Events reads the events of a conversation, in order.
func (s Store) Events(id string) ([]LogEvent, error) {
	data, err := os.ReadFile(filepath.Join(s.Dir(id), "events.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []LogEvent
	for line := range strings.SplitSeq(string(data), "\n") {
		if line == "" {
			continue
		}
		var ev LogEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, fmt.Errorf("events of %s: %v", id, err)
		}
		out = append(out, ev)
	}
	return out, nil
}
