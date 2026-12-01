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

// What a page derives from a conversation's log (its progress, its map, the review brief) is a pure function of the
// log, the span costs of the conversation and, for the brief, its quality. It is kept as a document stamped with the
// position of the log (see record.EventsStat), a digest of those span costs and whatever else the value was computed
// from, and with the build that computed it. A process that starts cold reads the document (a few KB) instead of the
// log and the role reports (which are most of a conversation's bytes), and a document whose stamp or build is not the
// current one is ignored and computed again. The rollups themselves read no clock, so the same inputs give the same value.

// KindDerived is the documents kind of the stored values, key "<name>/<request>".
const KindDerived = "rollup-derived"

// derivedVersion changes when the stored shapes change.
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

// digest identifies the span costs of one conversation.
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

// derived is Stamped for a value that also depends on the conversation's span costs.
func derived[T any](h record.Home, name, req, build, extra string, compute func(pr *Pricing) (T, error)) (T, error) {
	pr := PricingOf(h, []string{req})
	return Stamped(h, name, req, build, pr.digest(req)+"/"+extra, func() (T, error) { return compute(pr) })
}

// Stamped returns the value named name of conversation req: the stored one when it was computed for the log as it
// stands, else compute's, which is then stored. extra is what else the value depends on. build says which code
// computes it; an empty one keeps nothing. The value must survive a round trip through JSON.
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
	// The value stored under this stamp must be built from a log that reaches it.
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
		// No RETURNING: the document would come back to the writer.
		_, _ = h.DB.ExecIdem(context.Background(), `
INSERT INTO documents (kind, key, doc) VALUES ($1, $2, $3::jsonb)
ON CONFLICT (kind, key) DO UPDATE SET doc = EXCLUDED.doc, rev = documents.rev + 1, updated_at = now()`, KindDerived, key, json.RawMessage(doc))
	}
	return v, nil
}

// ProgressCached is ProgressOf, kept as described above.
func ProgressCached(h record.Home, req, build string) (Progress, error) {
	return derived(h, "progress", req, build, "", func(pr *Pricing) (Progress, error) { return progressWith(h, req, pr) })
}

// GraphCached is GraphOf, kept as described above.
func GraphCached(h record.Home, req string, detailed bool, build string) (FlowGraph, error) {
	return derived(h, fmt.Sprintf("graph-%t", detailed), req, build, "", func(pr *Pricing) (FlowGraph, error) { return graphWith(h, req, detailed, pr) })
}

// BriefGlance is the part of the review brief the overview shows.
type BriefGlance struct {
	Outcomes   OutcomeSummary `json:"outcomes"`
	Authorship string         `json:"authorship"`
	Warnings   []string       `json:"warnings"`
	Slop       []FocusItem    `json:"slop"`
}

// BriefGlanceCached is the BriefGlance of BriefWithQuality(h, req, q), kept as described above (q is part of what it is
// computed from).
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
