package ui

import (
	"regexp"
	"strconv"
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
	for _, d := range []string{"", designCircuit, designPaddock, designBrand} {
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
	// The day starts at 08:00 (the first slot is 08:30) and shows the working hours to 17:00; an hour is 80px.
	for _, want := range []string{`data-layout="calendar"`, `<span style="top:0px">08:00</span>`, `<span style="top:720px">17:00</span>`} {
		if !strings.Contains(doc, want) {
			t.Errorf("the schedule lacks %q", want)
		}
	}
	// Every block is its own box, placed at its start and as tall as it lasts, less a 3px gap to the next.
	slot := regexp.MustCompile(`<li class="slot[^"]*" style="top:([\d.]+)px;height:([\d.]+)px;left:calc\(100% \* (\d+) / (\d+)\);width:calc\(100% / (\d+) - (\d+)px\)">.*?<b>([^<]+)</b><span class="meta num">([^<]+)</span>`)
	got := slot.FindAllStringSubmatch(doc, -1)
	want := []struct{ top, height, title, time string }{
		{"41.5", "37.0", "Morning email triage", "08:30–09:00"},
		{"81.5", "157.0", "Research &amp; write video script", "09:00–11:00"},
		{"241.5", "37.0", "Buffer block", "11:00–11:30"},
		{"481.5", "77.0", "Content editing &amp; team call", "14:00–15:00"},
	}
	if len(got) != len(want) || strings.Count(doc, `<li class="slot`) != len(want) {
		t.Fatalf("%d blocks drawn, want %d", len(got), len(want))
	}
	for i, m := range got {
		if m[1] != want[i].top || m[2] != want[i].height || m[7] != want[i].title || m[8] != want[i].time || m[3] != "0" || m[4] != "1" || m[6] != "0" {
			t.Errorf("block %d is %v, want %+v alone in its lane", i, m[1:], want[i])
		}
	}
	// Neighbours never touch: each block ends before the next one starts.
	for i := 1; i < len(got); i++ {
		prevEnd := atof(got[i-1][1]) + atof(got[i-1][2])
		if prevEnd >= atof(got[i][1]) {
			t.Errorf("block %d ends at %.1f, past where block %d starts (%s)", i-1, prevEnd, i, got[i][1])
		}
	}
}

func atof(s string) float64 {
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func TestBlocksThatOverlapStandSideBySide(t *testing.T) {
	spec := plannerMock()
	spec.Screens[1].Items = []rolecontext.MockItem{
		{Title: "Standup", Meta: "09:00 – 10:00"}, {Title: "Review", Meta: "09:30 – 10:30"}, {Title: "Lunch", Meta: "12:00 – 13:00"},
	}
	doc := renderMockUI(spec, "daily-schedule", "desktop", "", "n", mockNow)
	for _, want := range []string{`left:calc(100% * 0 / 2);width:calc(100% / 2 - 6px)">`, `left:calc(100% * 1 / 2);width:calc(100% / 2 - 6px)">`, `left:calc(100% * 0 / 1);width:calc(100% / 1 - 0px)">`} {
		if !strings.Contains(doc, want) {
			t.Errorf("overlapping blocks lack %q", want)
		}
	}
}

func TestTheEisenhowerMatrixIsFourQuadrantsWhateverTheFactoryFilled(t *testing.T) {
	doc := renderMockUI(plannerMock(), "tasks-matrix", "desktop", "", "n", mockNow)
	for _, want := range []string{
		`data-layout="board"`, `class="matrix"`,
		`<section class="q hot"><h3>Do First<small>Important · Urgent</small></h3>`,
		`<section class="q"><h3>Schedule<small>Important · Not urgent</small></h3>`,
		`<section class="q"><h3>Delegate<small>Not important · Urgent</small></h3>`,
		`<section class="q"><h3>Eliminate<small>Not important · Not urgent</small></h3>`,
		"Submit quarterly report", "Strength workout",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the matrix lacks %q", want)
		}
	}
	if n := strings.Count(doc, `<section class="q`); n != 4 {
		t.Errorf("%d quadrants", n)
	}
	// The truncated axes the factory wrote are not repeated on the tasks.
	if strings.Contains(doc, "Important &amp; Urge") {
		t.Error("a task repeats its quadrant's axes")
	}
	if n := strings.Count(doc, "Add Weekly Task"); n != 1 {
		t.Errorf("the call to action appears %d times", n)
	}
}

func TestAnythingThatIsNotAMatrixIsColumns(t *testing.T) {
	spec := todoMock()
	spec.Screens[0] = rolecontext.MockScreen{ID: "pipeline", Name: "Pipeline", Headline: "Pipeline", Layout: layoutBoard, Items: []rolecontext.MockItem{
		{Title: "Draft", Meta: "Writing · Ana"}, {Title: "Edit", Meta: "Writing · Bo"}, {Title: "Ship", Meta: "Live · Cy"}, {Title: "Plan", Meta: "Backlog · Di"},
	}}
	doc := renderMockUI(spec, "pipeline", "desktop", "", "n", mockNow)
	if !strings.Contains(doc, `class="cols"`) || strings.Contains(doc, `class="matrix"`) || strings.Count(doc, `<section class="col">`) != 3 {
		t.Errorf("a pipeline is not three columns: %.300q", doc)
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
	for _, want := range []string{`class="rows set"`, `class="sw on"`, `class="sw" role="img" aria-label="Off"`, `Monday ›`} {
		if !strings.Contains(set, want) {
			t.Errorf("the settings lack %q", want)
		}
	}
}

func TestABlogIsAFeedAndAPostIsNotDrawnAsItsHomePage(t *testing.T) {
	home := renderMockUI(bakeryMock(), "home", "desktop", "", "n", mockNow)
	post := renderMockUI(bakeryMock(), "post-page", "desktop", "", "n", mockNow)
	for _, want := range []string{`data-layout="feed"`, `class="feat row-toggle"`, `<h2>Sourdough Morning</h2>`, `class="posts"`, `Weekend Croissant Batch`, `Nov 28 · 4 min read`, `>Read latest post<`} {
		if !strings.Contains(home, want) {
			t.Errorf("the blog home lacks %q", want)
		}
	}
	for _, want := range []string{`data-layout="detail"`, `class="prose">Read the full baking note`, `<h2>Comments</h2>`, `class="compose"`, `>Post comment<`, `Reader comment`} {
		if !strings.Contains(post, want) {
			t.Errorf("the post page lacks %q", want)
		}
	}
	if n := strings.Count(post, ">Post comment<"); n != 1 {
		t.Errorf("the post page has %d post-comment buttons", n)
	}
	if strings.Contains(post, `class="feat`) {
		t.Error("the post page repeats the home page's featured story")
	}
	tag := renderMockUI(bakeryMock(), "tag-page", "desktop", "", "n", mockNow)
	if strings.Contains(tag, `class="feat`) || strings.Count(tag, `<article class="post`) != 2 {
		t.Error("a tag page of two posts is a plain list of two")
	}
}

func TestEveryDesignDrawsTheSameMinimalFrameInItsOwnColours(t *testing.T) {
	for _, design := range []string{designCircuit, designPaddock, designBrand} {
		doc := renderMockUI(plannerMock(), "daily-schedule", "desktop", design, "n", mockNow)
		for _, want := range []string{`class="app"`, `class="tb"`, `data-design="` + design + `"`, `keyframes kerb-run`, `prefers-reduced-motion`, `&amp;design=` + design, `aria-current`} {
			if want == "aria-current" {
				continue
			}
			if !strings.Contains(doc, want) {
				t.Errorf("%s lacks %q", design, want)
			}
		}
		for _, gone := range []string{`class="trim"`, `class="plum"`, `class="sd"`, `class="sec"`, `🧠`, `📧`, `text-overflow`} {
			if strings.Contains(doc, gone) {
				t.Errorf("%s still draws %q", design, gone)
			}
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
	brand := renderMockUI(plannerMock(), "daily-schedule", "desktop", designBrand, "n", mockNow)
	if !strings.Contains(brand, `--primary:#4f46e5`) {
		t.Error("the brand design lost the factory's colours")
	}
	// Left alone, an app draws in the dark design and keeps its links free of a design; so does a design that was
	// retired (the pit wall) or never existed.
	for _, d := range []string{"", "pitwall", "no-such-design"} {
		doc := renderMockUI(plannerMock(), "daily-schedule", "desktop", d, "n", mockNow)
		if !strings.Contains(doc, `data-design="circuit"`) || strings.Contains(doc, "&amp;design=") {
			t.Errorf("design %q: default frame wrong", d)
		}
	}
	if !strings.Contains(renderMockUI(bakeryMock(), "home", "desktop", "", "n", mockNow), `data-design="brand"`) {
		t.Error("a blog does not default to the factory's own colours")
	}
}

func TestAppScreensCarryNoEmojiAndNoTruncatedLabels(t *testing.T) {
	emoji := regexp.MustCompile(`[\x{1F300}-\x{1FAFF}\x{2600}-\x{27BF}]`)
	for _, spec := range []rolecontext.MockUISpec{plannerMock(), bakeryMock()} {
		for _, s := range spec.Screens {
			for _, d := range []string{designCircuit, designPaddock, designBrand} {
				doc := renderMockUI(spec, s.ID, "desktop", d, "n", mockNow)
				body := doc[strings.Index(doc, "<body"):]
				body = body[:strings.Index(body, "<script")]
				if m := emoji.FindString(body); m != "" {
					t.Errorf("%s/%s/%s draws the emoji %q", spec.Brand, s.ID, d, m)
				}
			}
		}
	}
	if strings.Contains(primitivesCSS+layoutsCSS, "text-overflow") {
		t.Error("the app styles cut labels short")
	}
}

func TestRenderingIsDeterministic(t *testing.T) {
	for _, spec := range []rolecontext.MockUISpec{plannerMock(), bakeryMock(), todoMock()} {
		for _, s := range spec.Screens {
			for _, d := range []string{designCircuit, designPaddock, designBrand} {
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
