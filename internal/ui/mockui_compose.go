package ui

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// composeScreen draws the content of one screen of an app: a header and whatever the screen's layout calls for.
// Every word and number on the page comes from the spec; nothing is drawn to fill room. Hierarchy comes from type,
// weight and space; hairlines separate rows; there are no boxes inside boxes.
func (c *mockCtx) composeScreen() string {
	s := c.scr
	layout := layoutOf(s)
	if layout == layoutList && c.spec.Template == rolecontext.TemplateBlog {
		layout = layoutFeed
	}
	verb, what, quickAdd := creates(s.Cta)
	composer := quickAdd && layout == layoutList || layout == layoutDetail && quickAdd && commentThread(s)
	cls := "page"
	if layout == layoutForm || layout == layoutSettings {
		cls += " narrow"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="%s" data-layout="%s">`, cls, layout)
	b.WriteString(c.pageHeader(layout, !composer && layout != layoutCart))
	switch layout {
	case layoutForm:
		b.WriteString(c.formBody())
	case layoutDetail:
		b.WriteString(c.detailBody())
	case layoutCalendar:
		b.WriteString(c.calendarBody())
	case layoutBoard:
		b.WriteString(c.boardBody())
	case layoutSettings:
		b.WriteString(c.settingsBody())
	case layoutChart:
		b.WriteString(c.chartBody())
	case layoutFeed:
		b.WriteString(c.feedBody())
	case layoutCart:
		b.WriteString(c.cartBody())
	default:
		if composer {
			fmt.Fprintf(&b, `<div class="compose" data-k="compose">%s<span class="in">%s</span><button type="button" class="btn">%s</button></div>`,
				iconPlus, esc(composerHint(verb, what)), esc(s.Cta))
		}
		b.WriteString(c.listBody())
	}
	b.WriteString(`</div>`)
	return b.String()
}

const (
	iconPlus  = `<svg class="ic" viewBox="0 0 16 16" aria-hidden="true"><path d="M8 3v10M3 8h10" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/></svg>`
	iconCheck = `<svg viewBox="0 0 12 12" aria-hidden="true"><path d="M2.5 6.5l2.5 2.5 4.5-5.5" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>`
	iconArrow = `<svg class="ic" viewBox="0 0 16 16" aria-hidden="true"><path d="M3 8h10M9 4l4 4-4 4" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg>`
)

func composerHint(verb, what string) string {
	if what == "" {
		what = verb
	}
	r := []rune(what)
	if len(r) == 0 {
		return "…"
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:]) + "…"
}

// pageHeader is the three things a person reads first: where they are, what the page is, what they can do here.
func (c *mockCtx) pageHeader(layout string, withCta bool) string {
	s := c.scr
	var b strings.Builder
	b.WriteString(`<header class="ph" data-k="header"><div>`)
	if s.Eyebrow != "" {
		fmt.Fprintf(&b, `<p class="eyb">%s</p>`, esc(s.Eyebrow))
	}
	fmt.Fprintf(&b, `<h1>%s</h1>`, esc(s.Headline))
	if s.Tagline != "" && layout != layoutDetail {
		fmt.Fprintf(&b, `<p class="sub">%s</p>`, esc(s.Tagline))
	}
	b.WriteString(`</div>`)
	if withCta && s.Cta != "" && layout != layoutForm && layout != layoutFeed {
		fmt.Fprintf(&b, `<div class="ph-a"><button type="button" class="btn">%s</button></div>`, esc(s.Cta))
	}
	b.WriteString(`</header>`)
	return b.String()
}

func statusWord(st string) string {
	switch st {
	case statusDone:
		return "Done"
	case statusNow:
		return "Needs you"
	case statusBad:
		return "Needs attention"
	case statusActive:
		return "In progress"
	}
	return ""
}

func orNone(st string) string {
	if st == "" {
		return "none"
	}
	return st
}

func small(t string) string {
	if t == "" {
		return ""
	}
	return `<small>` + esc(t) + `</small>`
}

func smallIf(ok bool, t string) string {
	if !ok {
		return ""
	}
	return small(t)
}

// meta is the item's own detail, in plain text at the end of its row; a done item carries the chequered flag.
func meta(st, text string) string {
	if text == "" && st != statusDone {
		return ""
	}
	flag := ""
	if st == statusDone {
		flag = `<i class="flag" aria-hidden="true"></i>`
	}
	cls := "meta"
	if numeric(text) {
		cls += " num"
	}
	return `<span class="` + cls + `">` + flag + esc(text) + `</span>`
}

func srStatus(st string) string {
	if w := statusWord(st); w != "" {
		return `<span class="sr">` + w + `. </span>`
	}
	return ""
}

// --- list ---

func (c *mockCtx) listBody() string {
	items := c.scr.Items
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(`<ul class="rows" data-k="list">`)
	for _, it := range items {
		st := statusOf(it)
		mark := ""
		if st == statusDone {
			mark = iconCheck
		}
		fmt.Fprintf(&b, `<li class="row row-toggle s-%s">%s<span class="mk" aria-hidden="true">%s</span><div class="rt"><b>%s</b>%s</div>%s</li>`,
			orNone(st), srStatus(st), mark, esc(it.Title), small(it.Text), meta(st, it.Meta))
	}
	b.WriteString(`</ul>`)
	return b.String()
}

// --- board ---

func (c *mockCtx) boardBody() string {
	items := c.scr.Items
	if matrixShaped(c.scr) {
		return c.matrixBody()
	}
	if len(items) == 0 {
		return ""
	}
	heads, members := groups(items)
	if heads == nil {
		heads, members = []string{c.scr.Name}, [][]int{make([]int, len(items))}
		for i := range items {
			members[0][i] = i
		}
	}
	var b strings.Builder
	b.WriteString(`<div class="cols" data-k="board">`)
	for g, head := range heads {
		fmt.Fprintf(&b, `<section class="col"><h3><span>%s</span><span class="n">%d</span></h3><ul>`, esc(head), len(members[g]))
		for _, i := range members[g] {
			it := items[i]
			_, rest := groupOf(it)
			st := statusOf(it)
			fmt.Fprintf(&b, `<li class="card row-toggle s-%s">%s<b>%s</b>%s%s</li>`, orNone(st), srStatus(st), esc(it.Title), small(it.Text), meta(st, rest))
		}
		b.WriteString(`</ul></section>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

// matrixBody is the Eisenhower matrix: four quadrants in their places, filled with the factory's own items. A
// quadrant states its axes, so the items do not repeat them.
func (c *mockCtx) matrixBody() string {
	items := c.scr.Items
	var names [4]string
	var in [4][]int
	for i, it := range items {
		h, _ := groupOf(it)
		q := quadrantOf(h)
		if q < 0 {
			q = 0
		}
		if names[q] == "" {
			names[q] = h
		}
		in[q] = append(in[q], i)
	}
	var b strings.Builder
	b.WriteString(`<div class="matrix" data-k="matrix">`)
	for q, def := range quadrants {
		name := cmpStr(names[q], def.Name)
		hot := ""
		if q == 0 {
			hot = " hot"
		}
		fmt.Fprintf(&b, `<section class="q%s"><h3>%s<small>%s</small></h3><ul>`, hot, esc(name), esc(def.Axes))
		for _, i := range in[q] {
			it := items[i]
			st := statusOf(it)
			if st == statusNow {
				st = statusNone // the quadrant already says it: only the quadrant carries the kerb
			}
			fmt.Fprintf(&b, `<li class="card row-toggle s-%s">%s<b>%s</b>%s</li>`, orNone(st), srStatus(st), esc(it.Title), small(it.Text))
		}
		b.WriteString(`</ul></section>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

// --- calendar ---

const (
	hourPx    = 80
	slotGap   = 3 // px kept free between a slot and the next, so adjacent slots read as two
	minSlotPx = 28
	maxSpanHr = 14
	dayStart  = 9  // a day view always shows at least these working hours
	dayEnd    = 17 // so a morning of slots does not fill a screen of nothing
)

type placed struct {
	i           int
	sl          slot
	lane, lanes int
}

func clock(m int) string { return fmt.Sprintf("%02d:%02d", m/60%24, m%60) }

func (c *mockCtx) calendarBody() string {
	items := c.scr.Items
	if len(items) == 0 {
		return ""
	}
	var timed []placed
	var loose []int
	for i, it := range items {
		sl, ok := slotOf(it.Meta)
		if !ok {
			loose = append(loose, i)
			continue
		}
		if sl.end == 0 {
			sl.end = min(sl.start+30, 24*60)
		}
		timed = append(timed, placed{i: i, sl: sl})
	}
	if len(timed) < 2 {
		return c.agendaBody()
	}
	sort.SliceStable(timed, func(a, b int) bool { return timed[a].sl.start < timed[b].sl.start })
	first, last := timed[0].sl.start/60, 0
	for _, p := range timed {
		last = max(last, (p.sl.end+59)/60)
	}
	if last-first > maxSpanHr {
		return c.agendaBody()
	}
	first, last = min(first, dayStart), max(last, dayEnd)
	assignLanes(timed)
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="cal" data-k="calendar" style="--hh:%dpx"><div class="hrs" style="height:%dpx" aria-hidden="true">`, hourPx, (last-first)*hourPx)
	for h := first; h <= last; h++ {
		fmt.Fprintf(&b, `<span style="top:%dpx">%02d:00</span>`, (h-first)*hourPx, h%24)
	}
	fmt.Fprintf(&b, `</div><ol class="day" style="height:%dpx">`, (last-first)*hourPx)
	for _, p := range timed {
		it := items[p.i]
		top := float64(p.sl.start-first*60)/60*hourPx + slotGap/2.0
		h := math.Max(float64(p.sl.end-p.sl.start)/60*hourPx-slotGap, minSlotPx)
		st := statusOf(it)
		short := ""
		if h < 56 {
			short = " short"
		}
		fmt.Fprintf(&b, `<li class="slot%s row-toggle s-%s" style="top:%.1fpx;height:%.1fpx;left:calc(100%% * %d / %d);width:calc(100%% / %d - %dpx)">%s<div class="sh"><b>%s</b><span class="meta num">%s</span></div>%s</li>`,
			short, orNone(st), top, h, p.lane, p.lanes, p.lanes, laneGap(p.lanes), srStatus(st), esc(it.Title), esc(clock(p.sl.start)+"–"+clock(p.sl.end)), smallIf(h >= 56, it.Text))
	}
	b.WriteString(`</ol></div>`)
	if len(loose) > 0 {
		b.WriteString(`<ul class="rows" data-k="unscheduled">`)
		for _, i := range loose {
			it := items[i]
			fmt.Fprintf(&b, `<li class="row row-toggle"><span class="mk" aria-hidden="true"></span><div class="rt"><b>%s</b>%s</div>%s</li>`, esc(it.Title), small(it.Text), meta("", it.Meta))
		}
		b.WriteString(`</ul>`)
	}
	return b.String()
}

// laneGap is the space between slots that share a time; a slot alone runs to the edge of the day.
func laneGap(lanes int) int {
	if lanes > 1 {
		return 6
	}
	return 0
}

// assignLanes puts slots that overlap in time side by side.
func assignLanes(ps []placed) {
	var laneEnd []int
	start := 0
	for i := range ps {
		if i > start && ps[i].sl.start >= maxEnd(ps[start:i]) {
			for j := start; j < i; j++ {
				ps[j].lanes = len(laneEnd)
			}
			start, laneEnd = i, nil
		}
		lane := -1
		for l, e := range laneEnd {
			if e <= ps[i].sl.start {
				lane = l
				break
			}
		}
		if lane < 0 {
			lane = len(laneEnd)
			laneEnd = append(laneEnd, 0)
		}
		laneEnd[lane] = ps[i].sl.end
		ps[i].lane = lane
	}
	for j := start; j < len(ps); j++ {
		ps[j].lanes = len(laneEnd)
	}
}

func maxEnd(ps []placed) int {
	m := 0
	for _, p := range ps {
		m = max(m, p.sl.end)
	}
	return m
}

// agendaBody lists what happens when, for a calendar screen whose items name no clock times.
func (c *mockCtx) agendaBody() string {
	var b strings.Builder
	b.WriteString(`<ol class="agenda" data-k="agenda">`)
	for _, it := range c.scr.Items {
		st := statusOf(it)
		fmt.Fprintf(&b, `<li class="row-toggle s-%s">%s<time>%s</time><div class="rt"><b>%s</b>%s</div></li>`, orNone(st), srStatus(st), esc(it.Meta), esc(it.Title), small(it.Text))
	}
	b.WriteString(`</ol>`)
	return b.String()
}

// --- chart: only for numbers ---

func money(v float64, unit string) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if v >= 1000 {
		whole, frac, _ := strings.Cut(s, ".")
		var out []byte
		for i, ch := range []byte(whole) {
			if i > 0 && (len(whole)-i)%3 == 0 {
				out = append(out, ',')
			}
			out = append(out, ch)
		}
		s = string(out)
		if frac != "" {
			s += "." + frac
		}
	}
	if unit == "%" {
		return s + "%"
	}
	return unit + s
}

func bar(pct float64, over bool, label string) string {
	cls := ""
	if over {
		cls = ` class="over"`
	}
	return fmt.Sprintf(`<div class="bar" role="img" aria-label="%s: %.0f%%"><i%s style="width:%.1f%%"></i></div>`, esc(label), pct, cls, math.Min(pct, 100))
}

func (c *mockCtx) chartBody() string {
	items := c.scr.Items
	qs, ok := quantities(items)
	var used, limit float64
	same, n, unit := true, 0, ""
	for i, q := range qs {
		if !ok[i] || !q.Ratio || q.Unit == "%" {
			continue
		}
		if n > 0 && q.Unit != unit {
			same = false
		}
		unit, used, limit, n = q.Unit, used+q.Value, limit+q.Max, n+1
	}
	var b strings.Builder
	b.WriteString(`<div class="fin">`)
	if same && n >= 2 {
		pct := 0.0
		if limit > 0 {
			pct = used / limit * 100
		}
		fmt.Fprintf(&b, `<div class="sum" data-k="total"><b>%s</b><span>of %s in total</span>%s</div>`, esc(money(used, unit)), esc(money(limit, unit)), bar(pct, used > limit, "Total"))
	}
	peak := 0.0
	for i, q := range qs {
		if ok[i] && !q.Ratio {
			peak = math.Max(peak, q.Value)
		}
	}
	b.WriteString(`<ul class="rows mtr" data-k="chart">`)
	for i, it := range items {
		q := qs[i]
		if !ok[i] {
			fmt.Fprintf(&b, `<li class="row row-toggle"><div class="rt"><b>%s</b>%s</div></li>`, esc(it.Title), small(it.Text))
			continue
		}
		whole := q.Max
		if !q.Ratio {
			whole = peak
		}
		pct := 0.0
		if whole > 0 {
			pct = q.Value / whole * 100
		}
		fmt.Fprintf(&b, `<li class="row row-toggle"><div class="rt"><div class="hd"><b>%s</b><span class="meta num">%s</span></div>%s%s</div></li>`,
			esc(it.Title), esc(it.Meta), small(it.Text), bar(pct, q.Ratio && q.Value > q.Max, it.Title))
	}
	b.WriteString(`</ul></div>`)
	return b.String()
}

// --- form: each item is a field ---

func (c *mockCtx) formBody() string {
	var b strings.Builder
	b.WriteString(`<div class="form" data-k="form">`)
	for _, it := range c.scr.Items {
		tall := ""
		if hasAny(words(it.Title), "message", "note", "comment", "description", "reflection", "details", "bio", "reason") {
			tall = " tall"
		}
		fmt.Fprintf(&b, `<div class="fld%s"><span class="lbl">%s</span><div class="inp">%s</div>%s</div>`, tall, esc(it.Title), esc(it.Meta), small(it.Text))
	}
	if c.scr.Cta != "" {
		fmt.Fprintf(&b, `<div class="acts"><button type="button" class="btn">%s</button></div>`, esc(c.scr.Cta))
	}
	b.WriteString(`</div>`)
	return b.String()
}

// --- detail: one thing in full, and what was said about it ---

func (c *mockCtx) detailBody() string {
	s := c.scr
	var b strings.Builder
	b.WriteString(`<article class="detail" data-k="detail"><div class="main-col">`)
	if s.Tagline != "" {
		fmt.Fprintf(&b, `<p class="prose">%s</p>`, esc(s.Tagline))
	}
	if len(s.Items) == 0 && s.Cta != "" {
		fmt.Fprintf(&b, `<div class="acts"><button type="button" class="btn">%s</button></div>`, esc(s.Cta))
	}
	b.WriteString(`</div>`)
	if len(s.Items) > 0 {
		title := "Related"
		if commentThread(s) {
			title = "Comments"
		}
		fmt.Fprintf(&b, `<section class="thread"><h2>%s</h2><ul class="rows">`, title)
		for _, it := range s.Items {
			initial := "•"
			if r := []rune(strings.TrimSpace(it.Meta)); len(r) > 0 {
				initial = strings.ToUpper(string(r[:1]))
			}
			st := statusOf(it)
			fmt.Fprintf(&b, `<li class="row row-toggle s-%s">%s<span class="av" aria-hidden="true">%s</span><div class="rt"><b>%s</b>%s</div>%s</li>`,
				orNone(st), srStatus(st), esc(initial), esc(it.Title), small(it.Text), meta(st, it.Meta))
		}
		b.WriteString(`</ul>`)
		if _, what, ok := creates(s.Cta); ok && title == "Comments" {
			fmt.Fprintf(&b, `<div class="compose">%s<span class="in">%s</span><button type="button" class="btn">%s</button></div>`, iconPlus, esc(composerHint("", what)), esc(s.Cta))
		} else if s.Cta != "" {
			fmt.Fprintf(&b, `<div class="acts"><button type="button" class="btn">%s</button></div>`, esc(s.Cta))
		}
		b.WriteString(`</section>`)
	}
	b.WriteString(`</article>`)
	return b.String()
}

// commentThread says whether a screen's items are what people said about the thing the screen shows.
func commentThread(s rolecontext.MockScreen) bool {
	return len(s.Items) > 0 && hasAny(words(s.Items[0].Title+" "+s.Items[0].Meta), "comment", "reply", "review", "question")
}

// --- cart: the lines about to be bought, and what they come to ---

func (c *mockCtx) cartBody() string {
	items := c.scr.Items
	var total float64
	unit, same := "", true
	for _, it := range items {
		q, _, ok := priceOf(it)
		if !ok {
			continue
		}
		if unit != "" && q.Unit != unit {
			same = false
		}
		unit, total = q.Unit, total+q.Value
	}
	var b strings.Builder
	b.WriteString(`<div class="cartwrap" data-k="cart"><ul class="rows">`)
	for _, it := range items {
		fmt.Fprintf(&b, `<li class="row row-toggle"><div class="rt"><b>%s</b>%s</div>%s</li>`, esc(it.Title), small(it.Text), priceTag(it, ""))
	}
	b.WriteString(`</ul><aside class="summary">`)
	if same && unit != "" {
		fmt.Fprintf(&b, `<div class="tot"><span class="lbl">Total</span><b class="num">%s</b></div>`, esc(money(total, unit)))
	}
	if cta := c.ctaButton("lg"); cta != "" {
		b.WriteString(cta)
	}
	b.WriteString(`</aside></div>`)
	return b.String()
}

// --- settings ---

func (c *mockCtx) settingsBody() string {
	var b strings.Builder
	b.WriteString(`<ul class="rows set" data-k="settings">`)
	for _, it := range c.scr.Items {
		ctl := ""
		switch strings.ToLower(strings.TrimSpace(it.Meta)) {
		case "on", "enabled", "yes", "true":
			ctl = `<span class="sw on" role="img" aria-label="On"></span>`
		case "off", "disabled", "no", "false":
			ctl = `<span class="sw" role="img" aria-label="Off"></span>`
		case "":
			ctl = `<span class="val" aria-hidden="true">›</span>`
		default:
			ctl = `<span class="val">` + esc(it.Meta) + ` ›</span>`
		}
		fmt.Fprintf(&b, `<li class="row row-toggle"><div class="rt"><b>%s</b>%s</div>%s</li>`, esc(it.Title), small(it.Text), ctl)
	}
	b.WriteString(`</ul>`)
	return b.String()
}

// --- feed: a blog's posts, the first one larger ---

func (c *mockCtx) feedBody() string {
	items := c.scr.Items
	if len(items) == 0 {
		return ""
	}
	var b strings.Builder
	rest := items
	if len(items) >= 3 {
		f := items[0]
		fmt.Fprintf(&b, `<article class="feat row-toggle" data-k="featured">%s<h2>%s</h2>%s<span class="more">%s%s</span></article>`, feedMeta(f), esc(f.Title), pText(f.Text, "lede"), esc(cmpStr(c.scr.Cta, "Read post")), iconArrow)
		rest = items[1:]
	}
	b.WriteString(`<div class="posts" data-k="posts">`)
	for _, it := range rest {
		fmt.Fprintf(&b, `<article class="post row-toggle">%s<h3>%s</h3>%s</article>`, feedMeta(it), esc(it.Title), pText(it.Text, "lede"))
	}
	b.WriteString(`</div>`)
	return b.String()
}

func feedMeta(it rolecontext.MockItem) string {
	if it.Meta == "" {
		return ""
	}
	return `<p class="eyb">` + esc(it.Meta) + `</p>`
}

var numericRe = regexp.MustCompile(`^[\s$€£¥\d.,:/–\-%+]+$`)

// numeric says whether a meta is a number, a price, a time or a year: what mono is for.
func numeric(m string) bool {
	return numericRe.MatchString(m) && strings.ContainsAny(m, "0123456789")
}
