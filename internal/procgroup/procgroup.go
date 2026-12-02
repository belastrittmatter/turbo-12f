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

func Track(pgid int) {
	mu.Lock()
	live[pgid] = true
	mu.Unlock()
}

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
