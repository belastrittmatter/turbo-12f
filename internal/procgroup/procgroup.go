// Package procgroup keeps the process groups this process started, so a signal that ends it ends them too:
// an agent session runs in a group of its own, which a signal sent to ours does not reach.
package procgroup

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

var (
	mu   sync.Mutex
	live = map[int]bool{}
)

// Track records a started process that leads its own group.
func Track(pgid int) {
	mu.Lock()
	live[pgid] = true
	mu.Unlock()
}

// Untrack forgets a group once its leader has been waited for.
func Untrack(pgid int) {
	mu.Lock()
	delete(live, pgid)
	mu.Unlock()
}

func tracked(pgid int) bool {
	mu.Lock()
	defer mu.Unlock()
	return live[pgid]
}

// KillAll sends SIGTERM to every tracked group, waits up to grace for them to end, and sends SIGKILL to the rest.
// A group counts as ended once its leader has been waited for and no member is left.
func KillAll(grace time.Duration) {
	mu.Lock()
	groups := make([]int, 0, len(live))
	for pgid := range live {
		groups = append(groups, pgid)
	}
	mu.Unlock()
	for _, pgid := range groups {
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
	}
	deadline := time.Now().Add(grace)
	for {
		left := groups[:0]
		for _, pgid := range groups {
			if tracked(pgid) || syscall.Kill(-pgid, 0) == nil {
				left = append(left, pgid)
			}
		}
		groups = left
		if len(groups) == 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	for _, pgid := range groups {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	}
}

// ExitOnSignal makes SIGINT and SIGTERM end the tracked groups (KillAll with grace), run beforeExit (what the process
// must save before it is gone, each quick), and then exit with 128 plus the signal number. The returned function stops
// listening; once a signal has arrived it waits for that exit, so a caller whose sessions just ended cannot return its
// own exit code first.
func ExitOnSignal(grace time.Duration, beforeExit ...func()) (stop func()) {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	quit, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		select {
		case sig := <-sigs:
			KillAll(grace)
			for _, f := range beforeExit {
				f()
			}
			os.Exit(128 + int(sig.(syscall.Signal)))
		case <-quit:
			close(stopped)
		}
	}()
	return func() {
		signal.Stop(sigs)
		close(quit)
		<-stopped
	}
}
