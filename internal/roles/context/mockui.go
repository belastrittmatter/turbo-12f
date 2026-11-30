package rolecontext

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/schema"
)

// The mock UI is the picture the person approves before anything is built. The factory picks one template that
// fits what the person asked for (a New Year countdown is not a dashboard), gives it a palette, a mood and the
// words each screen shows; the UI server renders it as a sandboxed, self-contained page.

const (
	TemplateCountdown = "countdown"
	TemplateLanding   = "landing"
	TemplateMobileApp = "mobile-app"
	TemplateGame      = "game"
	TemplatePortfolio = "portfolio"
	TemplateBlog      = "blog"
	TemplateEcommerce = "ecommerce"
	TemplateDashboard = "dashboard"
)

// MockTemplates lists the templates the factory may choose from, in the order the prompt describes them.
var MockTemplates = []string{
	TemplateCountdown, TemplateLanding, TemplateMobileApp, TemplateGame,
	TemplatePortfolio, TemplateBlog, TemplateEcommerce, TemplateDashboard,
}

// MockLayouts are the ways one screen of an app (dashboard or mobile-app template) is composed. A screen that names
// none is composed from its words: a to-do list is a list, a schedule is a calendar, a budget with limits is a chart.
var MockLayouts = []string{"list", "form", "detail", "calendar", "board", "settings", "chart"}

// MockMoods are the decorative motifs a template draws with SVG and gradients.
var MockMoods = []string{"festive", "playful", "calm", "bold", "elegant", "techy", "warm", "dark"}

// MockFonts are system font stacks (the mock loads nothing from the network).
var MockFonts = []string{"sans", "serif", "mono", "rounded", "display"}

const (
	maxMockScreens = 6
	maxMockItems   = 8
)

type MockTheme struct {
	Background string `json:"background"`
	Surface    string `json:"surface"`
	Text       string `json:"text"`
	Muted      string `json:"muted"`
	Primary    string `json:"primary"`
	Secondary  string `json:"secondary"`
	Accent     string `json:"accent"`
}

type MockItem struct {
	Title string `json:"title"`
	Text  string `json:"text,omitempty"`
	Meta  string `json:"meta,omitempty"`
	Emoji string `json:"emoji,omitempty"`
}

type MockScreen struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Eyebrow  string     `json:"eyebrow,omitempty"`
	Headline string     `json:"headline"`
	Tagline  string     `json:"tagline,omitempty"`
	Cta      string     `json:"cta,omitempty"`
	Target   string     `json:"target,omitempty"`
	Layout   string     `json:"layout,omitempty"`
	Items    []MockItem `json:"items,omitempty"`
}

type MockUISpec struct {
	Template string       `json:"template"`
	Mood     string       `json:"mood"`
	Font     string       `json:"font"`
	Brand    string       `json:"brand"`
	Theme    MockTheme    `json:"theme"`
	Screens  []MockScreen `json:"screens"`
}

var hexColor = `^#[0-9a-fA-F]{6}$`

var hexColorRe = regexp.MustCompile(hexColor)

var mockUISchema = func() schema.S {
	color := func(role string) schema.S {
		return schema.Described(schema.Pattern(hexColor), role+" as #RRGGBB")
	}
	item := schema.Object(map[string]any{
		"title": schema.Text(),
		"text":  schema.String(),
		"meta":  schema.Described(schema.String(), "a small detail: a price, a date, a score, a tag"),
		"emoji": schema.Described(schema.String(), "one emoji that illustrates the item"),
	}, "title")
	screen := schema.Object(map[string]any{
		"id":       schema.Described(schema.Pattern(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`), "the glossary screen id this mock page shows"),
		"name":     schema.Text(),
		"eyebrow":  schema.Described(schema.String(), "a few words above the headline"),
		"headline": schema.Described(schema.Text(), "the big words on the page, in the project's own voice"),
		"tagline":  schema.String(),
		"cta":      schema.Described(schema.String(), "the main button's words"),
		"target": schema.Described(schema.String(),
			"countdown only: the moment being counted down to, as 2027-01-01T00:00:00 (local time) or a date 2027-01-01"),
		"layout": schema.Described(schema.Enum(MockLayouts...),
			"app templates only: how this page is composed: list (tasks, rows), form (fields to fill in; each item is one field), detail (one thing in full, with its thread), calendar (items with a time in meta), board (items grouped by the first part of meta, before the middle dot), settings (rows of preferences), chart (only when every item's meta is a number, a percentage or used / limit). Leave it out and the UI decides from the page's words"),
		"items": schema.Described(schema.Array(item, maxMockItems), "cards, posts, products, projects, stats, levels or rows that fill the page"),
	}, "id", "name", "headline")
	return schema.Object(map[string]any{
		"template": schema.Described(schema.Enum(MockTemplates...), "the layout family that fits the request"),
		"mood":     schema.Described(schema.Enum(MockMoods...), "picks the decorations drawn on the page"),
		"font":     schema.Described(schema.Enum(MockFonts...), "the type style"),
		"brand":    schema.Described(schema.Text(), "the project's name as the page shows it"),
		"theme": schema.Object(map[string]any{
			"background": color("page background"), "surface": color("card background"), "text": color("text"), "muted": color("quiet text"),
			"primary": color("main brand color"), "secondary": color("second brand color"), "accent": color("highlight color"),
		}, "background", "surface", "text", "muted", "primary", "secondary", "accent"),
		"screens": schema.NonEmptyArray(screen),
	}, "template", "mood", "font", "brand", "theme", "screens")
}()

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}

// ParseMockTarget reads the countdown moment a screen names.
func ParseMockTarget(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04", "2006-01-02", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func luminance(hexRGB string) float64 {
	channel := func(s string) float64 {
		v, _ := strconv.ParseUint(s, 16, 8)
		c := float64(v) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	h := strings.TrimPrefix(hexRGB, "#")
	return 0.2126*channel(h[0:2]) + 0.7152*channel(h[2:4]) + 0.0722*channel(h[4:6])
}

// Contrast is the WCAG contrast ratio of two #RRGGBB colors.
func Contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// checkMockUI trims the words to the room a page has and refuses what a person could not read.
func checkMockUI(m *MockUISpec) error {
	m.Brand = clip(m.Brand, 40)
	t := m.Theme
	for role, pair := range map[string][2]string{"text on background": {t.Text, t.Background}, "text on surface": {t.Text, t.Surface}} {
		if !hexColorRe.MatchString(pair[0]) || !hexColorRe.MatchString(pair[1]) {
			return fmt.Errorf("mock_ui.theme: colors are #RRGGBB")
		}
		if c := Contrast(pair[0], pair[1]); c < 4.5 {
			return fmt.Errorf("mock_ui.theme: %s has contrast %.1f:1; pick colors with at least 4.5:1", role, c)
		}
	}
	if c := Contrast(t.Muted, t.Background); c < 3 {
		return fmt.Errorf("mock_ui.theme: muted text on background has contrast %.1f:1; pick at least 3:1", c)
	}
	if len(m.Screens) > maxMockScreens {
		return fmt.Errorf("mock_ui.screens: at most %d screens; mock the most important pages", maxMockScreens)
	}
	seen := map[string]bool{}
	for i := range m.Screens {
		s := &m.Screens[i]
		if seen[s.ID] {
			return fmt.Errorf("mock_ui.screens[%d].id: %q is used twice", i, s.ID)
		}
		seen[s.ID] = true
		s.Name, s.Eyebrow = clip(s.Name, 30), clip(s.Eyebrow, 48)
		s.Headline, s.Tagline, s.Cta = clip(s.Headline, 90), clip(s.Tagline, 200), clip(s.Cta, 28)
		s.Target = strings.TrimSpace(s.Target)
		if s.Layout != "" && !slices.Contains(MockLayouts, s.Layout) {
			return fmt.Errorf("mock_ui.screens[%d].layout: %q is not one of %s", i, s.Layout, strings.Join(MockLayouts, ", "))
		}
		if s.Target != "" {
			if _, ok := ParseMockTarget(s.Target); !ok {
				return fmt.Errorf("mock_ui.screens[%d].target: %q is not a date like 2027-01-01 or 2027-01-01T00:00:00", i, s.Target)
			}
		}
		if len(s.Items) > maxMockItems {
			return fmt.Errorf("mock_ui.screens[%d].items: at most %d items", i, maxMockItems)
		}
		for j := range s.Items {
			it := &s.Items[j]
			it.Title, it.Text, it.Meta = clip(it.Title, 60), clip(it.Text, 160), clip(it.Meta, 60)
			it.Emoji = clip(it.Emoji, 8)
		}
	}
	return nil
}

// --- comments on the mock: pins the person drops on the page ---

// Events that carry the person's pins. They are folded, in order, into the list of comments.
const (
	EvMockComment   = "mock-ui-comment"
	EvMockResolved  = "mock-ui-comment-resolved"
	EvMockDeleted   = "mock-ui-comment-deleted"
	EvMockSubmitted = "mock-ui-comments-submitted"
	EvMockAddressed = "mock-ui-comments-addressed"
)

const maxMockComments = 60

type MockComment struct {
	ID       string  `json:"id"`
	N        int     `json:"n"`
	Screen   string  `json:"screen"`
	Device   string  `json:"device"`
	Selector string  `json:"selector"`
	Label    string  `json:"label,omitempty"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	PageX    float64 `json:"pageX"`
	PageY    float64 `json:"pageY"`
	ViewW    int     `json:"viewW"`
	ViewH    int     `json:"viewH"`
	Note     string  `json:"note"`
	By       string  `json:"by"`
	At       int64   `json:"at"`
	Resolved bool    `json:"resolved,omitempty"`
	// Submitted comments are change requests waiting for the factory; Addressed is the turn that answered them.
	Submitted bool `json:"submitted,omitempty"`
	Addressed int  `json:"addressed,omitempty"`
}

var (
	mockSelectorRe = regexp.MustCompile(`^[A-Za-z0-9_\-.#:>()+~\[\]="' ,*]{1,240}$`)
	mockDevices    = []string{"desktop", "tablet", "mobile"}
)

func unitClamp(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// NewMockComment checks what the browser sent for a pin and cleans it.
func NewMockComment(c MockComment) (MockComment, error) {
	c.Note = strings.TrimSpace(c.Note)
	if c.Note == "" {
		return c, errors.New("write what should change at this spot")
	}
	if len([]rune(c.Note)) > 1000 {
		return c, errors.New("keep a comment under 1000 characters")
	}
	if !slices.Contains(mockDevices, c.Device) {
		return c, fmt.Errorf("device %q is not one of %s", c.Device, strings.Join(mockDevices, ", "))
	}
	if !mockSelectorRe.MatchString(c.Selector) {
		return c, errors.New("the pin has no usable spot on the page")
	}
	if c.ViewW < 1 || c.ViewW > 5000 || c.ViewH < 0 || c.ViewH > 100000 {
		return c, errors.New("the pin has no screen size")
	}
	c.Screen = clip(c.Screen, 60)
	c.Label = clip(c.Label, 80)
	c.X, c.Y, c.PageX, c.PageY = unitClamp(c.X), unitClamp(c.Y), unitClamp(c.PageX), unitClamp(c.PageY)
	c.Resolved, c.Submitted, c.Addressed = false, false, 0
	return c, nil
}

func mustJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func newMockID() string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return "mc-" + hex.EncodeToString(b[:])
}

func commentEventDetail(c MockComment) map[string]any {
	return map[string]any{
		"id": c.ID, "screen": c.Screen, "device": c.Device, "selector": c.Selector, "label": c.Label,
		"x": c.X, "y": c.Y, "page_x": c.PageX, "page_y": c.PageY, "view_w": c.ViewW, "view_h": c.ViewH,
		"note": c.Note, "by": c.By,
	}
}

func detailString(d map[string]any, k string) string { s, _ := d[k].(string); return s }
func detailFloat(d map[string]any, k string) float64 { f, _ := d[k].(float64); return f }
func detailIDs(d map[string]any) []string {
	var out []string
	switch ids := d["ids"].(type) {
	case []string:
		out = ids
	case []any:
		for _, id := range ids {
			if s, ok := id.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// FoldMockComments replays the pin events into the current comments, oldest first. Pin numbers never change:
// deleting pin 2 leaves pin 3 as 3.
func FoldMockComments(events []record.Event) []MockComment {
	var out []MockComment
	n := 0
	at := func(id string) *MockComment {
		for i := range out {
			if out[i].ID == id {
				return &out[i]
			}
		}
		return nil
	}
	for _, ev := range events {
		d := ev.Detail
		switch ev.Type {
		case EvMockComment:
			n++
			out = append(out, MockComment{
				ID: detailString(d, "id"), N: n, Screen: detailString(d, "screen"), Device: detailString(d, "device"),
				Selector: detailString(d, "selector"), Label: detailString(d, "label"),
				X: detailFloat(d, "x"), Y: detailFloat(d, "y"), PageX: detailFloat(d, "page_x"), PageY: detailFloat(d, "page_y"),
				ViewW: int(detailFloat(d, "view_w")), ViewH: int(detailFloat(d, "view_h")),
				Note: detailString(d, "note"), By: detailString(d, "by"), At: int64(ev.TS),
			})
		case EvMockResolved:
			if c := at(detailString(d, "id")); c != nil {
				c.Resolved, _ = d["resolved"].(bool)
			}
		case EvMockDeleted:
			id := detailString(d, "id")
			out = slices.DeleteFunc(out, func(c MockComment) bool { return c.ID == id })
		case EvMockSubmitted:
			for _, id := range detailIDs(d) {
				if c := at(id); c != nil {
					c.Submitted = true
				}
			}
		case EvMockAddressed:
			turn := int(detailFloat(d, "turn"))
			for _, id := range detailIDs(d) {
				if c := at(id); c != nil {
					c.Addressed = turn
				}
			}
		}
	}
	return out
}

// MockComments is the current list of pins on a conversation's mock.
func MockComments(home record.Home, req string) ([]MockComment, error) {
	evs, err := home.Events(req)
	if err != nil {
		return nil, err
	}
	return FoldMockComments(evs), nil
}

// PendingMockComments are the change requests the person has sent that no turn has answered yet.
func PendingMockComments(all []MockComment) []MockComment {
	return slices.DeleteFunc(slices.Clone(all), func(c MockComment) bool { return !c.Submitted || c.Resolved || c.Addressed != 0 })
}

// AddMockComment saves a pin with its comment.
func AddMockComment(home record.Home, req string, c MockComment) (MockComment, error) {
	c, err := NewMockComment(c)
	if err != nil {
		return c, err
	}
	all, err := MockComments(home, req)
	if err != nil {
		return c, err
	}
	if len(all) >= maxMockComments {
		return c, fmt.Errorf("a mock holds at most %d comments; resolve or delete some", maxMockComments)
	}
	c.ID = newMockID()
	if _, err := home.Append(req, record.Event{Role: Role, Type: EvMockComment, Detail: commentEventDetail(c)}); err != nil {
		return c, err
	}
	all, err = MockComments(home, req)
	if err != nil {
		return c, err
	}
	for _, saved := range all {
		if saved.ID == c.ID {
			return saved, nil
		}
	}
	return c, errors.New("the comment was not saved")
}

func mockCommentExists(home record.Home, req, id string) error {
	all, err := MockComments(home, req)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(all, func(c MockComment) bool { return c.ID == id }) {
		return fmt.Errorf("no comment %q on this mock", id)
	}
	return nil
}

// ResolveMockComment marks a comment done (or open again).
func ResolveMockComment(home record.Home, req, id string, resolved bool) error {
	if err := mockCommentExists(home, req, id); err != nil {
		return err
	}
	_, err := home.Append(req, record.Event{Role: Role, Type: EvMockResolved, Detail: map[string]any{"id": id, "resolved": resolved}})
	return err
}

// DeleteMockComment removes a pin.
func DeleteMockComment(home record.Home, req, id string) error {
	if err := mockCommentExists(home, req, id); err != nil {
		return err
	}
	_, err := home.Append(req, record.Event{Role: Role, Type: EvMockDeleted, Detail: map[string]any{"id": id}})
	return err
}

// SubmitMockComments sends every open comment that has not been sent to the factory; the next turn reads them.
func SubmitMockComments(home record.Home, req, by string) ([]MockComment, error) {
	all, err := MockComments(home, req)
	if err != nil {
		return nil, err
	}
	var send []MockComment
	var ids []any
	for _, c := range all {
		if !c.Resolved && !c.Submitted {
			send = append(send, c)
			ids = append(ids, c.ID)
		}
	}
	if len(send) == 0 {
		return nil, errors.New("there are no new comments to send")
	}
	_, err = home.Append(req, record.Event{Role: Role, Type: EvMockSubmitted, Detail: map[string]any{"ids": ids, "by": by}})
	return send, err
}

func markMockAddressed(home record.Home, req string, turn int, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	list := make([]any, len(ids))
	for i, id := range ids {
		list[i] = id
	}
	_, err := home.Append(req, record.Event{Role: Role, Type: EvMockAddressed, Detail: map[string]any{"ids": list, "turn": turn}})
	return err
}

func mockCommentIDs(cs []MockComment) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.ID
	}
	return out
}

// mockPrompt tells the factory the mock it drew earlier and the change requests pinned on it.
func mockPrompt(spec *MockUISpec, pending []MockComment) string {
	var b strings.Builder
	if spec != nil {
		fmt.Fprintf(&b, "\n## Your earlier mock UI (change it as needed; keep what works)\n\n%s\n", mustJSON(spec))
	}
	if len(pending) > 0 {
		b.WriteString("\n## Change requests the person pinned on the mock UI\n\n" +
			"The person opened the mock, switched on comment mode and clicked the spots below. Each pin has a number, the screen and device size it was dropped on, " +
			"the page element (a CSS selector and its words) and where in that element the click landed (x, y from 0 to 1). " +
			"Send a new `mock_ui` that answers every one of them (same screen ids unless a request asks for a new page), and mention in `message` what you changed per pin number. " +
			"Change `change.design` and the requirements too when a comment changes what the project does.\n\n")
		for _, c := range pending {
			label := ""
			if c.Label != "" {
				label = fmt.Sprintf(" showing %q", c.Label)
			}
			fmt.Fprintf(&b, "- Pin %d on screen %q (%s, %d px wide), element `%s`%s, at x=%.2f y=%.2f of it: %s\n",
				c.N, c.Screen, c.Device, c.ViewW, c.Selector, label, c.X, c.Y, c.Note)
		}
	}
	return b.String()
}
