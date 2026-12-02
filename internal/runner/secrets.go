package runner

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"sync"
)

const Redacted = "[redacted]"

var secrets struct {
	mu     sync.RWMutex
	values []string
}

func RegisterSecret(value string) {
	if value == "" {
		return
	}
	secrets.mu.Lock()
	defer secrets.mu.Unlock()
	if slices.Contains(secrets.values, value) {
		return
	}
	secrets.values = append(secrets.values, value)
	slices.SortFunc(secrets.values, func(a, b string) int { return len(b) - len(a) })
}

func Scrub(s string) string {
	secrets.mu.RLock()
	defer secrets.mu.RUnlock()
	for _, v := range secrets.values {
		if strings.Contains(s, v) {
			s = strings.ReplaceAll(s, v, Redacted)
		}
	}
	return s
}

type ScrubWriter struct {
	mu  sync.Mutex
	w   io.Writer
	buf []byte
}

func NewScrubWriter(w io.Writer) *ScrubWriter { return &ScrubWriter{w: w} }

func (s *ScrubWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buf = append(s.buf, p...)
	for {
		i := bytes.IndexByte(s.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := Scrub(string(s.buf[:i+1]))
		s.buf = s.buf[i+1:]
		if _, err := io.WriteString(s.w, line); err != nil {
			return len(p), err
		}
	}
}

func (s *ScrubWriter) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.buf) == 0 {
		return nil
	}
	_, err := io.WriteString(s.w, Scrub(string(s.buf)))
	s.buf = nil
	return err
}
