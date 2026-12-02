package rollup

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const KindQualityFacts = "rollup-quality-facts"

const qualityFactsVersion = 1

type QualityFacts struct {
	Repo    string    `json:"repo"`
	Found   int       `json:"found"`
	Escaped []Escaped `json:"escaped"`
}

type qualityFactsDoc struct {
	Build string `json:"build"`
	Seq   int64  `json:"seq"`
	Mod   int64  `json:"mod"`
	QualityFacts
}

type factsMemo struct {
	mu sync.Mutex
	m  map[string]qualityFactsDoc
}

func factsOf(h record.Home, req string, events []record.Event) (QualityFacts, error) {
	var q Quality
	if err := q.addEvents(h, req, events); err != nil {
		return QualityFacts{}, err
	}
	return QualityFacts{Repo: boundRepoFromEvents(events), Found: q.Found, Escaped: q.Escaped}, nil
}

func QualityCached(h record.Home, req, build string) (Quality, error) {
	reqEvents, err := h.Events(req)
	if err != nil {
		return Quality{CatchRate: -1}, err
	}
	repo := boundRepoFromEvents(reqEvents)
	if repo == "" {
		return QualityFromEvents(h, req, repo, map[string][]record.Event{req: reqEvents})
	}
	stamps, err := h.LogStamps()
	if err != nil {
		return Quality{CatchRate: -1}, err
	}
	build = fmt.Sprintf("%d/%s", qualityFactsVersion, build)
	memo := h.DB.Memo("rollup.qualityfacts", func() any { return &factsMemo{m: map[string]qualityFactsDoc{}} }).(*factsMemo)
	ids := slices.Sorted(maps.Keys(stamps))
	current := func(id string) (qualityFactsDoc, bool) {
		memo.mu.Lock()
		defer memo.mu.Unlock()
		d, ok := memo.m[id]
		st := stamps[id]
		return d, ok && d.Seq == st.Seq && d.Mod == st.ModNano && d.Build == build
	}
	var stale []string
	for _, id := range ids {
		if _, ok := current(id); !ok && id != req {
			stale = append(stale, id)
		}
	}
	if len(stale) > 0 {
		loadStoredFacts(h, memo)
		stale = slices.DeleteFunc(stale, func(id string) bool { _, ok := current(id); return ok })
	}
	if len(stale) > 0 {
		atLeast := make(map[string]int64, len(stale))
		for _, id := range stale {
			atLeast[id] = stamps[id].Seq
		}
		_ = h.PrimeEvents(stale, atLeast)
	}
	facts := make(map[string]QualityFacts, len(ids))
	for _, id := range ids {
		if id == req {
			continue
		}
		d, ok := current(id)
		if !ok {
			st := stamps[id]
			events, err := h.Events(id)
			if err != nil {
				return Quality{CatchRate: -1}, err
			}
			n := min(int(st.Seq), len(events))
			f, err := factsOf(h, id, events[:n:n])
			if err != nil {
				return Quality{CatchRate: -1}, err
			}
			d = qualityFactsDoc{Build: build, Seq: st.Seq, Mod: st.ModNano, QualityFacts: f}
			if int64(n) == st.Seq {
				memo.mu.Lock()
				memo.m[id] = d
				memo.mu.Unlock()
				storeFacts(h, id, d)
			}
		}
		facts[id] = d.QualityFacts
	}
	own, err := factsOf(h, req, reqEvents)
	if err != nil {
		return Quality{CatchRate: -1}, err
	}
	facts[req] = own
	q := Quality{CatchRate: -1}
	for _, id := range slices.Sorted(maps.Keys(facts)) {
		f := facts[id]
		if id != req && f.Repo != repo {
			continue
		}
		q.Found += f.Found
		q.Escaped = append(q.Escaped, f.Escaped...)
	}
	if n := q.Found + len(q.Escaped); n > 0 {
		q.CatchRate = float64(q.Found) / float64(n)
	}
	q.BlockingQuestions = blockingQuestions(reqEvents)
	return q, nil
}

func loadStoredFacts(h record.Home, memo *factsMemo) {
	docs, err := h.DB.ListDocs(context.Background(), KindQualityFacts, "")
	if err != nil {
		return
	}
	memo.mu.Lock()
	defer memo.mu.Unlock()
	for _, d := range docs {
		var f qualityFactsDoc
		if json.Unmarshal(d.Data, &f) == nil {
			if cur, ok := memo.m[d.Key]; !ok || cur.Seq < f.Seq {
				memo.m[d.Key] = f
			}
		}
	}
}

func storeFacts(h record.Home, id string, d qualityFactsDoc) {
	raw, err := json.Marshal(d)
	if err != nil {
		return
	}
	_, _ = h.DB.ExecIdem(context.Background(), `
INSERT INTO documents (kind, key, doc) VALUES ($1, $2, $3::jsonb)
ON CONFLICT (kind, key) DO UPDATE SET doc = EXCLUDED.doc, rev = documents.rev + 1, updated_at = now()
WHERE (documents.doc->>'build') IS DISTINCT FROM (EXCLUDED.doc->>'build') OR (documents.doc->>'seq')::bigint <= (EXCLUDED.doc->>'seq')::bigint`,
		KindQualityFacts, id, json.RawMessage(raw))
}
