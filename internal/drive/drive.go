package drive

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Notify prints the message and hands it to the notify command.
func (d *Driver) Notify(message string) {
	fmt.Fprintln(d.Stdout, message)
	if len(d.NotifyCmd) == 0 {
		return
	}
	res, err := d.Cmd.Run(append(append([]string{}, d.NotifyCmd...), message), "", 60*time.Second)
	fmt.Fprint(d.Stdout, res.Stdout)
	fmt.Fprint(d.Stderr, res.Stderr)
	if err != nil {
		fmt.Fprintf(d.Stderr, "warning: notify failed: %v\n", err)
	}
}

// pyStr is str(v) for a value read from a run record.
func pyStr(v any) string {
	if v == nil {
		return "None"
	}
	return fmt.Sprint(v)
}

// Deliver pushes a local-verified run and opens its change request. It never merges, approves or
// closes. It reports what it did and returns an error only when the run record cannot be read.
func (d *Driver) Deliver(taskID string) error {
	run, err := d.record(taskID)
	if err != nil {
		return err
	}
	adapter := model.Str(run["delivery_adapter"])
	if run["phase"] != "local-verified" || adapter == "" {
		return nil
	}
	deliveries := model.List(run["deliveries"])
	if len(deliveries) > 0 {
		last := model.Obj(deliveries[len(deliveries)-1])
		switch last["outcome"] {
		case "confirmed":
			return nil
		case "uncertain":
			detail := ""
			if s, ok := last["detail"]; ok {
				detail = pyStr(s)
			}
			d.Notify(fmt.Sprintf("%s: delivery via %s is uncertain (%s); read it back and record it with "+
				"`t12 deliver --resolves`. The runner will not repeat it", taskID, adapter, detail))
			return nil
		}
	}
	forge, ok := Forges[adapter]
	if !ok {
		return fmt.Errorf("%s: no change-request adapter %q", taskID, adapter)
	}
	if d.Getenv(forge.TokenVar) == "" {
		fmt.Fprintf(d.Stdout, "%s: not delivered: set %s in the runner's environment\n", taskID, forge.TokenVar)
		return nil
	}
	report := filepath.Join(d.Home.Dir, "deliveries", taskID+".json")
	if err := store.MkdirPrivate(filepath.Dir(report)); err != nil {
		return err
	}
	worktree := model.Str(run["worktree"])
	steps := []struct {
		name string
		argv []string
	}{
		{"push", []string{"git", "push", "origin", model.Str(run["branch"])}},
		{adapter, []string{d.bin("t12-adapter"), adapter, forge.Verb, "--home", d.Home.Dir, "--task-id", taskID,
			"--out", report}},
		{"t12 deliver", []string{d.bin("t12"), "deliver", "--home", d.Home.Dir, "--task-id", taskID,
			"--adapter", adapter, "--report", report}},
	}
	for _, step := range steps {
		res, err := d.Cmd.Run(step.argv, worktree, 0)
		if err == nil && res.Code == 0 {
			continue
		}
		why := strings.TrimSpace(res.Stderr)
		if err != nil {
			why = err.Error()
		} else if res.Stderr == "" {
			why = strings.TrimSpace(res.Stdout)
		}
		fmt.Fprintf(d.Stdout, "%s: delivery stopped at %s: %s\n%s: retry with: cd %s && %s\n",
			taskID, step.name, why, taskID, Quote(worktree), Join(step.argv))
		return nil
	}
	after, err := d.record(taskID)
	if err != nil {
		return err
	}
	all := model.List(after["deliveries"])
	if len(all) == 0 {
		return fmt.Errorf("%s: t12 deliver recorded no delivery", taskID)
	}
	entry := model.Obj(all[len(all)-1])
	switch entry["outcome"] {
	case "confirmed":
		fmt.Fprintf(d.Stdout, "%s: delivered via %s: %s\n", taskID, adapter, pyStr(entry["ref"]))
	case "uncertain":
		return d.Deliver(taskID)
	default:
		detail := ""
		if s, ok := entry["detail"]; ok {
			detail = pyStr(s)
		}
		fmt.Fprintf(d.Stdout, "%s: %s did not confirm the delivery (%s: %s); retry with: %s && %s\n",
			taskID, adapter, pyStr(entry["outcome"]), detail, Join(steps[0].argv), Join(steps[1].argv))
	}
	return nil
}

// admit runs `t12-queue` and prints what it said; true if it started a run.
func (d *Driver) admit() (bool, error) {
	res, err := d.Cmd.Run([]string{d.bin("t12-queue"), "--home", d.Home.Dir, "--queue", d.Queue,
		"--max", fmt.Sprint(d.MaxActive)}, "", 0)
	if err != nil {
		return false, fmt.Errorf("t12-queue: %w", err)
	}
	started := false
	for _, line := range splitLines(res.Stdout + res.Stderr) {
		fmt.Fprintf(d.Stdout, "queue: %s\n", line)
		started = started || strings.HasPrefix(line, "started ")
	}
	return started, nil
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return lines
}

func taskIDs(rows []Row) []string {
	var ids []string
	seen := map[string]bool{}
	for _, r := range rows {
		if !seen[r.TaskID] {
			seen[r.TaskID] = true
			ids = append(ids, r.TaskID)
		}
	}
	return ids
}

// Drive makes pass after pass until no step moves a run, then reports what waits for a person.
func (d *Driver) Drive() error {
	d.attempts.open(d)
	sched := NewScheduler(d, d, SchedulerOptions{
		LaneCap: d.LaneCap, BackoffBase: d.BackoffBase, BackoffMax: d.BackoffMax,
		Sleep: d.Sleep, Now: d.Now, Out: d.Stdout,
	})
	defer d.attempts.finish(d.FBDrain, sched.StuckReason)
	handled := map[string]bool{}
	for moved := true; moved; {
		moved = false
		if d.Queue != "" {
			started, err := d.admit()
			if err != nil {
				return err
			}
			moved = started
		}
		rows, err := d.Rows()
		if err != nil {
			return err
		}
		d.attempts.waits(rows)
		d.runs.observeBoard(d, rows)
		for _, taskID := range taskIDs(rows) {
			ran, err := sched.RunTask(taskID)
			if err != nil {
				return err
			}
			moved = ran || moved
		}
		if rows, err = d.Rows(); err != nil {
			return err
		}
		d.runs.observeBoard(d, rows)
		for _, row := range rows {
			if row.Phase == "local-verified" && !handled[row.TaskID] {
				handled[row.TaskID] = true
				if err := d.Deliver(row.TaskID); err != nil {
					return err
				}
			}
		}
	}
	rows, err := d.Rows()
	if err != nil {
		return err
	}
	d.attempts.waits(rows)
	stuck := sched.Stuck()
	for _, row := range rows {
		if row.Phase == "local-verified" {
			run, err := d.record(row.TaskID)
			if err != nil {
				return err
			}
			if model.Str(run["delivery_adapter"]) == "" {
				fmt.Fprintf(d.Stdout, "%s: local-verified and ready to deliver by hand "+
					"(the profile sets no delivery adapter)\n", row.TaskID)
			}
		}
		reason := row.WaitingReason()
		if reason == "" {
			reason = stuck[row.Key()]
		}
		for _, step := range row.Parallel {
			if reason == "" {
				reason = stuck[Key{row.TaskID, row.Unit, step}]
			}
		}
		if reason != "" {
			d.Notify(fmt.Sprintf("waiting %s: %s", row.Label(), reason))
		}
	}
	return nil
}
