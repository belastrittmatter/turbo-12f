package tdd

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/model"
)

// The check names a lane's refusals carry, and the mode a merge that slowed the unit tier sends the run into.
const (
	LaneScope   = "lane-scope"
	LaneBudget  = "lane-budget"
	TierFixMode = "tier-fix"
)

// laneFraction of the operations and cycles that are left goes to the lanes, by item count; the
// rest stays with the run for integration greens and the cycles after the merge.
const laneFractionNum, laneFractionDen = 3, 4

// laneHost is the host as a LaneHost, or an error when it cannot run lanes.
func (e Engine) laneHost() (LaneHost, error) {
	lh, ok := e.Host.(LaneHost)
	if !ok {
		return nil, fmt.Errorf("this host cannot run lanes")
	}
	return lh, nil
}

// laneDone marks a lane whose loop reached its final: it waits for integrate.
func laneDone(tdd map[string]any) {
	if model.Str(tdd["unit"]) != "" && tdd["step"] == "final" {
		tdd["status"], tdd["finished_at"] = "done", model.NowS()
	}
}

// maxLanes is how many lanes the run may split into; the default when the record names none.
func maxLanes(tdd map[string]any) int {
	if v, ok := tdd["max_lanes"]; ok {
		return model.Int(v)
	}
	return model.DefaultMaxLanes
}

// unitProblem is a rule a declared unit or the item list breaks: the check it is refused under.
type unitProblem struct{ check, message string }

// unitPath is a unit's path as stored (cleaned) and whether it names a directory; ok is false when
// it is not a plain relative path with no glob characters.
func unitPath(raw string) (path string, isDir, ok bool) {
	if !model.IsWorktreePath(raw) || strings.ContainsAny(raw, "*?[]{}") || cleanPath(raw) == "." {
		return "", false, false
	}
	return cleanPath(raw), strings.HasSuffix(raw, "/"), true
}

func cleanPath(p string) string {
	parts := strings.Split(p, "/")
	var out []string
	for _, part := range parts {
		switch part {
		case "", ".":
		case "..":
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
		default:
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return "."
	}
	return strings.Join(out, "/")
}

var globFixed = regexp.MustCompile(`[*?\[]`)

// globMayMatchIn says some test glob can match a file inside the directory.
func globMayMatchIn(directory string, testGlobs []string) bool {
	prefix := directory + "/"
	for _, glob := range testGlobs {
		fixed := glob
		if loc := globFixed.FindStringIndex(glob); loc != nil {
			fixed = glob[:loc[0]]
		}
		if strings.HasPrefix(fixed, prefix) || strings.HasPrefix(prefix, fixed) {
			return true
		}
	}
	return false
}

func (e Engine) testsProblem(tdd map[string]any, unitID, path string, isDir bool) (string, error) {
	base, testGlobs := model.Str(tdd["last_good_commit"]), TestGlobs(tdd)
	switch {
	case isDir:
		if !globMayMatchIn(path, testGlobs) {
			return fmt.Sprintf("unit %s tests directory %s/ is not where test_globs %s put tests", unitID, path, repr(model.Anys(testGlobs))), nil
		}
		blobs, err := e.Repo.BlobMap(base, func(p string) bool { return model.Under(p, []string{path}) && globs.Match(p, testGlobs) })
		if err != nil {
			return "", err
		}
		if len(blobs) > 0 {
			existing := make([]string, 0, len(blobs))
			for p := range blobs {
				existing = append(existing, p)
			}
			sort.Strings(existing)
			return fmt.Sprintf("unit %s tests directory %s/ already holds test files at the base commit (%s); red only creates test files",
				unitID, path, strings.Join(existing[:min(3, len(existing))], ", ")), nil
		}
	case !globs.Match(path, testGlobs):
		return fmt.Sprintf("unit %s tests path %s does not match test_globs %s", unitID, path, repr(model.Anys(testGlobs))), nil
	case e.Repo.ExistsAt(base, path):
		return fmt.Sprintf("unit %s tests path %s exists at the base commit; red only creates test files", unitID, path), nil
	}
	return "", nil
}

type claim struct {
	unit, key, path string
	isDir           bool
}

// unitProblems checks the declared units and the items that name them. On success it returns the
// units as stored: cleaned paths, the same shape as a lane's scope.
func (e Engine) unitProblems(tdd map[string]any, units []map[string]any, items []any) (*unitProblem, []map[string]any, error) {
	used := map[string]bool{}
	for _, row := range model.List(e.Run["lanes"]) {
		used[model.Str(model.Obj(row)["unit"])] = true
	}
	var ids []string
	for _, unit := range units {
		id := model.Str(unit["id"])
		switch {
		case !model.ValidID(id):
			return &unitProblem{"unit-id", fmt.Sprintf("unit id %s must match %s", repr(id), model.IDPattern)}, nil, nil
		case slices.Contains(ids, id):
			return &unitProblem{"unit-id", fmt.Sprintf("unit %s is declared twice", id)}, nil, nil
		case used[id]:
			return &unitProblem{"unit-id", fmt.Sprintf("unit %s was already used by an earlier list of this run; declare new unit ids", id)}, nil, nil
		}
		ids = append(ids, id)
	}
	var stored []map[string]any
	var claimed []claim
	for position, unit := range units {
		id := model.Str(unit["id"])
		entry := map[string]any{"id": id, "owns": []any{}, "tests": []any{}, "after": unit["after"], "needed": unit["needed"]}
		for _, key := range []string{"owns", "tests"} {
			var cleaned []any
			for _, raw := range model.StringList(unit[key]) {
				path, isDir, ok := unitPath(raw)
				if !ok {
					return &unitProblem{"unit-paths", fmt.Sprintf("unit %s %s entry %s must be an exact file or a directory ending in '/', "+
						"relative, with no glob characters", id, key, repr(raw))}, nil, nil
				}
				cleaned = append(cleaned, path)
				claimed = append(claimed, claim{id, key, path, isDir})
			}
			entry[key] = append([]any{}, cleaned...)
		}
		if len(model.List(entry["owns"])) == 0 || len(model.List(entry["tests"])) == 0 {
			return &unitProblem{"unit-paths", fmt.Sprintf("unit %s needs at least one owns and one tests path", id)}, nil, nil
		}
		if position > 0 && strings.TrimSpace(model.Str(unit["needed"])) == "" {
			return &unitProblem{"unit-needed", fmt.Sprintf("unit %s is not the first unit and says nothing in needed: say why it "+
				"cannot share a lane with the others", id)}, nil, nil
		}
		stored = append(stored, entry)
	}
	for i, a := range claimed {
		for _, b := range claimed[i+1:] {
			if a.unit != b.unit && model.PathsOverlap(a.path, b.path) {
				return &unitProblem{"unit-overlap", fmt.Sprintf("%s %s %s overlaps %s %s %s: no path may belong to two units; a shared "+
					"file goes to one unit and the other names it in after", a.unit, a.key, repr(a.path), b.unit, b.key, repr(b.path))}, nil, nil
			}
		}
	}
	for _, c := range claimed {
		if c.key == "owns" {
			if outside := model.OutsideTouches(e.Run, []string{c.path}); len(outside) > 0 {
				return &unitProblem{"unit-touches", fmt.Sprintf("unit %s owns %s outside the task's touches %s",
					c.unit, c.path, repr(e.Run["touches"]))}, nil, nil
			}
			continue
		}
		message, err := e.testsProblem(tdd, c.unit, c.path, c.isDir)
		if err != nil {
			return nil, nil, err
		}
		if message != "" {
			return &unitProblem{"unit-tests", message}, nil, nil
		}
	}
	counts := map[string]int{}
	for _, id := range ids {
		counts[id] = 0
	}
	for position, raw := range items {
		unit, hasUnit := model.Obj(raw)["unit"]
		if _, known := counts[model.Str(unit)]; !hasUnit || !known {
			return &unitProblem{"unit-items", fmt.Sprintf("item %d names unit %s; every item names one of the declared units %s",
				position+1, repr(unit), repr(model.Anys(ids)))}, nil, nil
		}
		counts[model.Str(unit)]++
	}
	var empty []string
	for _, id := range ids {
		if counts[id] == 0 {
			empty = append(empty, id)
		}
	}
	if len(empty) > 0 {
		return &unitProblem{"unit-items", fmt.Sprintf("units %s have no item; every unit needs at least one", repr(model.Anys(empty)))}, nil, nil
	}
	for _, unit := range units {
		var unknown []string
		for _, a := range model.StringList(unit["after"]) {
			if _, ok := counts[a]; !ok {
				unknown = append(unknown, a)
			}
		}
		if len(unknown) > 0 {
			return &unitProblem{"unit-after", fmt.Sprintf("unit %s comes after unknown units %s", model.Str(unit["id"]), repr(model.Anys(unknown)))}, nil, nil
		}
	}
	waiting := map[string]map[string]bool{}
	for _, unit := range units {
		deps := map[string]bool{}
		for _, a := range model.StringList(unit["after"]) {
			deps[a] = true
		}
		waiting[model.Str(unit["id"])] = deps
	}
	for len(waiting) > 0 {
		var ready []string
		for id, deps := range waiting {
			blocked := false
			for d := range deps {
				if _, still := waiting[d]; still {
					blocked = true
				}
			}
			if !blocked {
				ready = append(ready, id)
			}
		}
		if len(ready) == 0 {
			var left []string
			for id := range waiting {
				left = append(left, id)
			}
			sort.Strings(left)
			return &unitProblem{"unit-after", fmt.Sprintf("the after lists of %s form a cycle", repr(model.Anys(left)))}, nil, nil
		}
		for _, id := range ready {
			delete(waiting, id)
		}
	}
	return nil, stored, nil
}

// Share is what a lane of `weight` items out of `total` gets of the operations and cycles that are
// left: three quarters of the pool, split by item count (rounded down), the rest kept for the run.
func Share(weight, total, opsLeft, cyclesLeft int) map[string]any {
	num, den := laneFractionNum, laneFractionDen
	opLimit, cycleLimit := opsLeft*num*weight/(den*total), cyclesLeft*num*weight/(den*total)
	return map[string]any{"op_limit": opLimit, "cycle_limit": cycleLimit,
		"share":      map[string]any{"op_limit": opLimit, "cycle_limit": cycleLimit},
		"cost_share": math.Round(float64(num*weight)/float64(den*total)*10000) / 10000}
}

func roundMs(s float64) float64 { return math.Round(s*1000) / 1000 }

// TimeRoom is the seconds the unit tier has left under its limit on the integration branch.
func TimeRoom(run model.Run) float64 {
	return math.Max(0, roundMs(float64(TDDLimitS)-SuiteSeconds(run)))
}

// timeShare is the part of the room a lane of `weight` items out of `total` gets, in seconds.
func timeShare(room float64, weight, total int) float64 {
	return roundMs(room * float64(weight) / float64(total))
}

// timeUsed is the seconds a lane's new tests add to the unit tier: the time of a unit run on its
// commit, less what the integration branch took when the lane forked.
func timeUsed(lane map[string]any, unitRunS float64) float64 {
	return math.Max(0, roundMs(unitRunS-model.Float(model.Obj(lane["budget"])["time_base_s"])))
}

// shareProblem is why a unit-tier run of a lane's red used more of the room than the lane's
// share, "" when it did not or the lane has no time share.
func shareProblem(lane map[string]any, unitRunS float64) string {
	budget := model.Obj(lane["budget"])
	share, ok := budget["time_s"]
	if !ok {
		return ""
	}
	if used := timeUsed(lane, unitRunS); used > model.Float(share) {
		return fmt.Sprintf("lane %s's new tests add %.1fs to the unit tier, over the lane's share of %.1fs of the room under the %ds limit; "+
			"a test that needs that long does not belong in this tier",
			model.Str(lane["unit"]), used, model.Float(share), TDDLimitS)
	}
	return ""
}

// startLane forks the lane's branch and worktree from the integration tip and makes the lane active.
func (e Engine) startLane(lh LaneHost, lane map[string]any) error {
	fork := model.Str(model.Obj(e.Run["tdd"])["last_good_commit"])
	if err := lh.StartLane(lane, fork); err != nil {
		return err
	}
	lane["status"], lane["fork_commit"], lane["last_good_commit"] = "active", fork, fork
	model.Obj(lane["budget"])["time_base_s"] = SuiteSeconds(e.Run)
	return nil
}

// fanOut turns a list of units into lanes: a record, a share of the budgets and, for a unit that
// follows no other, a branch and a worktree forked from the integration tip.
func (e Engine) fanOut(l lane, stored []map[string]any, rawItems []any, directives []string) (string, error) {
	lh, err := e.laneHost()
	if err != nil {
		return "", err
	}
	tdd := l.tdd
	budgets := model.Obj(e.Run["budgets"])
	opsLeft := max(0, model.Int(budgets["op_limit"])-model.Int(budgets["ops_used"]))
	cyclesLeft := max(0, model.Int(budgets["cycle_limit"])-model.Int(tdd["cycle"]))
	room := TimeRoom(e.Run)
	total := len(rawItems)
	var lanes []map[string]any
	for _, unit := range stored {
		status := "active"
		if len(model.List(unit["after"])) > 0 {
			status = "waiting"
		}
		record := model.NewLane(lh.Home(), e.Run, unit, status)
		for _, raw := range rawItems {
			if model.Obj(raw)["unit"] == unit["id"] {
				model.NewItem(record, spec(raw))
			}
		}
		weight := len(model.List(record["items"]))
		budget := Share(weight, total, opsLeft, cyclesLeft)
		budget["time_s"] = timeShare(room, weight, total)
		budget["share"].(map[string]any)["time_s"] = budget["time_s"]
		record["budget"] = budget
		if status == "active" {
			if err := e.startLane(lh, record); err != nil {
				return "", err
			}
		}
		lanes = append(lanes, record)
	}
	rows := model.List(e.Run["lanes"])
	opShares, cycleShares := 0, 0
	for _, lane := range lanes {
		rows = append(rows, model.LaneRow(lane))
		opShares += model.Int(model.Obj(lane["budget"])["op_limit"])
		cycleShares += model.Int(model.Obj(lane["budget"])["cycle_limit"])
	}
	e.Run["lanes"] = rows
	tdd["reserve"] = map[string]any{"op_limit": opsLeft - opShares, "cycle_limit": cyclesLeft - cycleShares}
	if tdd["pool"] == nil {
		tdd["pool"] = map[string]any{"op_limit": 0, "cycle_limit": 0}
	}
	tdd["step"] = "lanes"
	accepted(tdd, "analyzer")
	if e.Run["phase"] == "ready" {
		if err := model.Transition(e.Run, "tdd"); err != nil {
			return "", err
		}
	}
	var added, started []any
	for _, lane := range lanes {
		for _, i := range model.List(lane["items"]) {
			added = append(added, model.Obj(i)["id"])
		}
		if lane["status"] == "active" {
			started = append(started, lane["unit"])
		}
	}
	if err := lh.SaveLanes("tdd-list", map[string]any{"items": added, "gaps": tdd["gaps"],
		"directives": model.Anys(directives), "mode": tdd["mode"]}, lanes...); err != nil {
		return "", err
	}
	var units []any
	for _, lane := range lanes {
		units = append(units, map[string]any{"unit": lane["unit"], "owns": lane["owns"], "tests": lane["tests"],
			"after": lane["after"], "status": lane["status"], "branch": lane["branch"], "budget": lane["budget"],
			"items": itemIDs(lane)})
	}
	if err := e.Host.Save("tdd-fanout", map[string]any{"max_lanes": tdd["max_lanes"], "fork_commit": tdd["last_good_commit"],
		"reserve": tdd["reserve"], "time_room_s": room, "units": units}); err != nil {
		return "", err
	}
	names := make([]string, len(started))
	for i, s := range started {
		names[i] = model.Str(s)
	}
	return fmt.Sprintf("test list ready: %d items in %d lanes (%s started)", len(added), len(lanes), strings.Join(names, ", ")), nil
}

func itemIDs(lane map[string]any) []any {
	var ids []any
	for _, i := range model.List(lane["items"]) {
		ids = append(ids, model.Obj(i)["id"])
	}
	return ids
}

// LaneBudgetPause pauses a lane that has spent its share of operations, naming its unit. It returns
// the pause message, or "" while the lane has some left (or no more work to do: a lane at its final
// needs only integrate).
func (e Engine) LaneBudgetPause() (string, error) {
	lane := e.Lane
	limit, ok := model.Obj(lane["budget"])["op_limit"]
	if !ok || lane["status"] != "active" || lane["step"] == "final" || model.Int(lane["ops_used"]) < model.Int(limit) {
		return "", nil
	}
	question := fmt.Sprintf("lane %s used its share of %d operations (%d spent). It continues when a merging lane returns "+
		"operations to the pool, or when a human raises the share.", model.Str(lane["unit"]), model.Int(limit), model.Int(lane["ops_used"]))
	if err := e.pause(e.lane(), question, LaneBudget, map[string]any{"dimension": "ops"}); err != nil {
		return "", err
	}
	return "paused: " + question, nil
}

// CycleLimit is a lane's cycle limit, which is its own share; without one, the run's.
func CycleLimit(run model.Run, tdd map[string]any) int {
	if share, ok := model.Obj(tdd["budget"])["cycle_limit"]; ok {
		return model.Int(share)
	}
	return model.Int(model.Obj(run["budgets"])["cycle_limit"])
}
