// Package queue is t12-queue: one pass over a directory of task files that starts the tasks
// which cannot collide with the runs already going.
//
// A task with no run yet starts (through `t12 prepare`) when every task it depends on is
// local-verified and merged into its base, its touches overlap no run that is still
// unmerged, and fewer than --max runs are active. Every other task stays queued, with the
// reason printed. Running the pass again is safe: a task that already has a run is never
// prepared again. Start one orchestrator per `started` line.
//
// Host-side, like the delivery adapters: it reads run records and calls the CLI, and the
// core never imports it.
package queue

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Run is the part of a run record the queue reads. Touches is nil when the record has no
// usable list of paths: such a run claims everything.
type Run struct {
	TaskID    string
	Phase     string
	Base      string
	Candidate string
	Touches   []string
}

// Task is the part of a queued task file the queue reads. Touches is nil when the file's
// touches are not a list of strings (prepare refuses those, but the task still waits its
// turn like any other). Depends on entries that are not strings are left to prepare.
type Task struct {
	ID        string
	Path      string
	Touches   []string
	DependsOn []string
}

// Host is what the pass asks of the world: git and the CLI.
type Host interface {
	// IsAncestor says whether commit is reachable from ref in the project repo.
	IsAncestor(commit, ref string) bool
	// Prepare starts the task through `t12 prepare`. ok is false when prepare refused it;
	// stderr is then its message. err means prepare could not be started at all.
	Prepare(home, taskPath string) (ok bool, stderr string, err error)
}

// Normalize is a touches list as the core stores it; nil for anything that is not a list of strings.
func Normalize(touches any) []string {
	var list []string
	switch t := touches.(type) {
	case []string:
		list = t
	case []any:
		for _, v := range t {
			s, ok := v.(string)
			if !ok {
				return nil
			}
			list = append(list, s)
		}
	default:
		return nil
	}
	out := make([]string, len(list))
	for i, p := range list {
		out[i] = path.Clean(p)
	}
	return out
}

// Overlaps says whether two touches lists name the same path or one inside the other.
// A list that is missing (nil) overlaps everything.
func Overlaps(a, b []string) bool {
	if a == nil || b == nil {
		return true
	}
	for _, x := range a {
		for _, y := range b {
			if x == y || strings.HasPrefix(x, y+"/") || strings.HasPrefix(y, x+"/") {
				return true
			}
		}
	}
	return false
}

// claim is the touches one task holds.
type claim struct {
	id      string
	touches []string
}

// Admit is one pass over the tasks, in the order given (file-name order), over the runs that
// exist. It prints one line per task that has no run yet and returns the first error that
// stops the pass.
func Admit(h Host, home string, runs []Run, tasks []Task, maxActive int, out io.Writer) error {
	byTask := map[string]Run{}
	var order []string
	for _, run := range runs {
		if _, seen := byTask[run.TaskID]; !seen {
			order = append(order, run.TaskID)
		}
		byTask[run.TaskID] = run
	}
	merged := map[string]bool{}
	var claims []claim
	active := 0
	for _, id := range order {
		run := byTask[id]
		if run.Phase == "local-verified" && h.IsAncestor(run.Candidate, run.Base) {
			merged[id] = true
		}
		if run.Phase != "stopped" && !merged[id] {
			claims = append(claims, claim{id, run.Touches})
		}
		if run.Phase != "stopped" && run.Phase != "local-verified" {
			active++
		}
	}
	for _, task := range tasks {
		if _, started := byTask[task.ID]; started {
			continue
		}
		var unmet, clash []string
		for _, d := range task.DependsOn {
			if !merged[d] {
				unmet = append(unmet, d)
			}
		}
		for _, c := range claims {
			if Overlaps(task.Touches, c.touches) {
				clash = append(clash, c.id)
			}
		}
		switch {
		case len(unmet) > 0:
			fmt.Fprintf(out, "waiting %s: depends on %s, not merged yet\n", task.ID, strings.Join(unmet, ", "))
		case len(clash) > 0:
			fmt.Fprintf(out, "waiting %s: touches overlap %s\n", task.ID, strings.Join(clash, ", "))
		case active >= maxActive:
			fmt.Fprintf(out, "waiting %s: at capacity (%d active)\n", task.ID, active)
		default:
			ok, stderr, err := h.Prepare(home, task.Path)
			if err != nil {
				return err
			}
			if !ok {
				fmt.Fprintf(out, "failed %s: %s\n", task.ID, strings.TrimSpace(stderr))
				continue
			}
			fmt.Fprintf(out, "started %s\n", task.ID)
			claims = append(claims, claim{task.ID, task.Touches})
			active++
		}
	}
	return nil
}

// LoadRuns reads every run record in the database, in task-id order; archived (superseded)
// records are ignored.
func LoadRuns(h record.Home) ([]Run, error) {
	names, err := model.RunNames(h, false)
	if err != nil {
		return nil, err
	}
	var runs []Run
	for _, name := range names {
		rec, err := model.ReadRun(h, name)
		if err != nil {
			return nil, fmt.Errorf("run %s: %v", name, err)
		}
		id, _ := rec["task_id"].(string)
		phase, _ := rec["phase"].(string)
		if id == "" || phase == "" {
			return nil, fmt.Errorf("run %s: run record without task_id or phase", name)
		}
		run := Run{TaskID: id, Phase: phase, Touches: Normalize(rec["touches"])}
		run.Base, _ = rec["base"].(string)
		if c, ok := rec["candidate"].(map[string]any); ok {
			run.Candidate, _ = c["commit"].(string)
		}
		runs = append(runs, run)
	}
	return runs, nil
}

// LoadTasks reads every .json task file in dir, in file-name order.
func LoadTasks(dir string) ([]Task, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var tasks []Task
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		file := filepath.Join(dir, e.Name())
		var rec map[string]any
		if err := store.LoadJSON(file, &rec); err != nil {
			return nil, fmt.Errorf("%s: %v", file, err)
		}
		task := Task{ID: "None", Path: file, Touches: Normalize(rec["touches"])}
		if id, ok := rec["id"].(string); ok {
			task.ID = id
		}
		if list, ok := rec["depends_on"].([]any); ok {
			for _, d := range list {
				if s, ok := d.(string); ok {
					task.DependsOn = append(task.DependsOn, s)
				}
			}
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}

type osHost struct {
	repo string
	env  common.Env
	t12  string
}

func (h osHost) IsAncestor(commit, ref string) bool {
	_, err := h.env.Git(h.repo, "merge-base", "--is-ancestor", commit, ref)
	return err == nil
}

func (h osHost) Prepare(home, taskPath string) (bool, string, error) {
	var stderr strings.Builder
	cmd := exec.Command(h.t12, "prepare", "--home", home, "--task", taskPath)
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return true, "", nil
	case errors.As(err, &exit):
		return false, stderr.String(), nil
	}
	return false, "", fmt.Errorf("cannot run %s: %v", h.t12, err)
}

// Main is t12-queue. args are the flags after the program name.
func Main(args []string, env common.Env) int {
	set := flag.NewFlagSet("t12-queue", flag.ContinueOnError)
	homeFlag := set.String("home", "", "state home")
	queueDir := set.String("queue", "", "directory of task files")
	maxActive := set.Int("max", 0, "most runs active at once")
	if code, done := common.ParseFlags("t12-queue", set, args, env.Stderr, "home", "queue", "max"); done {
		return code
	}
	home, err := env.Home(*homeFlag)
	if err == nil {
		var dir string
		if dir, err = filepath.Abs(*queueDir); err == nil {
			err = pass(env, home, dir, *maxActive)
		}
	}
	var busy lockBusy
	switch {
	case errors.As(err, &busy):
		fmt.Fprintln(env.Stderr, "error: another t12-queue pass is running on this state home")
		return 1
	case err != nil:
		fmt.Fprintf(env.Stderr, "t12-queue: %v\n", err)
		return 1
	}
	return 0
}

type lockBusy struct{}

func (lockBusy) Error() string { return "busy" }

// AdmissionLease is the lease one admission pass holds, so two passes never admit at once.
const AdmissionLease = "queue:admission"

const admissionTTL = 30 * time.Second

// pass holds the admission lease for one admission pass; a pass that finds it held is refused at once.
func pass(env common.Env, home record.Home, queueDir string, maxActive int) error {
	err := home.WithLease(AdmissionLease, admissionTTL, 0, func(context.Context) error {
		return admit(env, home, queueDir, maxActive)
	})
	if errors.Is(err, record.ErrBusy) {
		return lockBusy{}
	}
	return err
}

func admit(env common.Env, home record.Home, queueDir string, maxActive int) error {
	config, ok, err := home.Config()
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("no turbo-12f state home at %s; run `init` first", home.Dir)
	}
	repo, _ := config["repo"].(string)
	runs, err := LoadRuns(home)
	if err != nil {
		return err
	}
	tasks, err := LoadTasks(queueDir)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	host := osHost{repo: repo, env: env, t12: filepath.Join(filepath.Dir(exe), "t12")}
	return Admit(host, home.Dir, runs, tasks, maxActive, env.Stdout)
}
