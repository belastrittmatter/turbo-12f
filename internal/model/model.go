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

const Version = 8

const lockBusyTimeout = 2 * time.Second

var taskIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

type Run = map[string]any

type Event = map[string]any

func RunStream(name string) string { return "run:" + name }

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

func CheckRunName(name string) error {
	if task, _, ok := strings.Cut(name, ".superseded-"); ok {
		return CheckID("task", task)
	}
	return CheckID("task", name)
}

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

func AppendEvent(h record.Home, run Run, eventType string, detail map[string]any) (Event, error) {
	return AppendEventTo(h, TaskID(run), run, eventType, detail)
}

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

type Repaired struct {
	Event Event
}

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

func withLease(h record.Home, name string, ttl time.Duration, busy string, fn func() error) error {
	err := h.WithLease(name, ttl, lockBusyTimeout, func(context.Context) error { return fn() })
	if errors.Is(err, record.ErrBusy) {
		return fmt.Errorf("%s: another t12 command holds %s; retry when it finishes", busy, name)
	}
	return err
}

func WithRunLock(h record.Home, taskID string, fn func() error) error {
	if err := CheckID("task", taskID); err != nil {
		return err
	}
	return withLease(h, "run:"+taskID, 60*time.Second, fmt.Sprintf("run %q is busy", taskID), fn)
}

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

func RunExists(h record.Home, name string) (bool, error) {
	_, err := h.DB.QueryRow(ctx(), `SELECT 1 FROM runs WHERE id = $1`, name)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}
