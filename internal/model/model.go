// Package model is the run record and its hash-chained event log.
package model

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Version is the run record's shape. The Python factory wrote 3; its runs are refused. Version 5
// added `product` and `product_paths`; a run of version 4 is refused and superseded. Version 6
// replaced the `gates` list and the gates and review phases with `static` and the QC record
// (static, verification, review in order); a run of version 5 is refused and superseded. Version 7
// added the verifier step between verification and review, the built-in `verifier` role, and the
// run's `verify_skill` and `skill_patches`; a run of version 6 is refused and superseded. Version 8
// renamed `product` and `product_paths` to `project` and `project_paths`; a run of version 7 is not
// refused: the startup migration (UpgradeRuns) moves it to 8.
const Version = 8

const lockBusyTimeout = 2 * time.Second

var taskIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// Run is the record as stored: open-ended JSON, numbers kept as written.
type Run = map[string]any

type Event = map[string]any

func RunPath(home, taskID string) string {
	return filepath.Join(home, "runs", taskID+".json")
}

func EventsPath(home, taskID string) string {
	return filepath.Join(home, "runs", taskID+".events.jsonl")
}

func LockPath(home, taskID string) string {
	return filepath.Join(home, "runs", taskID+".lock")
}

// EvidenceDir is where a task's evidence lives; a superseded run's evidence moves to the dir of its archive name.
func EvidenceDir(home, name string) string {
	return filepath.Join(home, "evidence", name)
}

func CheckID(kind, value string) error {
	if !taskIDRe.MatchString(value) {
		return fmt.Errorf("%s id must match %s: %q", kind, taskIDRe, value)
	}
	return nil
}

func TaskID(run Run) string {
	id, _ := run["task_id"].(string)
	return id
}

func LoadRun(home, taskID string) (Run, error) {
	run, err := ReadRun(home, taskID)
	if err != nil {
		return nil, err
	}
	if fmt.Sprint(run["version"]) != strconv.Itoa(Version) {
		return nil, fmt.Errorf("unsupported run version: %v; supersede the run (prepare --supersede)", run["version"])
	}
	return run, nil
}

// ReadRun loads a run record of any version, for the one command that may replace an old-version run.
func ReadRun(home, taskID string) (Run, error) {
	if err := CheckID("task", taskID); err != nil {
		return nil, err
	}
	var run Run
	if err := store.LoadJSON(RunPath(home, taskID), &run); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("no run for task %q in %s", taskID, home)
		}
		return nil, err
	}
	return run, nil
}

func SaveRun(home string, run Run) error {
	return store.SaveJSON(RunPath(home, TaskID(run)), run)
}

func GenesisPrev(taskID string) string {
	return store.SHA256([]byte("t12-genesis:" + taskID))
}

// ReadEvents fails on a missing or malformed log: a log that cannot be read cannot be trusted. A
// last line with no newline is a write cut short by a kill: it is refused until `t12 repair`.
func ReadEvents(path, taskID string) ([]Event, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no event log for task %q", taskID)
	}
	if err != nil {
		return nil, err
	}
	if tornTail(data) > 0 {
		return nil, fmt.Errorf("event log ends in a partial line (a write cut short by a kill); run `t12 repair --task-id %s` to drop it", taskID)
	}
	return parseEvents(data)
}

func parseEvents(data []byte) ([]Event, error) {
	var events []Event
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(nil, 64<<20)
	for lineno := 1; sc.Scan(); lineno++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var event Event
		if err := store.Decode(line, &event); err != nil || event == nil {
			return nil, fmt.Errorf("event log line %d is not a JSON object", lineno)
		}
		events = append(events, event)
	}
	return events, sc.Err()
}

func eventHash(event Event) (string, error) {
	content := make(Event, len(event))
	for k, v := range event {
		if k != "hash" {
			content[k] = v
		}
	}
	data, err := store.Canonical(content)
	return store.SHA256(data), err
}

func stateSHA(run Run) (string, error) {
	data, err := store.Canonical(run)
	return store.SHA256(data), err
}

// AppendEvent links one event to the previous event's hash and records the
// digest of the run record as saved. Editing, deleting or reordering an event
// breaks the chain; editing the run record after the last event breaks the digest.
func AppendEvent(home string, run Run, eventType string, detail map[string]any) (Event, error) {
	return AppendEventTo(EventsPath(home, TaskID(run)), run, eventType, detail)
}

// AppendEventTo is AppendEvent on a named log: a superseded run's archived log takes a rejection that way.
func AppendEventTo(path string, run Run, eventType string, detail map[string]any) (Event, error) {
	taskID := TaskID(run)
	prev := GenesisPrev(taskID)
	var events []Event
	if _, err := dropTornTail(path); err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err == nil {
		if events, err = ReadEvents(path, taskID); err != nil {
			return nil, err
		}
		if len(events) > 0 {
			prev, _ = events[len(events)-1]["hash"].(string)
		}
	}
	if detail == nil {
		detail = map[string]any{}
	}
	state, err := stateSHA(run)
	if err != nil {
		return nil, err
	}
	event := Event{
		"seq":       len(events) + 1,
		"ts":        float64(time.Now().UnixMicro()) / 1e6,
		"task_id":   taskID,
		"phase":     run["phase"],
		"type":      eventType,
		"detail":    detail,
		"prev":      prev,
		"state_sha": state,
	}
	if event["hash"], err = eventHash(event); err != nil {
		return nil, err
	}
	line, err := store.Canonical(event)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return nil, err
	}
	return event, f.Sync()
}

// tornTail is the length of a last line that has no newline. Every event is written with its
// newline in one write, so such a line was never a whole event.
func tornTail(data []byte) int {
	return len(data) - (bytes.LastIndexByte(data, '\n') + 1)
}

// dropTornTail removes a last line that has no newline: a write cut short by a kill. It returns
// the number of bytes removed.
func dropTornTail(path string) (int, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	torn := tornTail(data)
	if torn == 0 {
		return 0, nil
	}
	return torn, os.Truncate(path, int64(len(data)-torn))
}

// linkProblems lists what is wrong with the events themselves: seq, task_id, prev link and hash.
func linkProblems(events []Event, taskID string) []string {
	var problems []string
	prev := GenesisPrev(taskID)
	for i, event := range events {
		n := i + 1
		if fmt.Sprint(event["seq"]) != strconv.Itoa(n) {
			problems = append(problems, fmt.Sprintf("event %d: seq is %v, expected %d", n, event["seq"], n))
		}
		if event["task_id"] != taskID {
			problems = append(problems, fmt.Sprintf("event %d: task_id mismatch", n))
		}
		if event["prev"] != prev {
			problems = append(problems, fmt.Sprintf("event %d: prev link broken", n))
		}
		recorded, _ := event["hash"].(string)
		if got, err := eventHash(event); err != nil || got != recorded {
			problems = append(problems, fmt.Sprintf("event %d: hash mismatch (edited?)", n))
		}
		prev = recorded
	}
	return problems
}

// VerifyChain lists every problem with the log; none means the log is intact
// and the run record is exactly what the last event recorded.
func VerifyChain(home string, run Run) []string {
	taskID := TaskID(run)
	events, err := ReadEvents(EventsPath(home, taskID), taskID)
	if err != nil {
		return []string{err.Error() + logLost(home, taskID)}
	}
	if len(events) == 0 {
		return []string{"event log is empty"}
	}
	problems := linkProblems(events, taskID)
	if state, err := stateSHA(run); err != nil || events[len(events)-1]["state_sha"] != state {
		problems = append(problems, fmt.Sprintf("run record changed since the last event (state digest mismatch); if nobody edited it "+
			"(a kill fell between a save and its event), `t12 repair --task-id %s` records the gap", taskID))
	}
	return problems
}

// logLost is the rest of the message for a live run whose log is gone: a prepare --supersede moved
// the log and was killed before it moved the record. It is empty when that is not the cause.
func logLost(home, taskID string) string {
	if _, err := os.Stat(EventsPath(home, taskID)); !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if _, ok := interruptedArchive(home, taskID); !ok {
		return ""
	}
	return "; a prepare --supersede was interrupted after it moved the log: run prepare --supersede again to finish it"
}

// Repaired says what Repair changed: the bytes of a partial last line it dropped, and the
// `recovered` event it appended (nil when the record already matched the log).
type Repaired struct {
	TornBytes int
	Event     Event
}

// Repair is the operator's recovery from a kill, never an automatic one: a record edited by hand
// would be blessed by it. The caller holds the run lock. It drops a partial last line, and when the
// only thing wrong is that the record's digest is not the last event's state_sha (the kill fell
// between SaveRun and AppendEvent) it appends a `recovered` event naming both digests and the last
// seq, so the log shows the gap. A broken link, a seq gap, an edited event or an unreadable line is
// refused with the log untouched.
func Repair(home string, run Run) (Repaired, error) {
	taskID := TaskID(run)
	path := EventsPath(home, taskID)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Repaired{}, fmt.Errorf("no event log for task %q%s", taskID, logLost(home, taskID))
	}
	if err != nil {
		return Repaired{}, err
	}
	torn := tornTail(data)
	events, err := parseEvents(data[:len(data)-torn])
	if err != nil {
		return Repaired{}, err
	}
	if len(events) == 0 {
		return Repaired{}, errors.New("event log is empty: nothing to repair from; stop the run and prepare --supersede")
	}
	if problems := linkProblems(events, taskID); len(problems) > 0 {
		return Repaired{}, fmt.Errorf("not repaired: the event chain is broken beyond what a kill does: %s", strings.Join(problems[:min(3, len(problems))], "; "))
	}
	last := events[len(events)-1]
	state, err := stateSHA(run)
	if err != nil {
		return Repaired{}, err
	}
	if last["state_sha"] == state {
		_, err := dropTornTail(path)
		return Repaired{TornBytes: torn}, err
	}
	event, err := AppendEventTo(path, run, "recovered", map[string]any{
		"previous_state_sha": last["state_sha"], "state_sha": state, "last_seq": last["seq"], "torn_bytes": torn})
	return Repaired{TornBytes: torn, Event: event}, err
}

// WithRunLock holds the run's lock around fn, waiting up to two seconds for another command.
// A command that holds it for its whole length is a serial run's; a lane command takes it only
// around an event append and a lane-table write, and nothing runs tests under it.
func WithRunLock(home, taskID string, fn func() error) error {
	if err := CheckID("task", taskID); err != nil {
		return err
	}
	path := LockPath(home, taskID)
	if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
		return fmt.Errorf("no turbo-12f state home at %s; run `init` first", home)
	}
	return withFlock(path, fmt.Sprintf("run %q is busy: another t12 command holds %s; retry when it finishes", taskID, path), fn)
}

// withFlock runs fn under an exclusive lock on path (created when missing), waiting up to two
// seconds; busy is the error text when another process still holds it.
func withFlock(path, busy string, fn func() error) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	deadline := time.Now().Add(lockBusyTimeout)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}
		if time.Now().After(deadline) {
			return errors.New(busy)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// A child forked meanwhile holds a copy of f until it execs; closing f alone would leave it locked.
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return fn()
}
