package metrics

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"
)

// The price tables are FactoryBench's (internal/pricing/prices): USD per million tokens, one file per
// effective date, never edited once published. A session is priced by the table in force on the day it
// started. Add a new dated file when prices change; the newest file dated on or before the session wins.
//
//go:embed prices/*.json
var priceFiles embed.FS

type priceRow struct {
	Input      float64  `json:"input"`
	Output     float64  `json:"output"`
	CacheRead  *float64 `json:"cache_read"`
	CacheWrite *float64 `json:"cache_write"`
}

type priceTable struct {
	date   string // YYYY-MM-DD, the day the table takes effect
	models map[string]priceRow
}

var priceTables = loadPrices()

func loadPrices() []priceTable {
	entries, err := priceFiles.ReadDir("prices")
	if err != nil || len(entries) == 0 {
		panic(fmt.Sprintf("metrics: no price tables: %v", err))
	}
	var out []priceTable
	for _, e := range entries { // ReadDir sorts by name, and the names are dates
		raw, err := priceFiles.ReadFile(path.Join("prices", e.Name()))
		if err != nil {
			panic("metrics: " + err.Error())
		}
		var f struct {
			Models map[string]priceRow `json:"models"`
		}
		if err := json.Unmarshal(raw, &f); err != nil {
			panic("metrics: " + e.Name() + ": " + err.Error())
		}
		out = append(out, priceTable{date: strings.TrimSuffix(e.Name(), ".json"), models: f.Models})
	}
	return out
}

// tableAt is the table in force at t: the newest one dated on or before t's day, or the oldest when t is
// before every table.
func tableAt(t time.Time) priceTable {
	day := t.UTC().Format("2006-01-02")
	pick := priceTables[0]
	for _, c := range priceTables[1:] {
		if c.date <= day {
			pick = c
		}
	}
	return pick
}

var thinkingSuffix = regexp.MustCompile(`-(minimal|low|medium|high|xhigh)$`)

// normalizeModel drops the provider prefix ("anthropic/") and the thinking level a harness appends.
func normalizeModel(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if _, after, ok := strings.Cut(m, "/"); ok && after != "" {
		m = after
	}
	return m
}

// Usage is what one model billed in one session. The token classes do not overlap.
type Usage struct {
	Model      string
	Input      int64
	Output     int64
	CacheRead  int64
	CacheWrite int64
	// CostUSD is what the harness reported; 0 means it reported nothing.
	CostUSD float64
}

// EstimateCost prices u from its tokens at the prices in force at `at`. ok is false when the model, or a token
// class it used, has no price; the table date is returned for the cost source.
func EstimateCost(at time.Time, u Usage) (usd float64, table string, ok bool) {
	t := tableAt(at)
	name := normalizeModel(u.Model)
	row, found := t.models[name]
	if !found {
		row, found = t.models[thinkingSuffix.ReplaceAllString(name, "")]
	}
	if !found {
		return 0, "", false
	}
	usd = float64(u.Input)*row.Input + float64(u.Output)*row.Output
	for _, c := range []struct {
		n int64
		p *float64
	}{{u.CacheRead, row.CacheRead}, {u.CacheWrite, row.CacheWrite}} {
		if c.n == 0 {
			continue
		}
		if c.p == nil {
			return 0, "", false
		}
		usd += float64(c.n) * *c.p
	}
	return usd / 1e6, t.date, true
}

// CostOf is the cost of a session that billed usage, and where the number came from. A model's reported cost
// is used as it is; the rest are estimated from tokens. A session with no tokens costs 0 from "reported".
func CostOf(at time.Time, usage []Usage) (usd float64, source string) {
	reported, estimated, unpriced := 0, 0, 0
	table := ""
	for _, u := range usage {
		if u.Input+u.Output+u.CacheRead+u.CacheWrite == 0 && u.CostUSD == 0 {
			continue
		}
		if u.CostUSD > 0 {
			usd += u.CostUSD
			reported++
			continue
		}
		est, date, ok := EstimateCost(at, u)
		if !ok {
			unpriced++
			continue
		}
		usd += est
		estimated++
		table = date
	}
	switch {
	case unpriced > 0 && reported+estimated == 0:
		return 0, "unpriced"
	case unpriced > 0:
		return usd, "partial"
	case estimated > 0:
		return usd, "estimated:" + table
	}
	return usd, "reported"
}
