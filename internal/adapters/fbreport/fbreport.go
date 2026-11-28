// Package fbreport reports factory attempts to FactoryBench (best effort, never blocks).
//
// An attempt is one runner invocation working on one issue-sourced run. omp does not speak
// FactoryBench's OTLP dialect, so the factory reports everything itself, through the
// `factorybench` binary (which always exits 0): the lifecycle (`attempt.started`, `pr.linked`,
// `attempt.finished`), one `usage` event per model per worker session, a `gate` event per
// check result read from the run's event log, and `human.waiting` / `human.resumed`.
// Sends run on one goroutine per Sender, so a slow or dead FactoryBench delays nothing but
// the last Wait. The runner reports only when FACTORYBENCH_URL is set (see Enabled).
package fbreport

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Exec runs one command and returns its stdout. The exit status does not matter: an error
// means the command could not run or ran past the limit. dir "" is the current directory.
type Exec interface {
	Run(argv []string, dir string, timeout time.Duration) (string, error)
}

// OSExec runs real processes with stdin on /dev/null.
type OSExec struct{}

// Run starts argv, waits up to timeout (the process is killed after it) and returns stdout.
func (OSExec) Run(argv []string, dir string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && ctx.Err() == nil {
		err = nil
	}
	return stdout.String(), err
}

// SendLimit is how long one `factorybench emit` may run.
const SendLimit = 30 * time.Second

// Sender runs `factorybench emit` for each event, in the order given, on one goroutine that
// lives only while events wait. Queueing never blocks.
type Sender struct {
	x     Exec
	mu    sync.Mutex
	queue [][]string
	done  chan struct{} // closed when the running goroutine has emptied the queue; nil when none runs
}

// NewSender sends through x.
func NewSender(x Exec) *Sender { return &Sender{x: x} }

func (s *Sender) send(argv []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue = append(s.queue, argv)
	if s.done == nil {
		s.done = make(chan struct{})
		go s.work(s.done)
	}
}

func (s *Sender) work(done chan struct{}) {
	for {
		s.mu.Lock()
		if len(s.queue) == 0 {
			s.done = nil
			s.mu.Unlock()
			close(done)
			return
		}
		argv := s.queue[0]
		s.queue = s.queue[1:]
		s.mu.Unlock()
		s.x.Run(argv, "", SendLimit)
	}
}

// Wait returns once every queued event has been sent, or after limit with the events not yet
// started dropped (an event `factorybench` could not deliver is spooled by it, not dropped).
func (s *Sender) Wait(limit time.Duration) {
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	if done == nil {
		return
	}
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		s.mu.Lock()
		s.queue = nil
		s.mu.Unlock()
	}
}

// phases is the FactoryBench phase of each role kind; a kind not listed has none.
var phases = map[string]string{"analyzer": "implement", "red": "implement", "green": "implement",
	"refactor": "implement", "engineer": "implement", "review": "review"}

// Enabled is true when FACTORYBENCH_URL is set.
func Enabled(getenv func(string) string) bool { return getenv("FACTORYBENCH_URL") != "" }

// Emit queues one event; at is its time, or the zero time for now.
func (s *Sender) Emit(kind, attempt, key string, payload map[string]any, at time.Time) {
	s.emit(kind, attempt, key, payload, at)
}

func (s *Sender) emit(kind, attempt, key string, payload map[string]any, at time.Time) {
	data, err := store.Canonical(payload)
	if err != nil {
		return
	}
	argv := []string{"factorybench", "emit", kind, "--attempt", attempt, "--key", key, "--json", string(data)}
	if !at.IsZero() {
		argv = append(argv, "--ts", at.UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	s.send(argv)
}

// ConfigVersion names the factory build for omp: `turbo-12f@<git short sha>+omp@<omp version>`, then
// each of settings (what else changes the results: the models, the profile), with `unknown` for
// what could not be read. ompCmd is the omp command line without --version.
func ConfigVersion(x Exec, ompCmd []string, root string, settings ...string) string {
	return ConfigVersionWithHarness(x, "omp", ompCmd, root, settings...)
}

// ConfigVersionWithHarness names the factory build for any worker harness (`omp`, `agy`, `claude-code`):
// `turbo-12f@<git short sha>+<harness>@<version>`, followed by settings.
func ConfigVersionWithHarness(x Exec, harness string, cmd []string, root string, settings ...string) string {
	out := func(argv ...string) string {
		stdout, err := x.Run(argv, root, 10*time.Second)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(stdout)
	}
	sha := out("git", "rev-parse", "--short", "HEAD")
	if sha == "" {
		sha = "unknown"
	}
	ver := out(append(append([]string{}, cmd...), "--version")...)
	ver = strings.TrimSpace(ver[strings.LastIndex(ver, "/")+1:])
	// claude prints `2.1.329 (Claude Code)`: the version is its first word, so the config version has no spaces.
	ver, _, _ = strings.Cut(ver, " ")
	if ver == "" {
		ver = "unknown"
	}
	return strings.Join(append([]string{fmt.Sprintf("turbo-12f@%s+%s@%s", sha, harness, ver)}, settings...), "+")
}

// sourceRe is an issue ref whose repo matches FactoryBench's `owner/name` (spec/events.schema.json);
// any other ref, a nested GitLab group included, is not a work item FactoryBench can follow.
var sourceRe = regexp.MustCompile(`^([\w.-]+/[\w.-]+)#(\d+)$`)

// Attempt is one attempt per run; Start is idempotent. Every method is safe to call from
// several goroutines.
type Attempt struct {
	// ID is the attempt id every event of this attempt carries.
	ID string

	item    map[string]any
	repo    string
	version string
	log     string
	send    *Sender

	mu       sync.Mutex
	started  bool
	since    int  // events of the log before the attempt started
	reported int  // events of the log already looked at for check results
	pauses   int  // human waits reported
	waiting  bool // a human wait is open
}

// NewAttempt is the attempt for run, whose event log is at eventsPath. A run that did not come
// from an issue (`owner/repo#N` in its source ref) has no work item, and nothing is ever
// reported for it.
func NewAttempt(run map[string]any, version, eventsPath string, send *Sender) *Attempt {
	a := &Attempt{ID: "t12-" + uuid4(), version: version, log: eventsPath, send: send}
	source, _ := run["source"].(map[string]any)
	ref, _ := source["ref"].(string)
	if item, ok := WorkItem(ref); ok {
		a.repo = item["repo"].(string)
		a.item = item
	}
	return a
}

// WorkItem is the FactoryBench work item of an issue ref `owner/repo#N`; ok is false for any other ref.
func WorkItem(ref string) (item map[string]any, ok bool) {
	m := sourceRe.FindStringSubmatch(ref)
	if m == nil {
		return nil, false
	}
	number := strings.TrimLeft(m[2], "0")
	if number == "" {
		number = "0"
	}
	return map[string]any{"repo": m[1], "issue": json.Number(number)}, true
}

func uuid4() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return uuidOf(b, 0x40)
}

// UUIDFor is a UUID derived from name alone (version 5 layout over SHA-256), so one name always gives the
// same attempt id and a resend is a duplicate.
func UUIDFor(name string) string {
	sum := sha256.Sum256([]byte(name))
	return uuidOf([16]byte(sum[:16]), 0x50)
}

func uuidOf(b [16]byte, version byte) string {
	b[6] = b[6]&0x0f | version
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Start reports `attempt.started` once, when the run has a work item. Check results are
// reported from the event log as it stands now on.
func (a *Attempt) Start() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.item == nil || a.started {
		return
	}
	a.started = true
	a.since = len(readLog(a.log))
	a.reported = a.since
	a.send.emit("attempt.started", a.ID, "started",
		map[string]any{"work_item": a.item, "factory_config_version": a.version}, time.Time{})
}

// Usage is what one model billed in one worker session; see omprpc.ModelUsage.
type Usage struct {
	Model                                           string
	Input, Output, CacheRead, CacheWrite, Reasoning int
	CostUSD                                         float64
}

// Usage reports one `usage` event per model of a worker session, keyed by the session and the
// model so a repeat is a duplicate. kind is the role's kind (it gives the phase); took is the
// session's wall time, given to the first model's event only. Cache and reasoning tokens are left
// out when zero and so is the cost: omp reporting none is not a cost of zero.
func (a *Attempt) Usage(session, kind string, took time.Duration, usage []Usage) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.started {
		return
	}
	for i, u := range usage {
		payload := map[string]any{"model": u.Model, "input": u.Input, "output": u.Output}
		for name, n := range map[string]int{"cache_read": u.CacheRead, "cache_write": u.CacheWrite, "reasoning": u.Reasoning} {
			if n > 0 {
				payload[name] = n
			}
		}
		if u.CostUSD > 0 {
			payload["reported_cost_usd"] = u.CostUSD
		}
		if phase := phases[kind]; phase != "" {
			payload["phase"] = phase
		}
		if i == 0 {
			payload["duration_ms"] = took.Milliseconds()
		}
		a.send.emit("usage", a.ID, "usage:"+session+":"+u.Model, payload, time.Time{})
	}
}

// logEvent is the part of one line of the run's event log that check results are read from.
type logEvent struct {
	Type   string         `json:"type"`
	TS     float64        `json:"ts"`
	Detail map[string]any `json:"detail"`
}

// readLog is the complete lines of a run's event log; a line still being written is left out and
// a line that is not an event reads as an empty one, so a position in the log stays a position.
func readLog(path string) []logEvent {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var events []logEvent
	for len(data) > 0 {
		row, rest, complete := bytes.Cut(data, []byte("\n"))
		if !complete {
			break
		}
		var event logEvent
		if json.Unmarshal(row, &event) != nil {
			event = logEvent{}
		}
		events = append(events, event)
		data = rest
	}
	return events
}

func (e logEvent) text(key string) string {
	s, _ := e.Detail[key].(string)
	return s
}

// checkEvents maps a t12 event type to the gate it reports and whether it passed; an empty name
// is the gate the event itself names.
var checkEvents = map[string]struct {
	name   string
	passed bool
}{
	"tdd-list": {"tdd-list", true}, "tdd-list-failed": {"tdd-list", false},
	"tdd-red": {"red", true}, "red-failed": {"red", false},
	"tdd-green": {"green", true}, "tdd-green-failed": {"green", false},
	"tdd-refactor": {"refactor", true}, "tdd-refactor-failed": {"refactor", false},
	"tdd-engineer": {"engineer", true}, "tdd-engineer-failed": {"engineer", false},
	"tdd-integrated": {"integration", true}, "tdd-integration-failed": {"integration", false},
	"tdd-integration-conflict": {"integration", false},
	"tdd-final":                {"final", true}, "tdd-lane-final": {"final", true}, "tdd-final-failed": {"final", false},
	"static-passed": {"", true}, "static-failed": {"", false},
	"verification-passed": {"verification", true}, "verification-failed": {"verification", false},
	"verifier-passed": {"verifier", true}, "verifier-failed": {"verifier", false},
	"mutation-survived": {"mutation", false},
}

// line is the first line of text, cut to 200 characters; "" for no text.
func line(text string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	if r := []rune(first); len(r) > 200 {
		first = string(r[:200])
	}
	return strings.TrimSpace(first)
}

func exitReason(e logEvent) string {
	if code, ok := e.Detail["exit_code"].(float64); ok {
		return "exit " + strconv.FormatFloat(code, 'f', -1, 64)
	}
	return "failed"
}

// result is the gate, verdict and reason an event reports; ok is false for an event that reports
// none. A reason is one line and never output of a command.
func (e logEvent) result() (name string, passed bool, reason string, ok bool) {
	if e.Type == "worker-output-rejected" && e.text("role") == "analyzer" {
		return "tdd-list", false, line(e.text("error")), true
	}
	check, known := checkEvents[e.Type]
	if !known {
		return "", false, "", false
	}
	name = check.name
	if name == "" {
		if name = e.text("static"); name == "" {
			name = e.text("step")
		}
	}
	if name == "" {
		return "", false, "", false
	}
	switch {
	case check.passed:
		return name, true, "", true
	case e.Type == "tdd-integration-conflict":
		reason = "conflict"
	case e.Type == "static-failed" || e.Type == "verification-failed":
		reason = exitReason(e)
	case e.Type == "mutation-survived":
		reason = line(e.text("mutant"))
	case e.Type == "tdd-integration-failed":
		reason = line(e.text("check") + " failed on the merge")
	default:
		reason = line(e.text("message"))
	}
	return name, false, reason, true
}

// ReportChecks reports a `gate` event for each check result logged since the last call. The key
// counts that check's results (per lane) from where the attempt started in the log, so reading
// the same result again gives the same key and a retry a new one. Each event goes out with the
// time it was logged.
func (a *Attempt) ReportChecks() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.started {
		return
	}
	events := readLog(a.log)
	counts := map[string]int{}
	for i := a.since; i < len(events); i++ {
		name, passed, reason, ok := events[i].result()
		if !ok {
			continue
		}
		id := name
		if unit := events[i].text("unit"); unit != "" {
			id += "@" + unit
		}
		counts[id]++
		if i < a.reported {
			continue
		}
		payload := map[string]any{"name": name, "passed": passed}
		if reason != "" {
			payload["reason"] = reason
		}
		var at time.Time
		if ts := events[i].TS; ts > 0 {
			at = time.UnixMicro(int64(ts * 1e6))
		}
		a.send.emit("gate", a.ID, "gate:"+id+":"+strconv.Itoa(counts[id]), payload, at)
	}
	a.reported = max(a.reported, len(events))
}

// Human reports `human.waiting` when the run's `next` turns to `human: ` (once per wait, the
// reason being the text after it) and `human.resumed` once it names a step again. A run that
// stopped is not waiting for a person any more, and does not resume.
func (a *Attempt) Human(next string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.started {
		return
	}
	if reason, waits := strings.CutPrefix(next, "human: "); waits {
		if !a.waiting {
			a.waiting = true
			a.pauses++
			a.send.emit("human.waiting", a.ID, "wait:"+strconv.Itoa(a.pauses),
				map[string]any{"reason": line(reason)}, time.Time{})
		}
	} else if a.waiting && !strings.HasPrefix(next, "stopped: ") {
		a.waiting = false
		a.send.emit("human.resumed", a.ID, "resume:"+strconv.Itoa(a.pauses), map[string]any{}, time.Time{})
	}
}

// Finish reports the first change request of the run's repo found in the events file
// (`pr.linked`), then `attempt.finished` with status and, when given, a reason. It does
// nothing for an attempt that never started.
func (a *Attempt) Finish(status, reason string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.started {
		return
	}
	text, _ := os.ReadFile(a.log)
	pr := regexp.MustCompile(`https://github\.com/` + regexp.QuoteMeta(a.repo) + `/pull/\d+`).Find(text)
	if pr != nil {
		a.send.emit("pr.linked", a.ID, "pr", map[string]any{"pr_url": string(pr)}, time.Time{})
	}
	done := map[string]any{"status": status}
	if reason != "" {
		done["reason"] = reason
	}
	a.send.emit("attempt.finished", a.ID, "finished", done, time.Time{})
}

// ContextConfigVersion is the factory_config_version of a Context creator attempt:
// `t12-cc@<12 hex of the hash of every prompt and tool schema it uses>/<model>`. `t12-cc bench-version`
// prints it, state.json keeps it, and the benchmark records it with the attempt, so a result names the
// exact prompts it came from.
func ContextConfigVersion(hash12, model string) string {
	if model == "" {
		model = "default"
	}
	return "t12-cc@" + hash12 + "/" + model
}
