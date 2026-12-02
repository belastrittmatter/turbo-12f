package rollup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const KindDerived = "rollup-derived"

const derivedVersion = 1

type derivedDoc struct {
	Build string          `json:"build"`
	Stamp string          `json:"stamp"`
	Value json.RawMessage `json:"value"`
}

type derivedMemo struct {
	mu sync.Mutex
	m  map[string]derivedDoc
}

func (p *Pricing) digest(id string) string {
	if p == nil || len(p.rows[id]) == 0 {
		return "none"
	}
	h := sha256.New()
	for _, r := range p.rows[id] {
		fmt.Fprintf(h, "%s|%s|%s|%s|%s|%d|%v|%v;", r.Lane, r.Role, r.Mode, r.Harness, r.Model, r.Spans, r.Seconds, r.CostUSD)
	}
	return hex.EncodeToString(h.Sum(nil)[:12])
}

func derived[T any](h record.Home, name, req, build, extra string, compute func(pr *Pricing) (T, error)) (T, error) {
	pr := PricingOf(h, []string{req})
	return Stamped(h, name, req, build, pr.digest(req)+"/"+extra, func() (T, error) { return compute(pr) })
}

func Stamped[T any](h record.Home, name, req, build, extra string, compute func() (T, error)) (T, error) {
	seq, mod, ok := h.EventsStat(req)
	if !ok || build == "" || h.DB == nil {
		return compute()
	}
	stamp := fmt.Sprintf("%d/%d/%s", seq, mod, extra)
	build = fmt.Sprintf("%d/%s", derivedVersion, build)
	key := name + "/" + req
	memo := h.DB.Memo("rollup.derived", func() any { return &derivedMemo{m: map[string]derivedDoc{}} }).(*derivedMemo)
	current := func(d derivedDoc) bool { return d.Build == build && d.Stamp == stamp }
	use := func(d derivedDoc) (v T, ok bool) {
		return v, current(d) && json.Unmarshal(d.Value, &v) == nil
	}
	memo.mu.Lock()
	d, held := memo.m[key]
	memo.mu.Unlock()
	if held {
		if v, ok := use(d); ok {
			return v, nil
		}
	}
	if doc, err := h.DB.GetDoc(context.Background(), KindDerived, key); err == nil {
		var stored derivedDoc
		if doc.Decode(&stored) == nil {
			memo.mu.Lock()
			memo.m[key] = stored
			memo.mu.Unlock()
			if v, ok := use(stored); ok {
				return v, nil
			}
		}
	}
	_ = h.PrimeEvents([]string{req}, map[string]int64{req: seq})
	v, err := compute()
	if err != nil {
		return v, err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return v, nil
	}
	d = derivedDoc{Build: build, Stamp: stamp, Value: raw}
	memo.mu.Lock()
	memo.m[key] = d
	memo.mu.Unlock()
	if doc, err := json.Marshal(d); err == nil {
		_, _ = h.DB.ExecIdem(context.Background(), `
INSERT INTO documents (kind, key, doc) VALUES ($1, $2, $3::jsonb)
ON CONFLICT (kind, key) DO UPDATE SET doc = EXCLUDED.doc, rev = documents.rev + 1, updated_at = now()`, KindDerived, key, json.RawMessage(doc))
	}
	return v, nil
}

func ProgressCached(h record.Home, req, build string) (Progress, error) {
	return derived(h, "progress", req, build, "", func(pr *Pricing) (Progress, error) { return progressWith(h, req, pr) })
}

func GraphCached(h record.Home, req string, detailed bool, build string) (FlowGraph, error) {
	return derived(h, fmt.Sprintf("graph-%t", detailed), req, build, "", func(pr *Pricing) (FlowGraph, error) { return graphWith(h, req, detailed, pr) })
}

type BriefGlance struct {
	Outcomes   OutcomeSummary `json:"outcomes"`
	Authorship string         `json:"authorship"`
	Warnings   []string       `json:"warnings"`
	Slop       []FocusItem    `json:"slop"`
}

func BriefGlanceCached(h record.Home, req string, q Quality, build string) (BriefGlance, error) {
	qj, _ := json.Marshal(q)
	sum := sha256.Sum256(qj)
	return derived(h, "brief", req, build, hex.EncodeToString(sum[:8]), func(pr *Pricing) (BriefGlance, error) {
		d, err := loadWith(h, req, pr)
		if err != nil {
			return BriefGlance{}, err
		}
		b := buildBrief(h, d, q)
		return BriefGlance{Outcomes: b.Outcomes, Authorship: b.Authorship, Warnings: b.Warnings, Slop: b.Focus.Slop}, nil
	})
}
