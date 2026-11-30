package ui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

var mockNow = time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)

// plannerMock is the mock of the Proactive Planner conversation as the factory drew it: four pages that are
// nothing alike (a matrix of tasks, a day's schedule, a review, a budget).
func plannerMock() rolecontext.MockUISpec {
	return rolecontext.MockUISpec{
		Template: rolecontext.TemplateDashboard, Mood: "calm", Font: "sans", Brand: "Proactive Planner",
		Theme: rolecontext.MockTheme{Background: "#FFFFFF", Surface: "#F8FAFC", Text: "#111827", Muted: "#4B5563", Primary: "#4F46E5", Secondary: "#0F172A", Accent: "#4F46E5"},
		Screens: []rolecontext.MockScreen{
			{ID: "tasks-matrix", Name: "Tasks & Matrix", Eyebrow: "Step 1 & 2 · Weekly Priorities", Headline: "Tasks & Eisenhower Matrix", Cta: "Add Weekly Task",
				Tagline: "Capture weekly tasks and sort them by importance and urgency before blocking your day.",
				Items: []rolecontext.MockItem{
					{Title: "Submit quarterly report", Text: "Due Friday 17:00 — ready to schedule", Meta: "Do First · Important & Urge…", Emoji: "🔥"},
					{Title: "Dental checkup appointment", Text: "Confirm 14:30 slot for Thursday", Meta: "Schedule · Important & Not…", Emoji: "🦷"},
					{Title: "Research and write video script", Text: "2-hour deep work block needed", Meta: "Do First · Important & Urge…", Emoji: "✍️"},
					{Title: "Strength workout", Text: "45 min evening session", Meta: "Schedule · Important & Not…", Emoji: "🏋️"},
				}},
			{ID: "daily-schedule", Name: "Daily Schedule", Eyebrow: "Step 3 · Concrete Time Slots", Headline: "Daily Time-Block Schedule", Cta: "Assign Time Block",
				Items: []rolecontext.MockItem{
					{Title: "Morning email triage", Text: "Clear inbox and reply to urgent messages", Meta: "08:30 – 09:00", Emoji: "📧"},
					{Title: "Research & write video script", Text: "Deep focus block from Do First quadrant", Meta: "09:00 – 11:00", Emoji: "🧠"},
					{Title: "Buffer block", Text: "Reserved for unexpected tasks and overruns", Meta: "11:00 – 11:30", Emoji: "🛡️"},
					{Title: "Content editing & team call", Text: "Afternoon review and sync", Meta: "14:00 – 15:00", Emoji: "🤝"},
				}},
			{ID: "daily-review", Name: "Daily Review", Eyebrow: "End-of-Day Reflection", Headline: "Daily Review & Carry-Over", Cta: "Save Daily Review",
				Items: []rolecontext.MockItem{
					{Title: "Research & write video script", Text: "Drafted full intro and 3 main sections", Meta: "Done · 09:00 – 11:00", Emoji: "✅"},
					{Title: "Submit quarterly report", Text: "15 mins left — move remainder to tomorrow", Meta: "Partial · 14:00 – 15:00", Emoji: "⏳"},
				}},
			{ID: "budget-planner", Name: "Budget Planner", Eyebrow: "Monthly Income: $3,000", Headline: "4-Category Budget Planner", Cta: "Log Expense",
				Items: []rolecontext.MockItem{
					{Title: "Essential Expenses", Text: "Food, housing, and monthly utilities ($380 left)", Meta: "$1,120 / $1,500 limit", Emoji: "🏠"},
					{Title: "Personal Expenses", Text: "Dining out, hobbies, and shopping ($220 left)", Meta: "$180 / $400 limit", Emoji: "🎯"},
					{Title: "Financial Obligations", Text: "Loan installments and fixed dues ($50 left)", Meta: "$450 / $500 limit", Emoji: "📄"},
					{Title: "Savings & Emergency Fund", Text: "Emergency fund & long-term savings on track", Meta: "$600 / $600 target", Emoji: "🏦"},
				}},
		},
	}
}

// bakeryMock is the mock of the bakery blog conversation: a blog, whose post page is not its home page.
func bakeryMock() rolecontext.MockUISpec {
	return rolecontext.MockUISpec{
		Template: rolecontext.TemplateBlog, Mood: "warm", Font: "serif", Brand: "Lan's Bakery Blog",
		Theme: rolecontext.MockTheme{Background: "#FFFBF5", Surface: "#FFFFFF", Text: "#1C1917", Muted: "#57534E", Primary: "#9A3412", Secondary: "#78350F", Accent: "#D97706"},
		Screens: []rolecontext.MockScreen{
			{ID: "home", Name: "Home", Eyebrow: "Fresh from the oven", Headline: "Morning loaves, seasonal tarts, and notes from our kitchen", Cta: "Read latest post",
				Items: []rolecontext.MockItem{
					{Title: "Sourdough Morning", Text: "How we adjust hydration when the autumn rain rolls in.", Meta: "Nov 28 · 4 min read", Emoji: "🍞"},
					{Title: "Weekend Croissant Batch", Text: "Cold butter, patient folds, and a crisp honey glaze.", Meta: "Nov 24 · 3 min read", Emoji: "🥐"},
					{Title: "Autumn Pear Galette", Text: "Roasting orchard pears with thyme and brown butter.", Meta: "Nov 19 · 5 min read", Emoji: "🥧"},
				}},
			{ID: "tag-page", Name: "Tag Page", Eyebrow: "Tag · Sourdough", Headline: "Posts tagged Sourdough", Cta: "Back to all posts",
				Items: []rolecontext.MockItem{
					{Title: "Sourdough Morning", Text: "Adjusting starter feeding schedules for cooler mornings.", Meta: "Nov 28 · Sourdough", Emoji: "🍞"},
					{Title: "Rye Country Loaf", Text: "Testing stone-milled rye in our country loaf.", Meta: "Nov 12 · Sourdough", Emoji: "🥖"},
				}},
			{ID: "post-page", Name: "Post Page", Eyebrow: "Nov 28 · Sourdough", Headline: "Sourdough Morning", Cta: "Post comment",
				Tagline: "Read the full baking note and leave a comment for Lan.",
				Items:   []rolecontext.MockItem{{Title: "Reader comment", Text: "Tried this hydration ratio this morning and the crust sang!", Meta: "Maya · Approved", Emoji: "💬"}}},
		},
	}
}

func todoMock() rolecontext.MockUISpec {
	return rolecontext.MockUISpec{
		Template: rolecontext.TemplateDashboard, Mood: "calm", Font: "sans", Brand: "To-do",
		Theme: plannerMock().Theme,
		Screens: []rolecontext.MockScreen{
			{ID: "today", Name: "Today", Headline: "Today", Cta: "Add task", Items: []rolecontext.MockItem{
				{Title: "Water the basil", Meta: "Done"}, {Title: "Send the invoice", Meta: "Overdue"}, {Title: "Book the dentist", Meta: "Waiting for the clinic"}, {Title: "Call mum", Meta: "This week"},
			}},
			{ID: "new-task", Name: "New task", Headline: "New task", Cta: "Save task", Items: []rolecontext.MockItem{
				{Title: "Title", Text: "What needs doing"}, {Title: "Due date", Meta: "2026-12-01"}, {Title: "Notes"},
			}},
			{ID: "settings", Name: "Settings", Headline: "Settings", Items: []rolecontext.MockItem{
				{Title: "Daily reminder", Meta: "On"}, {Title: "Week starts on", Meta: "Monday"}, {Title: "Sound", Meta: "Off"},
			}},
		},
	}
}

func layoutsOf(spec rolecontext.MockUISpec) []string {
	var out []string
	for _, s := range spec.Screens {
		out = append(out, layoutOf(s))
	}
	return out
}

func TestEachScreenIsComposedFromWhatItIsFor(t *testing.T) {
	for name, tc := range map[string]struct {
		spec rolecontext.MockUISpec
		want []string
	}{
		"planner": {plannerMock(), []string{layoutBoard, layoutCalendar, layoutList, layoutChart}},
		"bakery":  {bakeryMock(), []string{layoutList, layoutList, layoutDetail}},
		"to-do":   {todoMock(), []string{layoutList, layoutForm, layoutSettings}},
	} {
		if got := layoutsOf(tc.spec); strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Errorf("%s: layouts %v, want %v", name, got, tc.want)
		}
	}
}

func TestAChartIsOnlyDrawnForNumbers(t *testing.T) {
	// A to-do app has no chart on any screen, whatever the template and design.
	for _, d := range []string{"", designCircuit, designPaddock, designPitWall, designBrand} {
		for _, s := range todoMock().Screens {
			doc := renderMockUI(todoMock(), s.ID, "desktop", d, "n", mockNow)
			for _, chart := range []string{`class="mtr"`, `class="bar"`, `class="sum"`, `<polyline`, `data-k="kpis"`, `data-k="chart"`} {
				if strings.Contains(doc, chart) {
					t.Errorf("%s/%s: a to-do screen drew a chart (%s)", d, s.ID, chart)
				}
			}
		}
	}
	// A factory that asks for a chart on dates gets a list.
	dates := rolecontext.MockScreen{ID: "overview", Name: "Overview", Layout: layoutChart, Headline: "Overview",
		Items: []rolecontext.MockItem{{Title: "Sourdough", Meta: "Nov 28"}, {Title: "Rye", Meta: "Nov 12"}, {Title: "Pear galette", Meta: "Nov 19"}}}
	if got := layoutOf(dates); got != layoutList {
		t.Errorf("a chart of dates: %s", got)
	}
	// Numbers on a page that is not about numbers are an index, not data.
	counted := rolecontext.MockScreen{ID: "levels", Name: "Levels", Headline: "Levels", Items: []rolecontext.MockItem{{Title: "A", Meta: "1"}, {Title: "B", Meta: "2"}, {Title: "C", Meta: "3"}}}
	if got := layoutOf(counted); got != layoutList {
		t.Errorf("numbered rows: %s", got)
	}
	// A page about usage whose items are numbers is a chart.
	usage := rolecontext.MockScreen{ID: "usage", Name: "Usage", Headline: "Usage this month", Items: []rolecontext.MockItem{{Title: "Builds", Meta: "42"}, {Title: "Deploys", Meta: "18"}, {Title: "Checks", Meta: "130"}}}
	if got := layoutOf(usage); got != layoutChart {
		t.Errorf("usage numbers: %s", got)
	}
}

func TestQuantitiesAreNumbersNotDatesOrTimes(t *testing.T) {
	for meta, want := range map[string]bool{
		"$1,120 / $1,500 limit": true, "64%": true, "42 guests": true, "3 / 5": true, "$24": true,
		"Nov 28 · 4 min read": false, "08:30 – 09:00": false, "11/28": false, "Done": false, "Maya · Approved": false, "": false,
	} {
		if _, ok := quantityOf(meta); ok != want {
			t.Errorf("quantityOf(%q) = %v, want %v", meta, ok, want)
		}
	}
	q, _ := quantityOf("$1,120 / $1,500 limit")
	if q.Value != 1120 || q.Max != 1500 || q.Unit != "$" || !q.Ratio {
		t.Errorf("quantity %+v", q)
	}
}

func TestTheBudgetIsDrawnFromItsOwnNumbers(t *testing.T) {
	doc := renderMockUI(plannerMock(), "budget-planner", "desktop", "", "n", mockNow)
	for _, want := range []string{
		`data-layout="chart"`, `<b>$2,350</b><span>of $3,000 in total</span>`, `width:74.7%`, `width:45.0%`, `width:90.0%`, `width:100.0%`, "$1,120 / $1,500 limit",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the budget lacks %q", want)
		}
	}
	if strings.Contains(doc, `data-k="kpis"`) || strings.Contains(doc, `Recent`) {
		t.Error("the budget carries the dashboard furniture")
	}
}

func TestTheScheduleSitsOnItsTimes(t *testing.T) {
	doc := renderMockUI(plannerMock(), "daily-schedule", "desktop", "", "n", mockNow)
	// 08:30 is the first slot: the hours start at 08:00; 09:00–11:00 is two hours tall.
	for _, want := range []string{`data-layout="calendar"`, `top:32px;height:32px`, `top:64px;height:128px`, `top:192px;height:32px`, `top:384px;height:64px`, "09:00–11:00", `<span style="top:0px">08:00</span>`, `class="rail"`} {
		if !strings.Contains(doc, want) {
			t.Errorf("the schedule lacks %q", want)
		}
	}
}

func TestTheMatrixIsABoardGroupedByTheFirstPartOfMeta(t *testing.T) {
	doc := renderMockUI(plannerMock(), "tasks-matrix", "desktop", "", "n", mockNow)
	for _, want := range []string{`data-layout="board"`, `class="cols mx"`, `<span>Do First</span><span class="n">2</span>`, `<span>Schedule</span><span class="n">2</span>`, `class="col hot"`, `class="col"`} {
		if !strings.Contains(doc, want) {
			t.Errorf("the matrix lacks %q", want)
		}
	}
	// The tasks keep their own words; the add button is the one call to action.
	if n := strings.Count(doc, "Add Weekly Task"); n != 1 {
		t.Errorf("the call to action appears %d times", n)
	}
}

func TestAToDoListHasAQuickAddAndMarksWhatIsDoneAndWhatNeedsYou(t *testing.T) {
	doc := renderMockUI(todoMock(), "today", "desktop", "", "n", mockNow)
	for _, want := range []string{`class="compose"`, `>Task…<`, `row-toggle s-done`, `row-toggle s-bad`, `row-toggle s-now`, `row-toggle s-none`, `class="sr">Done. `, `class="sr">Needs you. `, `class="sr">Needs attention. `} {
		if !strings.Contains(doc, want) {
			t.Errorf("the list lacks %q", want)
		}
	}
	if n := strings.Count(doc, ">Add task<"); n != 1 {
		t.Errorf("the add button appears %d times", n)
	}
}

func TestAFormIsItsFieldsAndASettingsPageItsSwitches(t *testing.T) {
	form := renderMockUI(todoMock(), "new-task", "desktop", "", "n", mockNow)
	for _, want := range []string{`class="form"`, `class="lbl">Title<`, `class="lbl">Due date<`, `class="fld tall"`, `>2026-12-01<`, `>Save task<`} {
		if !strings.Contains(form, want) {
			t.Errorf("the form lacks %q", want)
		}
	}
	set := renderMockUI(todoMock(), "settings", "desktop", "", "n", mockNow)
	for _, want := range []string{`class="set"`, `class="sw on"`, `class="sw" role="img" aria-label="Off"`, `Monday ›`} {
		if !strings.Contains(set, want) {
			t.Errorf("the settings lack %q", want)
		}
	}
}

func TestABlogPostIsNotDrawnAsItsHomePage(t *testing.T) {
	home := renderMockUI(bakeryMock(), "home", "desktop", "", "n", mockNow)
	post := renderMockUI(bakeryMock(), "post-page", "desktop", "", "n", mockNow)
	if !strings.Contains(home, `class="bl-mast"`) || strings.Contains(home, `data-layout=`) {
		t.Error("the blog home page is not the blog's own page")
	}
	for _, want := range []string{`data-layout="detail"`, `class="prose">Read the full baking note`, `<h2>Comments</h2>`, `class="compose"`, `>Post comment<`, `Reader comment`} {
		if !strings.Contains(post, want) {
			t.Errorf("the post page lacks %q", want)
		}
	}
	if strings.Contains(post, `class="feature"`) {
		t.Error("the post page repeats the home page's featured story")
	}
}

func TestEveryDesignDrawsItsOwnFrameWithTheRacingCues(t *testing.T) {
	for design, shell := range map[string]string{designCircuit: "shell-side", designPaddock: "shell-top", designPitWall: "shell-track", designBrand: "shell-side"} {
		doc := renderMockUI(plannerMock(), "daily-schedule", "desktop", design, "n", mockNow)
		for _, want := range []string{shell, `data-design="` + design + `"`, `class="trim"`, `class="plum"`, `keyframes kerb-run`, `prefers-reduced-motion`, `design=` + design} {
			if !strings.Contains(doc, want) {
				t.Errorf("%s lacks %q", design, want)
			}
		}
	}
	pit := renderMockUI(plannerMock(), "daily-schedule", "desktop", designPitWall, "n", mockNow)
	for _, want := range []string{`<li class="done">`, `<li class="here">`, `<li class="next">`, `aria-current="page"`, `02 Daily Schedule`} {
		if !strings.Contains(pit, want) {
			t.Errorf("the pit wall lacks %q", want)
		}
	}
	circuit := renderMockUI(plannerMock(), "daily-schedule", "desktop", designCircuit, "n", mockNow)
	for _, want := range []string{`--primary:#ff96ff`, `--bg:#0c0c0c`, `--plum:#543554`} {
		if !strings.Contains(circuit, want) {
			t.Errorf("circuit lacks the token %q", want)
		}
	}
	paddock := renderMockUI(plannerMock(), "daily-schedule", "desktop", designPaddock, "n", mockNow)
	if !strings.Contains(paddock, `--primary:#9e219e`) || !strings.Contains(paddock, `--bg:#faf8fa`) {
		t.Error("paddock is not the light turbo-12f palette")
	}
	// Left alone, the app draws in circuit and keeps its links free of a design; an unknown design is the same.
	for _, d := range []string{"", "no-such-design"} {
		doc := renderMockUI(plannerMock(), "daily-schedule", "desktop", d, "n", mockNow)
		if !strings.Contains(doc, `data-design="circuit"`) || strings.Contains(doc, "&design=") {
			t.Errorf("design %q: default frame wrong", d)
		}
	}
	if !strings.Contains(renderMockUI(bakeryMock(), "home", "desktop", "", "n", mockNow), `data-design="brand"`) {
		t.Error("a blog does not default to the factory's own colours")
	}
}

func TestRenderingIsDeterministic(t *testing.T) {
	for _, spec := range []rolecontext.MockUISpec{plannerMock(), bakeryMock(), todoMock()} {
		for _, s := range spec.Screens {
			for _, d := range []string{designCircuit, designPaddock, designPitWall, designBrand} {
				a := renderMockUI(spec, s.ID, "desktop", d, "n", mockNow)
				b := renderMockUI(spec, s.ID, "desktop", d, "n", mockNow)
				if a != b {
					t.Fatalf("%s/%s/%s drew two different pages", spec.Brand, s.ID, d)
				}
			}
		}
	}
}

func TestNoBrandIsInventedByTheTemplates(t *testing.T) {
	doc := renderMockUI(todoMock(), "today", "desktop", designCircuit, "n", mockNow)
	body := doc[strings.Index(doc, "<body"):]
	body = body[:strings.Index(body, "<script")]
	text := regexp.MustCompile(`<[^>]+>`).ReplaceAllString(body, " ")
	for _, fake := range []string{"Acme", "Lorem", "ipsum", "Your Company", "John Doe", "Jane Doe"} {
		if strings.Contains(text, fake) {
			t.Errorf("the page carries a made-up name %q", fake)
		}
	}
}

func TestTheFrameForwardsEscapeAndArrowsAndLeavesTypingAlone(t *testing.T) {
	doc := renderMockUI(plannerMock(), "tasks-matrix", "desktop", "", "n", mockNow)
	for _, want := range []string{`e.key==='Escape'`, `e.key==='ArrowLeft'`, `e.key==='ArrowRight'`, `typing(e.target)`, `post({type:'tab'`, `post({type:'key'`} {
		if !strings.Contains(doc, want) {
			t.Errorf("the frame script lacks %q", want)
		}
	}
}

func TestAnUnknownLayoutOrDesignNeverBreaksAPage(t *testing.T) {
	spec := todoMock()
	spec.Screens[0].Layout = "carousel"
	if got := layoutOf(spec.Screens[0]); got != layoutList {
		t.Errorf("an unknown layout drew %s", got)
	}
	for _, scr := range spec.Screens {
		if doc := renderMockUI(spec, scr.ID, "mobile", "neon", "n", mockNow); !strings.Contains(doc, "<h1>") {
			t.Errorf("%s: no page", scr.ID)
		}
	}
}
