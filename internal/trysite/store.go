package trysite

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// States of a publish attempt, as try_sites rows record them.
const (
	Building = "building"
	Live     = "live"
	Refused  = "refused"
	Failed   = "failed"
)

// Store is the record of publishes: the table try_sites. Every read here is one or two small statements, so the
// database (Neon's free plan) is touched as little as possible.
type Store struct {
	DB  *db.Client
	Now func() time.Time
}

// Open is the store on a database.
func Open(c *db.Client) Store { return Store{DB: c, Now: time.Now} }

func (s Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// advisoryLock serialises the reservation of a slot, so two publishes cannot both take the last one.
const advisoryLock = 7412030

// Refusal is a limit saying no, with the moment it frees up.
type Refusal struct {
	Reason  string
	FreesAt time.Time
}

func (r *Refusal) Error() string { return r.Reason }

// until says how long from now t is, in words.
func until(now, t time.Time) string {
	d := t.Sub(now).Round(time.Minute)
	switch {
	case d <= 0:
		return "now"
	case d < time.Minute:
		return "in under a minute"
	case d < time.Hour:
		return fmt.Sprintf("in %d min", int(d.Minutes()))
	}
	h, m := int(d.Hours()), int(d.Minutes())%60
	if m == 0 {
		return fmt.Sprintf("in %d h", h)
	}
	return fmt.Sprintf("in %d h %d min", h, m)
}

func clock(t time.Time) string { return t.UTC().Format("15:04") + " UTC" }

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// Check says whether the project may publish now: fewer than MaxLive other sites live across the factory, and
// fewer than PerProjectDay publishes by this project in the last day. A project's own live site does not count
// against the first limit: publishing again replaces it. It returns nil when the project may.
func (s Store) Check(ctx context.Context, project string, l Limits) (*Refusal, error) {
	now := s.now()
	res, err := s.DB.Batch(ctx,
		db.S(`SELECT project, max(expires_at) FROM try_sites
WHERE state IN ('building', 'live') AND expires_at > $1::timestamptz AND project <> $2::text GROUP BY project ORDER BY 2`, now, project),
		db.S(`SELECT created_at FROM try_sites
WHERE project = $1::text AND state IN ('building', 'live') AND created_at > $2::timestamptz ORDER BY created_at`, project, now.Add(-Window)))
	if err != nil {
		return nil, err
	}
	live := res[0]
	if live.Len() >= l.MaxLive {
		var first *time.Time
		if err := live.Row(live.Len()-l.MaxLive).Scan(new(string), &first); err != nil {
			return nil, err
		}
		return &Refusal{FreesAt: *first, Reason: fmt.Sprintf("The factory's free test sites are all in use (%s live at once); the next one frees up at %s (%s). Try again then.",
			plural(l.MaxLive, "site", "sites"), clock(*first), until(now, *first))}, nil
	}
	today := res[1]
	if today.Len() >= l.PerProjectDay {
		var at time.Time
		if err := today.Row(today.Len() - l.PerProjectDay).Scan(&at); err != nil {
			return nil, err
		}
		frees := at.Add(Window)
		return &Refusal{FreesAt: frees, Reason: fmt.Sprintf("This project already published %s in the last 24 hours (the limit); it can publish again at %s (%s).",
			plural(l.PerProjectDay, "test site", "test sites"), clock(frees), until(now, frees))}, nil
	}
	return nil, nil
}

// reserve takes a slot for the project if the limits still allow it, and returns its id; 0 means a limit said no.
func (s Store) reserve(ctx context.Context, a attempt, l Limits) (int64, error) {
	now := s.now()
	// Held to the end of the transaction: a second reservation waits here and then counts the first.
	res, err := s.DB.Batch(ctx,
		db.S(`SELECT pg_advisory_xact_lock($1::bigint)`, int64(advisoryLock)),
		db.S(`INSERT INTO try_sites (project, provider, state, tree, resource, extra, request_id, requested_by, created_at, expires_at)
SELECT $1::text, $2::text, 'building', $3::text, $4::text, $5::text, $6::text, $7::text, $8::timestamptz, $9::timestamptz
WHERE (SELECT count(DISTINCT project) FROM try_sites WHERE state IN ('building', 'live') AND expires_at > $8::timestamptz AND project <> $1::text) < $10::int
  AND (SELECT count(*) FROM try_sites WHERE project = $1::text AND state IN ('building', 'live') AND created_at > $11::timestamptz) < $12::int
RETURNING id`,
			a.project, a.provider, a.tree, a.resource, strings.Join(a.databases, ","), a.requestID, a.by,
			now, now.Add(l.TTL+BuildGrace), l.MaxLive, now.Add(-Window), l.PerProjectDay))
	if err != nil {
		return 0, err
	}
	if res[1].Len() == 0 {
		return 0, nil
	}
	var id int64
	return id, res[1].Row(0).Scan(&id)
}

// BuildGrace is how long past the site's lifetime a reserved slot is kept for the build and upload to finish; a
// worker that died in between leaves a slot the sweep frees after it.
const BuildGrace = 45 * time.Minute

type attempt struct {
	project, provider, tree, resource, requestID, by string
	databases                                        []string
}

func (s Store) markLive(ctx context.Context, id int64, url string, ttl time.Duration) (time.Time, error) {
	expires := s.now().Add(ttl)
	_, err := s.DB.ExecIdem(ctx, `UPDATE try_sites SET state = 'live', url = $2::text, expires_at = $3::timestamptz WHERE id = $1::bigint`, id, url, expires)
	return expires, err
}

// markFailed ends an attempt that did not publish. When nothing reached the provider (uploaded false) there is
// nothing to delete later, so the row forgets its resource; otherwise the next sweep removes what was started.
func (s Store) markFailed(ctx context.Context, id int64, detail string, uploaded bool) error {
	keep := ""
	if uploaded {
		keep = "keep"
	}
	_, err := s.DB.ExecIdem(ctx, `UPDATE try_sites SET state = 'failed', detail = $2::text, expires_at = $3::timestamptz,
resource = CASE WHEN $4::text = '' THEN '' ELSE resource END, extra = CASE WHEN $4::text = '' THEN '' ELSE extra END WHERE id = $1::bigint`,
		id, detail, s.now(), keep)
	return err
}

// recordRefusal writes the attempt that was turned away, so the page can say why.
func (s Store) recordRefusal(ctx context.Context, project, provider, requestID, by, reason string) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO try_sites (project, provider, state, detail, request_id, requested_by, created_at)
VALUES ($1::text, $2::text, 'refused', $3::text, $4::text, $5::text, $6::timestamptz)`, project, provider, reason, requestID, by, s.now())
	return err
}

// RecordRefusal writes a refusal the caller decided itself (the server turning a click away at a limit).
func (s Store) RecordRefusal(ctx context.Context, project, requestID, by, reason string) error {
	return s.recordRefusal(ctx, project, "", requestID, by, reason)
}

// Prune drops the rows of sites deleted, refused or failed more than 30 days ago.
func (s Store) prune(ctx context.Context) error {
	_, err := s.DB.ExecIdem(ctx, `DELETE FROM try_sites WHERE created_at < $1::timestamptz AND (deleted_at IS NOT NULL OR state IN ('refused', 'failed'))`,
		s.now().Add(-30*24*time.Hour))
	return err
}

type undeleted struct {
	id        int64
	provider  string
	resource  string
	databases []string
	expires   time.Time
}

// SweepReport says what a sweep did.
type SweepReport struct {
	// Deleted is the number of expired sites removed at their provider (or found already gone).
	Deleted int
	// Failed holds the sites it could not remove; they stay for the next sweep.
	Failed []error
}

// Sweep deletes every expired site at its provider. One cheap read finds them; when none is expired nothing else
// happens. A site whose provider is not in providers (its account was removed) is left alone. Several rows of one
// project share their provider resource: it is deleted only once none of them is still live.
func (s Store) Sweep(ctx context.Context, providers []Provider) (SweepReport, error) {
	var rep SweepReport
	res, err := s.DB.Query(ctx, `SELECT id, provider, resource, extra, expires_at FROM try_sites
WHERE deleted_at IS NULL AND state IN ('building', 'live', 'failed') ORDER BY id`)
	if err != nil {
		return rep, err
	}
	now := s.now()
	var rows []undeleted
	for i := range res.Len() {
		var u undeleted
		var extra string
		var exp *time.Time
		if err := res.Row(i).Scan(&u.id, &u.provider, &u.resource, &extra, &exp); err != nil {
			return rep, err
		}
		if exp != nil {
			u.expires = *exp
		}
		if extra != "" {
			u.databases = strings.Split(extra, ",")
		}
		rows = append(rows, u)
	}
	type key struct{ provider, resource string }
	stillLive := map[key]bool{}
	for _, u := range rows {
		if u.expires.After(now) && u.resource != "" {
			stillLive[key{u.provider, u.resource}] = true
		}
	}
	var done []string
	deletedAt := map[key]bool{}
	failed := map[key]bool{}
	for _, u := range rows {
		k := key{u.provider, u.resource}
		if u.expires.After(now) {
			continue
		}
		var p Provider
		if u.resource != "" {
			if p = providerNamed(providers, u.provider); p == nil {
				continue
			}
		}
		if p != nil && !stillLive[k] && !deletedAt[k] && !failed[k] {
			if err := p.Delete(ctx, u.resource, u.databases); err != nil {
				failed[k] = true
				rep.Failed = append(rep.Failed, fmt.Errorf("delete %s on %s: %w", u.resource, u.provider, err))
				continue
			}
			deletedAt[k] = true
			rep.Deleted++
		}
		if failed[k] {
			continue
		}
		done = append(done, strconv.FormatInt(u.id, 10))
	}
	if len(done) == 0 {
		return rep, nil
	}
	if _, err := s.DB.ExecIdem(ctx, `UPDATE try_sites SET deleted_at = $2::timestamptz WHERE id = ANY(string_to_array($1::text, ',')::bigint[])`,
		strings.Join(done, ","), now); err != nil {
		return rep, err
	}
	return rep, nil
}

func providerNamed(ps []Provider, name string) Provider {
	i := slices.IndexFunc(ps, func(p Provider) bool { return p.Name() == name })
	if i < 0 {
		return nil
	}
	return ps[i]
}

// Status is what the page shows of a project's test site: one state.
type Status struct {
	// State is "none" (never published), "building", "live", "expired", "refused" or "failed".
	State string `json:"state"`
	// URL is set only while the site is live: an expired site is not linked.
	URL string `json:"url,omitempty"`
	// ExpiresAt is when a live or expired site stops (or stopped) being served; RemainingSeconds is the time left
	// of a live one.
	ExpiresAt        time.Time `json:"expiresAt,omitzero"`
	RemainingSeconds int64     `json:"remainingSeconds,omitempty"`
	// Reason is why a refused or failed attempt did not publish.
	Reason string `json:"reason,omitempty"`
	// Provider is where it runs ("vercel", "cloudflare").
	Provider string `json:"provider,omitempty"`
	// At is when the attempt was made.
	At time.Time `json:"at,omitzero"`
}

// Slot is the job slot of a project's publish: one at a time per project.
func Slot(project string) string { return "try:" + project }

// StatusOf reads the project's latest attempt. It is one statement returning one row.
func (s Store) StatusOf(ctx context.Context, project string) (Status, error) {
	res, err := s.DB.Query(ctx, `SELECT provider, state, url, detail, expires_at, created_at FROM try_sites
WHERE project = $1::text ORDER BY created_at DESC, id DESC LIMIT 1`, project)
	if err != nil {
		return Status{}, err
	}
	if res.Len() == 0 {
		return Status{State: "none"}, nil
	}
	var provider, state, url, detail string
	var exp *time.Time
	var at time.Time
	if err := res.Row(0).Scan(&provider, &state, &url, &detail, &exp, &at); err != nil {
		return Status{}, err
	}
	st := Status{State: state, Provider: provider, Reason: detail, At: at}
	if exp != nil {
		st.ExpiresAt = *exp
	}
	now := s.now()
	switch state {
	case Live:
		if st.ExpiresAt.After(now) {
			st.URL = url
			st.RemainingSeconds = int64(st.ExpiresAt.Sub(now).Seconds())
		} else {
			st.State = "expired"
		}
	case Building:
		if st.ExpiresAt.Before(now) {
			st.State, st.Reason = Failed, "The publish did not finish."
		}
	}
	return st, nil
}
