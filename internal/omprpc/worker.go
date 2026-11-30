package omprpc

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	// DefaultStartupTimeout is how long a harness process may stay silent after it starts before a session built
	// by workersession gives up on it.
	DefaultStartupTimeout = 2 * time.Minute
	// DrainGrace is how long a worker may keep talking after the session ended before it is killed.
	DrainGrace = 10 * time.Second
	// KillGrace is how long a process that closed its output may take to exit.
	KillGrace = 2 * time.Second
	// WriteTimeout is how long one write to worker stdin may block before the process is killed.
	WriteTimeout = 30 * time.Second

	stderrTailLines = 50
	stderrTailChars = 2000
)

var RateLimited = regexp.MustCompile(`(?i)\b(?:429|503|529)\b|resource_exhausted|rate[ _-]?limit|overloaded|too many requests|quota exceeded|try again|at capacity`)

type StderrTail struct {
	mu    sync.Mutex
	lines []string
}

func (t *StderrTail) Add(line string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if runes := []rune(line); len(runes) > stderrTailChars {
		line = string(runes[len(runes)-stderrTailChars:])
	}
	if len(t.lines) == stderrTailLines {
		t.lines = t.lines[1:]
	}
	t.lines = append(t.lines, line)
}

func (t *StderrTail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	runes := []rune(strings.TrimSpace(strings.Join(t.lines, "")))
	if len(runes) > stderrTailChars {
		runes = runes[len(runes)-stderrTailChars:]
	}
	return string(runes)
}

func CheckImages(images []Image) error {
	for _, img := range images {
		if len(img.Data) == 0 || img.MIMEType == "" {
			return errors.New("invalid image attachment: missing data or MIME type")
		}
	}
	return nil
}

func DecodeJSON(text string) (any, bool) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, false
	}
	return v, true
}

func Show(v any) string {
	switch v := v.(type) {
	case nil:
		return "None"
	case string:
		return v
	}
	b, err := store.Canonical(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

type WorkerProcess struct {
	writeTimeout time.Duration
	Proc         Proc
	Clock        Clock
	Lines        <-chan string
	Timeout      <-chan time.Time
	// Startup fires when the process printed nothing within Spec.StartupTimeout; nil when the check is off. A
	// driver that has read its first line stops listening to it.
	Startup <-chan time.Time
	// Label is the harness as the person sees it ("agy (Gemini API key)").
	Label        string
	Tail         *StderrTail
	progress     func(string)
	startupLimit time.Duration
	transcript   *os.File
	done         chan struct{}
	exit         <-chan int
	exited       bool
	exitCode     int
	stderrEnd    <-chan struct{}
}

// progress is where a session's progress lines go: Spec.Progress, else stdout when a t12 run asked for progress
// (T12_UI_PROGRESS=1, which the cloud worker captures into the job's lines), else nowhere.
func (s Spec) progress() func(string) {
	if s.Progress != nil {
		return s.Progress
	}
	if os.Getenv("T12_UI_PROGRESS") == "1" {
		return func(line string) { fmt.Fprintln(os.Stdout, line) }
	}
	return nil
}

// Note records one progress line (Printf style); it does nothing when nobody listens.
func (w *WorkerProcess) Note(format string, args ...any) {
	if w.progress != nil {
		w.progress(fmt.Sprintf(format, args...))
	}
}

// StopSilent kills a process that printed nothing within the startup limit and says what that means: the
// session cannot make progress, and the usual causes are a prompt nobody can answer or a network that does not
// answer. The stderr it did write, if any, is the evidence.
func (w *WorkerProcess) StopSilent() string {
	_, tail := w.StopAndWait(KillGrace)
	detail := fmt.Sprintf("%s printed nothing in the %s after it started, so it is stuck before its first step "+
		"(waiting for a sign-in or another prompt it cannot show here, or for a network that does not answer)",
		w.Label, w.startupLimit)
	if tail != "" {
		detail += ": " + tail
	}
	return detail
}

func StartWorkerProcess(spec Spec, label string) (*WorkerProcess, error) {
	if spec.Starter == nil {
		spec.Starter = OSStarter{}
	}
	if spec.Clock == nil {
		spec.Clock = RealClock{}
	}
	timeout := spec.Clock.After(spec.Timeout)
	abs, err := filepath.Abs(spec.Transcript)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(abs), 0o755)
	}
	var file *os.File
	if err == nil {
		file, err = os.OpenFile(abs, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	}
	if err != nil {
		return nil, fmt.Errorf("cannot open the transcript: %w", err)
	}
	proc, err := spec.Starter.Start(spec.Argv, spec.Dir, spec.Env)
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("cannot start %s: %w", label, err)
	}
	done := make(chan struct{})
	lines := make(chan string)
	go pumpLines(proc.Stdout(), lines, done)
	tail := &StderrTail{}
	stderrEnd := make(chan struct{})
	go func() {
		defer close(stderrEnd)
		br := bufio.NewReader(proc.Stderr())
		for {
			line, err := br.ReadString('\n')
			if line != "" {
				tail.Add(line)
			}
			if err != nil {
				return
			}
		}
	}()
	exit := make(chan int, 1)
	go func() { exit <- proc.Wait() }()
	w := &WorkerProcess{
		writeTimeout: spec.Timeout, Proc: proc, Clock: spec.Clock, Lines: lines, Timeout: timeout,
		Tail: tail, transcript: file, done: done, exit: exit, stderrEnd: stderrEnd,
		progress: spec.progress(), Label: cmp.Or(spec.Label, label), startupLimit: spec.StartupTimeout,
	}
	if spec.StartupTimeout > 0 {
		w.Startup = spec.Clock.After(spec.StartupTimeout)
	}
	return w, nil
}

func pumpLines(r io.Reader, out chan<- string, done <-chan struct{}) {
	defer close(out)
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadString('\n')
		if line != "" {
			select {
			case out <- line:
			case <-done:
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (w *WorkerProcess) Close() {
	if !w.exited {
		w.Proc.Kill()
		w.exitCode, w.exited = <-w.exit, true
	}
	close(w.done)
	_ = w.transcript.Close()
}

func (w *WorkerProcess) Record(direction string, f any) {
	line, err := store.Canonical(map[string]any{"dir": direction, "frame": f})
	if err != nil {
		return
	}
	_, _ = w.transcript.Write(append(line, '\n'))
}

func (w *WorkerProcess) RecordOut(text string) (any, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, false
	}
	v, ok := DecodeJSON(trimmed)
	if ok {
		w.Record("out", v)
	} else {
		w.Record("out", trimmed)
	}
	return v, ok
}

func (w *WorkerProcess) Send(f any) {
	w.Record("in", f)
	line, err := store.Canonical(f)
	if err != nil {
		w.Proc.Kill()
		return
	}
	stdin := w.Proc.Stdin()
	if d, ok := stdin.(interface{ SetWriteDeadline(time.Time) error }); ok {
		limit := WriteTimeout
		if w.writeTimeout > 0 && w.writeTimeout < limit {
			limit = w.writeTimeout
		}
		_ = d.SetWriteDeadline(time.Now().Add(limit))
	}
	if _, err := stdin.Write(append(line, '\n')); err != nil {
		w.Proc.Kill()
	}
}

func (w *WorkerProcess) CloseStdin() {
	_ = w.Proc.Stdin().Close()
}

func (w *WorkerProcess) WaitExit(grace time.Duration) int {
	if w.exited {
		return w.exitCode
	}
	select {
	case w.exitCode = <-w.exit:
	case <-w.Clock.After(grace):
		w.Proc.Kill()
		w.exitCode = <-w.exit
	}
	w.exited = true
	return w.exitCode
}

func (w *WorkerProcess) WaitStderr(grace time.Duration) string {
	select {
	case <-w.stderrEnd:
	case <-w.Clock.After(grace):
	}
	return w.Tail.String()
}

func (w *WorkerProcess) DrainLines(grace time.Duration, onFrame func(map[string]any)) int {
	timer := w.Clock.After(grace)
loop:
	for {
		select {
		case line, ok := <-w.Lines:
			if !ok {
				break loop
			}
			if v, ok := w.RecordOut(line); ok && onFrame != nil {
				if f, isObj := v.(map[string]any); isObj {
					onFrame(f)
				}
			}
		case <-timer:
			w.Proc.Kill()
			break loop
		}
	}
	return w.WaitExit(KillGrace)
}

func (w *WorkerProcess) StopAndWait(grace time.Duration) (int, string) {
	w.CloseStdin()
	w.Proc.Kill()
	code := w.WaitExit(grace)
	tail := w.WaitStderr(grace)
	return code, tail
}
