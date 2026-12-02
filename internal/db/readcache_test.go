package db

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadCacheSharesOneReadAmongConcurrentCallersAndReusesItWithinTheTTL(t *testing.T) {
	var c ReadCache[int]
	var reads atomic.Int32
	release := make(chan struct{})
	read := func() (int, bool, error) {
		reads.Add(1)
		<-release
		return 7, true, nil
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if v, ok, err := c.Load("k", time.Minute, read); v != 7 || !ok || err != nil {
				t.Errorf("Load = %d, %v, %v", v, ok, err)
			}
		})
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if v, _, _ := c.Load("k", time.Minute, read); v != 7 || reads.Load() != 1 {
		t.Fatalf("value %d after %d reads, want 7 after 1", v, reads.Load())
	}
}

func TestReadCacheReadsAgainAfterTheTTLADropOrAnError(t *testing.T) {
	var c ReadCache[int]
	n := 0
	read := func() (int, bool, error) { n++; return n, true, nil }
	c.Load("k", time.Minute, read)
	if v, _, _ := c.Load("k", time.Nanosecond, read); v != 2 {
		t.Fatalf("after the TTL: %d, want a second read", v)
	}
	c.Drop("k")
	if v, _, _ := c.Load("k", time.Minute, read); v != 3 {
		t.Fatalf("after a drop: %d, want a third read", v)
	}
	fail := errors.New("down")
	c.Drop("k")
	if _, _, err := c.Load("k", time.Minute, func() (int, bool, error) { return 0, false, fail }); !errors.Is(err, fail) {
		t.Fatalf("err = %v", err)
	}
	if v, _, _ := c.Load("k", time.Minute, read); v != 4 {
		t.Fatalf("after an error: %d, want a fresh read, not the failure", v)
	}
}

func TestReadCacheDoesNotKeepAReadThatAWriteOvertook(t *testing.T) {
	var c ReadCache[string]
	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Load("k", time.Minute, func() (string, bool, error) {
			close(started)
			<-release
			return "old", true, nil
		})
	}()
	<-started
	c.Drop("k")
	close(release)
	<-done
	if v, _, _ := c.Load("k", time.Minute, func() (string, bool, error) { return "new", true, nil }); v != "new" {
		t.Fatalf("got %q: a read that started before the write was kept", v)
	}
}
