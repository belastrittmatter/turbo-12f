package ui

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

const (
	layoutList     = "list"
	layoutForm     = "form"
	layoutDetail   = "detail"
	layoutCalendar = "calendar"
	layoutBoard    = "board"
	layoutSettings = "settings"
	layoutChart    = "chart"
	layoutCart     = "cart"
	layoutFeed     = "feed"
)

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		out[w] = true
		out[strings.TrimSuffix(w, "s")] = true
	}
	return out
}

func exactWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		out[w] = true
	}
	return out
}

func hasAny(w map[string]bool, any ...string) bool {
	for _, a := range any {
		if w[a] {
			return true
		}
	}
	return false
}

func screenWords(s rolecontext.MockScreen) map[string]bool {
	return words(s.ID + " " + s.Name)
}

type quantity struct {
	Value, Max float64
	Unit       string
	Ratio      bool
}

var (
	ratioRe   = regexp.MustCompile(`^\s*([$€£¥]?)\s*(\d[\d,]*(?:\.\d+)?)\s*([kKmM%]?)\s*(?:/|of)\s*([$€£¥]?)\s*(\d[\d,]*(?:\.\d+)?)\s*([kKmM%]?)`)
	percentRe = regexp.MustCompile(`^\s*(\d+(?:\.\d+)?)\s*%`)
	numberRe  = regexp.MustCompile(`^\s*([$€£¥]?)\s*(\d[\d,]*(?:\.\d+)?)\s*([kKmM]?)(?:\s+[A-Za-z][A-Za-z ]{0,14})?\s*$`)
)

func parseNumber(n, suffix string) float64 {
	v, err := strconv.ParseFloat(strings.ReplaceAll(n, ",", ""), 64)
	if err != nil {
		return 0
	}
	switch strings.ToLower(suffix) {
	case "k":
		v *= 1e3
	case "m":
		v *= 1e6
	}
	return v
}

func quantityOf(meta string) (quantity, bool) {
	if m := ratioRe.FindStringSubmatch(meta); m != nil {
		spaced := strings.Contains(meta, " / ") || strings.Contains(meta, " of ")
		if !spaced && m[1] == "" && m[4] == "" && m[3] != "%" {
			return quantity{}, false
		}
		unit := m[1]
		if unit == "" {
			unit = m[4]
		}
		q := quantity{Value: parseNumber(m[2], m[3]), Max: parseNumber(m[5], m[6]), Unit: unit, Ratio: true}
		return q, q.Max > 0
	}
	if m := percentRe.FindStringSubmatch(meta); m != nil {
		return quantity{Value: parseNumber(m[1], ""), Max: 100, Unit: "%", Ratio: true}, true
	}
	if m := numberRe.FindStringSubmatch(meta); m != nil {
		return quantity{Value: parseNumber(m[2], m[3]), Unit: m[1]}, true
	}
	return quantity{}, false
}

var chartWords = []string{"budget", "usage", "analytic", "analytics", "report", "stat", "statistic", "metric", "spend", "spending", "revenue",
	"sale", "progress", "insight", "performance", "expense", "income", "total", "trend", "stats"}

func quantities(items []rolecontext.MockItem) (qs []quantity, ok []bool) {
	qs, ok = make([]quantity, len(items)), make([]bool, len(items))
	for i, it := range items {
		qs[i], ok[i] = quantityOf(it.Meta)
	}
	return qs, ok
}

func quantitative(s rolecontext.MockScreen) bool {
	qs, ok := quantities(s.Items)
	n, strong, weak := len(s.Items), 0, 0
	for i := range qs {
		if !ok[i] {
			continue
		}
		weak++
		if qs[i].Ratio {
			strong++
		}
	}
	if strong >= 2 && strong*10 >= n*6 {
		return true
	}
	return weak >= 3 && weak*10 >= n*6 && hasAny(screenWords(s), chartWords...)
}

var (
	timeRangeRe = regexp.MustCompile(`^\s*(\d{1,2}):(\d{2})\s*(?:–|—|-|to)\s*(\d{1,2}):(\d{2})`)
	timeOneRe   = regexp.MustCompile(`^\s*(\d{1,2}):(\d{2})\b`)
)

type slot struct{ start, end int }

func minutes(h, m string) int {
	hh, _ := strconv.Atoi(h)
	mm, _ := strconv.Atoi(m)
	return hh*60 + mm
}

func slotOf(meta string) (slot, bool) {
	if m := timeRangeRe.FindStringSubmatch(meta); m != nil {
		s := slot{minutes(m[1], m[2]), minutes(m[3], m[4])}
		if s.start < 24*60 && s.end > s.start && s.end <= 24*60 {
			return s, true
		}
		return slot{}, false
	}
	if m := timeOneRe.FindStringSubmatch(meta); m != nil {
		s := slot{start: minutes(m[1], m[2])}
		return s, s.start < 24*60
	}
	return slot{}, false
}

func timedItems(items []rolecontext.MockItem) int {
	n := 0
	for _, it := range items {
		if _, ok := slotOf(it.Meta); ok {
			n++
		}
	}
	return n
}

var monthRe = regexp.MustCompile(`(?i)^(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?\s+\d|^\d`)

func groupOf(it rolecontext.MockItem) (head, rest string) {
	h, r, found := strings.Cut(it.Meta, "·")
	h = strings.TrimSpace(h)
	if !found || h == "" || monthRe.MatchString(h) || len([]rune(h)) > 24 {
		return "", strings.TrimSpace(it.Meta)
	}
	return h, strings.TrimSpace(r)
}

func groups(items []rolecontext.MockItem) (heads []string, members [][]int) {
	at := map[string]int{}
	for i, it := range items {
		h, _ := groupOf(it)
		if h == "" {
			return nil, nil
		}
		k := strings.ToLower(h)
		g, seen := at[k]
		if !seen {
			g = len(heads)
			at[k] = g
			heads = append(heads, h)
			members = append(members, nil)
		}
		members[g] = append(members[g], i)
	}
	return heads, members
}

func boardShaped(items []rolecontext.MockItem) bool {
	heads, members := groups(items)
	if len(heads) < 2 || len(heads) > 5 || len(items) < 4 {
		return false
	}
	for _, m := range members {
		if len(m) > 1 {
			return true
		}
	}
	return false
}

type quadrant struct {
	Name, Axes string
	Aliases    []string
}

var quadrants = [4]quadrant{
	{"Do first", "Important · Urgent", []string{"do first", "do", "do now", "now"}},
	{"Schedule", "Important · Not urgent", []string{"schedule", "plan", "decide"}},
	{"Delegate", "Not important · Urgent", []string{"delegate"}},
	{"Eliminate", "Not important · Not urgent", []string{"eliminate", "delete", "drop", "skip"}},
}

func quadrantOf(head string) int {
	h := strings.ToLower(strings.TrimSpace(head))
	for i, q := range quadrants {
		for _, a := range q.Aliases {
			if h == a {
				return i
			}
		}
	}
	return -1
}

func matrixShaped(s rolecontext.MockScreen) bool {
	heads, _ := groups(s.Items)
	for _, h := range heads {
		if quadrantOf(h) < 0 {
			return false
		}
	}
	if len(heads) == 0 {
		return false
	}
	return hasAny(screenWords(s), "matrix", "quadrant", "eisenhower") || len(heads) >= 3
}

const (
	statusNone   = ""
	statusDone   = "done"
	statusNow    = "now"
	statusBad    = "bad"
	statusActive = "active"
)

var (
	doneWords   = []string{"done", "complete", "completed", "approved", "paid", "shipped", "delivered", "published", "resolved", "merged", "finished", "sent", "booked", "confirmed"}
	nowWords    = []string{"urgent", "waiting", "pending", "unanswered"}
	badWords    = []string{"overdue", "blocked", "failed", "late", "expired", "unpaid", "rejected", "error"}
	activeWords = []string{"partial", "started", "doing", "ongoing", "progress", "draft", "scheduled"}
)

func statusOf(it rolecontext.MockItem) string {
	w := words(it.Meta + " " + it.Title)
	if strings.Contains(it.Emoji, "✅") || hasAny(w, doneWords...) {
		return statusDone
	}
	if hasAny(w, badWords...) {
		return statusBad
	}
	if strings.Contains(strings.ToLower(it.Meta), "do first") || hasAny(w, nowWords...) {
		return statusNow
	}
	if hasAny(w, activeWords...) {
		return statusActive
	}
	return statusNone
}

var (
	settingsWords = []string{"setting", "preference", "notification", "privacy", "configuration", "option", "account", "integration", "billing"}
	calendarWords = []string{"schedule", "calendar", "agenda", "timetable", "timeline", "itinerary", "appointment", "booking", "week", "planner"}
	boardWords    = []string{"board", "kanban", "pipeline", "backlog", "matrix", "quadrant", "sprint", "column"}
	formWords     = []string{"new", "add", "create", "compose", "write", "edit", "form", "signup", "register", "rsvp", "checkout", "contact", "apply", "request", "submit", "log", "login", "signin", "invite"}
	detailWords   = []string{"detail", "post", "article", "product", "order", "ticket", "recipe", "invoice", "thread", "profile", "entry", "case", "study"}
	cartWords     = []string{"cart", "basket", "bag"}
)

func layoutOf(s rolecontext.MockScreen) string {
	w := screenWords(s)
	switch s.Layout {
	case layoutChart:
		if quantitative(s) {
			return layoutChart
		}
	case layoutCalendar:
		return layoutCalendar
	case layoutBoard:
		return layoutBoard
	case layoutForm:
		if len(s.Items) > 0 {
			return layoutForm
		}
	case layoutList, layoutDetail, layoutSettings:
		return s.Layout
	}
	if hasAny(w, cartWords...) && pricedCount(s.Items) > 0 {
		return layoutCart
	}
	if hasAny(exactWords(s.ID+" "+s.Name), detailWords...) {
		return layoutDetail
	}
	if quantitative(s) {
		return layoutChart
	}
	if hasAny(w, settingsWords...) && len(s.Items) > 0 {
		return layoutSettings
	}
	if hasAny(w, calendarWords...) && len(s.Items) > 0 || timedItems(s.Items) >= 2 && timedItems(s.Items)*2 >= len(s.Items) {
		return layoutCalendar
	}
	if hasAny(w, boardWords...) && len(s.Items) > 1 || boardShaped(s.Items) {
		return layoutBoard
	}
	if hasAny(w, formWords...) && len(s.Items) > 0 {
		return layoutForm
	}
	return layoutList
}

func composedOutsideItsFamily(s rolecontext.MockScreen) bool {
	if s.Layout != "" {
		return true
	}
	switch layoutOf(s) {
	case layoutDetail, layoutForm, layoutSettings:
		return true
	}
	return false
}

func creates(cta string) (verb, what string, ok bool) {
	v, rest, _ := strings.Cut(strings.TrimSpace(cta), " ")
	switch strings.ToLower(v) {
	case "add", "new", "create", "log", "write", "compose", "post", "start", "invite":
		return v, strings.TrimSpace(rest), true
	}
	return "", "", false
}
