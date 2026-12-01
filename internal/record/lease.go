package record

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// Every lock of the factory is a database lease: a row with a TTL that its holder renews while it works and
// deletes when it is done. A holder that dies stops renewing and the lease frees itself, which replaces the stale
// lock file. Names: home:<name>, req:<kind>:<req>, run:<id>, lane:<id>:<unit>, integration:<id>,
// activity:<owner>.

const (
	leaseTTL = 60 * time.Second
	// LockWaitFor is how long Lock tries before it says another command holds the lock.
	LockWaitFor = 10 * time.Second
	// Forever makes WithLease wait until the lease frees up.
	Forever time.Duration = -1

	activityTTL   = 30 * time.Second
	activityPoll  = 100 * time.Millisecond
	drainLease    = "home:activity-drain"
	activityNames = "activity:"
)

// ErrBusy is what a lease that stays held past the wait reports (errors.Is).
var ErrBusy = db.ErrLeaseHeld

// WithLease holds the lease name around fn and renews it every ttl/3 while fn runs. wait is how long to keep
// trying when another holder has it: 0 fails at once with ErrBusy, Forever waits for it. fn's context is cancelled
// if the lease is lost.
func (h Home) WithLease(name string, ttl, wait time.Duration, fn func(ctx context.Context) error) error {
	ctx := h.ctx()
	var deadline time.Time
	if wait > 0 {
		deadline = time.Now().Add(wait)
	}
	for {
		ran := false
		err := h.DB.WithLease(ctx, name, ttl, false, func(ctx context.Context, _ *db.Lease) error {
			ran = true
			return fn(ctx)
		})
		if ran || !errors.Is(err, db.ErrLeaseHeld) || wait == 0 || (wait > 0 && time.Now().After(deadline)) {
			return err
		}
		time.Sleep(activityPoll/2 + time.Duration(rand.Int64N(int64(activityPoll))))
	}
}

// leaseViewTTL bounds how old the live-lease view of a web server's Home may be (see LeaseHeld).
const leaseViewTTL = 3 * time.Second

// LeaseHeld says some other holder has the lease right now. A Home with the web server's caches (WithEventCache)
// answers from the process's view of the live leases, at most leaseViewTTL old, so a page that polls does not ask
// the database for each lock; it only shows or refuses early, the lock itself is taken in the database.
func (h Home) LeaseHeld(name string) bool {
	if h.cacheEvents {
		names, err := h.DB.LiveLeaseNames(h.ctx(), leaseViewTTL)
		_, held := names[name]
		return err == nil && held
	}
	_, ok, err := h.DB.LeaseHolder(h.ctx(), name)
	return err == nil && ok
}

// Lock runs fn under the home lock name, trying for ten seconds.
func (h Home) Lock(name string, fn func() error) error {
	return h.lock(name, LockWaitFor, fn)
}

// LockWait has no deadline, for a lock that serializes long work.
func (h Home) LockWait(name string, fn func() error) error {
	return h.lock(name, Forever, fn)
}

func (h Home) IsLocked(name string) bool {
	if h.DB == nil || checkID("lock", name) != nil {
		return false
	}
	return h.LeaseHeld("home:" + name)
}

func (h Home) lock(name string, wait time.Duration, fn func() error) error {
	if err := checkID("lock", name); err != nil {
		return err
	}
	err := h.WithLease("home:"+name, leaseTTL, wait, func(context.Context) error { return fn() })
	if errors.Is(err, db.ErrLeaseHeld) {
		return fmt.Errorf("%s is held by another t12 command", name)
	}
	return err
}

type RequestLock string

const (
	LockContext  RequestLock = "context"
	LockAsk      RequestLock = "ask"
	LockConfirm  RequestLock = "confirm"
	LockRun      RequestLock = "run"
	LockRunMerge RequestLock = "run-merge"
	LockRelease  RequestLock = "release"
)

func (l RequestLock) Name(req string) string { return string(l) + "-" + req }

func (l RequestLock) lease(req string) string { return "req:" + string(l) + ":" + req }

func (h Home) LockRequest(kind RequestLock, req string, fn func() error) error {
	if err := checkID("request", req); err != nil {
		return err
	}
	err := h.WithLease(kind.lease(req), leaseTTL, LockWaitFor, func(context.Context) error { return fn() })
	if errors.Is(err, db.ErrLeaseHeld) {
		return fmt.Errorf("%s is held by another t12 command", kind.Name(req))
	}
	return err
}

func (h Home) RequestLocked(kind RequestLock, req string) bool {
	if h.DB == nil || checkID("request", req) != nil {
		return false
	}
	return h.LeaseHeld(kind.lease(req))
}

// RequestLockedAny says whether any of the lock kinds is held on the request, with one query.
func (h Home) RequestLockedAny(kinds []RequestLock, req string) bool {
	if h.DB == nil || len(kinds) == 0 || checkID("request", req) != nil {
		return false
	}
	if h.cacheEvents {
		for _, k := range kinds {
			if h.LeaseHeld(k.lease(req)) {
				return true
			}
		}
		return false
	}
	names := make(db.TextArray, len(kinds))
	for i, k := range kinds {
		names[i] = k.lease(req)
	}
	res, err := h.DB.Query(h.ctx(), `SELECT 1 FROM leases WHERE name = ANY($1::text[]) AND expires_at > now() LIMIT 1`, names)
	return err == nil && res.Len() > 0
}

// RequestLockProbe reads every live request lock in one query and answers RequestLocked from it, for a page that asks
// about many requests. An error reads as "not locked", as RequestLocked does.
func (h Home) RequestLockProbe() func(kind RequestLock, req string) bool {
	live := map[string]bool{}
	if h.DB != nil && h.cacheEvents {
		if names, err := h.DB.LiveLeaseNames(h.ctx(), leaseViewTTL); err == nil {
			return func(kind RequestLock, req string) bool { _, ok := names[kind.lease(req)]; return ok }
		}
	} else if h.DB != nil {
		if leases, err := h.DB.LeasesWithPrefix(h.ctx(), "req:"); err == nil {
			for _, l := range leases {
				live[l.Name] = true
			}
		}
	}
	return func(kind RequestLock, req string) bool { return live[kind.lease(req)] }
}

// hold keeps the lease alive until the returned release is called.
func (h Home) hold(l *db.Lease) func() {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(l.TTL / 3)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				_ = l.Renew(h.ctx())
			}
		}
	}()
	return sync.OnceFunc(func() {
		close(stop)
		<-done
		rel, cancel := context.WithTimeout(h.ctx(), 10*time.Second)
		defer cancel()
		_ = l.Release(rel)
	})
}

// AcquireActivity registers this process as a user of the home (every t12 command does) until release is
// called. It waits while an exclusive holder (a drain) has the home.
func (h Home) AcquireActivity() (func(), error) {
	owner := db.NewOwner("activity")
	for {
		l, err := h.DB.AcquireLease(h.ctx(), activityNames+owner, owner, activityTTL)
		if err != nil {
			return nil, err
		}
		// Register first, then look for a drain: a drainer registers first and then looks for activity, so
		// at least one of the two sees the other.
		if _, draining, err := h.DB.LeaseHolder(h.ctx(), drainLease); err != nil {
			_ = l.Release(h.ctx())
			return nil, err
		} else if !draining {
			return h.hold(l), nil
		}
		_ = l.Release(h.ctx())
		time.Sleep(activityPoll)
	}
}

func (h Home) WithActivity(fn func() error) error {
	release, err := h.AcquireActivity()
	if err != nil {
		return err
	}
	defer release()
	return fn()
}

// TryExclusiveActivity takes the home when no command is using it, for a drain. busy is true when some command
// is, or another drain holds it.
func (h Home) TryExclusiveActivity() (release func(), busy bool, err error) {
	owner := db.NewOwner("drain")
	l, err := h.DB.AcquireLease(h.ctx(), drainLease, owner, leaseTTL)
	if errors.Is(err, db.ErrLeaseHeld) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	users, err := h.DB.LeasesWithPrefix(h.ctx(), activityNames)
	if err != nil || len(users) > 0 {
		_ = l.Release(h.ctx())
		return nil, err == nil, err
	}
	return h.hold(l), false, nil
}

// HoldLease takes the lease name (trying for wait: 0 once, Forever until it frees) and keeps it alive until the
// returned release is called, for a caller whose critical section is not one function (a lock held across
// several commands of a process). A lease that stays held reports ErrBusy.
func (h Home) HoldLease(name string, ttl, wait time.Duration) (release func(), err error) {
	owner := db.NewOwner("hold")
	var deadline time.Time
	if wait > 0 {
		deadline = time.Now().Add(wait)
	}
	for {
		l, err := h.DB.AcquireLease(h.ctx(), name, owner, ttl)
		if err == nil {
			return h.hold(l), nil
		}
		if !errors.Is(err, db.ErrLeaseHeld) || wait == 0 || (wait > 0 && time.Now().After(deadline)) {
			return nil, err
		}
		time.Sleep(activityPoll/2 + time.Duration(rand.Int64N(int64(activityPoll))))
	}
}
