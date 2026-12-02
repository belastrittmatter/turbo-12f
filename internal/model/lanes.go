package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const IntegrationGreen = "integration-green"

var LaneStatuses = []string{"waiting", "active", "done", "paused", "merged"}

func LaneCheckoutDir(home, taskID, unit string) string {
	return filepath.Join(home, "verify", taskID+"@"+unit)
}

func laneLease(taskID, unit string) string { return "lane:" + taskID + ":" + unit }

func integrationLease(taskID string) string { return "integration:" + taskID }

func IsLaneBusy(h record.Home, taskID, unit string) bool {
	return h.LeaseHeld(laneLease(taskID, unit))
}

func WithLaneLock(h record.Home, taskID, unit string, fn func() error) error {
	if err := CheckID("task", taskID); err != nil {
		return err
	}
	if err := CheckID("unit", unit); err != nil {
		return err
	}
	if _, err := h.DB.QueryRow(ctx(), `SELECT 1 FROM lanes WHERE owner = $1 AND unit = $2`, taskID, unit); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return fmt.Errorf("run %q has no lane %q", taskID, unit)
		}
		return err
	}
	return withLease(h, laneLease(taskID, unit), 120*time.Second, fmt.Sprintf("lane %q of run %q is busy", unit, taskID), fn)
}

func WithIntegrationLock(h record.Home, taskID string, fn func() error) error {
	if err := CheckID("task", taskID); err != nil {
		return err
	}
	if _, err := h.DB.QueryRow(ctx(), `SELECT 1 FROM lanes WHERE owner = $1 LIMIT 1`, taskID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return fmt.Errorf("run %q has no lanes", taskID)
		}
		return err
	}
	return withLease(h, integrationLease(taskID), 120*time.Second, fmt.Sprintf("run %q is integrating", taskID), fn)
}

func Clone[T any](v T) T {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var out T
	if err := store.Decode(data, &out); err != nil {
		panic(err)
	}
	return out
}

func sameValue(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func ApplyChanges(fresh, base, mine map[string]any) {
	for k, v := range mine {
		if sameValue(v, base[k]) {
			continue
		}
		f, fok := fresh[k].(map[string]any)
		b, bok := base[k].(map[string]any)
		m, mok := v.(map[string]any)
		switch {
		case fok && bok && mok:
			ApplyChanges(f, b, m)
		case sameValue(fresh[k], base[k]):
			fresh[k] = Clone(v)
		}
	}
}

func NewLane(home string, run Run, spec map[string]any, status string) map[string]any {
	tdd := Obj(run["tdd"])
	settings := map[string]any{}
	for _, key := range loopSettings {
		settings[key] = Clone(tdd[key])
	}
	lane := newLoop(settings, Str(tdd["last_good_commit"]))
	unit := Str(spec["id"])
	maps.Copy(lane, map[string]any{
		"step": "red", "unit": unit, "owns": Clone(spec["owns"]), "tests": Clone(spec["tests"]),
		"after": Clone(spec["after"]), "needed": Str(spec["needed"]), "status": status,
		"worktree": LaneWorktree(home, TaskID(run), unit), "branch": LaneBranch(TaskID(run), unit),
		"fork_commit": nil, "budget": map[string]any{}, "ops_used": 0, "acts": 0,
		"escalations": []any{}, "finished_at": nil,
	})
	return lane
}

func LaneRow(lane map[string]any) map[string]any {
	var tip any
	if lane["fork_commit"] != nil {
		tip = lane["last_good_commit"]
	}
	return map[string]any{"unit": lane["unit"], "status": lane["status"], "branch": lane["branch"],
		"fork_commit": lane["fork_commit"], "tip": tip, "merged_commit": lane["merged_commit"]}
}

func SyncLaneRow(run Run, lane map[string]any) {
	row := LaneRow(lane)
	table := List(run["lanes"])
	for i, entry := range table {
		if Obj(entry)["unit"] == lane["unit"] {
			table[i] = row
			run["lanes"] = table
			return
		}
	}
	run["lanes"] = append(table, row)
}

func LoadLane(h record.Home, taskID, unit string) (map[string]any, error) {
	row, err := h.DB.QueryRow(ctx(), `SELECT doc FROM lanes WHERE owner = $1 AND unit = $2`, taskID, unit)
	if errors.Is(err, db.ErrNotFound) {
		return nil, fmt.Errorf("run %q has no lane %q", taskID, unit)
	}
	if err != nil {
		return nil, err
	}
	return decodeDoc(row)
}

func SaveLane(h record.Home, taskID string, lane map[string]any) error {
	doc, err := store.Canonical(lane)
	if err != nil {
		return err
	}
	_, err = h.DB.ExecIdem(ctx(), `
INSERT INTO lanes (owner, unit, doc) VALUES ($1, $2, $3::jsonb)
ON CONFLICT (owner, unit) DO UPDATE SET doc = EXCLUDED.doc, rev = lanes.rev + 1, updated_at = now()`,
		taskID, Str(lane["unit"]), json.RawMessage(doc))
	return err
}

func ListLanes(h record.Home, taskID string) ([]Run, error) {
	res, err := h.DB.Query(ctx(), `SELECT doc FROM lanes WHERE owner = $1 ORDER BY (unit || '.json') COLLATE "C"`, taskID)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, decodeDoc)
}

func LaneOpsUsed(h record.Home, taskID string) int {
	lanes, _ := ListLanes(h, taskID)
	total := 0
	for _, lane := range lanes {
		if lane["status"] != "merged" {
			total += Int(lane["ops_used"])
		}
	}
	return total
}

func IntegrateHead(lanes []Run) string {
	var head Run
	for _, lane := range lanes {
		if lane["status"] != "done" || lane["step"] != "final" {
			continue
		}
		if head == nil {
			head = lane
			continue
		}
		a, b := Float(lane["finished_at"]), Float(head["finished_at"])
		if a < b || (a == b && Str(lane["unit"]) < Str(head["unit"])) {
			head = lane
		}
	}
	return Str(head["unit"])
}

func PendingMerge(run Run) map[string]any {
	tdd := Obj(run["tdd"])
	if Str(tdd["step"]) != IntegrationGreen {
		return nil
	}
	return Obj(tdd["pending_merge"])
}

func LaneNext(run Run, lane Run, lanes []Run) string {
	switch Str(lane["status"]) {
	case "waiting":
		return "waiting: after " + strings.Join(StringList(lane["after"]), ", ")
	case "paused":
		if pending := OpenEscalation(lane); pending != nil {
			return "human: answer " + profile.Repr(pending["question"])
		}
		return "human: resume"
	case "merged":
		return "merged"
	}
	step := Str(lane["step"])
	if Str(lane["status"]) == "done" || step == "final" {
		if pending := PendingMerge(run); pending != nil {
			if pending["unit"] == lane["unit"] {
				return "green: green"
			}
			return "waiting: after integration-green"
		}
		if head := IntegrateHead(lanes); head != "" && head != Str(lane["unit"]) {
			return "waiting: after " + head
		}
		return "tdd-step: integrate"
	}
	return step + ": " + step
}

func UnitsOf(run Run) []string {
	var units []string
	for _, row := range List(run["lanes"]) {
		units = append(units, Str(Obj(row)["unit"]))
	}
	slices.Sort(units)
	return slices.Compact(units)
}

var IDPattern = taskIDRe.String()

func ValidID(s string) bool { return taskIDRe.MatchString(s) }

func PathsOverlap(a, b string) bool { return pathsOverlap(a, b) }

func IsWorktreePath(p string) bool { return profile.IsRelative(p) }

func RunLease(taskID string) string { return "run:" + taskID }

func LaneLease(taskID, unit string) string { return laneLease(taskID, unit) }

func IntegrationLease(taskID string) string { return integrationLease(taskID) }
