package rollup_test

import (
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func bakeryRequest(t *testing.T) record.Home {
	t.Helper()
	h := recordtest.New(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Bakery blog"}); err != nil {
		t.Fatal(err)
	}
	task := func(lane, title, parent string) record.Event {
		return record.Event{Lane: lane, Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": lane, "title": title, "parent": parent}}
	}
	started := func(lane, step string) record.Event {
		return record.Event{Lane: lane, Type: record.EvStepStarted, Step: step}
	}
	for _, e := range []record.Event{
		{Type: record.EvInput, Detail: map[string]any{"text": "I want a blog for my bakery"}},
		{Type: record.EvConfirmed},
		task("t1", "Public pages", ""), task("t2", "Writer sign-in", ""), task("t3", "Comments", ""), task("t4", "Tags", ""),
		{Lane: "t1", Type: orchestrator.EvLaneSplit, Detail: map[string]any{"into": []string{"t1-1"}}},
		task("t1-1", "Home page and post page", "t1"),
		started("t1-1", orchestrator.Engineer), started("t1-1", orchestrator.QC),
		{Lane: "t1-1", Type: orchestrator.EvSendBack, Detail: map[string]any{"from": "code-review", "kind": "retry-token", "hash": "a"}},
		started("t1-1", orchestrator.Engineer),
		{Lane: "t1-1", Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator", "staging": "abc"}},
		started("t2", orchestrator.CodeReview),
		{Lane: "t2", Type: orchestrator.EvParked, Detail: map[string]any{"rule": "auth"}},
		started("t3", orchestrator.Engineer),
		{Lane: "t3", Type: record.EvProblem, Detail: map[string]any{"reason": "the Engineer asked who approves comments"}},
	} {
		if _, err := h.Append("r-1", e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.WriteDecision(record.Decision{Request: "r-1", Kind: "decided-for-you", Question: "How many posts on the home page?", Options: []string{"10", "20"},
		Choice: "The 10 newest", Reason: "A short page loads fast on a phone.", By: "factory:context-creator", DecidedForYou: true}); err != nil {
		t.Fatal(err)
	}
	began := time.Now().Add(-620 * time.Second)
	for _, r := range []record.RoleReport{
		{Role: "qc", Request: "r-1", Lane: "t1-1", Step: "qc", Verdict: record.Pass, Did: []string{"Ran 12 tests."}, Cost: record.Cost{Seconds: 120}},
		{Role: "code-review", Request: "r-1", Lane: "t1-1", Step: "code-review", Verdict: record.Fail, Did: []string{"Read the diff."},
			Findings: []record.Finding{{ID: "f", Severity: record.Blocking, Message: "drafts show on the home page\nmore"}}, Cost: record.Cost{Tokens: 90000, Seconds: 300}},
		{Role: "code-review", Request: "r-1", Lane: "t1-1", Step: "code-review", Verdict: record.Pass, Did: []string{"Read the fix."}, Cost: record.Cost{Tokens: 60000, Seconds: 200}},
	} {
		secs := time.Duration(r.Cost.Seconds) * time.Second
		began = began.Add(secs)
		r.Started, r.Ended, r.Next = began.Add(-secs), began, "Merge"
		if _, err := h.WriteReport(r); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func TestThePlainReportHasItsSixPartsInPlainWords(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	plain, err := rollup.Plain(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"### What you asked for", "> I want a blog for my bakery",
		"### What's done", "- Home page and post page: ready to try on the test site.", "- Writer sign-in: waiting for your OK.",
		"- Comments: stuck: needs you.", "- Tags: waiting its turn.", "1 of 4 parts are ready to try on the test site.",
		"### Chosen for you", "- How many posts on the home page? The 10 newest. A short page loads fast on a phone.",
		"### Not done and why", "- Comments is stuck and needs you.", "- Writer sign-in waits for your OK",
		"### How we checked it", "A separate reviewer read every change against what you asked for. This time it passed.",
		"### What it cost", "Extra tries used: 1.",
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("the plain report lacks %q", want)
		}
	}
	if strings.Contains(plain, "Public pages") {
		t.Error("a split task shows instead of its parts")
	}
	for _, word := range []string{"t1-1", "lane", "code-review", "qc"} {
		if strings.Contains(strings.ToLower(plain), word+" ") || strings.Contains(plain, word+":") {
			t.Errorf("the plain report says %q", word)
		}
	}
	if problems := rollup.Lint(plain); len(problems) != 0 {
		t.Fatalf("the plain report breaks the wording rules: %v\n%s", problems, plain)
	}
}

// Titles and decisions are written by agents; the plain report must still keep its own wording rules.
func TestThePlainReportFitsAgentTextToItsOwnRules(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	long := "A React app made of Optics components with Sonner toasts, Vaul drawers, Base UI menus, a shared layout and one set of colors, fonts and spacing for every page."
	if _, err := h.Append("r-1", record.Event{Lane: "t5", Type: orchestrator.EvTaskAdded,
		Detail: map[string]any{"id": "t5", "title": "Shared layout, design tokens, schema, and route seams"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteDecision(record.Decision{Request: "r-1", Kind: "decided-for-you", Question: "Which stack?", Choice: long,
		Reason: long, By: "factory:strategist", DecidedForYou: true}); err != nil {
		t.Fatal(err)
	}
	plain, err := rollup.Plain(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plain, "Shared layout, design settings, schema, and route seams") || !strings.Contains(plain, "- Which stack? A React app") {
		t.Errorf("agent text is missing or not fitted:\n%s", plain)
	}
	if problems := rollup.Lint(plain); len(problems) != 0 {
		t.Fatalf("the plain report breaks the wording rules: %v\n%s", problems, plain)
	}
}

func TestThePlainReportDoesNotCountFreeSendBacksAsExtraTries(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	if _, err := h.Append("r-1", record.Event{Lane: "t1-1", Type: orchestrator.EvSendBack,
		Detail: map[string]any{"from": "qc", "kind": "retry-token", "free": true, "hash": "b"}}); err != nil {
		t.Fatal(err)
	}
	plain, err := rollup.Plain(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plain, "Extra tries used: 1.") {
		t.Errorf("a free send-back counted as an extra try:\n%s", plain)
	}
}

func TestTheLaneSummaryShowsEachStepsLatestResultAndWhatSentItBack(t *testing.T) {
	t.Parallel()
	h := bakeryRequest(t)
	summary, err := rollup.LaneSummary(h, "r-1", "t1-1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"### Lane t1-1: Home page and post page", "State: Ready to try on the test site.",
		"| qc/qc | pass | 0 | Ran 12 tests. |", "| code-review/code-review | pass | 0 | Read the fix. |",
		"Sent back: code-review (retry-token) ×1.", "Cost: 150000 tokens, $0.00, 10 minutes."} {
		if !strings.Contains(summary, want) {
			t.Errorf("the lane summary lacks %q:\n%s", want, summary)
		}
	}
	if strings.Contains(summary, "Open blocking findings") {
		t.Error("a finding the latest review no longer has is listed as open")
	}
	detailed, err := rollup.Detailed(h, "r-1")
	if err != nil || !strings.Contains(detailed, "| t3 | Comments | Stuck: needs you: the Engineer asked who approves comments |") ||
		!strings.Contains(detailed, "### Lane t2: Writer sign-in") {
		t.Fatalf("detailed: %v\n%s", err, detailed)
	}
}

func TestWorkTimeCountsOnlyTheTimeAStepWasRunning(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if _, err := h.Create("r-1", map[string]any{"title": "Bakery blog"}); err != nil {
		t.Fatal(err)
	}
	t0 := time.Now().Add(-2 * time.Hour)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	for _, r := range []record.RoleReport{
		{Role: "context-creator", Step: "turn-1", Started: at(0), Ended: at(60), Cost: record.Cost{Seconds: 60}},
		{Role: "engineer", Lane: "a", Step: "engineer", Started: at(1000), Ended: at(1300), Cost: record.Cost{Seconds: 300}},
		{Role: "engineer", Lane: "b", Step: "engineer", Started: at(1100), Ended: at(1400), Cost: record.Cost{Seconds: 300}},
		{Role: "qc", Lane: "a", Step: "qc", Started: at(1300), Ended: at(1330), Cost: record.Cost{Seconds: 30}},
	} {
		r.Request, r.Verdict, r.Next, r.Did = "r-1", record.Pass, "Merge", []string{"Worked."}
		if _, err := h.WriteReport(r); err != nil {
			t.Fatal(err)
		}
	}
	p, err := rollup.ProgressOf(h, "r-1")
	if err != nil {
		t.Fatal(err)
	}
	if want := 60.0 + 400; p.Spend.Seconds != want {
		t.Errorf("work time %v s, want %v: 60 s of context, then lanes a and b overlapping from 1000 to 1400 s; the wait before them is not counted", p.Spend.Seconds, want)
	}
}

func TestAStuckPartSaysWhetherAnotherTryHelpsAndTheReasonEndsWhenItMovesOn(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if _, err := h.Create("r-2", map[string]any{"title": "Bakery blog"}); err != nil {
		t.Fatal(err)
	}
	var events []record.Event
	for _, lane := range []string{"t1", "t2", "t3"} {
		events = append(events, record.Event{Lane: lane, Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": lane, "title": "Part " + lane}})
	}
	events = append(events,
		record.Event{Lane: "t1", Type: record.EvRequestBlocked, Detail: map[string]any{"reason": "the session ended at its turn cap"}},
		record.Event{Lane: "t2", Type: record.EvProblem, Detail: map[string]any{"reason": "fix attempts used up"}},
		record.Event{Lane: "t3", Type: orchestrator.EvParked, Detail: map[string]any{"waiting_for": "a person's OK on sign-in"}},
	)
	for _, e := range events {
		if _, err := h.Append("r-2", e); err != nil {
			t.Fatal(err)
		}
	}
	tasks := func() map[string]rollup.Task {
		t.Helper()
		list, err := rollup.Tasks(h, "r-2")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]rollup.Task{}
		for _, task := range list {
			out[task.Lane] = task
		}
		return out
	}
	got := tasks()
	if g := got["t1"]; g.State != rollup.StateStuck || !g.Resumable || g.Reason != "the session ended at its turn cap" {
		t.Errorf("a blocked part: %+v", g)
	}
	// A part that used up its tries is resumable too: a person's Try again reopens it with fresh fix attempts.
	if g := got["t2"]; g.State != rollup.StateStuck || !g.Resumable || g.Reason != "fix attempts used up" {
		t.Errorf("a part that used up its tries: %+v", g)
	}
	if g := got["t3"]; g.State != rollup.StateYourOK || g.Resumable || g.Reason != "a person's OK on sign-in" {
		t.Errorf("a part waiting for an OK: %+v", g)
	}
	for _, e := range []record.Event{
		{Lane: "t1", Type: record.EvStepStarted, Step: orchestrator.Engineer},
		{Lane: "t3", Type: orchestrator.EvSendBack, Detail: map[string]any{"kind": "retry-token"}},
	} {
		if _, err := h.Append("r-2", e); err != nil {
			t.Fatal(err)
		}
	}
	got = tasks()
	for _, lane := range []string{"t1", "t3"} {
		if g := got[lane]; g.Reason != "" || g.Resumable || g.State == rollup.StateStuck || g.State == rollup.StateYourOK {
			t.Errorf("part %s kept its old reason after moving on: %+v", lane, g)
		}
	}
	if g := got["t2"]; g.Reason == "" || !g.Resumable {
		t.Errorf("an untouched part lost its reason: %+v", g)
	}
}

func TestEstimatedCostPerTaskAndProgressFromAgySessions(t *testing.T) {
	t.Parallel()
	h := recordtest.New(t)
	if _, err := h.Create("r-cost", map[string]any{"title": "Cost baseline"}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range []record.Event{
		{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Auth flow"}},
		{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t2", "title": "Dashboard"}},
	} {
		if _, err := h.Append("r-cost", ev); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.SessionDone("r-cost", "t1", "engineer", "engineer", record.Session{
		ID:      "s1",
		Harness: "agy",
		Model:   "gemini-4-neon",
		Status:  "accepted",
		Turns:   2,
		Usage: []record.SessionUsage{
			{Model: "gemini-4-neon", Input: 1_000_000, Output: 100_000},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteReport(record.RoleReport{
		Role:    "engineer",
		Request: "r-cost",
		Lane:    "t1",
		Step:    "engineer",
		Verdict: record.Pass,
		Did:     []string{"Implemented auth."},
		Next:    "QC",
		Cost:    record.Cost{Harness: "agy", Model: "gemini-4-neon", Tokens: 1_100_000, Seconds: 30},
	}); err != nil {
		t.Fatal(err)
	}

	prog, err := rollup.ProgressOf(h, "r-cost")
	if err != nil {
		t.Fatal(err)
	}
	if prog.Spend.EstimatedUSD < 2.24 || prog.Spend.EstimatedUSD > 2.26 {
		t.Fatalf("Spend.EstimatedUSD = %v, want ~2.25", prog.Spend.EstimatedUSD)
	}

	detailed, err := rollup.Detailed(h, "r-cost")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"### Cost per task",
		"| t1 | Auth flow | 1100000 | 0.00 | 2.25 |",
		"| **all** | 2 task(s) | 1100000 | 0.00 | 2.25 |",
	} {
		if !strings.Contains(detailed, want) {
			t.Fatalf("detailed report missing %q:\n%s", want, detailed)
		}
	}

	plain, err := rollup.Plain(h, "r-cost")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plain, "Model fees: about $2.25.") {
		t.Fatalf("plain report missing estimated fee:\n%s", plain)
	}
	if problems := rollup.Lint(plain); len(problems) != 0 {
		t.Fatalf("plain report failed lint: %v\n%s", problems, plain)
	}
}
