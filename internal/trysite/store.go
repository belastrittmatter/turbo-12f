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

const (
	Building = "building"
	Live     = "live"
	Refused  = "refused"
	Failed   = "failed"
)

type Store struct {
	DB  *db.Client
	Now func() time.Time
}

func Open(c *db.Client) Store { return Store{DB: c, Now: time.Now} }

func (s Store) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

const advisoryLock = 7412030

type Refusal struct {
	Reason  string
	FreesAt time.Time
}

func (r *Refusal) Error() string { return r.Reason }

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

func (s Store) recordRefusal(ctx context.Context, project, provider, requestID, by, reason string) error {
	_, err := s.DB.Exec(ctx, `INSERT INTO try_sites (project, provider, state, detail, request_id, requested_by, created_at)
VALUES ($1::text, $2::text, 'refused', $3::text, $4::text, $5::text, $6::timestamptz)`, project, provider, reason, requestID, by, s.now())
	return err
}

func (s Store) RecordRefusal(ctx context.Context, project, requestID, by, reason string) error {
	return s.recordRefusal(ctx, project, "", requestID, by, reason)
}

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

type SweepReport struct {
	Deleted int
	Failed  []error
}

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

type Status struct {
	State            string    `json:"state"`
	URL              string    `json:"url,omitempty"`
	ExpiresAt        time.Time `json:"expiresAt,omitzero"`
	RemainingSeconds int64     `json:"remainingSeconds,omitempty"`
	Reason           string    `json:"reason,omitempty"`
	Provider         string    `json:"provider,omitempty"`
	At               time.Time `json:"at,omitzero"`
}

func Slot(project string) string { return "try:" + project }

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
