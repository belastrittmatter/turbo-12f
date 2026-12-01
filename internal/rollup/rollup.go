package rollup

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

const (
	StateWaiting   = "Waiting its turn"
	StateBuilding  = "Being built"
	StateChecking  = "Being checked"
	StateFixing    = "Fixing a problem we found"
	StateYourOK    = "Waiting for your OK"
	StateOnTest    = "Ready to try on the test site"
	StateHeldBack  = "Held back"
	StateStuck     = "Stuck: needs you"
	StateLive      = "Live"
	StateUndone    = "Live but undone while we fix a problem"
	StateLiveFixes = "Fixing a problem on the live site"
)

type Task struct {
	Lane      string `json:"lane"`
	Title     string `json:"title"`
	State     string `json:"state"`
	Reason    string `json:"reason"`
	Resumable bool   `json:"resumable"`
}

// session is a logged agent session as a span, with the dollars its harness itself reported (see reportedCost).
type session struct {
	metrics.Span
	reportedUSD float64
}

// reportedCost is the dollars the harness reported for a session: the cost_usd of each model it billed, none for
// agy, which reports no cost.
func reportedCost(harness string, detail map[string]any) float64 {
	if harness == "agy" {
		return 0
	}
	var usd float64
	items, _ := detail["usage"].([]any)
	for _, item := range items {
		m, _ := item.(map[string]any)
		if c, ok := m["cost_usd"].(float64); ok && c > 0 {
			usd += c
		}
	}
	return usd
}

type data struct {
	req       string
	status    record.Status
	events    []record.Event
	reports   []record.RoleReport
	decisions []record.Decision
	// priced is set when the reports' cost was taken from the conversation's agent spans (see pricing.go); extra is
	// the span cost of roles that have no report.
	priced bool
	extra  []Unattached
	// sessions is every agent session the conversation logged, as the span the agent timeline shows: the before-build
	// roles (context, strategy) and the observer as well as the roles that run in a lane.
	sessions []session
}

func load(h record.Home, req string) (data, error) {
	return loadWith(h, req, nil)
}

// loadWith is load with the span costs of many conversations already read, so a rollup over many reads them once.
func loadWith(h record.Home, req string, pr *Pricing) (data, error) {
	d := data{req: req}
	var err error
	if d.events, err = h.Events(req); err != nil {
		return d, err
	}
	if d.reports, err = h.Reports(req); err != nil {
		return d, err
	}
	if pr == nil {
		pr = PricingOf(h, []string{req})
	}
	d.reports, d.extra, d.priced = pr.apply(req, d.reports)
	for _, e := range d.events {
		if e.Type != record.EvSession {
			continue
		}
		if sp, ok := metrics.SpanFromSession(req, e.Lane, e.Role, e.Step, e.Detail); ok {
			d.sessions = append(d.sessions, session{Span: sp, reportedUSD: reportedCost(sp.Harness, e.Detail)})
		}
	}
	if d.decisions, err = h.Decisions(req); err != nil {
		return d, err
	}
	d.status, err = h.LogStatus(req)
	return d, err
}

// totals is the conversation's cost, tokens and busy time: the reports' sum plus the span cost of roles with no report.
func (d data) totals() (usd float64, tokens int, secs float64) {
	usd, tokens, secs = totals(d.reports)
	return usd + unattachedUSD(d.extra), tokens, secs
}

func Tasks(h record.Home, req string) ([]Task, error) {
	d, err := load(h, req)
	if err != nil {
		return nil, err
	}
	return d.tasks(), nil
}

func (d data) tasks() []Task {
	return TasksFromEvents(d.events)
}

func TasksFromEvents(events []record.Event) []Task {
	return reduceLanes(events).tasks()
}

var plainChecks = []struct{ role, text string }{
	{"qc", "We built it and ran every automatic test, in a sealed box with no internet."},
	{"ui-check", "We took pictures of every screen and compared them with the test site."},
	{"deslop", "We cleaned up copied, unused and over-built code."},
	{"red-team", "We looked for leaked secrets, unsafe packages and ways around sign-in."},
	{"code-review", "A separate reviewer read every change against what you asked for."},
	{"devops", "We checked that it builds for the live site."},
}

func plainResult(r record.RoleReport) string {
	switch r.Verdict {
	case record.Pass:
		return "it passed"
	case record.Fail:
		return "it found problems, which we fixed or list above"
	default:
		return "it could not run, and we list why in the detailed report"
	}
}

func Plain(h record.Home, req string) (string, error) {
	d, err := load(h, req)
	if err != nil {
		return "", err
	}
	q, err := QualityOf(h, req)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n\n", cmp.Or(d.status.Title, "Your request"))

	b.WriteString("### What you asked for\n\n")
	for _, e := range d.events {
		if e.Type == record.EvInput && e.Lane == "" {
			if t, _ := e.Detail["text"].(string); t != "" {
				fmt.Fprintf(&b, "> %s\n\n", strings.ReplaceAll(strings.TrimSpace(t), "\n", "\n> "))
			}
		}
	}

	tasks := d.tasks()
	b.WriteString("### What's done\n\n")
	ready := 0
	for _, t := range tasks {
		fmt.Fprintf(&b, "- %s: %s.\n", spec.PlainFit(t.Title), strings.ToLower(t.State[:1])+t.State[1:])
		if t.State == StateOnTest {
			ready++
		}
	}
	if len(tasks) == 0 {
		b.WriteString("- Nothing has started yet.\n")
	} else {
		fmt.Fprintf(&b, "\n%d of %d parts are ready to try on the test site.\n", ready, len(tasks))
	}
	if line := bugBashLine(d.events); line != "" {
		b.WriteString("\n" + line + "\n")
	}

	b.WriteString("\n### Chosen for you\n\n")
	chosen := 0
	for _, dec := range d.decisions {
		if dec.DecidedForYou {
			fmt.Fprintf(&b, "- %s %s %s\n", plainSentence(dec.Question), plainSentence(dec.Choice), plainSentence(dec.Reason))
			chosen++
		}
	}
	if chosen == 0 {
		b.WriteString("Nothing: you decided everything.\n")
	} else {
		b.WriteString("\nYou can change any of these at any time.\n")
	}

	b.WriteString("\n### Not done and why\n\n")
	open := 0
	for _, t := range tasks {
		switch t.State {
		case StateOnTest, StateLive:
			continue
		case StateStuck:
			fmt.Fprintf(&b, "- %s is stuck and needs you.\n", spec.PlainFit(t.Title))
		case StateYourOK:
			fmt.Fprintf(&b, "- %s waits for your OK before it goes on the test site.\n", spec.PlainFit(t.Title))
		default:
			fmt.Fprintf(&b, "- %s is not finished yet.\n", spec.PlainFit(t.Title))
		}
		open++
	}
	if open == 0 {
		b.WriteString("Everything you asked for is on the test site.\n")
	}

	b.WriteString("\n### How we checked it\n\n")
	latest := latestByRole(d.reports)
	for _, c := range plainChecks {
		r, ok := latest[c.role]
		if !ok {
			continue
		}
		text := c.text
		if c.role == "qc" && slices.Contains(r.Done, "e2e passed") {
			text += " Every example you confirmed also ran in a real browser."
		}
		fmt.Fprintf(&b, "- %s This time %s.\n", text, plainResult(r))
	}
	b.WriteString("- Built by software factory agents, then checked by automated scripts and tests.\n")
	deslopReps := latestActiveRoleReports(d, "deslop")
	if len(deslopReps) > 0 {
		incomplete, openFindings := summarizeDeslopReports(deslopReps)
		if incomplete {
			b.WriteString("- Caution: part of the slop check did not finish this time.\n")
		} else if openFindings == 0 {
			b.WriteString("- The slop check finished with zero open findings.\n")
		}
	}
	if q.CatchRate >= 0 {
		fmt.Fprintf(&b, "- Our checks caught %.0f%% of the problems found so far: %d by us, %d reported by people.\n", q.CatchRate*100, q.Found, len(q.Escaped))
	}
	fmt.Fprintf(&b, "- We had to ask you %d question(s) while building.\n", q.BlockingQuestions)

	b.WriteString("\n### What it cost\n\n")
	usd, units, secs := d.totals()
	estUSD := d.estimatedSpend(d.reports, "")
	extra, _ := d.tries()
	fees := fmt.Sprintf("Model fees: $%.2f.", usd)
	if usd == 0 && estUSD > 0 {
		fees = fmt.Sprintf("Model fees: about $%.2f.", estUSD)
	}
	fmt.Fprintf(&b, "%s The models read and wrote %.1f million units of text. Work time: %s. Extra tries used: %d.\n",
		fees, float64(units)/1e6, plainDuration(secs), extra)
	return b.String(), nil
}

// plainSentence is text an agent wrote, fitted to the plain view and closed as a sentence, so the next one starts
// a sentence of its own and the word limit counts each apart.
func plainSentence(s string) string {
	s = strings.TrimSpace(spec.PlainFit(strings.TrimSpace(s)))
	if s == "" || strings.ContainsAny(s[len(s)-1:], ".!?") {
		return s
	}
	return s + "."
}

func Lint(text string) []spec.Problem { return spec.LintPlain(text) }

func Detailed(h record.Home, req string) (string, error) {
	return detailedReport(h, req, true)
}

func DetailedWithoutBrief(h record.Home, req string) (string, error) {
	return detailedReport(h, req, false)
}

func detailedReport(h record.Home, req string, includeBrief bool) (string, error) {
	d, err := load(h, req)
	if err != nil {
		return "", err
	}
	q, err := QualityOf(h, req)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## %s (detailed)\n\nRequest `%s`. Status: %s.\n\n", cmp.Or(d.status.Title, req), req, d.status.State)
	if includeBrief {
		b.WriteString(RenderReviewBrief(buildBrief(h, d, q)))
	}
	b.WriteString("### Tasks\n\n| Lane | Task | State |\n|---|---|---|\n")
	tasks := d.tasks()
	for _, t := range tasks {
		state := t.State
		if t.Reason != "" {
			state += ": " + t.Reason
		}
		fmt.Fprintf(&b, "| %s | %s | %s |\n", t.Lane, t.Title, state)
	}

	var oks []string
	for _, e := range d.events {
		switch {
		case e.Type == mergepolicy.EvApproval:
			oks = append(oks, fmt.Sprintf("- Lane %s, %v: approved by %v (%v)", e.Lane, e.Detail["rule"], e.Detail["by"], e.Detail["why"]))
		case e.Type == mergepolicy.EvMatch && e.Detail["would_wait"] == true:
			oks = append(oks, fmt.Sprintf("- Lane %s, %v: would have waited for the %v (%v)", e.Lane, e.Detail["rule"], e.Detail["approver"], e.Detail["why"]))
		}
	}
	if len(oks) > 0 {
		b.WriteString("\n### Needs your OK\n\nChanges our merge policy holds for a person: data that could be lost, sign-in, licences and delivery.\n\n")
		b.WriteString(strings.Join(oks, "\n") + "\n")
	}

	latest := latestByRole(d.reports)
	roles := make([]string, 0, len(latest))
	for r := range latest {
		roles = append(roles, r)
	}
	slices.Sort(roles)
	b.WriteString("\n### Latest result per role\n\n| Role | Step | Verdict | Findings | Notes |\n|---|---|---|---|---|\n")
	for _, role := range roles {
		r := latest[role]
		note := ""
		if r.Stub {
			note = "stub"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %d | %s |\n", role, r.Step, r.Verdict, len(r.Findings), note)
	}

	b.WriteString("\n### Quality\n\n" + q.Render())

	b.WriteString("\n### Not done\n\n")
	m := 0
	for _, role := range roles {
		for _, nd := range latest[role].NotDone {
			fmt.Fprintf(&b, "- %s: %s\n", role, nd)
			m++
		}
	}
	if m == 0 {
		b.WriteString("- Nothing.\n")
	}

	b.WriteString("\n### Cost per role\n\n| Role | Runs | Tokens | USD | Time |\n|---|---|---|---|---|\n")
	type sum struct {
		runs, tokens int
		usd, secs    float64
	}
	per := map[string]*sum{}
	for _, r := range d.reports {
		s := per[r.Role]
		if s == nil {
			s = &sum{}
			per[r.Role] = s
		}
		s.runs++
		s.tokens += r.Cost.Tokens
		s.usd += r.Cost.USD
		s.secs += r.Cost.Seconds
	}
	all := make([]string, 0, len(per))
	for r := range per {
		all = append(all, r)
	}
	slices.Sort(all)
	for _, r := range all {
		s := per[r]
		fmt.Fprintf(&b, "| %s | %d | %d | %.2f | %s |\n", r, s.runs, s.tokens, s.usd, plainDuration(s.secs))
	}
	usd, units, secs := d.totals()
	fmt.Fprintf(&b, "| **all** | %d | %d | %.2f | %s |\n", len(d.reports), units, usd, plainDuration(secs))

	if len(tasks) > 0 {
		b.WriteString("\n### Cost per task\n\n| Lane | Task | Tokens | Reported USD | Est. USD | Time |\n|---|---|---|---|---|---|\n")
		var taskTokens int
		var taskUSD, taskEstUSD, taskSecs float64
		for _, t := range tasks {
			var lReports []record.RoleReport
			for _, r := range d.reports {
				if r.Lane == t.Lane {
					lReports = append(lReports, r)
				}
			}
			sp := d.laneSpend(lReports, t.Lane)
			taskTokens += sp.Tokens
			taskUSD += sp.USD
			taskEstUSD += sp.EstimatedUSD
			taskSecs += sp.Seconds
			fmt.Fprintf(&b, "| %s | %s | %d | %.2f | %.2f | %s |\n", t.Lane, t.Title, sp.Tokens, sp.USD, sp.EstimatedUSD, plainDuration(sp.Seconds))
		}
		allEst := d.estimatedSpend(d.reports, "")
		if allEst < taskEstUSD {
			allEst = taskEstUSD
		}
		fmt.Fprintf(&b, "| **all** | %d task(s) | %d | %.2f | %.2f | %s |\n", len(tasks), units, usd, allEst, plainDuration(secs))
		_ = taskTokens
		_ = taskUSD
		_ = taskSecs
	}

	for _, t := range tasks {
		text, err := laneSummary(d, t.Lane)
		if err != nil {
			return "", err
		}
		b.WriteString("\n" + text)
	}
	return b.String(), nil
}

func LaneSummary(h record.Home, req, lane string) (string, error) {
	d, err := load(h, req)
	if err != nil {
		return "", err
	}
	return laneSummary(d, lane)
}

func laneSummary(d data, lane string) (string, error) {
	var task *Task
	for _, t := range d.tasks() {
		if t.Lane == lane {
			task = &t
			break
		}
	}
	if task == nil {
		return "", fmt.Errorf("request %s has no lane %s", d.req, lane)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "### Lane %s: %s\n\nState: %s.\n\n", lane, task.Title, task.State)
	if task.Reason != "" {
		fmt.Fprintf(&b, "Stopped because: %s\n\n", task.Reason)
	}
	latest := map[string]record.RoleReport{}
	var steps []string
	var usd, secs float64
	tokens := 0
	for _, r := range d.reports {
		if r.Lane != lane {
			continue
		}
		key := r.Role + "/" + r.Step
		if _, seen := latest[key]; !seen {
			steps = append(steps, key)
		}
		latest[key] = r
		usd += r.Cost.USD
		secs += r.Cost.Seconds
		tokens += r.Cost.Tokens
	}
	b.WriteString("| Step | Verdict | Findings | Did |\n|---|---|---|---|\n")
	for _, k := range steps {
		r := latest[k]
		did := ""
		if len(r.Did) > 0 {
			did = strings.Join(strings.Fields(strings.ReplaceAll(r.Did[len(r.Did)-1], "|", "/")), " ")
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %s |\n", k, r.Verdict, len(r.Findings), did)
	}
	sendBacks := map[string]int{}
	for _, e := range d.events {
		if e.Lane == lane && e.Type == orchestrator.EvSendBack {
			from, _ := e.Detail["from"].(string)
			kind, _ := e.Detail["kind"].(string)
			sendBacks[from+" ("+kind+")"]++
		}
	}
	if len(sendBacks) > 0 {
		keys := make([]string, 0, len(sendBacks))
		for k := range sendBacks {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		b.WriteString("\nSent back: ")
		for i, k := range keys {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s ×%d", k, sendBacks[k])
		}
		b.WriteString(".\n")
	}
	var open []string
	for _, k := range steps {
		for _, f := range latest[k].Findings {
			if f.Severity == record.Blocking && latest[k].Verdict != record.Pass {
				open = append(open, fmt.Sprintf("- %s: %s", k, firstLine(f.Message)))
			}
		}
	}
	if len(open) > 0 {
		b.WriteString("\nOpen blocking findings:\n\n" + strings.Join(open, "\n") + "\n")
	}
	estUSD := d.estimatedSpend(d.reports, lane)
	if usd == 0 && estUSD > 0 {
		fmt.Fprintf(&b, "\nCost: %d tokens, est. $%.2f, %s.\n", tokens, estUSD, plainDuration(secs))
	} else {
		fmt.Fprintf(&b, "\nCost: %d tokens, $%.2f, %s.\n", tokens, usd, plainDuration(secs))
	}
	return b.String(), nil
}

func totals(rs []record.RoleReport) (usd float64, tokens int, secs float64) {
	for _, r := range rs {
		usd += r.Cost.USD
		tokens += r.Cost.Tokens
	}
	return usd, tokens, busySeconds(rs)
}

type interval struct{ from, to time.Time }

func reportIntervals(rs []record.RoleReport) []interval {
	out := make([]interval, 0, len(rs))
	for _, r := range rs {
		if r.Ended.IsZero() || r.Cost.Seconds <= 0 {
			continue
		}
		out = append(out, interval{r.Ended.Add(-time.Duration(r.Cost.Seconds * float64(time.Second))), r.Ended})
	}
	return out
}

// busyTime is how long at least one of the intervals was running: overlapping ones count once.
func busyTime(spans []interval) float64 {
	slices.SortFunc(spans, func(a, b interval) int { return a.from.Compare(b.from) })
	var busy time.Duration
	var cur interval
	for i, s := range spans {
		switch {
		case i == 0:
			cur = s
		case s.from.After(cur.to):
			busy += cur.to.Sub(cur.from)
			cur = s
		case s.to.After(cur.to):
			cur.to = s.to
		}
	}
	busy += cur.to.Sub(cur.from)
	return busy.Seconds()
}

func busySeconds(rs []record.RoleReport) float64 { return busyTime(reportIntervals(rs)) }

func plainDuration(secs float64) string {
	d := time.Duration(secs) * time.Second
	count := func(n int, unit string) string {
		if n == 1 {
			return "1 " + unit
		}
		return fmt.Sprintf("%d %ss", n, unit)
	}
	if d < time.Minute {
		return count(int(d.Seconds()), "second")
	}
	h, m := int(d.Hours()), int(d.Minutes())%60
	if h == 0 {
		return count(m, "minute")
	}
	return fmt.Sprintf("%d h %02d min", h, m)
}

func latestByRole(rs []record.RoleReport) map[string]record.RoleReport {
	m := map[string]record.RoleReport{}
	for _, r := range rs {
		m[r.Role] = r
	}
	return m
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(line); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return line
}

func bugBashLine(events []record.Event) string {
	pass, fail, bugs := BugBashTally(events)
	if pass+fail == 0 && bugs == 0 {
		return ""
	}
	return fmt.Sprintf("Bug bash so far: %d step(s) passed, %d failed, %d bug(s) reported.", pass, fail, bugs)
}
