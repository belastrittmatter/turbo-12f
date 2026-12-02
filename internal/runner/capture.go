package runner

import (
	"fmt"
	"io"
	"os"
)

const streamKeep = 1 << 20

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

type Capture struct {
	buf    capped
	filter *goJSONFilter
}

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

func (c *Capture) Close() error {
	if c.filter != nil {
		return c.filter.Close()
	}
	return nil
}

func (c *Capture) String() string { return c.buf.String() }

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

func (d *drain) start() {
	go func() {
		defer close(d.done)
		_, _ = io.Copy(d.buf, d.read)
		_ = d.buf.Close()
	}()
}
