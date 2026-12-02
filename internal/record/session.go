package record

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

const EvSession = "session"

type SessionUsage struct {
	Model      string   `json:"model"`
	Input      int      `json:"input"`
	Output     int      `json:"output"`
	CacheRead  int      `json:"cache_read,omitempty"`
	CacheWrite int      `json:"cache_write,omitempty"`
	Reasoning  int      `json:"reasoning,omitempty"`
	CostUSD    *float64 `json:"cost_usd,omitempty"`
}

type SessionTool struct {
	Name   string  `json:"name"`
	Failed bool    `json:"failed,omitempty"`
	At     float64 `json:"at"`
	MS     int64   `json:"ms"`
}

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

func Unix(t time.Time) float64 {
	if t.IsZero() {
		return 0
	}
	return float64(t.UnixMicro()) / 1e6
}
