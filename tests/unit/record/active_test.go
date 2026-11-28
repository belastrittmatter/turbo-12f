package record_test

import (
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestWithActivitySharesLockAndBlocksExclusiveDrain(t *testing.T) {
	t.Parallel()
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	entered1 := make(chan struct{})
	entered2 := make(chan struct{})
	releaseBoth := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := home.WithActivity(func() error {
			close(entered1)
			<-releaseBoth
			return nil
		}); err != nil {
			t.Error(err)
		}
	})
	<-entered1

	wg.Go(func() {
		if err := home.WithActivity(func() error {
			close(entered2)
			<-releaseBoth
			return nil
		}); err != nil {
			t.Error(err)
		}
	})

	select {
	case <-entered2:
	case <-time.After(2 * time.Second):
		t.Fatal("second WithActivity blocked while first held shared lock")
	}

	rel, busy, err := home.TryExclusiveActivity()
	if err != nil || !busy || rel != nil {
		t.Fatalf("TryExclusiveActivity while active = (%v, %v, %v), want (nil, true, nil)", rel != nil, busy, err)
	}

	close(releaseBoth)
	wg.Wait()

	rel, busy, err = home.TryExclusiveActivity()
	if err != nil || busy || rel == nil {
		t.Fatalf("TryExclusiveActivity when idle = (%v, %v, %v), want (release, false, nil)", rel != nil, busy, err)
	}
	rel2, busy2, err2 := home.TryExclusiveActivity()
	if err2 != nil || !busy2 || rel2 != nil {
		t.Fatalf("TryExclusiveActivity while exclusive lock held = (%v, %v, %v), want (nil, true, nil)", rel2 != nil, busy2, err2)
	}
	rel()
	rel()

	rel3, busy3, err3 := home.TryExclusiveActivity()
	if err3 != nil || busy3 || rel3 == nil {
		t.Fatalf("TryExclusiveActivity after release = (%v, %v, %v), want (release, false, nil)", rel3 != nil, busy3, err3)
	}
	rel3()
}

func TestAcquireActivitySharedAndIdempotentRelease(t *testing.T) {
	t.Parallel()
	home, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r1, err := home.AcquireActivity()
	if err != nil {
		t.Fatal(err)
	}
	r2, err := home.AcquireActivity()
	if err != nil {
		t.Fatal(err)
	}
	if _, busy, err := home.TryExclusiveActivity(); err != nil || !busy {
		t.Fatalf("TryExclusiveActivity with two AcquireActivity = (%v, %v)", busy, err)
	}
	r1()
	r1()
	if _, busy, err := home.TryExclusiveActivity(); err != nil || !busy {
		t.Fatalf("TryExclusiveActivity with second still held = (%v, %v)", busy, err)
	}
	r2()
	rel, busy, err := home.TryExclusiveActivity()
	if err != nil || busy || rel == nil {
		t.Fatalf("TryExclusiveActivity after all released = (%v, %v, %v)", rel != nil, busy, err)
	}
	rel()
}
