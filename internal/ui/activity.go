package ui

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// What a person did, and when, read from the records the factory already keeps: the conversations' event log
// (opened, answered, plan confirmed, approved, delivered), the boards' audit logs (tickets filed, comments) and the
// release ledgers (sign-offs). Nothing is stored for it: one query buckets the events by UTC day, and the viewer's
// access to the project decides what is counted (see activityVisible).

// Kinds of activity. The web app names and draws each one.
const (
	actConversation = "conversation"
	actAnswer       = "answer"
	actPlan         = "plan"
	actSignoff      = "signoff"
	actRelease      = "release"
	actTicket       = "ticket"
	actComment      = "comment"
)

// activityKinds counts actions per kind; a kind with none is left out of the JSON.
type activityKinds struct {
	Conversation int `json:"conversation,omitempty"`
	Answer       int `json:"answer,omitempty"`
	Plan         int `json:"plan,omitempty"`
	Signoff      int `json:"signoff,omitempty"`
	Release      int `json:"release,omitempty"`
	Ticket       int `json:"ticket,omitempty"`
	Comment      int `json:"comment,omitempty"`
}

func (k *activityKinds) slot(kind string) *int {
	switch kind {
	case actConversation:
		return &k.Conversation
	case actAnswer:
		return &k.Answer
	case actPlan:
		return &k.Plan
	case actSignoff:
		return &k.Signoff
	case actRelease:
		return &k.Release
	case actTicket:
		return &k.Ticket
	case actComment:
		return &k.Comment
	}
	return new(int)
}

func (k *activityKinds) add(kind string, n int) { *k.slot(kind) += n }

// heatWeeks is how many weeks the default heat map covers.
const heatWeeks = 52

// maxFeed bounds the activity feed of one answer.
const maxFeed = 150

// activityRow is one person's activity of one kind on one UTC day in one conversation or ticket.
type activityRow struct {
	Day     string
	Kind    string
	Source  string // "request", "board" or "release": where the row was read
	Ref     string // the conversation or ticket
	Project string
	Title   string
	Opener  string // who opened the conversation: it decides who may see work outside any project
	N       int
	Last    time.Time
}

// The events that count, by where they are read. "by" names people as an email, "person:<email>" or "github:<login>";
// the automated actors (observer, factory:*, orchestrator) never match a person.
const activitySQL = `WITH acts AS (
  SELECT e.created_at AS at, 'request' AS src, substr(e.stream, 9) AS ref, '' AS project, '' AS hint,
    CASE e.doc->>'type' WHEN 'request-opened' THEN 'conversation' WHEN 'input' THEN 'answer'
      WHEN 'decision-issue-resolved' THEN 'answer' WHEN 'confirmed' THEN 'plan' WHEN 'delivered' THEN 'release'
      ELSE 'signoff' END AS kind
  FROM events e
  WHERE e.stream LIKE 'request:%'
    AND e.doc->>'type' IN ('request-opened', 'input', 'decision-issue-resolved', 'confirmed', 'delivered', 'mock-ui-approved', 'approval')
    AND e.created_at >= $2::timestamptz AND e.created_at < $3::timestamptz
    AND lower(regexp_replace(trim(coalesce(CASE WHEN e.doc->>'type' = 'request-opened' THEN e.doc #>> '{detail,opened_by}'
      ELSE e.doc #>> '{detail,by}' END, '')), '^(person|github):', '')) = ANY($1::text[])
  UNION ALL
  SELECT l.at, 'board', coalesce(l.line->>'issue', ''), substr(l.stream, 7), coalesce(l.line #>> '{detail,title}', ''),
    CASE l.line->>'action' WHEN 'created' THEN 'ticket' ELSE 'comment' END
  FROM log_entries l
  WHERE l.stream LIKE 'board:%' AND l.line->>'action' IN ('created', 'commented')
    AND l.at >= $2::timestamptz AND l.at < $3::timestamptz
    AND lower(regexp_replace(trim(coalesce(l.line->>'by', '')), '^(person|github):', '')) = ANY($1::text[])
  UNION ALL
  SELECT l.at, 'release', coalesce(l.line->>'request', ''), split_part(l.stream, ':', 2), '', 'signoff'
  FROM log_entries l
  WHERE l.stream LIKE 'release:%:signoffs'
    AND l.at >= $2::timestamptz AND l.at < $3::timestamptz
    AND lower(regexp_replace(trim(coalesce(l.line->>'by', '')), '^(person|github):', '')) = ANY($1::text[])
), rows AS (
  SELECT a.at, a.kind, a.src, a.ref,
    CASE WHEN a.src = 'request' THEN coalesce(c.project, '') ELSE a.project END AS project,
    CASE WHEN a.src = 'board' THEN coalesce(nullif(bi.title, ''), a.hint) ELSE coalesce(c.title, '') END AS title,
    CASE WHEN a.src = 'request' THEN coalesce((SELECT o.doc #>> '{detail,opened_by}' FROM events o
      WHERE o.stream = 'request:' || a.ref AND o.seq = 1), '') ELSE '' END AS opener
  FROM acts a
  LEFT JOIN conversations c ON a.src <> 'board' AND c.request_id = a.ref
  LEFT JOIN board_issues bi ON a.src = 'board' AND bi.id = a.ref
)
`

const (
	activityDaysSQL = activitySQL + `SELECT to_char(at AT TIME ZONE 'UTC', 'YYYY-MM-DD'), kind, src, ref, project, title, opener, count(*)::int, max(at)
FROM rows GROUP BY 1, 2, 3, 4, 5, 6, 7`
	activityYearsSQL = activitySQL + `SELECT extract(year FROM at AT TIME ZONE 'UTC')::int, project, opener, count(*)::int
FROM rows GROUP BY 1, 2, 3`
)

// genericActors are names the factory writes for no one in particular; no account answers to them.
var genericActors = map[string]bool{"person": true, "github": true, "factory": true, "observer": true, "orchestrator": true, "system": true}

// activityIdents are the names the records may use for u: the email, the handle, the GitHub login and the part of
// the email before the @ — each only while no other account answers to the same name, so one person's work is never
// counted for another.
func activityIdents(st access.State, u access.User) []string {
	owners := map[string]map[string]bool{}
	claim := func(name, email string) {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			return
		}
		if owners[name] == nil {
			owners[name] = map[string]bool{}
		}
		owners[name][email] = true
	}
	for _, o := range st.Users {
		local, _, _ := strings.Cut(o.Email, "@")
		for _, n := range []string{o.Email, o.Handle, o.GitHubLogin, local} {
			claim(n, o.Email)
		}
	}
	local, _, _ := strings.Cut(u.Email, "@")
	var out []string
	for _, n := range []string{u.Email, u.Handle, u.GitHubLogin, local} {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "" || genericActors[n] || len(owners[n]) != 1 || slices.Contains(out, n) {
			continue
		}
		out = append(out, n)
	}
	return out
}

// activitySeen says whether the viewer may see activity in a project: people see everything they did themselves
// (own, true); otherwise it is the viewer's access to the project, the same rule the conversation lists use. Work
// outside any project is visible to its opener only (and to Operators).
type activitySeen func(project, opener string) bool

func seenBy(st access.State, viewer access.User, own bool) activitySeen {
	return func(project, opener string) bool { return own || st.CanSee(viewer, project, opener) }
}

func (s *Server) activityRows(ctx context.Context, idents []string, from, to time.Time) ([]activityRow, error) {
	if len(idents) == 0 {
		return nil, nil
	}
	res, err := s.Home.DB.Query(ctx, activityDaysSQL, db.TextArray(idents), from, to)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, func(r db.Row) (activityRow, error) {
		var a activityRow
		return a, r.Scan(&a.Day, &a.Kind, &a.Source, &a.Ref, &a.Project, &a.Title, &a.Opener, &a.N, &a.Last)
	})
}

// activityYears lists the calendar years (UTC) in which the viewer may see something, newest first.
func (s *Server) activityYears(ctx context.Context, seen activitySeen, idents []string) ([]int, error) {
	if len(idents) == 0 {
		return nil, nil
	}
	res, err := s.Home.DB.Query(ctx, activityYearsSQL, db.TextArray(idents), time.Unix(0, 0).UTC(), time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return nil, err
	}
	type yearRow struct {
		year            int
		project, opener string
	}
	rows, err := db.Collect(res, func(r db.Row) (yearRow, error) {
		var y yearRow
		return y, r.Scan(&y.year, &y.project, &y.opener, new(int))
	})
	if err != nil {
		return nil, err
	}
	var years []int
	for _, r := range rows {
		if seen(r.project, r.opener) && !slices.Contains(years, r.year) {
			years = append(years, r.year)
		}
	}
	slices.SortFunc(years, func(a, b int) int { return cmp.Compare(b, a) })
	return years, nil
}

// activityDay is one day that has activity; days without any are left out and the web app draws them empty.
type activityDay struct {
	Date  string        `json:"date"`
	Count int           `json:"count"`
	Level int           `json:"level"`
	Kinds activityKinds `json:"kinds"`
}

// activityItem is one line of the feed: what someone did in one conversation or ticket on one day.
type activityItem struct {
	Date    string `json:"date"`
	At      string `json:"at"`
	Kind    string `json:"kind"`
	Count   int    `json:"count"`
	Project string `json:"project,omitempty"`
	Ref     string `json:"ref,omitempty"`
	Title   string `json:"title,omitempty"`
}

type activityPage struct {
	Handle string `json:"handle"`
	// Year is the calendar year shown, or 0 for the last 52 weeks.
	Year int `json:"year"`
	// Start and End are the first and last day of the heat map (UTC dates). The default view starts on a Sunday.
	Start string `json:"start"`
	End   string `json:"end"`
	Total int    `json:"total"`
	// Max is the busiest day's count. Levels 1-4 run from one action to the 90th percentile of busy days (heatPeak).
	Max         int            `json:"max"`
	Days        []activityDay  `json:"days"`
	Kinds       activityKinds  `json:"kinds"`
	Years       []int          `json:"years"`
	Feed        []activityItem `json:"feed"`
	FeedHasMore bool           `json:"feedHasMore"`
}

// activityWindow is the UTC days the heat map covers and the half-open time range to read. year 0 is the last
// 52 weeks ending today, starting on a Sunday so the weeks line up; otherwise the calendar year.
func activityWindow(now time.Time, year int) (start, end time.Time) {
	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if year == 0 {
		sunday := today.AddDate(0, 0, -int(today.Weekday()))
		return sunday.AddDate(0, 0, -7*(heatWeeks-1)), today
	}
	return time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC)
}

// heatPeak is the count the darkest shade starts at: the 90th percentile of the busy days, so one huge day does not
// wash every other day out to the lightest shade.
func heatPeak(days []activityDay) int {
	counts := make([]int, len(days))
	for i, d := range days {
		counts[i] = d.Count
	}
	slices.Sort(counts)
	if len(counts) == 0 {
		return 0
	}
	return counts[(9*len(counts)+9)/10-1]
}

// heatLevel is the shade of a day: 0 for none, 1 for a single action, 4 from the peak (see heatPeak) up, the rest
// spread evenly between.
func heatLevel(count, peak int) int {
	switch {
	case count <= 0 || peak <= 0:
		return 0
	case count <= 1:
		return 1
	case count >= peak:
		return 4
	}
	return min(4, 1+(6*(count-1)+(peak-1))/(2*(peak-1)))
}

// buildActivity turns the visible rows of one window into the heat map and the feed.
func buildActivity(rows []activityRow, start, end time.Time) activityPage {
	page := activityPage{
		Start: start.Format(time.DateOnly), End: end.Format(time.DateOnly),
		Days: []activityDay{}, Years: []int{}, Feed: []activityItem{},
	}
	byDay := map[string]*activityDay{}
	for _, r := range rows {
		if r.Day < page.Start || r.Day > page.End {
			continue
		}
		d := byDay[r.Day]
		if d == nil {
			d = &activityDay{Date: r.Day}
			byDay[r.Day] = d
		}
		d.Count += r.N
		d.Kinds.add(r.Kind, r.N)
		page.Total += r.N
		page.Kinds.add(r.Kind, r.N)
		page.Feed = append(page.Feed, activityItem{
			Date: r.Day, At: r.Last.UTC().Format(time.RFC3339), Kind: r.Kind, Count: r.N,
			Project: r.Project, Ref: r.Ref, Title: r.Title,
		})
	}
	for _, d := range byDay {
		page.Max = max(page.Max, d.Count)
		page.Days = append(page.Days, *d)
	}
	peak := heatPeak(page.Days)
	for i := range page.Days {
		page.Days[i].Level = heatLevel(page.Days[i].Count, peak)
	}
	slices.SortFunc(page.Days, func(a, b activityDay) int { return strings.Compare(a.Date, b.Date) })
	slices.SortFunc(page.Feed, func(a, b activityItem) int {
		return cmp.Or(strings.Compare(b.At, a.At), strings.Compare(a.Ref, b.Ref), strings.Compare(a.Kind, b.Kind))
	})
	if len(page.Feed) > maxFeed {
		page.Feed, page.FeedHasMore = page.Feed[:maxFeed], true
	}
	return page
}

// activityOf reads what the people behind idents did in the window and keeps what the viewer may see.
func (s *Server) activityOf(ctx context.Context, seen activitySeen, idents []string, year int, now time.Time) (activityPage, error) {
	start, end := activityWindow(now, year)
	rows, err := s.activityRows(ctx, idents, start, end.AddDate(0, 0, 1))
	if err != nil {
		return activityPage{}, err
	}
	rows = slices.DeleteFunc(rows, func(r activityRow) bool { return !seen(r.Project, r.Opener) })
	page := buildActivity(rows, start, end)
	page.Year = year
	if page.Years, err = s.activityYears(ctx, seen, idents); err != nil {
		return activityPage{}, err
	}
	if cur := now.UTC().Year(); !slices.Contains(page.Years, cur) {
		page.Years = append([]int{cur}, page.Years...)
	}
	return page, nil
}
