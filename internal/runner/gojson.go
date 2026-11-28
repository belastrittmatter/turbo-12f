package runner

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
)

// A `go test -json` run prints every line a test prints as an event of its own, and a run, pause and
// cont event for each test besides. A unit tier whose passing tests are chatty is megabytes of events,
// nearly all of them events of tests that passed, and the head-and-tail cap drops the middle of such
// a stream, the failing test's events with it. goJSONFilter keeps the stream small and whole instead:
// it holds every event of a running test (its output, its run, pause and cont) until the test ends,
// and writes them out only when the test failed or never ended. A test that passed or was skipped
// leaves its end event, which carries its time; nothing else of it is kept. Every event of the
// package itself (start, output, the summary, a build failure) and every line that is not an event
// passes through at once, as the exact bytes the go tool printed.
const (
	// holdHead and holdTail bound what one running test may have held: its first and its last
	// events, so a passing test that prints without end cannot exhaust memory and a failing one
	// still shows how it began and how it ended. What lies between them is replaced by one event.
	holdHead = 32 << 10
	holdTail = 96 << 10
	// maxLine is the longest line the filter waits for the end of; a longer one goes through as it is.
	maxLine = streamKeep
)

type testKey struct{ pkg, test string }

// heldTest is the events of one running test.
type heldTest struct {
	seq                int
	head, tail         [][]byte
	headSize, tailSize int
	dropped            int
}

func (h *heldTest) add(line []byte) {
	line = append([]byte(nil), line...)
	if h.headSize+len(line) <= holdHead && len(h.tail) == 0 {
		h.head = append(h.head, line)
		h.headSize += len(line)
		return
	}
	h.tail = append(h.tail, line)
	h.tailSize += len(line)
	for h.tailSize > holdTail && len(h.tail) > 1 {
		h.dropped += len(h.tail[0])
		h.tailSize -= len(h.tail[0])
		h.tail[0] = nil
		h.tail = h.tail[1:]
	}
}

type goJSONFilter struct {
	next io.Writer
	line []byte
	held map[testKey]*heldTest
	seq  int
}

func newGoJSONFilter(next io.Writer) *goJSONFilter {
	return &goJSONFilter{next: next, held: map[testKey]*heldTest{}}
}

func (f *goJSONFilter) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			f.line = append(f.line, p...)
			if len(f.line) > maxLine {
				f.emit(f.line)
				f.line = f.line[:0]
			}
			break
		}
		if len(f.line) == 0 {
			f.handle(p[:i+1])
		} else {
			f.line = append(f.line, p[:i+1]...)
			f.handle(f.line)
			f.line = f.line[:0]
		}
		p = p[i+1:]
	}
	return n, nil
}

// Close writes out what is still held: a test that never ended did not pass, and a last line
// with no newline is whatever the process printed last.
func (f *goJSONFilter) Close() error {
	f.flush(func(testKey) bool { return true })
	if len(f.line) > 0 {
		f.emit(f.line)
		f.line = nil
	}
	return nil
}

func (f *goJSONFilter) emit(line []byte) { _, _ = f.next.Write(line) }

func (f *goJSONFilter) handle(line []byte) {
	var ev struct{ Action, Package, Test string }
	if line[0] != '{' || json.Unmarshal(line, &ev) != nil || ev.Action == "" {
		f.emit(line)
		return
	}
	key := testKey{ev.Package, ev.Test}
	switch {
	case ev.Test == "":
		if ev.Action == "pass" || ev.Action == "fail" || ev.Action == "skip" {
			f.flush(func(k testKey) bool { return k.pkg == ev.Package })
		}
	case ev.Action == "pass" || ev.Action == "skip":
		delete(f.held, key)
	case ev.Action == "fail":
		f.flush(func(k testKey) bool { return k == key })
	default:
		h := f.held[key]
		if h == nil {
			f.seq++
			h = &heldTest{seq: f.seq}
			f.held[key] = h
		}
		h.add(line)
		return
	}
	f.emit(line)
}

// flush writes out, oldest first, the held tests the match picks, and forgets them.
func (f *goJSONFilter) flush(match func(testKey) bool) {
	var keys []testKey
	for k := range f.held {
		if match(k) {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return f.held[keys[i]].seq < f.held[keys[j]].seq })
	for _, k := range keys {
		h := f.held[k]
		for _, line := range h.head {
			f.emit(line)
		}
		if h.dropped > 0 {
			note, _ := json.Marshal(map[string]any{"Action": "output", "Package": k.pkg, "Test": k.test,
				"Output": fmt.Sprintf("[... %d bytes of this test's events dropped ...]\n", h.dropped)})
			f.emit(append(note, '\n'))
		}
		for _, line := range h.tail {
			f.emit(line)
		}
		delete(f.held, k)
	}
}
