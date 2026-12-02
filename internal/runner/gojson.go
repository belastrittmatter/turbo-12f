package runner

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
)

const (
	holdHead = 32 << 10
	holdTail = 96 << 10
	maxLine  = streamKeep
)

type testKey struct{ pkg, test string }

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
