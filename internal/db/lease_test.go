package db_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
)

func TestLeaseExclusionRenewRelease(t *testing.T) {
	c := dbtest.New(t)
	a, err := c.AcquireLease(ctx(t), "run:r1", "alice", 30*time.Second)
	if err != nil || a.Generation != 1 {
		t.Fatalf("acquire: %+v %v", a, err)
	}
	if _, err := c.AcquireLease(ctx(t), "run:r1", "bob", 30*time.Second); !errors.Is(err, db.ErrLeaseHeld) {
		t.Fatalf("a held lease must refuse another owner: %v", err)
	}
	again, err := c.AcquireLease(ctx(t), "run:r1", "alice", 30*time.Second)
	if err != nil || again.Generation != 1 {
		t.Fatalf("the same owner acquiring again renews, same generation: %+v %v", again, err)
	}
	before := a.ExpiresAt
	time.Sleep(50 * time.Millisecond)
	if err := a.Renew(ctx(t)); err != nil || !a.ExpiresAt.After(before) {
		t.Fatalf("renew: %v (%v -> %v)", err, before, a.ExpiresAt)
	}
	info, ok, err := c.LeaseHolder(ctx(t), "run:r1")
	if err != nil || !ok || info.Owner != "alice" {
		t.Fatalf("holder: %+v %v %v", info, ok, err)
	}
	if list, err := c.LeasesWithPrefix(ctx(t), "run:"); err != nil || len(list) != 1 {
		t.Fatalf("prefix list: %v %v", list, err)
	}
	if err := a.Release(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if err := a.Release(ctx(t)); err != nil {
		t.Fatalf("release twice: %v", err)
	}
	if _, ok, _ := c.LeaseHolder(ctx(t), "run:r1"); ok {
		t.Fatal("released lease still has a holder")
	}
	if err := a.Renew(ctx(t)); !errors.Is(err, db.ErrLeaseLost) {
		t.Fatalf("renewing a released lease = %v", err)
	}
	if _, err := c.AcquireLease(ctx(t), "run:r1", "bob", 30*time.Second); err != nil {
		t.Fatalf("a released lease is free: %v", err)
	}
}

func TestLeaseStolenAfterExpiry(t *testing.T) {
	c := dbtest.New(t)
	old, err := c.AcquireLease(ctx(t), "lane:r1:u1", "crashed", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.AcquireLease(ctx(t), "lane:r1:u1", "thief", time.Second); !errors.Is(err, db.ErrLeaseHeld) {
		t.Fatalf("before expiry: %v", err)
	}
	time.Sleep(1300 * time.Millisecond)
	if _, ok, _ := c.LeaseHolder(ctx(t), "lane:r1:u1"); ok {
		t.Fatal("an expired lease has no holder")
	}
	thief, err := c.AcquireLease(ctx(t), "lane:r1:u1", "thief", time.Minute)
	if err != nil || thief.Generation != old.Generation+1 {
		t.Fatalf("steal: %+v %v (fencing token must grow)", thief, err)
	}
	if err := old.Renew(ctx(t)); !errors.Is(err, db.ErrLeaseLost) {
		t.Fatalf("the old holder must learn it lost the lease: %v", err)
	}
	if err := old.Release(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if err := thief.Renew(ctx(t)); err != nil {
		t.Fatalf("the old holder's release must not free the thief's lease: %v", err)
	}
}

// Many acquirers at once: exactly one wins.
func TestLeaseSimultaneousAcquireHasOneWinner(t *testing.T) {
	c := dbtest.New(t)
	const n = 10
	var wins, held atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := c.AcquireLease(ctx(t), "integration:p", db.NewOwner("w"+string(rune('a'+i))), time.Minute)
			switch {
			case err == nil:
				wins.Add(1)
			case errors.Is(err, db.ErrLeaseHeld):
				held.Add(1)
			default:
				t.Error(err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if wins.Load() != 1 || held.Load() != n-1 {
		t.Fatalf("winners=%d refused=%d, want 1 and %d", wins.Load(), held.Load(), n-1)
	}
}

// Concurrent critical sections guarded by WithLease never overlap, and a read-modify-write of shared state
// outside the database loses no update.
func TestLeaseMutualExclusionUnderContention(t *testing.T) {
	c := dbtest.New(t)
	const workers, rounds = 6, 3
	var inside, overlaps atomic.Int32
	shared := 0
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range rounds {
				err := c.WithLease(ctx(t), "migrate:home", 20*time.Second, true, func(context.Context, *db.Lease) error {
					if inside.Add(1) != 1 {
						overlaps.Add(1)
					}
					v := shared
					time.Sleep(20 * time.Millisecond)
					shared = v + 1
					inside.Add(-1)
					return nil
				})
				if err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if overlaps.Load() != 0 || shared != workers*rounds {
		t.Fatalf("overlaps=%d shared=%d, want 0 and %d", overlaps.Load(), shared, workers*rounds)
	}
	if _, ok, _ := c.LeaseHolder(ctx(t), "migrate:home"); ok {
		t.Fatal("WithLease must release")
	}
}

func TestWithLeaseKeepsRenewingAndNoWaitFailsFast(t *testing.T) {
	c := dbtest.New(t)
	err := c.WithLease(ctx(t), "products:home", 900*time.Millisecond, false, func(ctx context.Context, l *db.Lease) error {
		time.Sleep(2400 * time.Millisecond) // well past the TTL: only the background renewal keeps the lease
		if _, err := c.AcquireLease(ctx, "products:home", "intruder", time.Second); !errors.Is(err, db.ErrLeaseHeld) {
			t.Errorf("a long-held lease must stay held: %v", err)
		}
		return ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	hold, err := c.AcquireLease(ctx(t), "products:home", "other", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Release(ctx(t))
	if err := c.WithLease(ctx(t), "products:home", time.Second, false, func(context.Context, *db.Lease) error { return nil }); !errors.Is(err, db.ErrLeaseHeld) {
		t.Fatalf("no-wait on a held lease = %v", err)
	}
	wctx, cancel := context.WithTimeout(ctx(t), 400*time.Millisecond)
	defer cancel()
	if err := c.WithLease(wctx, "products:home", time.Second, true, func(context.Context, *db.Lease) error { return nil }); !errors.Is(err, db.ErrLeaseHeld) {
		t.Fatalf("wait that times out = %v", err)
	}
}

func TestWithLeaseCancelsWorkWhenLeaseIsLost(t *testing.T) {
	c := dbtest.New(t)
	err := c.WithLease(ctx(t), "run:lost", 900*time.Millisecond, false, func(ctx context.Context, l *db.Lease) error {
		// someone deletes the row out from under us
		if _, err := c.Exec(ctx, `DELETE FROM leases WHERE name = 'run:lost'`); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(10 * time.Second):
			return errors.New("work was not cancelled after the lease was lost")
		}
	})
	if !errors.Is(err, db.ErrLeaseLost) {
		t.Fatalf("err = %v, want ErrLeaseLost", err)
	}
}

func TestLiveLeaseNamesAreReusedButOwnChangesShowAtOnce(t *testing.T) {
	c := dbtest.New(t)
	has := func(name string) bool {
		t.Helper()
		names, err := c.LiveLeaseNames(ctx(t), time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		_, ok := names[name]
		return ok
	}
	if has("run:v1") {
		t.Fatal("a lease nobody holds reads as held")
	}
	before := c.Calls()
	for range 10 {
		has("run:v1")
	}
	if n := c.Calls() - before; n != 0 {
		t.Fatalf("ten reads of a fresh view cost %d calls, want none", n)
	}
	l, err := c.AcquireLease(ctx(t), "run:v1", "alice", 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !has("run:v1") {
		t.Fatal("a lease taken by this client does not show at once")
	}
	if err := l.Release(ctx(t)); err != nil {
		t.Fatal(err)
	}
	if has("run:v1") {
		t.Fatal("a lease released by this client still shows")
	}
	// A different process cannot be seen through the view until it is asked again.
	if _, err := c.Exec(ctx(t), `INSERT INTO leases (name, owner, generation, acquired_at, renewed_at, expires_at) VALUES ('run:v2', 'bob', 1, now(), now(), now() + interval '1 minute')`); err != nil {
		t.Fatal(err)
	}
	if has("run:v2") {
		t.Fatal("the view was refreshed inside its age")
	}
	names, err := c.LiveLeaseNames(ctx(t), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := names["run:v2"]; !ok {
		t.Fatal("asking for a view of age 0 did not read the database")
	}
}
