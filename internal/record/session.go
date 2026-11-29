package record

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// EvSession records one finished agent session: what it cost and which tools it ran. A role run has one or
// more sessions (the Engineer's fix attempts are several); the role report sums them, the session events keep
// them apart for the benchmark.
const EvSession = "session"

// SessionUsage is what one model billed in a session. The token classes do not overlap: Input is the
// non-cached input, CacheRead and CacheWrite are separate, Reasoning is part of Output. CostUSD is nil when the
// harness reported no cost (agy), never 0 for unknown.
type SessionUsage struct {
	Model      string   `json:"model"`
	Input      int      `json:"input"`
	Output     int      `json:"output"`
	CacheRead  int      `json:"cache_read,omitempty"`
	CacheWrite int      `json:"cache_write,omitempty"`
	Reasoning  int      `json:"reasoning,omitempty"`
	CostUSD    *float64 `json:"cost_usd,omitempty"`
}

// SessionTool is one tool call of a session. At is when it started (Unix seconds); MS is 0 when it never ended.
type SessionTool struct {
	Name   string  `json:"name"`
	Failed bool    `json:"failed,omitempty"`
	At     float64 `json:"at"`
	MS     int64   `json:"ms"`
}

// Session is the detail of an EvSession event. ID is unique within the request. Tools is nil when the harness
// client does not report tool calls, and empty when the session ran none.
type Session struct {
	ID      string         `json:"id"`
	Harness string         `json:"harness"`
	Model   string         `json:"model,omitempty"`
	Started float64        `json:"started"`
	Ended   float64        `json:"ended"`
	Status  string         `json:"status"`
	Turns   int            `json:"turns"`
	Usage   []SessionUsage `json:"usage"`
	Tools   []SessionTool  `json:"tools"`
}

// SessionDone appends an EvSession event for a session the role ran in lane at step ("" lane for a
// request-level role such as the Context creator). An id the request already logged gets a "-2", "-3", ...
// suffix, so a role run again (a re-review of the same commit) keeps its sessions apart.
func (h Home) SessionDone(req, lane, role, step string, s Session) error {
	if s.ID == "" || role == "" {
		return fmt.Errorf("session event needs an id and a role")
	}
	if s.Usage == nil {
		s.Usage = []SessionUsage{}
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	var detail map[string]any
	if err := json.Unmarshal(raw, &detail); err != nil {
		return err
	}
	if err := checkID("request", req); err != nil {
		return err
	}
	for {
		events, _, err := h.readEvents(req)
		if err != nil {
			return err
		}
		taken := map[string]bool{}
		for _, e := range events {
			if e.Type != EvSession {
				continue
			}
			if id, _ := e.Detail["id"].(string); id != "" {
				taken[id] = true
			}
		}
		id := s.ID
		for n := 2; taken[id]; n++ {
			id = fmt.Sprintf("%s-%d", s.ID, n)
		}
		own := maps.Clone(detail)
		own["id"] = id
		_, err = h.appendEvent(appendSpec{
			req: req,
			// another session logged meanwhile: its id may be the one chosen, so choose again
			guard: func(head db.EventHead) error {
				if head.Seq != int64(len(events)) {
					return errStale
				}
				return nil
			},
			build: func(int64) (Event, []blobWrite, error) {
				return Event{Lane: lane, Role: role, Step: step, Type: EvSession, Detail: own}, nil, nil
			},
		})
		if !errors.Is(err, errStale) {
			return err
		}
	}
}

// Sessions returns the request's session events in log order.
func (h Home) Sessions(req string) ([]Event, error) {
	events, err := h.Events(req)
	if err != nil {
		return nil, err
	}
	var out []Event
	for _, e := range events {
		if e.Type == EvSession {
			out = append(out, e)
		}
	}
	return out, nil
}

// Unix is t as the Unix seconds the session fields use; 0 for the zero time.
func Unix(t time.Time) float64 {
	if t.IsZero() {
		return 0
	}
	return float64(t.UnixMicro()) / 1e6
}
