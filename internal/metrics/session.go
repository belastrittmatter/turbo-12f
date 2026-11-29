package metrics

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// SessionSpanID is the stable key of the span of a session event: the conversation plus the session id the
// event carries (unique within the conversation).
func SessionSpanID(conversation, session string) string { return "s:" + conversation + ":" + session }

// SpanFromSession turns the detail of a session event (record.Session as JSON) into a span. role, lane and
// step are the event's own. A step that differs from the role is the mode the role ran in.
func SpanFromSession(conversation, lane, role, step string, detail map[string]any) (Span, bool) {
	id := str(detail["id"])
	if id == "" {
		return Span{}, false
	}
	started, ended := fromUnix(num(detail["started"])), fromUnix(num(detail["ended"]))
	if started.IsZero() {
		return Span{}, false
	}
	s := Span{
		ID: SessionSpanID(conversation, id), Conversation: conversation, Lane: lane, Role: role,
		Harness: str(detail["harness"]), Model: str(detail["model"]), Started: started, Ended: ended,
		Exit:  str(detail["status"]),
		Attrs: map[string]any{"session": id, "turns": int64(num(detail["turns"])), "step": step},
	}
	if step != "" && step != role {
		s.Mode = step
	}
	var usage []Usage
	if list, ok := detail["usage"].([]any); ok {
		for _, item := range list {
			m, _ := item.(map[string]any)
			u := Usage{Model: str(m["model"]), Input: int64(num(m["input"])), Output: int64(num(m["output"])),
				CacheRead: int64(num(m["cache_read"])), CacheWrite: int64(num(m["cache_write"])), CostUSD: num(m["cost_usd"])}
			if u.Model == "" {
				u.Model = s.Model
			}
			s.TokensIn += u.Input
			s.TokensOut += u.Output
			s.CacheRead += u.CacheRead
			s.CacheWrite += u.CacheWrite
			usage = append(usage, u)
		}
	}
	if s.Model == "" && len(usage) > 0 {
		s.Model = usage[0].Model
	}
	if s.Harness == "agy" { // agy reports no cost; a number it appears to carry is not trusted
		for i := range usage {
			usage[i].CostUSD = 0
		}
	}
	s.CostUSD, s.CostSource = CostOf(started, usage)
	if tools, ok := detail["tools"].([]any); ok {
		for _, item := range tools {
			m, _ := item.(map[string]any)
			s.ToolCalls++
			if b, _ := m["failed"].(bool); b {
				s.ToolFailures++
			}
		}
	} else {
		s.Attrs["tools_reported"] = false
	}
	return s, true
}

// RecordSession records the span of a finished session through the default recorder.
func RecordSession(conversation, lane, role, step string, detail map[string]any) {
	if Default() == nil {
		return
	}
	if s, ok := SpanFromSession(conversation, lane, role, step, detail); ok {
		Default().Span(s)
	}
}

// RecordSpan records a span through the default recorder.
func RecordSpan(s Span) { Default().Span(s) }

// RecordWait records a wait through the default recorder.
func RecordWait(w Wait) { Default().Wait(w) }

// RecordSamples records samples through the default recorder.
func RecordSamples(samples ...Sample) { Default().Samples(samples...) }

// Observe derives and records a conversation's waits and samples through the default recorder.
func Observe(key string, load func() (Snapshot, error)) { Default().Observe(key, load) }

// Flush waits for the default recorder to drain, for at most limit.
func Flush(limit time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	_ = Default().Flush(ctx)
}

// StartFromEnv makes a recorder on the DATABASE_URL database the default and returns the function that flushes
// and stops it, to call before the process exits. Without DATABASE_URL it records nothing and returns a no-op;
// that is not an error here because metrics are never required for a run (the process's own start-up check
// owns that). It does not migrate: the schema is the owner of that.
func StartFromEnv() (stop func()) {
	c, err := db.FromEnv()
	if err != nil {
		if os.Getenv(db.EnvURL) != "" {
			fmt.Fprintln(os.Stderr, "metrics: not recording:", err)
		}
		return func() {}
	}
	r := New(c, Options{})
	SetDefault(r)
	return func() {
		r.Close(15 * time.Second)
		if n := r.Stats().Dropped; n > 0 {
			fmt.Fprintf(os.Stderr, "metrics: %d row(s) were dropped\n", n)
		}
	}
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func num(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case float32:
		return float64(n)
	}
	return 0
}
