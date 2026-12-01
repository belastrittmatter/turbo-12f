package metrics

import (
	"context"
	"errors"
	"math"
	"sort"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// Store reads metrics rows.
type Store struct{ db *db.Client }

// NewStore reads through c.
func NewStore(c *db.Client) *Store { return &Store{db: c} }

// ErrBadRange is returned for a range other than 7d, 30d or 90d.
var ErrBadRange = errors.New("metrics: range must be 7d, 30d or 90d")

// ErrBadScope is returned for a scope other than ui, code or questions.
var ErrBadScope = errors.New("metrics: scope must be ui, code or questions")

// ParseRange reads "7d", "30d" or "90d"; empty is 30d.
func ParseRange(s string) (days int, label string, err error) {
	switch s {
	case "", "30d":
		return 30, "30d", nil
	case "7d":
		return 7, "7d", nil
	case "90d":
		return 90, "90d", nil
	}
	return 0, "", ErrBadRange
}

func ms(t time.Time) int64 { return t.UnixMilli() }

func msPtr(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	v := t.UnixMilli()
	return &v
}

// TimelineSpan is one bar of the Gantt chart.
type TimelineSpan struct {
	ID           string  `json:"id"`
	Role         string  `json:"role"`
	Lane         string  `json:"lane"`
	Mode         string  `json:"mode"`
	Harness      string  `json:"harness"`
	Model        string  `json:"model"`
	Run          string  `json:"run"`
	StartMs      int64   `json:"startMs"`
	EndMs        *int64  `json:"endMs"`
	TokensIn     int64   `json:"tokensIn"`
	TokensOut    int64   `json:"tokensOut"`
	CacheRead    int64   `json:"cacheRead"`
	CacheWrite   int64   `json:"cacheWrite"`
	CostUSD      float64 `json:"costUsd"`
	CostSource   string  `json:"costSource"`
	ToolCalls    int     `json:"toolCalls"`
	ToolFailures int     `json:"toolFailures"`
	Exit         string  `json:"exit"`
	Error        string  `json:"error"`
}

// TimelineWait is one hatched bar: time spent waiting on a person.
type TimelineWait struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	WaitingOn string `json:"waitingOn"`
	Lane      string `json:"lane"`
	StartMs   int64  `json:"startMs"`
	EndMs     *int64 `json:"endMs"`
}

// Totals sums spans and waits.
type Totals struct {
	Spans         int     `json:"spans"`
	Conversations int     `json:"conversations"`
	Seconds       float64 `json:"seconds"`
	WaitSeconds   float64 `json:"waitSeconds"`
	TokensIn      int64   `json:"tokensIn"`
	TokensOut     int64   `json:"tokensOut"`
	CacheRead     int64   `json:"cacheRead"`
	CacheWrite    int64   `json:"cacheWrite"`
	CostUSD       float64 `json:"costUsd"`
	ToolCalls     int64   `json:"toolCalls"`
	ToolFailures  int64   `json:"toolFailures"`
}

// TimelinePage is GET /api/c/{id}/timeline. AsOfMs is the moment it was read: a bar still running has lasted until
// then, so a page that is shown later must not stretch it by its own clock for longer than it can know.
type TimelinePage struct {
	Conversation string         `json:"conversation"`
	Project      string         `json:"project"`
	StartMs      *int64         `json:"startMs"`
	EndMs        *int64         `json:"endMs"`
	AsOfMs       int64          `json:"asOfMs"`
	Running      bool           `json:"running"`
	Spans        []TimelineSpan `json:"spans"`
	Waits        []TimelineWait `json:"waits"`
	Totals       Totals         `json:"totals"`
}

// Timeline reads a conversation's spans and waits.
func (s *Store) Timeline(ctx context.Context, conversation string, now time.Time) (TimelinePage, error) {
	page := TimelinePage{Conversation: conversation, AsOfMs: ms(now), Spans: []TimelineSpan{}, Waits: []TimelineWait{}}
	res, err := s.db.Query(ctx, `SELECT a.span_id, a.role, a.lane, a.mode, a.harness, a.model, a.run_id, a.started_at, a.ended_at,
    a.tokens_in, a.tokens_out, a.tokens_cache_read, a.tokens_cache_write, a.cost_usd::float8, a.attrs ->> 'cost_source',
    a.tool_calls, a.tool_failures, a.exit, a.error, COALESCE(NULLIF(a.project, ''), NULLIF(c.project, ''), (SELECT doc -> 'project' ->> 'name' FROM documents WHERE kind = 'context-state' AND key = a.conversation_id), '')
FROM agent_spans a LEFT JOIN conversations c ON c.request_id = a.conversation_id
WHERE a.conversation_id = $1 ORDER BY a.started_at, a.span_id`, conversation)
	if err != nil {
		return page, err
	}
	var first time.Time
	var lastEnd time.Time
	err = res.Each(func(r db.Row) error {
		var sp TimelineSpan
		var start time.Time
		var end *time.Time
		var source *string
		var project string
		if err := r.Scan(&sp.ID, &sp.Role, &sp.Lane, &sp.Mode, &sp.Harness, &sp.Model, &sp.Run, &start, &end,
			&sp.TokensIn, &sp.TokensOut, &sp.CacheRead, &sp.CacheWrite, &sp.CostUSD, &source,
			&sp.ToolCalls, &sp.ToolFailures, &sp.Exit, &sp.Error, &project); err != nil {
			return err
		}
		sp.StartMs, sp.EndMs = ms(start), msPtr(end)
		if source != nil {
			sp.CostSource = *source
		}
		if project != "" {
			page.Project = project
		}
		if first.IsZero() || start.Before(first) {
			first = start
		}
		if end == nil {
			page.Running = true
			lastEnd = now
		} else {
			page.Totals.Seconds += end.Sub(start).Seconds()
			if end.After(lastEnd) {
				lastEnd = *end
			}
		}
		t := &page.Totals
		t.Spans++
		t.TokensIn += sp.TokensIn
		t.TokensOut += sp.TokensOut
		t.CacheRead += sp.CacheRead
		t.CacheWrite += sp.CacheWrite
		t.CostUSD += sp.CostUSD
		t.ToolCalls += int64(sp.ToolCalls)
		t.ToolFailures += int64(sp.ToolFailures)
		page.Spans = append(page.Spans, sp)
		return nil
	})
	if err != nil {
		return page, err
	}
	res, err = s.db.Query(ctx, `SELECT wait_id, kind, waiting_on, lane, asked_at, answered_at FROM human_waits
WHERE conversation_id = $1 ORDER BY asked_at, wait_id`, conversation)
	if err != nil {
		return page, err
	}
	err = res.Each(func(r db.Row) error {
		var w TimelineWait
		var asked time.Time
		var answered *time.Time
		if err := r.Scan(&w.ID, &w.Kind, &w.WaitingOn, &w.Lane, &asked, &answered); err != nil {
			return err
		}
		w.StartMs, w.EndMs = ms(asked), msPtr(answered)
		if first.IsZero() || asked.Before(first) {
			first = asked
		}
		end := now
		if answered != nil {
			end = *answered
		}
		page.Totals.WaitSeconds += end.Sub(asked).Seconds()
		if answered == nil {
			page.Running = true
		} else if answered.After(lastEnd) {
			lastEnd = *answered
		}
		page.Waits = append(page.Waits, w)
		return nil
	})
	if err != nil {
		return page, err
	}
	if !first.IsZero() {
		v := ms(first)
		page.StartMs = &v
		e := ms(lastEnd)
		if lastEnd.IsZero() {
			e = v
		}
		page.EndMs = &e
	}
	if page.Totals.Spans > 0 {
		page.Totals.Conversations = 1
	}
	return page, nil
}

// MetricGroup is spend and time grouped by one key.
type MetricGroup struct {
	Key          string  `json:"key"`
	Spans        int     `json:"spans"`
	Seconds      float64 `json:"seconds"`
	Tokens       int64   `json:"tokens"`
	CostUSD      float64 `json:"costUsd"`
	ToolCalls    int64   `json:"toolCalls"`
	ToolFailures int64   `json:"toolFailures"`
}

// PhaseTime is agent time in one phase of the work; the "waiting" phase is time waiting on people.
type PhaseTime struct {
	Phase   string  `json:"phase"`
	Seconds float64 `json:"seconds"`
	Spans   int     `json:"spans"`
}

// ProjectMetricsPage is GET /api/p/{project}/metrics.
type ProjectMetricsPage struct {
	Project    string             `json:"project"`
	Range      string             `json:"range"`
	FromMs     int64              `json:"fromMs"`
	ToMs       int64              `json:"toMs"`
	Totals     Totals             `json:"totals"`
	ByRole     []MetricGroup      `json:"byRole"`
	ByHarness  []MetricGroup      `json:"byHarness"`
	ByModel    []MetricGroup      `json:"byModel"`
	ByMode     []MetricGroup      `json:"byMode"`
	Phases     []PhaseTime        `json:"phases"`
	Sloppiness []SloppinessMetric `json:"sloppiness"`
}

const spansOfProject = `WITH s AS (SELECT a.*, COALESCE(NULLIF(a.project, ''), NULLIF(c.project, ''), (SELECT doc -> 'project' ->> 'name' FROM documents WHERE kind = 'context-state' AND key = a.conversation_id), '') AS proj
    FROM agent_spans a LEFT JOIN conversations c ON c.request_id = a.conversation_id)`

func (s *Store) groups(ctx context.Context, column string, project string, from time.Time) ([]MetricGroup, error) {
	res, err := s.db.Query(ctx, spansOfProject+`
SELECT COALESCE(NULLIF(`+column+`, ''), 'unspecified') AS k, count(*)::bigint,
    COALESCE(sum(extract(epoch FROM (ended_at - started_at))) FILTER (WHERE ended_at IS NOT NULL), 0)::float8,
    sum(tokens_in + tokens_out + tokens_cache_read + tokens_cache_write)::bigint, sum(cost_usd)::float8,
    sum(tool_calls)::bigint, sum(tool_failures)::bigint
FROM s WHERE proj = $1 AND started_at >= $2 GROUP BY 1 ORDER BY 3 DESC, 2 DESC, 1`, project, from)
	if err != nil {
		return nil, err
	}
	out := []MetricGroup{}
	err = res.Each(func(r db.Row) error {
		var g MetricGroup
		var n int64
		if err := r.Scan(&g.Key, &n, &g.Seconds, &g.Tokens, &g.CostUSD, &g.ToolCalls, &g.ToolFailures); err != nil {
			return err
		}
		g.Spans = int(n)
		out = append(out, g)
		return nil
	})
	return out, err
}

// ProjectMetrics reads a project's totals, groupings, time per phase and sloppiness over the last days days.
func (s *Store) ProjectMetrics(ctx context.Context, project string, days int, label string, now time.Time) (ProjectMetricsPage, error) {
	from := now.AddDate(0, 0, -days)
	page := ProjectMetricsPage{Project: project, Range: label, FromMs: ms(from), ToMs: ms(now),
		ByRole: []MetricGroup{}, ByHarness: []MetricGroup{}, ByModel: []MetricGroup{}, ByMode: []MetricGroup{}, Phases: []PhaseTime{}}
	var err error
	for _, g := range []struct {
		col string
		dst *[]MetricGroup
	}{{"role", &page.ByRole}, {"harness", &page.ByHarness}, {"model", &page.ByModel}, {"mode", &page.ByMode}} {
		if *g.dst, err = s.groups(ctx, g.col, project, from); err != nil {
			return page, err
		}
	}
	row, err := s.db.QueryRow(ctx, spansOfProject+`
SELECT count(*)::bigint, count(DISTINCT conversation_id)::bigint,
    COALESCE(sum(extract(epoch FROM (ended_at - started_at))) FILTER (WHERE ended_at IS NOT NULL), 0)::float8,
    COALESCE(sum(tokens_in), 0)::bigint, COALESCE(sum(tokens_out), 0)::bigint, COALESCE(sum(tokens_cache_read), 0)::bigint,
    COALESCE(sum(tokens_cache_write), 0)::bigint, COALESCE(sum(cost_usd), 0)::float8,
    COALESCE(sum(tool_calls), 0)::bigint, COALESCE(sum(tool_failures), 0)::bigint
FROM s WHERE proj = $1 AND started_at >= $2`, project, from)
	if err != nil {
		return page, err
	}
	var spans, convs int64
	t := &page.Totals
	if err := row.Scan(&spans, &convs, &t.Seconds, &t.TokensIn, &t.TokensOut, &t.CacheRead, &t.CacheWrite, &t.CostUSD, &t.ToolCalls, &t.ToolFailures); err != nil {
		return page, err
	}
	t.Spans, t.Conversations = int(spans), int(convs)

	row, err = s.db.QueryRow(ctx, `SELECT COALESCE(sum(extract(epoch FROM (COALESCE(w.answered_at, $3) - w.asked_at))), 0)::float8
FROM human_waits w LEFT JOIN conversations c ON c.request_id = w.conversation_id
WHERE COALESCE(NULLIF(w.project, ''), NULLIF(c.project, ''), (SELECT doc -> 'project' ->> 'name' FROM documents WHERE kind = 'context-state' AND key = w.conversation_id), '') = $1 AND w.asked_at >= $2`, project, from, now)
	if err != nil {
		return page, err
	}
	if err := row.Scan(&t.WaitSeconds); err != nil {
		return page, err
	}

	phase := map[string]*PhaseTime{}
	for _, g := range page.ByRole {
		p := PhaseOf(g.Key)
		if phase[p] == nil {
			phase[p] = &PhaseTime{Phase: p}
		}
		phase[p].Seconds += g.Seconds
		phase[p].Spans += g.Spans
	}
	for _, name := range Phases {
		if p := phase[name]; p != nil && p.Spans > 0 {
			page.Phases = append(page.Phases, *p)
		}
	}
	if t.WaitSeconds > 0 {
		page.Phases = append(page.Phases, PhaseTime{Phase: "waiting", Seconds: t.WaitSeconds})
	}

	trends, _, _, err := s.trends(ctx, "", project, from, now, 0)
	if err != nil {
		return page, err
	}
	page.Sloppiness = trends
	return page, nil
}

// SloppinessPoint is the mean value of a metric over the conversations last measured on one day.
type SloppinessPoint struct {
	Day   string  `json:"day"`
	Value float64 `json:"value"`
	N     int     `json:"n"`
}

// SloppinessMetric is one metric's trend and where it stands against its limit.
type SloppinessMetric struct {
	Scope      string            `json:"scope"`
	Metric     string            `json:"metric"`
	Title      string            `json:"title"`
	Unit       string            `json:"unit"`
	Direction  string            `json:"direction"`
	Limit      float64           `json:"limit"`
	Definition string            `json:"definition"`
	Latest     *float64          `json:"latest"`
	Previous   *float64          `json:"previous"`
	Samples    int               `json:"samples"`
	Breaches   int               `json:"breaches"`
	Points     []SloppinessPoint `json:"points"`
}

// SloppinessOffence is one metric a conversation breached.
type SloppinessOffence struct {
	Scope  string  `json:"scope"`
	Metric string  `json:"metric"`
	Title  string  `json:"title"`
	Unit   string  `json:"unit"`
	Value  float64 `json:"value"`
	Limit  float64 `json:"limit"`
}

// SloppinessOffender is a conversation with metrics past their limits.
type SloppinessOffender struct {
	Conversation string              `json:"conversation"`
	Title        string              `json:"title"`
	Project      string              `json:"project"`
	ObservedMs   int64               `json:"observedMs"`
	Breaches     int                 `json:"breaches"`
	Offences     []SloppinessOffence `json:"offences"`
}

// SloppinessPage is GET /api/metrics/sloppiness.
type SloppinessPage struct {
	Scope     string               `json:"scope"`
	Project   string               `json:"project"`
	Range     string               `json:"range"`
	FromMs    int64                `json:"fromMs"`
	ToMs      int64                `json:"toMs"`
	Samples   int                  `json:"samples"`
	Metrics   []SloppinessMetric   `json:"metrics"`
	Offenders []SloppinessOffender `json:"offenders"`
}

// MaxOffenders is how many conversations the page lists.
const MaxOffenders = 10

// Sloppiness reads the trends and the worst conversations of a scope ("" is all three), for a project ("" is
// the whole factory).
func (s *Store) Sloppiness(ctx context.Context, scope, project string, days int, label string, now time.Time) (SloppinessPage, error) {
	if scope != "" && scope != ScopeUI && scope != ScopeCode && scope != ScopeQuestions {
		return SloppinessPage{}, ErrBadScope
	}
	from := now.AddDate(0, 0, -days)
	trends, offenders, n, err := s.trends(ctx, scope, project, from, now, MaxOffenders)
	if err != nil {
		return SloppinessPage{}, err
	}
	return SloppinessPage{Scope: scope, Project: project, Range: label, FromMs: ms(from), ToMs: ms(now), Samples: n,
		Metrics: trends, Offenders: offenders}, nil
}

type perConversation struct {
	metric       string
	conversation string
	at           time.Time
	value        float64
	cur          bool // observed in the period asked for, not in the one before it
}

// trends aggregates samples per conversation and metric (counts add up over lanes, other units average), then
// per metric over days. A metric with no data is still listed so the monitor shows what will be measured.
func (s *Store) trends(ctx context.Context, scope, project string, from, to time.Time, offenders int) ([]SloppinessMetric, []SloppinessOffender, int, error) {
	res, err := s.db.Query(ctx, `WITH s AS (
    SELECT x.metric, x.unit, x.conversation_id, x.value, x.observed_at, (x.observed_at >= $1) AS cur, COALESCE(NULLIF(x.project, ''), NULLIF(c.project, ''), (SELECT doc -> 'project' ->> 'name' FROM documents WHERE kind = 'context-state' AND key = x.conversation_id), '') AS proj
    FROM sloppiness_samples x LEFT JOIN conversations c ON c.request_id = x.conversation_id
    WHERE x.observed_at >= $1::timestamptz - ($2::timestamptz - $1::timestamptz) AND x.observed_at <= $2 AND ($3::text = '' OR x.scope = $3::text))
SELECT metric, conversation_id, cur, max(observed_at),
    (CASE WHEN min(unit) = 'count' THEN sum(value) ELSE avg(value) END)::float8, count(*)::bigint
FROM s WHERE ($4::text = '' OR proj = $4::text) GROUP BY metric, conversation_id, cur`, from, to, scope, project)
	if err != nil {
		return nil, nil, 0, err
	}
	var rows []perConversation
	total := 0
	err = res.Each(func(r db.Row) error {
		var p perConversation
		var n int64
		if err := r.Scan(&p.metric, &p.conversation, &p.cur, &p.at, &p.value, &n); err != nil {
			return err
		}
		if p.cur {
			total += int(n)
		}
		rows = append(rows, p)
		return nil
	})
	if err != nil {
		return nil, nil, 0, err
	}

	// "latest" is the mean over this period and "previous" the mean over the period of the same length before it
	type acc struct {
		days              map[string]*SloppinessPoint
		early, late       []float64
		samples, breaches int
	}
	byMetric := map[string]*acc{}
	offences := map[string][]SloppinessOffence{}
	seen := map[string]time.Time{}
	for _, p := range rows {
		if !p.cur {
			if def, ok := Lookup(p.metric); ok && !def.Hidden {
				a := byMetric[p.metric]
				if a == nil {
					a = &acc{days: map[string]*SloppinessPoint{}}
					byMetric[p.metric] = a
				}
				a.early = append(a.early, p.value)
			}
			continue
		}
		def, ok := Lookup(p.metric)
		if !ok || def.Hidden {
			continue
		}
		a := byMetric[p.metric]
		if a == nil {
			a = &acc{days: map[string]*SloppinessPoint{}}
			byMetric[p.metric] = a
		}
		day := p.at.UTC().Format("2006-01-02")
		pt := a.days[day]
		if pt == nil {
			pt = &SloppinessPoint{Day: day}
			a.days[day] = pt
		}
		pt.Value += p.value // summed here, divided by N below
		pt.N++
		a.samples++
		a.late = append(a.late, p.value)
		if def.Breached(p.value) {
			a.breaches++
			offences[p.conversation] = append(offences[p.conversation], SloppinessOffence{Scope: def.Scope, Metric: def.Name,
				Title: def.Title, Unit: def.Unit, Value: p.value, Limit: def.Limit})
		}
		if p.at.After(seen[p.conversation]) {
			seen[p.conversation] = p.at
		}
	}

	var out []SloppinessMetric
	for _, def := range Catalogue {
		if def.Hidden || (scope != "" && def.Scope != scope) {
			continue
		}
		m := SloppinessMetric{Scope: def.Scope, Metric: def.Name, Title: def.Title, Unit: def.Unit, Direction: def.Good,
			Limit: def.Limit, Definition: def.Definition, Points: []SloppinessPoint{}}
		if a := byMetric[def.Name]; a != nil {
			m.Samples, m.Breaches = a.samples, a.breaches
			for _, pt := range a.days {
				m.Points = append(m.Points, SloppinessPoint{Day: pt.Day, Value: pt.Value / float64(pt.N), N: pt.N})
			}
			sort.Slice(m.Points, func(i, j int) bool { return m.Points[i].Day < m.Points[j].Day })
			m.Latest, m.Previous = meanPtr(a.late), meanPtr(a.early)
		}
		out = append(out, m)
	}

	var list []SloppinessOffender
	if offenders > 0 && len(offences) > 0 {
		ids := make([]string, 0, len(offences))
		for id := range offences {
			ids = append(ids, id)
		}
		titles, projects, err := s.conversationInfo(ctx, ids)
		if err != nil {
			return nil, nil, 0, err
		}
		for id, o := range offences {
			if id == "" {
				continue
			}
			sort.Slice(o, func(i, j int) bool { return over(o[i]) > over(o[j]) })
			list = append(list, SloppinessOffender{Conversation: id, Title: titles[id], Project: projects[id],
				ObservedMs: ms(seen[id]), Breaches: len(o), Offences: o})
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].Breaches != list[j].Breaches {
				return list[i].Breaches > list[j].Breaches
			}
			if oi, oj := over(list[i].Offences[0]), over(list[j].Offences[0]); oi != oj {
				return oi > oj
			}
			return list[i].Conversation < list[j].Conversation
		})
		if len(list) > offenders {
			list = list[:offenders]
		}
	}
	if list == nil {
		list = []SloppinessOffender{}
	}
	return out, list, total, nil
}

// over is how far past its limit an offence is, relative to the limit (or to 1 when the limit is 0).
func over(o SloppinessOffence) float64 {
	return math.Abs(o.Value-o.Limit) / math.Max(math.Abs(o.Limit), 1)
}

func meanPtr(v []float64) *float64 {
	if len(v) == 0 {
		return nil
	}
	sum := 0.0
	for _, x := range v {
		sum += x
	}
	m := sum / float64(len(v))
	return &m
}

func (s *Store) conversationInfo(ctx context.Context, ids []string) (titles, projects map[string]string, err error) {
	titles, projects = map[string]string{}, map[string]string{}
	res, err := s.db.Query(ctx, `SELECT request_id, title, project FROM conversations WHERE request_id = ANY($1::text[])`, db.TextArray(ids))
	if err != nil {
		return nil, nil, err
	}
	err = res.Each(func(r db.Row) error {
		var id, title, project string
		if err := r.Scan(&id, &title, &project); err != nil {
			return err
		}
		titles[id], projects[id] = title, project
		return nil
	})
	return titles, projects, err
}
