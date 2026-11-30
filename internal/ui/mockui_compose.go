package ui

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// composeScreen draws the content of one screen of an app: a header and whatever the screen's layout calls for.
// Every number on the page comes from the spec; nothing is drawn to fill room.
func (c *mockCtx) composeScreen() string {
	s := c.scr
	layout := layoutOf(s)
	var b strings.Builder
	verb, what, quickAdd := creates(s.Cta)
	composer := quickAdd && layout == layoutList
	fmt.Fprintf(&b, `<div class="page" data-layout="%s">`, layout)
	b.WriteString(c.pageHeader(layout, !composer))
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
	default:
		if composer {
			fmt.Fprintf(&b, `<div class="compose" data-k="compose"><span class="in">%s</span><button type="button" class="btn">%s</button></div>`,
				esc(composerHint(verb, what)), esc(s.Cta))
		}
		b.WriteString(c.listBody())
	}
	b.WriteString(`</div>`)
	return b.String()
}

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
	if withCta && s.Cta != "" && layout != layoutForm {
		fmt.Fprintf(&b, `<div class="ph-a"><button type="button" class="btn">%s</button></div>`, esc(s.Cta))
	}
	b.WriteString(`</header><div class="plum" aria-hidden="true"></div>`)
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

func (c *mockCtx) emoji(it rolecontext.MockItem) string {
	if it.Emoji == "" {
		return ""
	}
	return `<span class="em" aria-hidden="true">` + esc(it.Emoji) + `</span>`
}

func chip(meta string) string {
	if meta == "" {
		return ""
	}
	return `<span class="chip">` + esc(meta) + `</span>`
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
			mark = "✓"
		}
		sr := ""
		if w := statusWord(st); w != "" {
			sr = `<span class="sr">` + w + `. </span>`
		}
		fmt.Fprintf(&b, `<li class="row row-toggle s-%s">%s<span class="mk" aria-hidden="true">%s</span><div class="rt"><b>%s%s</b>%s</div>%s</li>`,
			orNone(st), sr, mark, c.emoji(it), esc(it.Title), small(it.Text), chip(it.Meta))
	}
	b.WriteString(`</ul>`)
	return b.String()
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

// --- board ---

func (c *mockCtx) boardBody() string {
	items := c.scr.Items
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
	matrix := hasAny(screenWords(c.scr), "matrix", "quadrant") && len(heads) <= 4
	cls := "cols"
	if matrix {
		cls += " mx"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="%s" data-k="board">`, cls)
	for g, head := range heads {
		hot := ""
		if hasAny(words(head), "first", "urgent", "now", "overdue", "blocked", "today") {
			hot = " hot"
		}
		fmt.Fprintf(&b, `<section class="col%s"><h3><span>%s</span><span class="n">%d</span></h3><ul>`, hot, esc(head), len(members[g]))
		for _, i := range members[g] {
			it := items[i]
			_, rest := groupOf(it)
			st := statusOf(it)
			fmt.Fprintf(&b, `<li class="card row-toggle s-%s"><b>%s%s</b>%s%s</li>`, orNone(st), c.emoji(it), esc(it.Title), small(it.Text), chip(rest))
		}
		b.WriteString(`</ul></section>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

// --- calendar ---

const (
	hourPx    = 64
	maxSpanHr = 14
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
	assignLanes(timed)
	var b strings.Builder
	fmt.Fprintf(&b, `<div class="cal" data-k="calendar" style="--hh:%dpx"><div class="hrs" style="height:%dpx" aria-hidden="true">`, hourPx, (last-first)*hourPx)
	for h := first; h <= last; h++ {
		fmt.Fprintf(&b, `<span style="top:%dpx">%02d:00</span>`, (h-first)*hourPx, h%24)
	}
	fmt.Fprintf(&b, `</div><ol class="day" style="height:%dpx"><li class="rail" aria-hidden="true"></li>`, (last-first)*hourPx)
	for _, p := range timed {
		it := items[p.i]
		top := float64(p.sl.start-first*60) / 60 * hourPx
		h := math.Max(float64(p.sl.end-p.sl.start)/60*hourPx, 30)
		st := statusOf(it)
		fmt.Fprintf(&b, `<li class="slot row-toggle s-%s" style="top:%.0fpx;height:%.0fpx;left:calc(1.6rem + (100%% - 2rem) * %d / %d);width:calc((100%% - 2rem) / %d - 4px)"><i class="pt" aria-hidden="true"></i><div class="sh"><b>%s%s</b><span class="chip">%s</span></div>%s</li>`,
			orNone(st), top, h, p.lane, p.lanes, p.lanes, c.emoji(it), esc(it.Title), esc(clock(p.sl.start)+"–"+clock(p.sl.end)), smallIf(h >= 52, it.Text))
	}
	b.WriteString(`</ol></div>`)
	if len(loose) > 0 {
		b.WriteString(`<ul class="rows" data-k="unscheduled">`)
		for _, i := range loose {
			it := items[i]
			fmt.Fprintf(&b, `<li class="row row-toggle"><span class="mk" aria-hidden="true"></span><div class="rt"><b>%s%s</b>%s</div>%s</li>`, c.emoji(it), esc(it.Title), small(it.Text), chip(it.Meta))
		}
		b.WriteString(`</ul>`)
	}
	return b.String()
}

func smallIf(ok bool, t string) string {
	if !ok {
		return ""
	}
	return small(t)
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
		fmt.Fprintf(&b, `<li class="row-toggle s-%s"><time>%s</time><i class="pt" aria-hidden="true"></i><div class="rt"><b>%s%s</b>%s</div></li>`, orNone(st), esc(it.Meta), c.emoji(it), esc(it.Title), small(it.Text))
	}
	b.WriteString(`</ol>`)
	return b.String()
}

// --- chart: only for numbers ---

func money(v float64, unit string) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if v >= 1000 {
		whole, frac, _ := strings.Cut(strconv.FormatFloat(v, 'f', -1, 64), ".")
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

func (c *mockCtx) chartBody() string {
	items := c.scr.Items
	qs, ok := quantities(items)
	var b strings.Builder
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
	if same && n >= 2 {
		fmt.Fprintf(&b, `<div class="sum" data-k="total"><b>%s</b><span>of %s in total</span></div>`, esc(money(used, unit)), esc(money(limit, unit)))
	}
	peak := 0.0
	for i, q := range qs {
		if ok[i] && !q.Ratio {
			peak = math.Max(peak, q.Value)
		}
	}
	b.WriteString(`<ul class="mtr" data-k="chart">`)
	for i, it := range items {
		q := qs[i]
		if !ok[i] {
			fmt.Fprintf(&b, `<li class="row-toggle"><div class="hd"><b>%s%s</b></div>%s</li>`, c.emoji(it), esc(it.Title), small(it.Text))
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
		cls := ""
		if q.Ratio && q.Value > q.Max {
			cls = " over"
		}
		fmt.Fprintf(&b, `<li class="row-toggle"><div class="hd"><b>%s%s</b><span class="chip">%s</span></div>%s<div class="bar" role="img" aria-label="%s: %.0f%%"><i class="%s" style="width:%.1f%%"></i></div></li>`,
			c.emoji(it), esc(it.Title), esc(it.Meta), small(it.Text), esc(it.Title), pct, strings.TrimSpace(cls), math.Min(pct, 100))
	}
	b.WriteString(`</ul>`)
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
		fmt.Fprintf(&b, `<div class="fld%s"><span class="lbl">%s%s</span><div class="inp">%s</div>%s</div>`, tall, c.emoji(it), esc(it.Title), esc(it.Meta), small(it.Text))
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
	b.WriteString(`<article class="detail" data-k="detail">`)
	if s.Tagline != "" {
		fmt.Fprintf(&b, `<p class="prose">%s</p>`, esc(s.Tagline))
	}
	if len(s.Items) > 0 {
		title := "Related"
		if hasAny(words(s.Items[0].Title+" "+s.Items[0].Meta), "comment", "reply", "review", "question") {
			title = "Comments"
		}
		fmt.Fprintf(&b, `<section class="thread"><h2>%s</h2><ul>`, title)
		for _, it := range s.Items {
			initial := "•"
			if r := []rune(strings.TrimSpace(it.Meta)); len(r) > 0 {
				initial = strings.ToUpper(string(r[0]))
			}
			st := statusOf(it)
			fmt.Fprintf(&b, `<li class="cmt row-toggle s-%s"><span class="av" aria-hidden="true">%s</span><div class="rt"><b>%s</b>%s%s</div></li>`, orNone(st), esc(initial), esc(it.Title), small(it.Text), chip(it.Meta))
		}
		b.WriteString(`</ul>`)
		if _, what, ok := creates(s.Cta); ok && title == "Comments" {
			fmt.Fprintf(&b, `<div class="compose"><span class="in">%s</span><button type="button" class="btn">%s</button></div>`, esc(composerHint("", what)), esc(s.Cta))
		} else if s.Cta != "" {
			fmt.Fprintf(&b, `<div class="acts"><button type="button" class="btn">%s</button></div>`, esc(s.Cta))
		}
		b.WriteString(`</section>`)
	} else if s.Cta != "" {
		fmt.Fprintf(&b, `<div class="acts"><button type="button" class="btn">%s</button></div>`, esc(s.Cta))
	}
	b.WriteString(`</article>`)
	return b.String()
}

// --- settings ---

func (c *mockCtx) settingsBody() string {
	var b strings.Builder
	b.WriteString(`<ul class="set" data-k="settings">`)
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
		fmt.Fprintf(&b, `<li class="row-toggle"><div class="rt"><b>%s%s</b>%s</div>%s</li>`, c.emoji(it), esc(it.Title), small(it.Text), ctl)
	}
	b.WriteString(`</ul>`)
	return b.String()
}
