package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

// The cloud release gate asks every conversation of the factory three things (which repository it is bound to, whether
// it merged, whether it was delivered) and, of the ones merged and not yet delivered, which scenarios and screens their
// plans name. Reading every log to ask costs the whole factory's logs; the answers are a few bytes per conversation. So
// each conversation's answers are kept as a document stamped with the position of its log and the build that derived
// them (as the quality facts are), and a conversation that appends an event is the only one read again.

// kindGateFacts is the documents kind of a conversation's gate facts, key the request id.
const kindGateFacts = "ui-gate-facts"

// gateFactsVersion changes when the stored shape, or what is derived, changes.
const gateFactsVersion = 1

type gateFacts struct {
	Repo      string   `json:"repo"`
	GitHub    string   `json:"github"`
	Merged    bool     `json:"merged"`
	Delivered bool     `json:"delivered"`
	Scenarios []string `json:"scenarios,omitempty"`
	Screens   []string `json:"screens,omitempty"`
}

type gateFactsDoc struct {
	Build string `json:"build"`
	Seq   int64  `json:"seq"`
	Mod   int64  `json:"mod"`
	gateFacts
}

type gateFactsMemo struct {
	mu sync.Mutex
	m  map[string]gateFactsDoc
}

// gateFactsFrom derives a conversation's facts from its log. complete is false when a plan could not be read for a
// reason that may pass (the facts are then right for this answer and not kept).
func (s *Server) gateFactsFrom(id string, events []record.Event) (f gateFacts, complete bool) {
	complete = true
	for _, e := range events {
		switch e.Type {
		case record.EvProjectBound:
			f.Repo, _ = e.Detail["repo"].(string)
			f.GitHub, _ = e.Detail["github"].(string)
		case record.EvStepDone:
			if e.Step == "merge" && e.Detail["by"] == "orchestrator" {
				f.Merged = true
			}
		case record.EvDelivered:
			f.Delivered = true
		}
	}
	if !f.Merged || f.Delivered {
		return f, complete
	}
	for _, t := range rollup.TasksFromEvents(events) {
		plan, err := rollup.PlanFromEvents(s.Home, id, events, t.Lane)
		if err != nil {
			if !strings.Contains(err.Error(), "has no plan") {
				complete = false
			}
			continue
		}
		for _, m := range plan.Criteria {
			f.Scenarios = append(f.Scenarios, m.ID)
		}
		for _, sc := range plan.Screens {
			if !slices.Contains(f.Screens, sc) {
				f.Screens = append(f.Screens, sc)
			}
		}
	}
	return f, complete
}

// gateFactsOfAll is the facts of every conversation, by id, from what is stored while a conversation's log has not
// moved. A conversation whose log cannot be read has none.
func (s *Server) gateFactsOfAll() (map[string]gateFacts, error) {
	stamps, err := s.Home.LogStamps()
	if err != nil {
		return nil, err
	}
	build := fmt.Sprintf("%d/%s", gateFactsVersion, s.summaryBuild())
	memo := s.Home.DB.Memo("ui.gatefacts", func() any { return &gateFactsMemo{m: map[string]gateFactsDoc{}} }).(*gateFactsMemo)
	ids := slices.Sorted(maps.Keys(stamps))
	current := func(id string) (gateFactsDoc, bool) {
		memo.mu.Lock()
		defer memo.mu.Unlock()
		d, ok := memo.m[id]
		st := stamps[id]
		return d, ok && d.Seq == st.Seq && d.Mod == st.ModNano && d.Build == build
	}
	var stale []string
	for _, id := range ids {
		if _, ok := current(id); !ok {
			stale = append(stale, id)
		}
	}
	if len(stale) > 0 {
		if docs, err := s.Home.DB.ListDocs(context.Background(), kindGateFacts, ""); err == nil {
			memo.mu.Lock()
			for _, d := range docs {
				var f gateFactsDoc
				if json.Unmarshal(d.Data, &f) == nil {
					if cur, ok := memo.m[d.Key]; !ok || cur.Seq < f.Seq {
						memo.m[d.Key] = f
					}
				}
			}
			memo.mu.Unlock()
		}
		stale = slices.DeleteFunc(stale, func(id string) bool { _, ok := current(id); return ok })
	}
	if len(stale) > 0 {
		atLeast := make(map[string]int64, len(stale))
		for _, id := range stale {
			atLeast[id] = stamps[id].Seq
		}
		_ = s.Home.PrimeEvents(stale, atLeast)
	}
	out := make(map[string]gateFacts, len(ids))
	for _, id := range ids {
		d, ok := current(id)
		if !ok {
			events, err := s.Home.Events(id)
			if err != nil {
				continue
			}
			st := stamps[id]
			n := min(int(st.Seq), len(events))
			f, complete := s.gateFactsFrom(id, events[:n:n])
			d = gateFactsDoc{Build: build, Seq: st.Seq, Mod: st.ModNano, gateFacts: f}
			if complete && int64(n) == st.Seq {
				memo.mu.Lock()
				memo.m[id] = d
				memo.mu.Unlock()
				s.storeGateFacts(id, d)
			}
		}
		out[id] = d.gateFacts
	}
	return out, nil
}

func (s *Server) storeGateFacts(id string, d gateFactsDoc) {
	if !s.summaryOn() {
		return
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return
	}
	// No RETURNING, and a newer document is never replaced by an older one.
	_, err = s.Home.DB.ExecIdem(context.Background(), `
INSERT INTO documents (kind, key, doc) VALUES ($1, $2, $3::jsonb)
ON CONFLICT (kind, key) DO UPDATE SET doc = EXCLUDED.doc, rev = documents.rev + 1, updated_at = now()
WHERE (documents.doc->>'build') IS DISTINCT FROM (EXCLUDED.doc->>'build') OR (documents.doc->>'seq')::bigint <= (EXCLUDED.doc->>'seq')::bigint`,
		kindGateFacts, id, json.RawMessage(raw))
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(s.Log, "t12 ui: store gate facts %s: %v\n", id, err)
	}
}
