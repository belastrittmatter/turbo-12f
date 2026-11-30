package ui

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// How one screen of an app is composed is decided here, from what the screen is for: its name, its words and the
// shape of its items. A to-do list is a list, a schedule a calendar, a form a set of fields, and a chart is only
// drawn when the items carry numbers. The decision is deterministic: the same spec always draws the same page.

const (
	layoutList     = "list"
	layoutForm     = "form"
	layoutDetail   = "detail"
	layoutCalendar = "calendar"
	layoutBoard    = "board"
	layoutSettings = "settings"
	layoutChart    = "chart"
	layoutCart     = "cart" // derived only: the lines a person is about to buy, with their total
	layoutFeed     = "feed" // a blog's list of posts: never named by the factory, drawn for the blog template's list screens
)

// words splits a text into lower-case words, so "Sign-up & RSVP" is sign, up, rsvp.
func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		out[w] = true
		out[strings.TrimSuffix(w, "s")] = true
	}
	return out
}

// exactWords splits a text into lower-case words as written, so "Products" is not "Product".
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

// screenWords are the words that say what a screen is: its id and its name. A headline is the project's own voice
// ("Write it once. Find it in a second.") and says nothing about the screen's shape.
func screenWords(s rolecontext.MockScreen) map[string]bool {
	return words(s.ID + " " + s.Name)
}

// --- quantities: numbers an item carries in its meta ---

type quantity struct {
	Value, Max float64
	Unit       string // a currency symbol, "%", or ""
	Ratio      bool   // "used / limit" or a percentage: there is a whole to measure against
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

// quantityOf reads the number in a meta: "$1,120 / $1,500 limit", "64%", "42 guests". Dates, times and words are
// not quantities.
func quantityOf(meta string) (quantity, bool) {
	if m := ratioRe.FindStringSubmatch(meta); m != nil {
		spaced := strings.Contains(meta, " / ") || strings.Contains(meta, " of ")
		if !spaced && m[1] == "" && m[4] == "" && m[3] != "%" {
			return quantity{}, false // 11/28 is a date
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

// quantities reads every item's meta; ok marks the items that carry a number.
func quantities(items []rolecontext.MockItem) (qs []quantity, ok []bool) {
	qs, ok = make([]quantity, len(items)), make([]bool, len(items))
	for i, it := range items {
		qs[i], ok[i] = quantityOf(it.Meta)
	}
	return qs, ok
}

// quantitative says whether a screen's data is numbers worth drawing: most items measure something against a
// whole (a limit, a percentage), or the page is about numbers and most items carry one.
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

// --- times: calendar slots ---

var (
	timeRangeRe = regexp.MustCompile(`^\s*(\d{1,2}):(\d{2})\s*(?:–|—|-|to)\s*(\d{1,2}):(\d{2})`)
	timeOneRe   = regexp.MustCompile(`^\s*(\d{1,2}):(\d{2})\b`)
)

// A slot is named by the time the meta starts with: "09:00 – 11:00". A meta that merely mentions a time ("Done · 09:00")
// is a status, not a place on a day.

// slot is a time on a day, in minutes since midnight; end is zero when the item names one time only.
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

// --- groups: the first part of a meta, before the middle dot ---

var monthRe = regexp.MustCompile(`(?i)^(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.?\s+\d|^\d`)

// groupOf is the column an item belongs to: "Do first" in "Do first · Important and urgent".
func groupOf(it rolecontext.MockItem) (head, rest string) {
	h, r, found := strings.Cut(it.Meta, "·")
	h = strings.TrimSpace(h)
	if !found || h == "" || monthRe.MatchString(h) || len([]rune(h)) > 24 {
		return "", strings.TrimSpace(it.Meta)
	}
	return h, strings.TrimSpace(r)
}

// groups lists the columns in the order they first appear and the item indexes in each. It is nil unless every
// item names one.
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

// --- the Eisenhower matrix: four quadrants, whichever of them the factory filled ---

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

// matrixShaped says whether a board is the four quadrants: the page says so, or every group is a quadrant's name.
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

// --- status: what an item says about itself ---

const (
	statusNone   = ""
	statusDone   = "done"   // finished: the chequered flag
	statusNow    = "now"    // needs a person now: the kerb
	statusBad    = "bad"    // failed, overdue, blocked: the danger kerb
	statusActive = "active" // under way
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

// --- the decision ---

var (
	settingsWords = []string{"setting", "preference", "notification", "privacy", "configuration", "option", "account", "integration", "billing"}
	calendarWords = []string{"schedule", "calendar", "agenda", "timetable", "timeline", "itinerary", "appointment", "booking", "week", "planner"}
	boardWords    = []string{"board", "kanban", "pipeline", "backlog", "matrix", "quadrant", "sprint", "column"}
	formWords     = []string{"new", "add", "create", "compose", "write", "edit", "form", "signup", "register", "rsvp", "checkout", "contact", "apply", "request", "submit", "log", "login", "signin", "invite"}
	detailWords   = []string{"detail", "post", "article", "product", "order", "ticket", "recipe", "invoice", "thread", "profile", "entry", "case", "study"}
	cartWords     = []string{"cart", "basket", "bag"}
)

// layoutOf is how a screen is composed: the layout the factory named, or the one its words and items call for.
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
	// One thing in full: "Product" or "Case study", not "Products" (a list of them).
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

// composedOutsideItsFamily says whether a screen of a page-family template (landing, portfolio, blog, shop) is drawn
// as an app screen instead of the family's signature page: the factory asked for a layout, or the screen is one
// thing in full, a form or preferences, which no signature page has.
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

// creates reports whether a button's words start something new: "Add weekly task" is a quick add, "Read the post" is not.
func creates(cta string) (verb, what string, ok bool) {
	v, rest, _ := strings.Cut(strings.TrimSpace(cta), " ")
	switch strings.ToLower(v) {
	case "add", "new", "create", "log", "write", "compose", "post", "start", "invite":
		return v, strings.TrimSpace(rest), true
	}
	return "", "", false
}
