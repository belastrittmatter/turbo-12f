package docs

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const Server = "context7"

var Tools = []string{"resolve-library-id", "query-docs"}

type Call struct {
	At      float64        `json:"at"`
	Tool    string         `json:"tool"`
	Args    map[string]any `json:"args,omitempty"`
	Status  string         `json:"status"`
	Seconds float64        `json:"seconds"`
}

type Session struct {
	socket, log, dir string
	cmd              *exec.Cmd
	done             chan error
	failed           string
}

func Open(on bool, log string) *Session {
	if !on {
		return nil
	}
	s, err := start(log)
	if err != nil {
		return &Session{failed: err.Error()}
	}
	return s
}

func (s *Session) Socket() string {
	if s == nil {
		return ""
	}
	return s.socket
}

func (s *Session) Finish() []string {
	switch {
	case s == nil:
		return nil
	case s.failed != "":
		return []string{"context7 unavailable, no docs looked up: " + s.failed}
	}
	_ = s.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-s.done:
	case <-time.After(3 * time.Second):
		_ = s.cmd.Process.Kill()
		<-s.done
	}
	os.RemoveAll(s.dir)
	calls, err := Calls(s.log)
	if err != nil {
		return []string{"context7 call log unreadable: " + err.Error()}
	}
	return Lines(calls)
}

// start runs the forwarder. The socket gets a short private directory: macOS caps a unix socket's path at 104
// bytes, and state-home paths run longer.
func start(log string) (*Session, error) {
	adapter, err := adapterPath()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("/tmp", "t12d-")
	if err != nil {
		return nil, err
	}
	s := &Session{socket: filepath.Join(dir, "c7.sock"), log: log, dir: dir, done: make(chan error, 1)}
	s.cmd = exec.Command(adapter, Server, "serve", "--socket", s.socket, "--log", log)
	s.cmd.Stdout, s.cmd.Stderr = os.Stderr, os.Stderr
	if err := s.cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return nil, fmt.Errorf("start the context7 forwarder: %w", err)
	}
	go func() { s.done <- s.cmd.Wait() }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(s.socket); err == nil {
			return s, nil
		}
		select {
		case err := <-s.done:
			os.RemoveAll(dir)
			return nil, fmt.Errorf("the context7 forwarder exited before it listened: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			_ = s.cmd.Process.Kill()
			<-s.done
			os.RemoveAll(dir)
			return nil, errors.New("the context7 forwarder did not listen within 5 s")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func adapterPath() (string, error) {
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "t12-adapter")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	p, err := exec.LookPath("t12-adapter")
	if err != nil {
		return "", errors.New("docs: t12-adapter is neither next to t12 nor on PATH")
	}
	return p, nil
}

func Calls(log string) ([]Call, error) {
	f, err := os.Open(log)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Call
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		var c Call
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			return nil, fmt.Errorf("docs: call log %s: %w", log, err)
		}
		out = append(out, c)
	}
	return out, sc.Err()
}

func Lines(calls []Call) []string {
	var out []string
	for _, c := range calls {
		var what string
		switch c.Tool {
		case "query-docs":
			what = fmt.Sprintf("%v: %v", c.Args["libraryId"], c.Args["query"])
		case "resolve-library-id":
			what = fmt.Sprintf("find %v", c.Args["libraryName"])
		default:
			what = c.Tool
		}
		out = append(out, fmt.Sprintf("context7 %s (%s)", strings.TrimSpace(what), c.Status))
	}
	return out
}

func Log(scratch, session string) string { return filepath.Join(scratch, session+"-context7.jsonl") }
