package runner

import (
	"fmt"
	"io"
	"os"
)

// streamKeep is how much of the start and of the end of one output stream is kept. A command that
// prints more has its middle dropped, so a test printing forever cannot exhaust memory. Failures
// sit near the end, which is why the end is kept as well as the start.
const streamKeep = 1 << 20

// capped keeps the first and the last streamKeep bytes written to it and counts the rest.
type capped struct {
	head, tail []byte
	dropped    int64
}

func (c *capped) Write(p []byte) (int, error) {
	n := len(p)
	if room := streamKeep - len(c.head); room > 0 {
		take := min(room, len(p))
		c.head = append(c.head, p[:take]...)
		p = p[take:]
	}
	c.tail = append(c.tail, p...)
	if len(c.tail) >= 2*streamKeep {
		c.trim()
	}
	return n, nil
}

// trim drops the oldest tail bytes beyond streamKeep.
func (c *capped) trim() {
	if extra := len(c.tail) - streamKeep; extra > 0 {
		c.dropped += int64(extra)
		c.tail = c.tail[:copy(c.tail, c.tail[extra:])]
	}
}

func (c *capped) String() string {
	c.trim()
	if c.dropped == 0 {
		return string(c.head) + string(c.tail)
	}
	return fmt.Sprintf("%s\n[... %d bytes dropped from the middle of the output ...]\n%s", c.head, c.dropped, c.tail)
}

// Capture is what the runner keeps of one output stream: the first and the last streamKeep bytes.
// A `go test -json` stream is first cut down by goJSONFilter, so the cap is the last line of defence
// on what is left and not the thing that decides which tests' events survive.
type Capture struct {
	buf    capped
	filter *goJSONFilter
}

// NewCapture is an empty capture. With goJSON the stream is `go test -json` events and the output
// events of tests that passed or were skipped are dropped as they arrive (see goJSONFilter).
func NewCapture(goJSON bool) *Capture {
	c := &Capture{}
	if goJSON {
		c.filter = newGoJSONFilter(&c.buf)
	}
	return c
}

func (c *Capture) Write(p []byte) (int, error) {
	if c.filter != nil {
		return c.filter.Write(p)
	}
	return c.buf.Write(p)
}

// Close ends the stream: a go-json capture writes out what it still held. A capture is read after Close.
func (c *Capture) Close() error {
	if c.filter != nil {
		return c.filter.Close()
	}
	return nil
}

func (c *Capture) String() string { return c.buf.String() }

// drain copies a pipe into a capture until the pipe reaches end of file or is closed.
type drain struct {
	read, write *os.File
	buf         *Capture
	done        chan struct{}
}

func newDrain(goJSON bool) (*drain, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	return &drain{read: r, write: w, buf: NewCapture(goJSON), done: make(chan struct{})}, nil
}

// start begins copying; the caller has handed d.write to the child and closes its own copy.
func (d *drain) start() {
	go func() {
		defer close(d.done)
		_, _ = io.Copy(d.buf, d.read)
		_ = d.buf.Close()
	}()
}
