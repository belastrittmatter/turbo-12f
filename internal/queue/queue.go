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

type Run struct {
	TaskID    string
	Phase     string
	Base      string
	Candidate string
	Touches   []string
}

type Task struct {
	ID        string
	Path      string
	Touches   []string
	DependsOn []string
}

type Host interface {
	IsAncestor(commit, ref string) bool
	Prepare(home, taskPath string) (ok bool, stderr string, err error)
}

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

type claim struct {
	id      string
	touches []string
}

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

const AdmissionLease = "queue:admission"

const admissionTTL = 30 * time.Second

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
