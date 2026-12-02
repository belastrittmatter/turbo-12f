package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"time"
)

var (
	ErrLeaseHeld = errors.New("db: lease held by another owner")
	ErrLeaseLost = errors.New("db: lease lost")
)

func NewOwner(prefix string) string {
	host, _ := os.Hostname()
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s@%s:%d:%s", prefix, host, os.Getpid(), hex.EncodeToString(b[:]))
}

type Lease struct {
	Name       string
	Owner      string
	Generation int64
	ExpiresAt  time.Time
	TTL        time.Duration

	c *Client
}

type LeaseInfo struct {
	Name       string
	Owner      string
	Generation int64
	AcquiredAt time.Time
	ExpiresAt  time.Time
}

func ttlSecs(ttl time.Duration) float64 { return ttl.Seconds() }

func (c *Client) AcquireLease(ctx context.Context, name, owner string, ttl time.Duration) (*Lease, error) {
	if name == "" || owner == "" || ttl <= 0 {
		return nil, errors.New("db: lease needs a name, an owner and a positive ttl")
	}
	res, err := c.ExecIdem(ctx, `
INSERT INTO leases (name, owner, generation, acquired_at, renewed_at, expires_at)
VALUES ($1, $2, 1, now(), now(), now() + make_interval(secs => $3::float8))
ON CONFLICT (name) DO UPDATE SET
  generation  = CASE WHEN leases.owner = EXCLUDED.owner THEN leases.generation ELSE leases.generation + 1 END,
  acquired_at = CASE WHEN leases.owner = EXCLUDED.owner THEN leases.acquired_at ELSE now() END,
  owner       = EXCLUDED.owner,
  renewed_at  = now(),
  expires_at  = EXCLUDED.expires_at
WHERE leases.expires_at <= now() OR leases.owner = EXCLUDED.owner
RETURNING generation, expires_at`, name, owner, ttlSecs(ttl))
	c.liveLeases().forget()
	if err != nil {
		return nil, err
	}
	if res.Len() == 0 {
		return nil, fmt.Errorf("%w: %s", ErrLeaseHeld, name)
	}
	l := &Lease{Name: name, Owner: owner, TTL: ttl, c: c}
	return l, res.Row(0).Scan(&l.Generation, &l.ExpiresAt)
}

func (c *Client) WaitLease(ctx context.Context, name, owner string, ttl, poll time.Duration) (*Lease, error) {
	if poll <= 0 {
		poll = 100 * time.Millisecond
	}
	for {
		l, err := c.AcquireLease(ctx, name, owner, ttl)
		if err != nil && ctx.Err() != nil && !errors.Is(err, ErrLeaseHeld) {
			return nil, fmt.Errorf("%w: %s (waited: %v)", ErrLeaseHeld, name, ctx.Err())
		}
		if !errors.Is(err, ErrLeaseHeld) {
			return l, err
		}
		select {
		case <-time.After(poll + time.Duration(randInt64n(int64(poll)/2+1))):
		case <-ctx.Done():
			return nil, fmt.Errorf("%w (waited: %v)", err, ctx.Err())
		}
	}
}

func (l *Lease) Renew(ctx context.Context) error {
	res, err := l.c.ExecIdem(ctx, `
UPDATE leases SET renewed_at = now(), expires_at = now() + make_interval(secs => $4::float8)
WHERE name = $1 AND owner = $2 AND generation = $3
RETURNING expires_at`, l.Name, l.Owner, l.Generation, ttlSecs(l.TTL))
	if err != nil {
		return err
	}
	if res.Len() == 0 {
		return fmt.Errorf("%w: %s", ErrLeaseLost, l.Name)
	}
	return res.Row(0).Scan(&l.ExpiresAt)
}

func (l *Lease) Release(ctx context.Context) error {
	_, err := l.c.ExecIdem(ctx, `DELETE FROM leases WHERE name = $1 AND owner = $2 AND generation = $3`, l.Name, l.Owner, l.Generation)
	l.c.liveLeases().forget()
	return err
}

func (c *Client) LeaseHolder(ctx context.Context, name string) (info LeaseInfo, ok bool, err error) {
	res, err := c.Query(ctx, `SELECT name, owner, generation, acquired_at, expires_at FROM leases WHERE name = $1 AND expires_at > now()`, name)
	if err != nil || res.Len() == 0 {
		return LeaseInfo{}, false, err
	}
	err = res.Row(0).Scan(&info.Name, &info.Owner, &info.Generation, &info.AcquiredAt, &info.ExpiresAt)
	return info, err == nil, err
}

func (c *Client) LeasesWithPrefix(ctx context.Context, prefix string) ([]LeaseInfo, error) {
	res, err := c.Query(ctx, `SELECT name, owner, generation, acquired_at, expires_at FROM leases WHERE starts_with(name, $1) AND expires_at > now() ORDER BY name`, prefix)
	if err != nil {
		return nil, err
	}
	return Collect(res, func(r Row) (LeaseInfo, error) {
		var i LeaseInfo
		return i, r.Scan(&i.Name, &i.Owner, &i.Generation, &i.AcquiredAt, &i.ExpiresAt)
	})
}

func (c *Client) WithLease(ctx context.Context, name string, ttl time.Duration, wait bool, fn func(ctx context.Context, l *Lease) error) error {
	owner := NewOwner("lease")
	var l *Lease
	var err error
	if wait {
		l, err = c.WaitLease(ctx, name, owner, ttl, 0)
	} else {
		l, err = c.AcquireLease(ctx, name, owner, ttl)
	}
	if err != nil {
		return err
	}
	run, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(ttl / 3)
		defer tick.Stop()
		for {
			select {
			case <-run.Done():
				return
			case <-tick.C:
				if err := l.Renew(run); err != nil && run.Err() == nil {
					if errors.Is(err, ErrLeaseLost) || time.Until(l.ExpiresAt) <= 0 {
						cancel(ErrLeaseLost)
						return
					}
				}
			}
		}
	}()
	ferr := fn(run, l)
	cancel(nil)
	<-done
	rel, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	rerr := l.Release(rel)
	if errors.Is(context.Cause(run), ErrLeaseLost) {
		return errors.Join(ErrLeaseLost, ferr)
	}
	if ferr != nil {
		return ferr
	}
	return rerr
}
