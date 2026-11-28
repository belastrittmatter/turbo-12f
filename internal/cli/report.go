package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/limits"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/retro"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// requireHome refuses a directory that `init` has not made a state home.
func requireHome(home string) error {
	var config map[string]any
	if err := store.LoadJSON(filepath.Join(home, "config.json"), &config); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("no turbo-12f state home at %s; run `init` first", home)
		}
		return err
	}
	return nil
}

// sortedJSON is the indented JSON of a value with every object's keys sorted, whatever its Go types.
func sortedJSON(v any) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	var generic any
	if err := store.Decode(data, &generic); err != nil {
		return "", err
	}
	out, err := json.MarshalIndent(generic, "", "  ")
	return string(out), err
}

func homeFlag(set *flag.FlagSet, args []string) (string, error) {
	h := set.String("home", "", "state home")
	if err := parse(set, args, "home"); err != nil {
		return "", err
	}
	return absHome(*h)
}

func runLimitsReport(e env, home string, asJSON bool) error {
	data := limits.Collect(home)
	rec := limits.Recommend(data.Completed)
	if !asJSON {
		fmt.Fprint(e.stdout, limits.ReportText(home, data, rec))
		return nil
	}
	out, err := sortedJSON(map[string]any{"home": home, "report": data, "recommendation": rec, "lanes": limits.RecommendLanes(data.Integration)})
	if err != nil {
		return err
	}
	fmt.Fprintln(e.stdout, out)
	return nil
}

func cmdCalibrate(e env, set *flag.FlagSet, args []string) error {
	apply := set.Bool("apply", false, "write the recommended defaults to limits.json")
	home, err := homeFlag(set, args)
	if err != nil {
		return err
	}
	data := limits.Collect(home)
	rec := limits.Recommend(data.Completed)
	if rec == nil {
		fmt.Fprintf(e.stdout, "not enough data: %d completed runs, need at least %d\n", len(data.Completed), limits.MinSample)
		return errFailed
	}
	fmt.Fprint(e.stdout, limits.ReportText(home, data, rec))
	if !*apply {
		fmt.Fprintln(e.stdout, "dry run: re-run with --apply to write limits.json")
		return nil
	}
	lanes := limits.RecommendLanes(data.Integration)
	if err := withHomeActivity(home, func() error {
		_, err := limits.Save(home, rec, lanes)
		return err
	}); err != nil {
		return err
	}
	line := fmt.Sprintf("wrote %s: time_limit_s=%d op_limit=%d repair_cap=%d", limits.Path(home),
		rec.Recommended["time_limit_s"], rec.Recommended["op_limit"], rec.Recommended["repair_cap"])
	if lanes != nil {
		line += fmt.Sprintf(" max_lanes=%d", lanes.MaxLanes)
	}
	fmt.Fprintln(e.stdout, line)
	return nil
}

func cmdRetro(e env, set *flag.FlagSet, args []string) error {
	asJSON := set.Bool("json", false, "print the retro as JSON")
	minCount := set.Int("min", retro.MinCount, "how often a lesson must recur to be proposed")
	home, err := homeFlag(set, args)
	if err != nil {
		return err
	}
	if err := requireHome(home); err != nil {
		return err
	}
	data := retro.Collect(home)
	found := retro.Proposals(data, *minCount)
	if !*asJSON {
		fmt.Fprint(e.stdout, retro.ReportText(home, data, found))
		return nil
	}
	if found == nil {
		found = []retro.Proposal{}
	}
	out, err := sortedJSON(struct {
		retro.Data
		Home      string           `json:"home"`
		Proposals []retro.Proposal `json:"proposals"`
	}{data, home, found})
	if err != nil {
		return err
	}
	fmt.Fprintln(e.stdout, out)
	return nil
}

// boardRow is one line of the board: a run, or one of its lanes.
func boardRow(run model.Run) map[string]any {
	tdd := model.Obj(run["tdd"])
	return map[string]any{
		"task_id": run["task_id"], "phase": run["phase"], "candidate": nilIfEmpty(model.Str(model.Obj(run["candidate"])["commit"])),
		"qc_step": qcStep(run), "tdd_step": tdd["step"], "cycle": tdd["cycle"], "unit": nil, "waiting": nil, "max_lanes": tdd["max_lanes"],
	}
}

// qcStep is the QC step a run in phase qc is at, nil in any other phase.
func qcStep(run model.Run) any {
	if run["phase"] != "qc" {
		return nil
	}
	return nilIfEmpty(model.QCStepOf(run))
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// budgetLeft sets the time, ops and repairs a run has left; a finished run has none, which the board shows as null.
func budgetLeft(row map[string]any, run model.Run, done bool, opsSpentByLanes int) {
	b := model.Obj(run["budgets"])
	row["time_left_s"], row["ops_left"], row["repairs_left"] = nil, nil, nil
	if !done {
		row["time_left_s"] = int(model.TimeLeftS(run))
		row["ops_left"] = model.Int(b["op_limit"]) - model.Int(b["ops_used"]) - opsSpentByLanes
		row["repairs_left"] = model.Int(b["repair_cap"]) - model.Int(b["repairs_used"])
	}
}

func laneRows(home string, run model.Run, done bool) ([]map[string]any, error) {
	taskID := model.TaskID(run)
	lanes, err := model.ListLanes(home, taskID)
	if err != nil {
		return nil, err
	}
	pending := model.PendingMerge(run)
	var rows []map[string]any
	for _, lane := range lanes {
		if lane["status"] == "merged" || (pending != nil && pending["unit"] == lane["unit"]) {
			continue
		}
		next := model.LaneNext(run, lane, lanes)
		row := map[string]any{
			"task_id": taskID, "unit": lane["unit"], "phase": run["phase"], "candidate": nil,
			"qc_step": nil, "tdd_step": lane["step"], "cycle": lane["cycle"], "static_passed": 0,
			"busy": model.IsLaneBusy(home, taskID, model.Str(lane["unit"])), "next": next, "waiting": nil, "max_lanes": nil,
		}
		if after, ok := strings.CutPrefix(next, "waiting: "); ok {
			row["waiting"] = after
		}
		budgetLeft(row, run, done, model.LaneOpsUsed(home, taskID))
		rows = append(rows, row)
	}
	return rows, nil
}

func cmdBoard(e env, set *flag.FlagSet, args []string) error {
	asJSON := set.Bool("json", false, "print the board as JSON")
	home, err := homeFlag(set, args)
	if err != nil {
		return err
	}
	if err := requireHome(home); err != nil {
		return err
	}
	names, err := os.ReadDir(filepath.Join(home, "runs"))
	if err != nil {
		return err
	}
	rows := []map[string]any{}
	for _, entry := range names {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") || strings.Contains(name, ".superseded-") {
			continue
		}
		run, err := model.LoadRun(home, strings.TrimSuffix(name, ".json"))
		if err != nil {
			return err
		}
		taskID := model.TaskID(run)
		phase := model.Str(run["phase"])
		done := phase == "local-verified" || phase == "stopped"
		row := boardRow(run)
		passed := 0
		for _, s := range model.List(model.Obj(run["qc"])["static"]) {
			if model.Obj(s)["status"] == "passed" {
				passed++
			}
		}
		row["static_passed"], row["busy"], row["next"] = passed, model.IsBusy(home, taskID), model.NextStep(run)
		if pending := model.PendingReviews(run); len(pending) > 0 {
			row["parallel"] = pending
		}
		budgetLeft(row, run, done, model.LaneOpsUsed(home, taskID))
		rows = append(rows, row)
		if phase == "tdd" {
			lanes, err := laneRows(home, run, done)
			if err != nil {
				return err
			}
			rows = append(rows, lanes...)
		}
	}
	if *asJSON {
		out, err := sortedJSON(rows)
		if err != nil {
			return err
		}
		fmt.Fprintln(e.stdout, out)
		return nil
	}
	boardTable(e, rows)
	return nil
}

// boardTable prints the rows as aligned columns, the free-text NEXT column last.
func boardTable(e env, rows []map[string]any) {
	header := []string{"TASK", "PHASE", "CANDIDATE", "TIME", "OPS", "REPAIRS", "NEXT"}
	table := [][]string{header}
	dash := func(v any, unit string) string {
		if v == nil {
			return "-"
		}
		return fmt.Sprint(v) + unit
	}
	for _, r := range rows {
		task := model.Str(r["task_id"])
		if unit := model.Str(r["unit"]); unit != "" {
			task += "@" + unit
		}
		phase := model.Str(r["phase"])
		if step := model.Str(r["qc_step"]); step != "" {
			phase += ":" + step
		}
		if r["busy"] == true {
			phase += " (busy)"
		}
		candidate := model.Str(r["candidate"])
		if candidate == "" {
			candidate = "-"
		}
		table = append(table, []string{task, phase, candidate[:min(12, len(candidate))], dash(r["time_left_s"], "s"),
			dash(r["ops_left"], ""), dash(r["repairs_left"], ""), model.Str(r["next"])})
	}
	widths := make([]int, len(header)-1)
	for _, row := range table {
		for i := range widths {
			widths[i] = max(widths[i], len(row[i]))
		}
	}
	for _, row := range table {
		var line strings.Builder
		for i, w := range widths {
			fmt.Fprintf(&line, "%-*s  ", w, row[i])
		}
		fmt.Fprintln(e.stdout, line.String()+row[len(row)-1])
	}
}
