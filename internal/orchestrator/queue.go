package orchestrator

import (
	"slices"
	"sync"
	"time"
)

const (
	OverlapParallel = "parallel"
	OverlapWait     = "wait"
)

type fileLocks struct {
	mu   sync.Mutex
	cond *sync.Cond
	held map[string]string
}

func newFileLocks() *fileLocks {
	l := &fileLocks{held: map[string]string{}}
	l.cond = sync.NewCond(&l.mu)
	return l
}

func (l *fileLocks) acquire(lane string, files []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for slices.ContainsFunc(files, func(f string) bool { h, ok := l.held[f]; return ok && h != lane }) {
		l.cond.Wait()
	}
	for _, f := range files {
		l.held[f] = lane
	}
}

func (l *fileLocks) release(lane string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for f, h := range l.held {
		if h == lane {
			delete(l.held, f)
		}
	}
	l.cond.Broadcast()
}

type MergeQueueState struct {
	Event  string
	Queued int
}

type mergeQueue struct {
	mu      sync.Mutex
	queued  int
	changed time.Time
	notify  chan struct{}
	onEvent func(MergeQueueState)
}

func (q *mergeQueue) emit(fn func(MergeQueueState), event string, queued int) {
	if fn != nil {
		fn(MergeQueueState{Event: event, Queued: queued})
	}
}

func (q *mergeQueue) add(n int) {
	q.mu.Lock()
	q.queued += n
	q.changed = time.Now()
	if q.notify != nil {
		close(q.notify)
		q.notify = nil
	}
	fn, queued := q.onEvent, q.queued
	q.mu.Unlock()
	switch {
	case n > 0:
		q.emit(fn, "enter", queued)
	case n < 0:
		q.emit(fn, "leave", queued)
	}
}

func (q *mergeQueue) waitQuiet(window time.Duration) {
	q.mu.Lock()
	fn, queued := q.onEvent, q.queued
	q.mu.Unlock()
	q.emit(fn, "wait", queued)
	for {
		q.mu.Lock()
		idle := q.queued == 0
		remaining := window - time.Since(q.changed)
		if idle && remaining <= 0 {
			fn, queued = q.onEvent, q.queued
			q.mu.Unlock()
			q.emit(fn, "quiet", queued)
			return
		}
		if q.notify == nil {
			q.notify = make(chan struct{})
		}
		ch := q.notify
		q.mu.Unlock()
		if !idle {
			<-ch
			continue
		}
		timer := time.NewTimer(remaining)
		select {
		case <-ch:
			timer.Stop()
		case <-timer.C:
		}
	}
}
