package metrics

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func ev(seq int, at float64, typ, lane, role string, detail map[string]any) Event {
	return Event{Seq: seq, TS: 1_700_000_000 + at, Type: typ, Lane: lane, Role: role, Detail: detail}
}

func near(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

func sampleOf(t *testing.T, samples []Sample, metric string) Sample {
	t.Helper()
	for _, s := range samples {
		if s.Metric == metric {
			return s
		}
	}
	t.Fatalf("no %s sample in %d samples", metric, len(samples))
	return Sample{}
}

func hasSample(samples []Sample, metric string) bool {
	for _, s := range samples {
		if s.Metric == metric {
			return true
		}
	}
	return false
}

func TestEstimateCostUsesTheTableInForceOnTheDay(t *testing.T) {
	cr, cw := int64(1_000_000), int64(1_000_000)
	u := Usage{Model: "claude-haiku-5-5", Input: 1_000_000, Output: 1_000_000, CacheRead: cr, CacheWrite: cw}
	usd, table, ok := EstimateCost(time.Date(2026, 11, 11, 9, 0, 0, 0, time.UTC), u)
	if !ok || table != "2026-11-11" {
		t.Fatalf("ok=%v table=%s", ok, table)
	}
	near(t, "haiku on 11-11", usd, 1+5+0.10+1.25)
	usd, table, _ = EstimateCost(time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC), u)
	if table != "2026-11-13" {
		t.Fatalf("table = %s", table)
	}
	near(t, "haiku on 11-15", usd, 0.1+0.5+0.01+0.125)
	neon := Usage{Model: "gemini-4-neon-medium", Input: 1_000_000, Output: 1_000_000}
	if _, _, ok := EstimateCost(time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC), neon); ok {
		t.Fatal("gemini-4-neon priced before its 2026-11-18 release")
	}
	usd, table, _ = EstimateCost(time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), neon)
	if table != "2026-11-18" {
		t.Fatalf("neon table = %s", table)
	}
	near(t, "neon on 11-20", usd, 3+15)
	gem := Usage{Model: "gemini-4-carbon", Input: 1_000_000, Output: 1_000_000}
	usd, _, _ = EstimateCost(time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), gem)
	near(t, "gemini before the increase", usd, 12)
	usd, _, _ = EstimateCost(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), gem)
	near(t, "gemini after the increase", usd, 24)
}

func TestEstimateCostNormalizesProviderAndThinkingLevel(t *testing.T) {
	at := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	usd, _, ok := EstimateCost(at, Usage{Model: "anthropic/claude-sonnet-5-5", Input: 1_000_000})
	if !ok {
		t.Fatal("provider prefix must be dropped")
	}
	near(t, "sonnet input", usd, 2)
	if _, _, ok := EstimateCost(at, Usage{Model: "gemini-3.8-flash-high", Input: 1}); !ok {
		t.Fatal("a thinking level suffix must be dropped")
	}
	if _, _, ok := EstimateCost(at, Usage{Model: "mystery-model", Input: 1}); ok {
		t.Fatal("an unknown model must be unpriced")
	}
	if _, _, ok := EstimateCost(at, Usage{Model: "gemini-3-pro", Input: 1, CacheWrite: 5}); ok {
		t.Fatal("a token class without a price must be unpriced, not free")
	}
}

func TestCostOfPrefersReportedAndSaysWhereTheNumberCameFrom(t *testing.T) {
	at := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	usd, src := CostOf(at, []Usage{{Model: "claude-opus-5-5", Input: 10, CostUSD: 0.42}})
	if usd != 0.42 || src != "reported" {
		t.Fatalf("reported: %v %s", usd, src)
	}
	usd, src = CostOf(at, []Usage{{Model: "claude-opus-5-5", Input: 1_000_000}})
	near(t, "estimated", usd, 4)
	if src != "estimated:2026-11-18" {
		t.Fatalf("source %s", src)
	}
	if usd, src = CostOf(at, []Usage{{Model: "mystery", Input: 5}}); usd != 0 || src != "unpriced" {
		t.Fatalf("unpriced: %v %s", usd, src)
	}
	if _, src = CostOf(at, []Usage{{Model: "claude-opus-5-5", Input: 1}, {Model: "mystery", Input: 1}}); src != "partial" {
		t.Fatalf("partial: %s", src)
	}
	if usd, src = CostOf(at, nil); usd != 0 || src != "reported" {
		t.Fatalf("no usage: %v %s", usd, src)
	}
}

func TestSpanFromSession(t *testing.T) {
	detail := map[string]any{
		"id": "analyzer-abc", "harness": "omp", "model": "anthropic/claude-sonnet-5-5", "started": 1_700_000_000.0, "ended": 1_700_000_090.5,
		"status": "accepted", "turns": 4.0,
		"usage": []any{map[string]any{"model": "anthropic/claude-sonnet-5-5", "input": 1000.0, "output": 200.0, "cache_read": 5000.0, "cache_write": 300.0}},
		"tools": []any{map[string]any{"name": "bash", "at": 1.0, "ms": 5.0}, map[string]any{"name": "edit", "failed": true}},
	}
	s, ok := SpanFromSession("r-1", "t1", "analyzer", "analyze", detail)
	if !ok {
		t.Fatal("no span")
	}
	if s.ID != "s:r-1:analyzer-abc" || s.Lane != "t1" || s.Role != "analyzer" || s.Mode != "analyze" || s.Harness != "omp" || s.Exit != "accepted" {
		t.Fatalf("span %+v", s)
	}
	if s.TokensIn != 1000 || s.TokensOut != 200 || s.CacheRead != 5000 || s.CacheWrite != 300 || s.ToolCalls != 2 || s.ToolFailures != 1 {
		t.Fatalf("counts %+v", s)
	}
	if got := s.Ended.Sub(s.Started); got != 90500*time.Millisecond {
		t.Fatalf("duration %v", got)
	}
	want := (1000*3.0 + 200*15.0 + 5000*0.3 + 300*3.75) / 1e6 // a session before the first table is priced by the earliest table
	near(t, "cost", s.CostUSD, want)
	if !strings.HasPrefix(s.CostSource, "estimated:") {
		t.Fatalf("source %s", s.CostSource)
	}

	detail["usage"].([]any)[0].(map[string]any)["cost_usd"] = 1.5
	if s, _ = SpanFromSession("r-1", "", "context-creator", "context-creator", detail); s.CostUSD != 1.5 || s.CostSource != "reported" || s.Mode != "" {
		t.Fatalf("reported cost: %+v", s)
	}
	detail["harness"] = "agy"
	if s, _ = SpanFromSession("r-1", "", "x", "x", detail); s.CostSource == "reported" {
		t.Fatal("agy reports no cost; a number on its session must not be trusted")
	}
	if _, ok := SpanFromSession("r-1", "", "x", "x", map[string]any{"started": 1.0}); ok {
		t.Fatal("a session without an id has no stable key")
	}
}

func TestWaitsFromEvents(t *testing.T) {
	events := []Event{
		ev(1, 0, EvInput, "", "context-creator", map[string]any{"text": "build me a blog", "by": "person:a"}),
		ev(2, 10, EvQuestion, "", "context-creator", map[string]any{"turn": 1.0, "id": "q1-1", "text": "Name?"}),
		ev(3, 10, EvQuestion, "", "context-creator", map[string]any{"turn": 1.0, "id": "q1-2", "text": "Colour?"}),
		ev(4, 70, EvInput, "", "context-creator", map[string]any{"text": "x", "by": "person:a"}),
		ev(5, 80, EvSpecWritten, "", "context-creator", map[string]any{"gate_open": false, "draft": true}),
		ev(6, 200, EvConfirmed, "", "context-creator", nil),
		ev(7, 300, EvRequestBlocked, "t1", "engineer", nil),
		ev(8, 360, EvAnswer, "t1", "engineer", map[string]any{"text": "go", "by": "person:a"}),
		ev(9, 400, EvQuestion, "t2", "analyzer", map[string]any{"text": "Which db?"}),
	}
	waits := WaitsFromEvents("r-1", "demo", events)
	if len(waits) != 4 {
		t.Fatalf("got %d waits: %+v", len(waits), waits)
	}
	q, plan, blocked, open := waits[0], waits[1], waits[2], waits[3]
	if q.Kind != WaitQuestion || q.Answered.Sub(q.Asked) != 60*time.Second || int(num(q.Attrs["questions"])) != 2 {
		t.Fatalf("question batch: %+v", q)
	}
	if q.ID != "w:r-1:2:question" || q.Project != "demo" || q.Attrs["answered_by"] != "person:a" {
		t.Fatalf("question identity: %+v", q)
	}
	if plan.Kind != WaitPlanConfirm || plan.Answered.Sub(plan.Asked) != 120*time.Second {
		t.Fatalf("plan wait: %+v", plan)
	}
	if blocked.Kind != WaitBlocked || blocked.Lane != "t1" || blocked.Answered.Sub(blocked.Asked) != 60*time.Second {
		t.Fatalf("blocked wait: %+v", blocked)
	}
	if open.Kind != WaitQuestion || open.Lane != "t2" || !open.Answered.IsZero() {
		t.Fatalf("a question with no answer is an open wait: %+v", open)
	}
}

func TestPlanWaitEndsWhenAChangeIsRequested(t *testing.T) {
	events := []Event{
		ev(1, 0, EvSpecWritten, "", "", map[string]any{"gate_open": false}),
		ev(2, 30, EvInput, "", "", map[string]any{"text": "Change the plan: no newsletter"}),
		ev(3, 60, EvSpecWritten, "", "", map[string]any{"gate_open": false}),
		ev(4, 100, EvConfirmed, "", "", nil),
	}
	waits := WaitsFromEvents("r", "", events)
	if len(waits) != 2 || waits[0].Answered.Sub(waits[0].Asked) != 30*time.Second || waits[1].Answered.Sub(waits[1].Asked) != 40*time.Second {
		t.Fatalf("%+v", waits)
	}
}

// A person's Try again resumes a blocked lane without an answer: once the lane starts a step again, nothing waits on
// them, so the wait must end there and not grow while the factory works.
func TestALanesWaitEndsWhenTheLaneStartsAgain(t *testing.T) {
	events := []Event{
		ev(1, 0, EvRequestBlocked, "t1", "red-team", nil),
		ev(2, 20, EvQuestion, "t2", "engineer", map[string]any{"text": "Which db?"}),
		ev(3, 30, EvQuestion, "", "context-creator", map[string]any{"text": "Name?"}),
		ev(4, 50, EvStepStarted, "t2", "", nil),
		ev(5, 90, EvStepStarted, "t1", "", nil),
		ev(6, 100, EvRequestBlocked, "t1", "qc", nil),
	}
	waits := WaitsFromEvents("r", "", events)
	if len(waits) != 4 {
		t.Fatalf("got %d waits: %+v", len(waits), waits)
	}
	blocked, question, asked, again := waits[0], waits[1], waits[2], waits[3]
	if blocked.Answered.Sub(blocked.Asked) != 90*time.Second {
		t.Fatalf("t1's block should end when t1 starts again (and not when t2 does): %+v", blocked)
	}
	if question.Answered.Sub(question.Asked) != 30*time.Second {
		t.Fatalf("t2's question should end when t2 starts again: %+v", question)
	}
	if !asked.Answered.IsZero() {
		t.Fatalf("a question before the build waits for a person, whatever lane starts: %+v", asked)
	}
	if again.Kind != WaitBlocked || again.Lane != "t1" || !again.Answered.IsZero() {
		t.Fatalf("a new block after the restart is a new open wait: %+v", again)
	}
}

func questionEvent(seq int, at float64, turn int, id, text, must, rec string, options ...string) Event {
	var opts []any
	for _, o := range options {
		opts = append(opts, map[string]any{"label": o})
	}
	d := map[string]any{"turn": float64(turn), "id": id, "text": text, "must_have": must, "recommended": rec}
	if len(opts) > 0 {
		d["options"] = opts
	}
	return ev(seq, at, EvQuestion, "", "context-creator", d)
}

func TestQuestionSamples(t *testing.T) {
	events := []Event{
		ev(1, 0, EvInput, "", "context-creator", map[string]any{"text": "a shop", "by": "person:a"}),
		questionEvent(2, 5, 1, "q1-1", "What is the shop called?", "name", ""),
		questionEvent(3, 5, 1, "q1-2", "Which style?", "style", "Warm", "Warm", "Plain", "Bold"),
		questionEvent(4, 5, 1, "q1-3", "Take cards?", "pay", "Yes", "Yes", "No"),
		ev(5, 65, EvInput, "", "context-creator", map[string]any{"by": "person:a",
			"text": "1. What is the shop called?\nAnswer: Bean There\n\n2. Which style?\nAnswer: Warm\n\n3. Take cards?\nAnswer: only on Fridays"}),
		questionEvent(6, 70, 2, "q2-1", "Which style would you like?", "style", "", "Warm", "Plain"),
		ev(7, 100, EvInput, "", "context-creator", map[string]any{"by": "person:a", "text": "Plain"}),
		ev(8, 110, EvSpecWritten, "", "context-creator", map[string]any{"gate_open": false, "draft": true, "decided_for_you": []any{"currency"}}),
		ev(9, 150, EvInput, "", "context-creator", map[string]any{"by": "person:a", "text": "Change the plan: add a wishlist"}),
		ev(10, 160, EvSpecWritten, "", "context-creator", map[string]any{"gate_open": false, "draft": true}),
		ev(11, 700, EvConfirmed, "", "context-creator", nil),
	}
	got := QuestionSamples("r-1", "demo", events)
	near(t, "asked", sampleOf(t, got, QuestionsAsked).Value, 4)
	near(t, "rounds", sampleOf(t, got, QuestionsRounds).Value, 2)
	near(t, "reasked", sampleOf(t, got, QuestionsReasked).Value, 1) // "style" came back in round 2

	// Answered with options: style=Warm (an option), pay="only on Fridays" (custom), style=Plain (option). Two of three offered options and
	// one was custom; "Bean There" had no options so it is out of the denominator.
	custom := sampleOf(t, got, QuestionsCustomRate)
	near(t, "custom rate", custom.Value, 1.0/3.0)

	// defaulted: Warm == recommended (1); everything else is not a suggestion; plus one decided for you out of 4 answers + 1.
	def := sampleOf(t, got, QuestionsDefaultRate)
	near(t, "default rate", def.Value, 2.0/5.0)

	near(t, "plan change rate", sampleOf(t, got, QuestionsPlanChange).Value, 0.5)
	ttc := sampleOf(t, got, QuestionsTimeToAccept)
	near(t, "time to confirm", ttc.Value, 700)
	if ttc.Key != "q:r-1:questions.time_to_confirm" || ttc.Scope != ScopeQuestions || ttc.Project != "demo" || ttc.Unit != "seconds" {
		t.Fatalf("identity %+v", ttc)
	}
	if !ttc.At.Equal(fromUnix(1_700_000_700)) {
		t.Fatalf("time to confirm is observed at the confirmation: %v", ttc.At)
	}
}

func TestQuestionSamplesOmitRatesWithoutADenominator(t *testing.T) {
	events := []Event{ev(1, 0, EvInput, "", "context-creator", map[string]any{"text": "hi"})}
	got := QuestionSamples("r", "", events)
	near(t, "asked", sampleOf(t, got, QuestionsAsked).Value, 0)
	for _, m := range []string{QuestionsCustomRate, QuestionsDefaultRate, QuestionsPlanChange, QuestionsTimeToAccept} {
		if hasSample(got, m) {
			t.Errorf("%s must not be recorded without data", m)
		}
	}
	if len(QuestionSamples("r", "", nil)) != 0 {
		t.Fatal("an empty conversation has no question samples")
	}
}

func TestNotSureAndFactoryAnswersCountAsDefaults(t *testing.T) {
	events := []Event{
		questionEvent(1, 0, 1, "q1-1", "Which colour?", "colour", "", "Red", "Blue"),
		ev(2, 10, EvInput, "", "context-creator", map[string]any{"by": "person:a", "text": "Not sure, pick the best"}),
		questionEvent(3, 20, 2, "q2-1", "Which font?", "font", "", "Serif", "Sans"),
		ev(4, 30, EvInput, "", "context-creator", map[string]any{"by": "factory:observer", "text": "Sans"}),
	}
	got := QuestionSamples("r", "", events)
	near(t, "default rate", sampleOf(t, got, QuestionsDefaultRate).Value, 1)
	near(t, "custom rate", sampleOf(t, got, QuestionsCustomRate).Value, 0.5) // "Not sure, pick the best" is free text on a question with options
}

func qcReport(lane, mutation string, lintFailures int) Report {
	r := Report{Role: "qc", Lane: lane, Step: "static", Verdict: "pass",
		Checks: []Check{{Name: "mutation", Status: "passed", Detail: mutation}}}
	for range lintFailures {
		r.Findings = append(r.Findings, Finding{ID: "x", Rule: "qc-lint"})
	}
	return r
}

func TestCodeSamples(t *testing.T) {
	snap := Snapshot{Conversation: "r-1", Project: "demo",
		Events: []Event{
			ev(1, 0, EvStepDone, "t1", "", map[string]any{"files": []any{"a.go", "b.go"}}),
			ev(2, 10, EvSendBack, "t1", "", map[string]any{"kind": "fix-attempt"}),
			ev(3, 20, EvSendBack, "t1", "", map[string]any{"kind": "retry-token"}),
			ev(4, 30, EvSendBack, "t2", "", map[string]any{"kind": "fix-attempt"}),
			ev(5, 40, EvStepDone, "t2", "", map[string]any{"files": []any{"b.go", "c.go"}}),
			ev(6, 50, EvBugReported, "", "", nil),
		},
		Reports: []Report{
			qcReport("t1", "1 mutants killed, 9 survived; 2 changed test files checked", 2),
			qcReport("t1", "8 mutants killed, 2 survived; 2 changed test files checked", 1), // the later run replaces the first
			qcReport("t2", "2 mutants killed, 0 survived; 1 changed test files checked", 0),
			{Role: "code-review", Lane: "t1", Verdict: "fail"},
			{Role: "code-review", Lane: "t1", Verdict: "pass"},
		},
	}
	got := CodeSamples(snap)
	score := sampleOf(t, got, CodeMutationScore)
	near(t, "mutation score", score.Value, 10.0/12.0)
	near(t, "surviving", sampleOf(t, got, CodeSurvivingMutants).Value, 2)
	near(t, "lint", sampleOf(t, got, CodeLintFindings).Value, 3)
	near(t, "review rounds", sampleOf(t, got, CodeReviewRounds).Value, 1)
	loops := sampleOf(t, got, CodeRepairLoops)
	near(t, "repair loops", loops.Value, 3)
	if loops.Dims["fix-attempt"] != 2 || loops.Dims["retry-token"] != 1 {
		t.Fatalf("loop dims %v", loops.Dims)
	}
	near(t, "escaped", sampleOf(t, got, CodeEscapedDefects).Value, 1)
	files := sampleOf(t, got, CodeFilesTouched)
	near(t, "files", files.Value, 3)
	if names, _ := files.Dims["files"].([]string); len(names) != 3 || names[0] != "a.go" {
		t.Fatalf("file names %v", files.Dims["files"])
	}
	if score.Key != "c:r-1:code.mutation_score" || score.Scope != ScopeCode || score.Project != "demo" {
		t.Fatalf("identity %+v", score)
	}
}

func TestCodeSamplesSayNothingBeforeTheBuildRuns(t *testing.T) {
	got := CodeSamples(Snapshot{Conversation: "r", Events: []Event{ev(1, 0, EvInput, "", "", nil)}})
	if len(got) != 0 {
		t.Fatalf("a conversation with no reports has no code samples: %+v", got)
	}
}

func TestUIStatsSamples(t *testing.T) {
	u := UIStats{Conversation: "r-1", Lane: "t1", Compared: 6, Unpredicted: 2, DiffRatio: 0.0125, DiffValid: true, Unstyled: 1,
		Axe: map[string]int{"critical": 1, "serious": 2, "minor": 4}, AxeRan: true,
		Design: map[string]int{DesignInlineStyle: 2, DesignHardColor: 3}, DesignScanned: true}
	got := u.Samples()
	near(t, "axe", sampleOf(t, got, UIAxeViolations).Value, 7)
	near(t, "axe serious", sampleOf(t, got, UIAxeSerious).Value, 3)
	near(t, "diff", sampleOf(t, got, UIVisualDiffRatio).Value, 0.0125)
	near(t, "unpredicted", sampleOf(t, got, UIUnpredictedShots).Value, 2)
	near(t, "design", sampleOf(t, got, UIDesignViolations).Value, 5)
	near(t, "unstyled", sampleOf(t, got, UIUnstyledScreens).Value, 1)
	if s := sampleOf(t, got, UIAxeViolations); s.Key != "u:r-1:t1:ui.axe_violations" || s.Dims["critical"] != 1 || s.Dims["lane"] != "t1" {
		t.Fatalf("axe sample %+v", s)
	}
	bare := UIStats{Conversation: "r", Lane: "t"}.Samples()
	for _, m := range []string{UIAxeViolations, UIAxeSerious, UIVisualDiffRatio, UIDesignViolations} {
		if hasSample(bare, m) {
			t.Errorf("%s must not be recorded when it was not measured", m)
		}
	}
}

func TestScanDesign(t *testing.T) {
	added := []AddedLine{
		{"src/Card.tsx", `<div style={{ color: "red" }} className="p-4">`},
		{"src/Card.tsx", `<p className="text-[#ff0000] w-[13px]">hi</p>`},
		{"src/card.css", `.card { background: #fafafa; border: 1px solid rgb(0 0 0 / 10%); }`},
		{"src/index.css", `  --brand: #112233;`},
		{"src/theme.css", `.dark { color: #fff; }`},
		{"src/util.ts", `const c = "#abcdef"`},
		{"src/Page.tsx", `<div className="bg-background text-foreground p-4">`},
	}
	counts, scanned := ScanDesign(added)
	if !scanned {
		t.Fatal("UI source was scanned")
	}
	if counts[DesignInlineStyle] != 1 || counts[DesignHardColor] != 2 || counts[DesignArbitrary] != 2 {
		t.Fatalf("counts %v", counts)
	}
	if _, scanned := ScanDesign([]AddedLine{{"main.go", `x := "#fff"`}}); scanned {
		t.Fatal("a change with no UI source is not scanned")
	}
}

func solid(w, h int, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	return img
}

func encode(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPixelDiffRatio(t *testing.T) {
	white := color.RGBA{255, 255, 255, 255}
	a := solid(10, 10, white)
	b := solid(10, 10, white)
	for x := range 10 {
		b.Set(x, 0, color.RGBA{0, 0, 0, 255}) // one row of ten differs
	}
	got, err := PixelDiffRatio(encode(t, a), encode(t, b))
	if err != nil {
		t.Fatal(err)
	}
	near(t, "one row of ten", got, 0.1)
	got, _ = PixelDiffRatio(encode(t, a), encode(t, a))
	near(t, "identical", got, 0)
	got, _ = PixelDiffRatio(encode(t, solid(10, 10, white)), encode(t, solid(10, 20, white)))
	near(t, "a taller page differs by the new area", got, 0.5)
	if _, err := PixelDiffRatio([]byte("not a png"), encode(t, a)); err == nil {
		t.Fatal("garbage must be an error")
	}
}

func TestCatalogueIsDocumented(t *testing.T) {
	raw, err := os.ReadFile("../../docs/metrics.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	seen := map[string]bool{}
	for _, d := range Catalogue {
		if seen[d.Name] {
			t.Errorf("%s is defined twice", d.Name)
		}
		seen[d.Name] = true
		if !strings.Contains(doc, "`"+d.Name+"`") {
			t.Errorf("docs/metrics.md does not define %s", d.Name)
		}
		if d.Unit == "" || d.Definition == "" || (d.Good != Lower && d.Good != Higher) {
			t.Errorf("%s has an incomplete definition", d.Name)
		}
		if !strings.Contains(doc, d.Unit) {
			t.Errorf("docs/metrics.md never names the unit %s", d.Unit)
		}
	}
}

func TestBreached(t *testing.T) {
	mut, _ := Lookup(CodeMutationScore)
	if !mut.Breached(0.5) || mut.Breached(0.9) || mut.Breached(0.8) {
		t.Fatal("a higher-is-better metric breaches below its limit only")
	}
	axe, _ := Lookup(UIAxeSerious)
	if !axe.Breached(1) || axe.Breached(0) {
		t.Fatal("a lower-is-better metric breaches above its limit only")
	}
}

func TestPhaseOf(t *testing.T) {
	for role, want := range map[string]string{
		"context-creator": "plan", "strategist": "plan", "analyzer": "analyze", "engineer": "implement", "green": "implement",
		"code-review": "review", "qc": "verify", "ui-check": "verify", "red-team": "verify", "release": "release", "observer": "other",
	} {
		if got := PhaseOf(role); got != want {
			t.Errorf("PhaseOf(%s) = %s, want %s", role, got, want)
		}
	}
}

func TestRunSpan(t *testing.T) {
	start := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	s := RunSpan(RunSession{Run: "run-1", Lane: "u1", Role: "green", Mode: "tdd", Session: "abc", Project: "demo", Harness: "omp",
		Started: start, Ended: start.Add(time.Minute), Status: "accepted", Turns: 2,
		Usage:      []Usage{{Model: "claude-opus-5-5", Input: 1_000_000, Output: 1_000_000}},
		ToolFailed: []bool{false, true, false}})
	if s.ID != "run:run-1:abc" || s.Run != "run-1" || s.Conversation != "" || s.Project != "demo" || s.Mode != "tdd" || s.Exit != "accepted" {
		t.Fatalf("span %+v", s)
	}
	near(t, "cost", s.CostUSD, 24)
	if s.CostSource != "estimated:2026-11-18" || s.ToolCalls != 3 || s.ToolFailures != 1 || s.TokensIn != 1_000_000 {
		t.Fatalf("span %+v", s)
	}
	agy := RunSpan(RunSession{Run: "r", Session: "s", Harness: "agy", Started: start, Usage: []Usage{{Model: "mystery", Input: 1, CostUSD: 5}}})
	if agy.CostUSD != 0 || agy.CostSource != "unpriced" || agy.Attrs["tools_reported"] != false {
		t.Fatalf("agy span %+v", agy)
	}
}

func TestApprovalWaitIsOneRowAskedThenAnswered(t *testing.T) {
	asked := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	open := ApprovalWait("1-abc", "r-1", "t1", "engineer", asked, time.Time{}, "")
	closed := ApprovalWait("1-abc", "r-1", "t1", "engineer", asked, asked.Add(time.Minute), "allow")
	if open.ID != closed.ID || open.Kind != WaitApproval || !open.Answered.IsZero() || closed.Attrs["decision"] != "allow" {
		t.Fatalf("%+v %+v", open, closed)
	}
}
