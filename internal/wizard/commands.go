package wizard

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func stateDir(ws Workspace) string { return filepath.Join(ws.WorkDir, "state") }

// intakeLine is a line of `t12-adapter github-issues intake`: wrote|skipped|unchanged|has-run
// <task id>: reason. The issue number is the digits that end the task id.
var intakeLine = regexp.MustCompile(`^(wrote|skipped|unchanged|has-run) \S*?(\d+)(?::\s*(.*))?$`)

// take labels each issue, runs intake once, and says what happened to each issue.
func (w *wizard) take(ws Workspace, issues []int) error {
	if ok, err := w.loggedIn(); err != nil {
		return err
	} else if !ok {
		return fail("no forge login found; run `gh auth login` and retry")
	}
	repo := slug(ws.ProjectRepo)
	var labelled []string
	for _, n := range issues {
		r, err := w.exec("", nil, "gh", "issue", "edit", strconv.Itoa(n), "-R", repo, "--add-label", Label)
		if err != nil {
			return err
		}
		if r.Code != 0 {
			done := ""
			if len(labelled) > 0 {
				done = "; labelled but not run through intake: " + strings.Join(labelled, ", ")
			}
			return fail("could not label issue %d: %s%s", n, strings.TrimSpace(r.Out()), done)
		}
		labelled = append(labelled, strconv.Itoa(n))
	}
	token, err := w.ghToken()
	if err != nil {
		return err
	}
	state := stateDir(ws)
	r, err := w.exec("", map[string]string{"GITHUB_TOKEN": token}, w.tool("t12-adapter"), "github-issues", "intake",
		"--repo", repo, "--label", Label, "--out-dir", filepath.Join(state, "queue"), "--home", state)
	if err != nil {
		return err
	}
	type result struct{ verb, rest string }
	results := map[int]result{}
	for _, line := range strings.Split(r.Stdout, "\n") {
		if m := intakeLine.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			if n, err := strconv.Atoi(m[2]); err == nil {
				results[n] = result{m[1], m[3]}
			}
		}
	}
	for _, n := range issues {
		switch res, ok := results[n]; {
		case ok && (res.verb == "wrote" || res.verb == "unchanged"):
			w.printf("issue %d: queued", n)
		case ok:
			w.printf("issue %d: skipped: %s", n, res.rest)
		default:
			said := strings.TrimSpace(r.Out())
			if said == "" {
				said = "nothing"
			}
			w.printf("issue %d: not queued; intake said: %s", n, said)
		}
	}
	if r.Code != 0 {
		return exit{1, ""}
	}
	return nil
}

type boardRow struct {
	TaskID string `json:"task_id"`
	Phase  string `json:"phase"`
	Next   string `json:"next"`
	Busy   bool   `json:"busy"`
}

// board is the rows of `t12 board`. A board that cannot be read gives no rows and a problem
// to show; err means t12 could not be started at all.
func (w *wizard) board(ws Workspace) (rows []boardRow, problem string, err error) {
	r, err := w.exec("", nil, w.tool("t12"), "board", "--home", stateDir(ws), "--json")
	if err != nil {
		return nil, "", err
	}
	if r.Code != 0 {
		return nil, strings.TrimSpace(r.Out()), nil
	}
	if err := json.Unmarshal([]byte(r.Stdout), &rows); err != nil {
		return nil, err.Error(), nil
	}
	return rows, "", nil
}

// sentence says, in one line, what a run needs from the person.
func sentence(row boardRow) string {
	task, next := row.TaskID, row.Next
	_, after, _ := strings.Cut(next, ":")
	after = strings.TrimSpace(after)
	switch {
	case next == "human: merge":
		return task + ": finished and verified; deliver it."
	case strings.HasPrefix(next, "human: answer"):
		return fmt.Sprintf("%s: waiting for you; answer %s.", task, strings.TrimSpace(strings.TrimPrefix(next, "human: answer")))
	case strings.HasPrefix(next, "stopped"):
		if after == "" {
			after = row.Phase
		}
		return fmt.Sprintf("%s: stopped (%s); report it.", task, after)
	case strings.HasPrefix(next, "human"):
		return fmt.Sprintf("%s: waiting for you; %s.", task, after)
	}
	return fmt.Sprintf("%s: still in progress (%s); rerun the factory to keep it moving.", task, row.Phase)
}

func (w *wizard) status(ws Workspace) error {
	rows, problem, err := w.board(ws)
	if err != nil {
		return err
	}
	if problem != "" {
		return fail("could not read the board: %s", problem)
	}
	if len(rows) == 0 {
		w.printf("No runs yet; start one with `t12-wizard take <issue number>`.")
	}
	for _, row := range rows {
		w.printf("%s", sentence(row))
	}
	return nil
}

// run starts the runner over the queue and, every progress interval, says which steps are
// still going and for how long. The runner's own stdout passes through; its stderr is
// kept and shown when it fails.
func (w *wizard) run(ws Workspace) error {
	state := stateDir(ws)
	queue := filepath.Join(state, "queue")
	entries, _ := os.ReadDir(queue)
	queued := false
	for _, e := range entries {
		queued = queued || strings.HasSuffix(e.Name(), ".json")
	}
	if !queued {
		rows, _, err := w.board(ws)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			w.printf("Nothing to run: the queue is empty and no runs are active; add work with `t12-wizard take <issue number>`.")
			return nil
		}
	}
	interval := 60.0
	if v := w.Getenv("T12_WIZARD_PROGRESS_SECS"); v != "" {
		var err error
		if interval, err = strconv.ParseFloat(v, 64); err != nil || interval <= 0 {
			return fail("T12_WIZARD_PROGRESS_SECS must be a number of seconds above 0, not %q", v)
		}
	}
	tick := time.Duration(interval * float64(time.Second))
	argv := []string{w.tool("t12-runner"), "--home", state, "--queue", queue}
	for _, o := range []struct{ value, flag string }{{ws.OmpCmd, "--omp-cmd"}, {ws.OmpProfile, "--omp-profile"}, {ws.OmpModel, "--omp-model"}} {
		if o.value != "" {
			argv = append(argv, o.flag, o.value)
		}
	}
	var stderr strings.Builder
	proc, err := w.Exec.Start(Cmd{Argv: argv, Dir: w.Dir, Stdout: w.Stdout, Stderr: &stderr})
	if err != nil {
		return fail("could not run %s: %v", argv[0], err)
	}
	type step struct{ task, next string }
	started := map[step]time.Time{}
	for !proc.Wait(tick) {
		now := w.Now()
		rows, _, _ := w.board(ws)
		for _, row := range rows {
			if !row.Busy {
				continue
			}
			key := step{row.TaskID, row.Next}
			if _, seen := started[key]; !seen {
				started[key] = now.Add(-tick)
			}
			what := row.Next
			if what == "" {
				what = row.Phase
			}
			w.printf("%s: %s, running for %ds", row.TaskID, what, int(now.Sub(started[key])/time.Second))
		}
	}
	if code := proc.ExitCode(); code != 0 {
		return fail("the runner failed (exit %d):\n%s\nretry: t12-wizard run", code, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// loadRun reads the run record of an issue.
func loadRun(ws Workspace, n int) (map[string]any, error) {
	path := filepath.Join(stateDir(ws), "runs", fmt.Sprintf("gh-%d.json", n))
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fail("no run for issue %d; start one with `t12-wizard take %d`", n, n)
	}
	var run map[string]any
	if err := json.Unmarshal(data, &run); err != nil || run == nil {
		return nil, fail("the run record %s is not a JSON object", path)
	}
	return run, nil
}

func text(v any) string {
	s, _ := v.(string)
	return s
}

// answer shows the open question of a run and records the answer through `t12 resume`.
// It never answers by itself: without an answer from the person nothing is recorded.
func (w *wizard) answer(ws Workspace, n int, given optString) error {
	run, err := loadRun(ws, n)
	if err != nil {
		return err
	}
	var asked map[string]any
	if list, _ := run["escalations"].([]any); len(list) > 0 {
		asked, _ = list[len(list)-1].(map[string]any)
	}
	if question := asked["question"]; question == nil || question == "" || asked["answer"] != nil {
		return fail("gh-%d has no open question (phase: %s)", n, text(run["phase"]))
	}
	w.printf("%v", asked["question"])
	answer := given.value
	if !given.set {
		answer, _ = w.input("Your answer: ")
	}
	if answer == "" {
		return fail("no answer given; nothing recorded. Type one, or pass --answer TEXT")
	}
	r, err := w.exec("", nil, w.tool("t12"), "resume", "--home", stateDir(ws), "--task-id", fmt.Sprintf("gh-%d", n), "--answer", answer)
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return fail("could not record the answer: %s", strings.TrimSpace(r.Out()))
	}
	w.printf("answer recorded for gh-%d; rerun the factory with `t12-wizard run`", n)
	return nil
}

// deliver pushes the branch, opens the change request through the delivery adapter and
// records the adapter's report. It stops at the first failing step and names the retry.
// It never merges.
func (w *wizard) deliver(ws Workspace, n int) error {
	state, task := stateDir(ws), fmt.Sprintf("gh-%d", n)
	run, err := loadRun(ws, n)
	if err != nil {
		return err
	}
	if phase := text(run["phase"]); phase != "local-verified" {
		return fail("%s is in phase '%s', not local-verified; nothing was pushed", task, phase)
	}
	worktree, adapter := text(run["worktree"]), text(run["delivery_adapter"])
	if adapter == "" {
		return fail("%s has no delivery adapter: set `delivery` in the profile on the trunk branch, then prepare the task again; nothing was pushed", task)
	}
	token, err := w.ghToken()
	if err != nil {
		return err
	}
	if token == "" {
		token = w.Getenv("GITHUB_TOKEN")
	}
	report := filepath.Join(state, "reports", task+"-delivery.json")
	if err := os.MkdirAll(filepath.Dir(report), 0o777); err != nil {
		return fail("could not make %s: %v", filepath.Dir(report), err)
	}
	create := "create-pr"
	if adapter == "gitlab" {
		create = "create-mr"
	}
	steps := []struct {
		name string
		argv []string
	}{
		{"push branch", []string{"git", "push", "origin", text(run["branch"])}},
		{"open pull request", []string{w.tool("t12-adapter"), adapter, create, "--home", state, "--task-id", task, "--out", report}},
		{"record delivery", []string{w.tool("t12"), "deliver", "--home", state, "--task-id", task, "--adapter", adapter, "--report", report}},
	}
	for _, s := range steps {
		stepEnv := map[string]string{"GITHUB_TOKEN": token}
		if s.argv[0] == "git" {
			// The push runs in the run's worktree, which the worker wrote: no hook of its may run on the
			// host. The wizard imports no factory package, so this repeats gitio.HardenedEnv.
			maps.Copy(stepEnv, map[string]string{"GIT_CONFIG_COUNT": "2",
				"GIT_CONFIG_KEY_0": "core.hooksPath", "GIT_CONFIG_VALUE_0": "/dev/null",
				"GIT_CONFIG_KEY_1": "core.fsmonitor", "GIT_CONFIG_VALUE_1": "false"})
		}
		r, err := w.exec(worktree, stepEnv, s.argv...)
		if err != nil {
			return err
		}
		if r.Code != 0 {
			return fail("delivery failed at step '%s':\n%s\nretry: %s", s.name, strings.TrimSpace(r.Out()), join(s.argv))
		}
	}
	data, err := os.ReadFile(report)
	var got map[string]any
	if err != nil || json.Unmarshal(data, &got) != nil {
		return fail("could not read the delivery report %s", report)
	}
	if outcome := text(got["outcome"]); outcome != "confirmed" {
		return fail("%s: delivery %s: %v (report: %s)", task, outcome, got["detail"], report)
	}
	w.printf("%s delivered: %v", task, got["ref"])
	return nil
}

// sync pulls the factory clone and the project's main branch and, with local rules,
// rebases the trunk branch onto main. A rebase that conflicts is aborted and the project
// clone is left on main.
func (w *wizard) sync(ws Workspace) error {
	project := filepath.Join(ws.WorkDir, "project")
	git := func(dir string, args ...string) (Result, error) {
		return w.exec(dir, nil, append([]string{"git"}, args...)...)
	}
	r, err := git(filepath.Join(ws.WorkDir, "factory"), "pull", "--ff-only")
	if err != nil {
		return err
	}
	if r.Code != 0 {
		return fail("could not pull the factory clone: %s", strings.TrimSpace(r.Out()))
	}
	for _, args := range [][]string{{"checkout", "main"}, {"pull", "--ff-only"}} {
		if r, err = git(project, args...); err != nil {
			return err
		}
		if r.Code != 0 {
			return fail("could not pull the project's main branch: %s", strings.TrimSpace(r.Out()))
		}
	}
	if ws.RulesBranch == "local" {
		if r, err = git(project, "checkout", Trunk); err != nil {
			return err
		}
		if r.Code == 0 {
			if r, err = git(project, "rebase", "main"); err != nil {
				return err
			}
		}
		if r.Code != 0 {
			git(project, "rebase", "--abort")
			git(project, "checkout", "main")
			return fail("the project changed under the profile: rebasing %s onto main conflicted.\n%s\n"+
				"The rebase was aborted and the project clone is on main. Resolve it by hand: in the project clone run "+
				"`git checkout %s`, `git rebase main`, fix the conflicts, then rerun `t12-wizard sync`.",
				Trunk, strings.TrimSpace(r.Out()), Trunk)
		}
	}
	w.printf("synced")
	return nil
}
