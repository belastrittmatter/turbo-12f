package uistate

import (
	"context"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

func JobLogStream(key string) string { return "job-log:" + key }

const (
	logFlushEvery = time.Second
	logFlushLines = 200
)

type LogWriter struct {
	db      *db.Client
	stream  string
	onError func(error)

	mu      sync.Mutex
	partial []byte
	lines   []string
	closed  bool
	stop    chan struct{}
	done    chan struct{}
}

func (s Store) NewLogWriter(key string, onError func(error)) *LogWriter {
	w := &LogWriter{db: s.DB, stream: JobLogStream(key), onError: onError, stop: make(chan struct{}), done: make(chan struct{})}
	go w.loop()
	return w
}

func (w *LogWriter) loop() {
	defer close(w.done)
	t := time.NewTicker(logFlushEvery)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			w.flush()
		case <-w.stop:
			return
		}
	}
}

func (w *LogWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.partial = append(w.partial, p...)
	for {
		i := indexNL(w.partial)
		if i < 0 {
			break
		}
		w.lines = append(w.lines, string(w.partial[:i]))
		w.partial = w.partial[i+1:]
	}
	full := len(w.lines) >= logFlushLines
	w.mu.Unlock()
	if full {
		w.flush()
	}
	return len(p), nil
}

func indexNL(b []byte) int {
	for i, c := range b {
		if c == '\n' {
			return i
		}
	}
	return -1
}

func (w *LogWriter) flush() {
	w.mu.Lock()
	lines := w.lines
	w.lines = nil
	w.mu.Unlock()
	if len(lines) == 0 {
		return
	}
	_, err := w.db.Exec(context.Background(), `
INSERT INTO log_entries (stream, line)
SELECT $1, jsonb_build_object('text', t) FROM unnest($2::text[]) WITH ORDINALITY AS u(t, n) ORDER BY n`,
		w.stream, db.TextArray(lines))
	if err != nil && w.onError != nil {
		w.onError(err)
	}
}

func (w *LogWriter) Close() error {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return nil
	}
	w.closed = true
	if len(w.partial) > 0 {
		w.lines = append(w.lines, string(w.partial))
		w.partial = nil
	}
	w.mu.Unlock()
	close(w.stop)
	<-w.done
	w.flush()
	return nil
}
