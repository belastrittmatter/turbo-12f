// Package model is the run record and its hash-chained event log. Both live in Postgres: the record is a row of
// `runs`, the log a stream of `events`, the locks are leases. record.Home carries the database; Home.Dir is only the
// scratch root for worktrees and checkouts.
package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Version is the run record's shape. The Python factory wrote 3; its runs are refused. Version 5
// added `product` and `product_paths`; a run of version 4 is refused and superseded. Version 6
// replaced the `gates` list and the gates and review phases with `static` and the QC record
// (static, verification, review in order); a run of version 5 is refused and superseded. Version 7
// added the verifier step between verification and review, the built-in `verifier` role, and the
// run's `verify_skill` and `skill_patches`; a run of version 6 is refused and superseded. Version 8
// renamed `product` and `product_paths` to `project` and `project_paths`; a run of version 7 is not
// refused: UpgradeRuns (run by the importer) moves it to 8.
const Version = 8

const lockBusyTimeout = 2 * time.Second

var taskIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// Run is the record as stored: open-ended JSON, numbers kept as written.
type Run = map[string]any

type Event = map[string]any

// RunStream is the event stream of a run (or of an archived run, by its archive name).
func RunStream(name string) string { return "run:" + name }

// RunScope is the scope of a run's evidence files (or of an archived run's, by its archive name).
func RunScope(name string) string { return "run:" + name }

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

func ctx() context.Context { return context.Background() }

func LoadRun(h record.Home, taskID string) (Run, error) {
	run, err := ReadRun(h, taskID)
	if err != nil {
		return nil, err
	}
	if fmt.Sprint(run["version"]) != strconv.Itoa(Version) {
		return nil, fmt.Errorf("unsupported run version: %v; supersede the run (prepare --supersede)", run["version"])
	}
	return run, nil
}

// ReadRun loads a run record of any version, for the one command that may replace an old-version run.
func ReadRun(h record.Home, name string) (Run, error) {
	if err := CheckRunName(name); err != nil {
		return nil, err
	}
	row, err := h.DB.QueryRow(ctx(), `SELECT doc FROM runs WHERE id = $1`, name)
	if errors.Is(err, db.ErrNotFound) {
		return nil, fmt.Errorf("no run for task %q in %s", name, h.Dir)
	}
	if err != nil {
		return nil, err
	}
	return decodeDoc(row)
}

func decodeDoc(row db.Row) (map[string]any, error) {
	var raw json.RawMessage
	if err := row.Scan(&raw); err != nil {
		return nil, err
	}
	return decodeRaw(raw)
}

func decodeRaw(raw []byte) (map[string]any, error) {
	var doc map[string]any
	if err := store.Decode(raw, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// CheckRunName accepts a task id and the archive name of a superseded run (<task>.superseded-<unix>).
func CheckRunName(name string) error {
	if task, _, ok := strings.Cut(name, ".superseded-"); ok {
		return CheckID("task", task)
	}
	return CheckID("task", name)
}

// SaveRun stores the run record. Callers hold the run's lease, so this is a plain upsert; the revision grows
// with every save.
func SaveRun(h record.Home, run Run) error {
	return saveRunAs(h, TaskID(run), run)
}

func saveRunAs(h record.Home, name string, run Run) error {
	doc, err := store.Canonical(run)
	if err != nil {
		return err
	}
	phase, _ := run["phase"].(string)
	project, _ := run["project"].(string)
	_, err = h.DB.ExecIdem(ctx(), `
INSERT INTO runs (id, version, phase, project, doc) VALUES ($1, $2, $3, $4, $5::jsonb)
ON CONFLICT (id) DO UPDATE SET version = EXCLUDED.version, phase = EXCLUDED.phase, project = EXCLUDED.project,
  doc = EXCLUDED.doc, rev = runs.rev + 1, updated_at = now()`, name, Int(run["version"]), phase, project, json.RawMessage(doc))
	return err
}

func GenesisPrev(taskID string) string {
	return store.SHA256([]byte("t12-genesis:" + taskID))
}

// ReadEvents fails on a missing log: a log that cannot be read cannot be trusted. name is the task id, or the
// archive name of a superseded run.
func ReadEvents(h record.Home, name string) ([]Event, error) {
	events, _, err := readRows(h, name)
	return events, err
}

func readRows(h record.Home, name string) ([]Event, []db.EventRow, error) {
	rows, err := h.DB.ReadEvents(ctx(), RunStream(name), 0, 0)
	if err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 {
		return nil, nil, fmt.Errorf("no event log for task %q", name)
	}
	events := make([]Event, 0, len(rows))
	for _, r := range rows {
		var event Event
		if err := store.Decode(r.Line, &event); err != nil || event == nil {
			return nil, nil, fmt.Errorf("event %d of %s is not a JSON object", r.Seq, name)
		}
		events = append(events, event)
	}
	return events, rows, nil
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

// stateSHA is the digest of the run record. The record is read back from Postgres as jsonb, which writes a number
// in plain decimal and orders keys itself, so the digest is taken over the record's JSON form with its numbers
// in plain decimal: the in-memory record and the stored one then agree.
func stateSHA(run Run) (string, error) {
	raw, err := store.Canonical(run)
	if err != nil {
		return "", err
	}
	var generic any
	if err := store.Decode(raw, &generic); err != nil {
		return "", err
	}
	data, err := store.Canonical(plainNumbers(generic))
	return store.SHA256(data), err
}

func plainNumbers(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, e := range t {
			t[k] = plainNumbers(e)
		}
	case []any:
		for i, e := range t {
			t[i] = plainNumbers(e)
		}
	case json.Number:
		if strings.ContainsAny(string(t), "eE") {
			if f, err := t.Float64(); err == nil {
				return json.Number(strconv.FormatFloat(f, 'f', -1, 64))
			}
		}
	}
	return v
}

// AppendEvent links one event to the previous event's hash and records the
// digest of the run record as saved. Editing, deleting or reordering an event
// breaks the chain; editing the run record after the last event breaks the digest.
func AppendEvent(h record.Home, run Run, eventType string, detail map[string]any) (Event, error) {
	return AppendEventTo(h, TaskID(run), run, eventType, detail)
}

// AppendEventTo is AppendEvent on a named log: a superseded run's archived log takes a rejection that way.
func AppendEventTo(h record.Home, name string, run Run, eventType string, detail map[string]any) (Event, error) {
	taskID := TaskID(run)
	if detail == nil {
		detail = map[string]any{}
	}
	state, err := stateSHA(run)
	if err != nil {
		return nil, err
	}
	var event Event
	_, err = h.DB.AppendChained(ctx(), RunStream(name), GenesisPrev(taskID), func(seq int64, prev string) (db.EventRow, error) {
		event = Event{
			"seq":       int(seq),
			"ts":        float64(time.Now().UnixMicro()) / 1e6,
			"task_id":   taskID,
			"phase":     run["phase"],
			"type":      eventType,
			"detail":    detail,
			"prev":      prev,
			"state_sha": state,
		}
		hash, err := eventHash(event)
		if err != nil {
			return db.EventRow{}, err
		}
		event["hash"] = hash
		line, err := store.Canonical(event)
		return db.EventRow{Hash: hash, Line: line}, err
	})
	if err != nil {
		return nil, err
	}
	return event, nil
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
func VerifyChain(h record.Home, run Run) []string {
	taskID := TaskID(run)
	events, rows, err := readRows(h, taskID)
	if err != nil {
		return []string{err.Error()}
	}
	problems := linkProblems(events, taskID)
	for i, row := range rows {
		if recorded, _ := events[i]["hash"].(string); row.Hash != recorded {
			problems = append(problems, fmt.Sprintf("event %d: the stored line and its hash column disagree", i+1))
		}
	}
	if state, err := stateSHA(run); err != nil || events[len(events)-1]["state_sha"] != state {
		problems = append(problems, fmt.Sprintf("run record changed since the last event (state digest mismatch); if nobody edited it "+
			"(a kill fell between a save and its event), `t12 repair --task-id %s` records the gap", taskID))
	}
	return problems
}

// Repaired says what Repair changed: the `recovered` event it appended (nil when the record already matched the
// log).
type Repaired struct {
	Event Event
}

// Repair is the operator's recovery from a kill, never an automatic one: a record edited by hand
// would be blessed by it. The caller holds the run lock. When the only thing wrong is that the record's digest
// is not the last event's state_sha (the kill fell between SaveRun and AppendEvent) it appends a `recovered`
// event naming both digests and the last seq, so the log shows the gap. A broken link, a seq gap, an edited event
// or an unreadable line is refused with the log untouched.
func Repair(h record.Home, run Run) (Repaired, error) {
	taskID := TaskID(run)
	events, _, err := readRows(h, taskID)
	if err != nil {
		return Repaired{}, err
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
		return Repaired{}, nil
	}
	event, err := AppendEventTo(h, taskID, run, "recovered", map[string]any{
		"previous_state_sha": last["state_sha"], "state_sha": state, "last_seq": last["seq"]})
	return Repaired{Event: event}, err
}

// withLease holds the lease around fn, waiting up to two seconds for another command, and reports busy as
// the command's refusal. A command that holds a run lease for its whole length is a serial run's; a lane
// command takes it only around an event append and a lane-table write, and nothing runs tests under it.
func withLease(h record.Home, name string, ttl time.Duration, busy string, fn func() error) error {
	err := h.WithLease(name, ttl, lockBusyTimeout, func(context.Context) error { return fn() })
	if errors.Is(err, record.ErrBusy) {
		return fmt.Errorf("%s: another t12 command holds %s; retry when it finishes", busy, name)
	}
	return err
}

// WithRunLock holds the run's lease around fn, waiting up to two seconds for another command.
func WithRunLock(h record.Home, taskID string, fn func() error) error {
	if err := CheckID("task", taskID); err != nil {
		return err
	}
	return withLease(h, "run:"+taskID, 60*time.Second, fmt.Sprintf("run %q is busy", taskID), fn)
}

// RunNames lists the names of the run records, sorted: task ids, and with archived the archive names
// (<task>.superseded-<unix>) of superseded runs too.
func RunNames(h record.Home, archived bool) ([]string, error) {
	q := `SELECT id FROM runs`
	if !archived {
		q += ` WHERE position('.superseded-' in id) = 0`
	}
	res, err := h.DB.Query(ctx(), q+` ORDER BY id COLLATE "C"`)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, func(r db.Row) (string, error) {
		var id string
		return id, r.Scan(&id)
	})
}

// LogNames lists the names of the run event logs, sorted: task ids and archive names.
func LogNames(h record.Home) ([]string, error) {
	streams, err := h.DB.EventStreams(ctx(), RunStream(""))
	if err != nil {
		return nil, err
	}
	names := make([]string, len(streams))
	for i, s := range streams {
		names[i] = strings.TrimPrefix(s, RunStream(""))
	}
	return names, nil
}

// RunExists says a run record of that name is stored.
func RunExists(h record.Home, name string) (bool, error) {
	_, err := h.DB.QueryRow(ctx(), `SELECT 1 FROM runs WHERE id = $1`, name)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
