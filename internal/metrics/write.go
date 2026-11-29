package metrics

import (
	"fmt"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}

func clampText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}

// spanStmt is the idempotent upsert of one span.
func spanStmt(s Span) db.Stmt {
	ended := s.Ended
	if !ended.IsZero() && ended.Before(s.Started) {
		ended = s.Started
	}
	attrs := orEmpty(s.Attrs)
	if s.CostSource != "" {
		attrs = withAttr(attrs, "cost_source", s.CostSource)
	}
	return db.Idem(`INSERT INTO agent_spans (span_id, conversation_id, project, run_id, lane, role, mode, harness, model,
    started_at, ended_at, tokens_in, tokens_out, tokens_cache_read, tokens_cache_write, cost_usd, tool_calls, tool_failures, exit, error, attrs)
VALUES ($1, $2, `+projectSQL(3, 2)+`, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)
ON CONFLICT (span_id) DO UPDATE SET conversation_id = EXCLUDED.conversation_id, project = EXCLUDED.project, run_id = EXCLUDED.run_id,
    lane = EXCLUDED.lane, role = EXCLUDED.role, mode = EXCLUDED.mode, harness = EXCLUDED.harness, model = EXCLUDED.model,
    started_at = EXCLUDED.started_at, ended_at = EXCLUDED.ended_at, tokens_in = EXCLUDED.tokens_in, tokens_out = EXCLUDED.tokens_out,
    tokens_cache_read = EXCLUDED.tokens_cache_read, tokens_cache_write = EXCLUDED.tokens_cache_write, cost_usd = EXCLUDED.cost_usd,
    tool_calls = EXCLUDED.tool_calls, tool_failures = EXCLUDED.tool_failures, exit = EXCLUDED.exit, error = EXCLUDED.error, attrs = EXCLUDED.attrs`,
		s.ID, s.Conversation, s.Project, s.Run, s.Lane, s.Role, s.Mode, s.Harness, s.Model,
		s.Started.UTC(), nullTime(ended), s.TokensIn, s.TokensOut, s.CacheRead, s.CacheWrite, s.CostUSD,
		s.ToolCalls, s.ToolFailures, s.Exit, clampText(s.Error, 2000), attrs)
}

// projectSQL resolves a row's project: the one the caller knew ($project), else the conversation's own.
func projectSQL(project, conversation int) string {
	return fmt.Sprintf(`COALESCE(NULLIF($%d, ''), (SELECT project FROM conversations WHERE request_id = $%d), '')`, project, conversation)
}

func withAttr(m map[string]any, k string, v any) map[string]any {
	out := make(map[string]any, len(m)+1)
	for a, b := range m {
		out[a] = b
	}
	out[k] = v
	return out
}

// waitStmt is the idempotent upsert of one wait.
func waitStmt(w Wait) db.Stmt {
	answered := w.Answered
	if !answered.IsZero() && answered.Before(w.Asked) {
		answered = w.Asked
	}
	return db.Idem(`INSERT INTO human_waits (wait_id, conversation_id, project, run_id, lane, kind, waiting_on, asked_at, answered_at, attrs)
VALUES ($1, $2, `+projectSQL(3, 2)+`, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (wait_id) DO UPDATE SET conversation_id = EXCLUDED.conversation_id, project = EXCLUDED.project, run_id = EXCLUDED.run_id,
    lane = EXCLUDED.lane, kind = EXCLUDED.kind, waiting_on = EXCLUDED.waiting_on, asked_at = EXCLUDED.asked_at,
    answered_at = EXCLUDED.answered_at, attrs = EXCLUDED.attrs`,
		w.ID, w.Conversation, w.Project, w.Run, w.Lane, w.Kind, w.WaitingOn, w.Asked.UTC(), nullTime(answered), orEmpty(w.Attrs))
}

// sampleStmt is the idempotent upsert of one sample. A sample without a key is rejected by Recorder.Sample.
func sampleStmt(s Sample) db.Stmt {
	at := s.At
	if at.IsZero() {
		at = time.Now()
	}
	return db.Idem(`INSERT INTO sloppiness_samples (sample_key, scope, metric, value, unit, project, conversation_id, run_id, observed_at, source, dims)
VALUES ($1, $2, $3, $4, $5, `+projectSQL(6, 7)+`, $7, $8, $9, $10, $11)
ON CONFLICT (sample_key) DO UPDATE SET scope = EXCLUDED.scope, metric = EXCLUDED.metric, value = EXCLUDED.value, unit = EXCLUDED.unit,
    project = EXCLUDED.project, conversation_id = EXCLUDED.conversation_id, run_id = EXCLUDED.run_id, observed_at = EXCLUDED.observed_at,
    source = EXCLUDED.source, dims = EXCLUDED.dims`,
		s.Key, s.Scope, s.Metric, s.Value, s.Unit, s.Project, s.Conversation, s.Run, at.UTC(), s.Source, orEmpty(s.Dims))
}
