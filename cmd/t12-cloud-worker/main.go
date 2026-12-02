package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghcli"
	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/backend"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/cloudstate"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/decisions"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/issuelink"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/kanban"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/credhome"
	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

// workerConfig is one worker run. HomeDir is the scratch root of the run (project checkouts, worktrees, caches,
// staged images); everything durable is in the database State reads and writes.
type workerConfig struct {
	// Token is the GitHub token of the person the run is for (see resolveCredentials).
	Token       string
	Person      string
	Environment string
	HomeDir     string
	State       cloudstate.Store
	T12Bin      string
	Action      string
	RequestID   string
	Project     string
	Repository  string
	Acceptor    string
	// SharedToken is set when Token is the factory's own, not the person's: the Operator's shared credentials.
	SharedToken bool
	JobKey      string
	Args        map[string]string
	RunID       int64
	HTMLURL     string
	AskPass     string
	// Progress writes one line to the run's log and to the job's lines, which the conversation shows while the
	// run works. runMain sets it; nil is silent.
	Progress func(string)
}

type rollingTail struct {
	mu    sync.Mutex
	lines []string
}

func (r *rollingTail) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, raw := range strings.Split(strings.ReplaceAll(string(p), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if len(line) > 256 {
			line = line[:253] + "..."
		}
		r.lines = append(r.lines, runner.Scrub(line))
		if len(r.lines) > 80 {
			r.lines = r.lines[len(r.lines)-80:]
		}
	}
	return len(p), nil
}

func (r *rollingTail) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.lines))
	copy(out, r.lines)
	return out
}

// jobLinesInterval is how often the lines of a running job are saved, when they changed: the conversation shows them.
const jobLinesInterval = 3 * time.Second

func main() {
	if err := runMain(); err != nil {
		fmt.Fprintln(os.Stderr, "t12-cloud-worker:", err)
		os.Exit(1)
	}
}

func loadConfig() (workerConfig, error) {
	homeDir := cmp.Or(strings.TrimSpace(os.Getenv("T12_HOME")), filepath.Join(os.TempDir(), "t12-worker-home"))
	absHome, err := filepath.Abs(homeDir)
	if err != nil {
		return workerConfig{}, err
	}
	t12Bin := cmp.Or(strings.TrimSpace(os.Getenv("T12_BIN")), "bin/t12")
	absBin, err := filepath.Abs(t12Bin)
	if err != nil {
		return workerConfig{}, err
	}
	args := map[string]string{}
	if raw := strings.TrimSpace(os.Getenv("T12_INPUT_ARGS_JSON")); raw != "" {
		_ = json.Unmarshal([]byte(raw), &args)
	}
	runID, _ := strconv.ParseInt(strings.TrimSpace(os.Getenv("GITHUB_RUN_ID")), 10, 64)
	htmlURL := ""
	if srv := strings.TrimSpace(os.Getenv("GITHUB_SERVER_URL")); srv != "" && os.Getenv("GITHUB_REPOSITORY") != "" && runID > 0 {
		htmlURL = fmt.Sprintf("%s/%s/actions/runs/%d", strings.TrimRight(srv, "/"), os.Getenv("GITHUB_REPOSITORY"), runID)
	}
	action := strings.TrimSpace(os.Getenv("T12_INPUT_ACTION"))
	reqID := strings.TrimSpace(os.Getenv("T12_INPUT_REQUEST_ID"))
	jobKey := cmp.Or(strings.TrimSpace(os.Getenv("T12_INPUT_JOB_KEY")), reqID, "job-"+strconv.FormatInt(time.Now().Unix(), 10))
	return workerConfig{
		Environment: cmp.Or(strings.TrimSpace(os.Getenv("T12_ENV")), "production"),
		HomeDir:     absHome,
		T12Bin:      absBin,
		Action:      action,
		RequestID:   reqID,
		// T12_INPUT_PRODUCT is what a worker workflow copied before the project rename passes.
		Project:    cmp.Or(strings.TrimSpace(os.Getenv("T12_INPUT_PROJECT")), strings.TrimSpace(os.Getenv("T12_INPUT_PRODUCT"))),
		Repository: strings.TrimSpace(os.Getenv("T12_INPUT_REPOSITORY")),
		Acceptor:   strings.TrimSpace(os.Getenv("T12_INPUT_ACCEPTOR")),
		JobKey:     jobKey,
		Args:       args,
		RunID:      runID,
		HTMLURL:    htmlURL,
	}, nil
}

func makeAskPass(token string) (string, func(), error) {
	f, err := os.CreateTemp("", "t12-askpass-*")
	if err != nil {
		return "", nil, err
	}
	script := "#!/bin/sh\ncase \"$1\" in\n  *Username*) printf 'x-access-token\\n' ;;\n  *) printf '%s\\n' \"$T12_GH_TOKEN\" ;;\nesac\n"
	if _, err := f.WriteString(script); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", nil, err
	}
	if err := f.Chmod(0o700); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return "", nil, err
	}
	_ = f.Close()
	return f.Name(), func() { _ = os.Remove(f.Name()) }, nil
}

// repoOwner is the GitHub account the run creates the project's repository in: the one the person chose on the
// conversation, else their own (""). The factory's T12_GITHUB_OWNER applies only on the factory's shared token.
func (c workerConfig) repoOwner(home record.Home) string {
	if events, err := home.Events(c.RequestID); err == nil {
		if owner := rollup.RepoOwner(events); owner != "" {
			return owner
		}
	}
	if c.SharedToken {
		return strings.TrimSpace(os.Getenv("T12_GITHUB_OWNER"))
	}
	return ""
}

func (c workerConfig) gitEnv() []string {
	env := append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS="+c.AskPass,
		"T12_GH_TOKEN="+c.Token,
	)
	return env
}

func runGit(env []string, dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	if err != nil {
		return out.String(), fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, strings.TrimSpace(out.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// accessRefused says whether git's output is GitHub refusing this run's token the repository: the App is not
// installed on its owner, or the token was not given that repository.
func accessRefused(out string) bool {
	return strings.Contains(out, "error: 403") || strings.Contains(out, "access to repository not granted") ||
		strings.Contains(out, "Repository not found") || (strings.Contains(out, "Permission to ") && strings.Contains(out, " denied"))
}

// repoAccessError replaces git's raw refusal with what to do about it; any other error is returned as it is.
func (c workerConfig) repoAccessError(err error) error {
	if err == nil || !accessRefused(err.Error()) {
		return err
	}
	if c.SharedToken {
		return fmt.Errorf("the factory's own GitHub token cannot reach %s: give it access to that repository, then try again", c.Repository)
	}
	owner, _, _ := strings.Cut(c.Repository, "/")
	install := "the factory's GitHub App"
	if u := connections.GitHubAppInstallURL("", os.Getenv); u != "" {
		install += " (" + u + ")"
	}
	return fmt.Errorf("GitHub did not let the factory reach %s: install %s on %s with access to this repository, then try again", c.Repository, install, owner)
}

func (c workerConfig) prepareProjectRepo(prodDir string) error {
	if c.Repository == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(prodDir), 0o755); err != nil {
		return err
	}
	env := c.gitEnv()
	url := "https://github.com/" + c.Repository + ".git"
	if _, err := os.Stat(filepath.Join(prodDir, ".git")); os.IsNotExist(err) {
		if _, err := runGit(env, "", "clone", url, prodDir); err != nil {
			return c.repoAccessError(err)
		}
	} else {
		if _, err := runGit(env, prodDir, "fetch", "--all", "--prune"); err != nil {
			return c.repoAccessError(err)
		}
	}
	_, _ = runGit(env, prodDir, "config", "user.name", "t12-cloud-worker")
	_, _ = runGit(env, prodDir, "config", "user.email", "t12-cloud-worker@users.noreply.github.com")
	for _, branch := range []string{"main", "staging", "t12-staging"} {
		if _, err := runGit(env, prodDir, "rev-parse", "--verify", "refs/remotes/origin/"+branch); err == nil {
			_, _ = runGit(env, prodDir, "branch", "-f", branch, "refs/remotes/origin/"+branch)
		}
	}
	return nil
}

// sharedBranches are the branches the factory and people both write to; they are pushed without force.
var sharedBranches = []string{"main", "master", "staging", "t12-staging"}

// pushProjectRepo pushes the project's shared branches (never forced) and its lane branches (forced). When GitHub
// moved a shared branch during the job the push is rejected; the factory's merges are then reconciled with what is
// on GitHub (fast-forward, or a merge commit) and pushed again, so neither side's work is lost.
func (c workerConfig) pushProjectRepo(prodDir string) error {
	if c.Repository == "" || prodDir == "" {
		return nil
	}
	if _, err := os.Stat(filepath.Join(prodDir, ".git")); err != nil {
		return nil
	}
	env := c.gitEnv()
	var refs []string
	for _, b := range sharedBranches {
		if _, err := runGit(env, prodDir, "rev-parse", "--verify", "refs/heads/"+b); err == nil {
			refs = append(refs, "refs/heads/"+b)
		}
	}
	// Lane branches carry work in progress; a later run on a new runner restores its lanes from them. They are
	// rewritten as lanes reset, so they are force-pushed.
	if out, err := runGit(env, prodDir, "for-each-ref", "--format=%(refname)", "refs/heads/t12/"); err == nil {
		for _, ref := range strings.Fields(out) {
			refs = append(refs, "+"+ref)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	args := append([]string{"push", "origin"}, refs...)
	_, pushErr := runGit(env, prodDir, args...)
	if pushErr == nil {
		return nil
	}
	if _, err := runGit(env, prodDir, "fetch", "origin"); err != nil {
		return c.repoAccessError(errors.Join(pushErr, err))
	}
	for _, b := range sharedBranches {
		if err := reconcileSharedBranch(env, prodDir, b); err != nil {
			return err
		}
	}
	_, err := runGit(env, prodDir, args...)
	return c.repoAccessError(err)
}

// reconcileSharedBranch brings the local branch to include origin's, after a fetch: nothing when it already does, a
// fast-forward when it is behind, a merge commit when the two diverged. A conflict aborts the merge and is an error.
func reconcileSharedBranch(env []string, prodDir, branch string) error {
	local, remote := "refs/heads/"+branch, "refs/remotes/origin/"+branch
	old, err := runGit(env, prodDir, "rev-parse", "--verify", "--quiet", local)
	if err != nil {
		return nil
	}
	if _, err := runGit(env, prodDir, "rev-parse", "--verify", "--quiet", remote); err != nil {
		return nil
	}
	if has, err := isAncestor(env, prodDir, remote, local); err != nil || has {
		return err
	}
	behind, err := isAncestor(env, prodDir, local, remote)
	if err != nil {
		return err
	}
	checkedOut := branchWorktree(env, prodDir, branch)
	if behind {
		if checkedOut != "" {
			_, err := runGit(env, checkedOut, "merge", "--ff-only", remote)
			return err
		}
		_, err := runGit(env, prodDir, "update-ref", local, remote, old)
		return err
	}
	dir := checkedOut
	if dir == "" {
		tmp, err := os.MkdirTemp("", "t12-reconcile-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		dir = filepath.Join(tmp, "wt")
		if _, err := runGit(env, prodDir, "worktree", "add", "--detach", dir, local); err != nil {
			return err
		}
		defer func() { _, _ = runGit(env, prodDir, "worktree", "remove", "--force", dir) }()
	}
	merge := []string{"-c", "user.name=t12-cloud-worker", "-c", "user.email=t12-cloud-worker@users.noreply.github.com",
		"merge", "--no-edit", "-m", "Merge origin/" + branch + " into " + branch, remote}
	if _, merr := runGit(env, dir, merge...); merr != nil {
		files, _ := runGit(env, dir, "diff", "--name-only", "--diff-filter=U")
		_, _ = runGit(env, dir, "merge", "--abort")
		if files = strings.Join(strings.Fields(files), ", "); files != "" {
			return fmt.Errorf("%s on GitHub moved and conflicts with the factory's merges: %s", branch, files)
		}
		return merr
	}
	if checkedOut != "" {
		return nil
	}
	merged, err := runGit(env, dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	_, err = runGit(env, prodDir, "update-ref", local, merged, old)
	return err
}

func isAncestor(env []string, dir, ancestor, descendant string) (bool, error) {
	_, err := runGit(env, dir, "merge-base", "--is-ancestor", ancestor, descendant)
	if err == nil {
		return true, nil
	}
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return false, err
}

// branchWorktree is the path of the worktree that has branch checked out, or "".
func branchWorktree(env []string, dir, branch string) string {
	out, err := runGit(env, dir, "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	path := ""
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "worktree "):
			path = strings.TrimPrefix(line, "worktree ")
		case line == "branch refs/heads/"+branch:
			return path
		}
	}
	return ""
}

func (c workerConfig) snapshotProject(prodName, prodDir string) {
	if prodName == "" || prodDir == "" {
		return
	}
	staging := project.StagingBranchOf(prodDir)
	pj, _ := exec.Command("git", "-C", prodDir, "show", staging+":"+project.ConfigPath).Output()
	if len(pj) == 0 {
		pj, _ = exec.Command("git", "-C", prodDir, "show", staging+":"+project.LegacyConfigPath).Output()
	}
	pr, _ := exec.Command("git", "-C", prodDir, "show", staging+":"+project.PreferencesPath).Output()
	treeRaw, _ := exec.Command("git", "-C", prodDir, "rev-parse", staging+"^{tree}").Output()
	if len(pj) == 0 {
		pj, _ = os.ReadFile(project.ConfigPathIn(prodDir))
	}
	if len(pr) == 0 {
		pr, _ = os.ReadFile(filepath.Join(prodDir, project.PreferencesPath))
	}
	_ = c.State.WriteSnapshot(prodName, cloudstate.Snapshot{Config: pj, Preferences: pr, StagingTree: strings.TrimSpace(string(treeRaw))})
}

func filterWorkerEnv(environ []string, homeDir, askPass, ghToken string, rm *project.RoleModel, autonomy string) []string {
	dropExact := map[string]bool{
		"SSH_CONNECTION":      true,
		"SSH_CLIENT":          true,
		"SSH_TTY":             true,
		"GIT_TERMINAL_PROMPT": true,
		"GIT_ASKPASS":         true,
		"T12_GH_TOKEN":        true,
		"T12_HOME":            true,
		"T12_UI_PROGRESS":     true,
	}
	if autonomy != "" {
		dropExact["T12_AUTONOMY"] = true
	}
	if rm != nil && rm.Harness != "" {
		dropExact["T12_HARNESS"] = true
		if rm.Model != "" {
			dropExact["T12_MODEL"] = true
		}
		if rm.Thinking != "" {
			dropExact["T12_THINKING"] = true
		}
	}
	out := make([]string, 0, len(environ)+8)
	for _, kv := range environ {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || dropExact[k] {
			continue
		}
		if (k == "GEMINI_API_KEY" || k == "ANTHROPIC_API_KEY") && strings.TrimSpace(v) == "" {
			continue
		}
		out = append(out, kv)
	}
	out = append(out, "GIT_TERMINAL_PROMPT=0", "T12_HOME="+homeDir, "T12_UI_PROGRESS=1")
	if askPass != "" {
		out = append(out, "GIT_ASKPASS="+askPass, "T12_GH_TOKEN="+ghToken)
	}
	if autonomy != "" {
		out = append(out, "T12_AUTONOMY="+autonomy)
	}
	if rm != nil && rm.Harness != "" {
		out = append(out, "T12_HARNESS="+rm.Harness)
		if rm.Model != "" {
			out = append(out, "T12_MODEL="+rm.Model)
		}
		if rm.Thinking != "" {
			out = append(out, "T12_THINKING="+rm.Thinking)
		}
	}
	return out
}

// approvalMode and agentSetting are the settings the Vercel function stores for the factory as a whole, read here
// so a worker runs with the autonomy and agent the operator chose.
func (c workerConfig) approvalMode() string {
	mode, err := approvals.ReadMode(c.State.Home)
	if err != nil {
		return ""
	}
	return string(mode.Mode)
}

func (c workerConfig) agentSetting() (project.RoleModel, bool) {
	raw, ok, err := uistate.Open(c.State.Home.DB).Agent(context.Background())
	if err != nil || !ok {
		return project.RoleModel{}, false
	}
	var rm project.RoleModel
	if json.Unmarshal(raw, &rm) != nil || rm.Harness == "" {
		return project.RoleModel{}, false
	}
	return rm, true
}

func (c workerConfig) workerEnv() []string {
	var rmPtr *project.RoleModel
	if rm, ok := c.agentSetting(); ok {
		rmPtr = &rm
	}
	return filterWorkerEnv(os.Environ(), c.HomeDir, c.AskPass, c.Token, rmPtr, c.approvalMode())
}

// loadAskTask is the task the Vercel function stored for this job before it dispatched the workflow.
func (c workerConfig) loadAskTask() (cloudstate.AskTask, error) {
	task, ok, err := c.State.LoadTask(c.JobKey)
	if err != nil {
		return cloudstate.AskTask{}, err
	}
	if !ok {
		return cloudstate.AskTask{}, fmt.Errorf("missing cloud ask task %s", c.JobKey)
	}
	return task, nil
}

// stageImages writes the images of a task into the scratch directory and returns their paths.
func (c workerConfig) stageImages(task cloudstate.AskTask) ([]string, error) {
	if len(task.Images) == 0 {
		return nil, nil
	}
	got, err := c.State.ReadImages(c.JobKey, task.Images)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(task.Images))
	for _, rel := range task.Images {
		dst := filepath.Join(c.HomeDir, "cloud", "tasks", filepath.Base(c.JobKey)+"-images", filepath.FromSlash(strings.TrimPrefix(rel, "images/")))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dst, got[rel], 0o600); err != nil {
			return nil, err
		}
		paths = append(paths, dst)
	}
	return paths, nil
}

func (c workerConfig) buildContextOptions(task cloudstate.AskTask, prodDir string) (rolecontext.Options, error) {
	rm := project.HostRoleModel()
	if accessAgent, ok := c.agentSetting(); ok {
		rm = accessAgent
	}
	if task.Agent != nil && task.Agent.Harness != "" {
		if task.Agent.Harness != rm.Harness {
			rm = *task.Agent
		} else {
			if task.Agent.Model != "" {
				rm.Model = task.Agent.Model
			}
			if task.Agent.Thinking != "" {
				rm.Thinking = task.Agent.Thinking
			}
		}
	}
	rm = project.NormalizeRoleModel(rm)
	realHome := credhome.Dir()
	imgs, err := c.stageImages(task)
	if err != nil {
		return rolecontext.Options{}, err
	}
	opts := rolecontext.Options{
		Harness:       rm.Harness,
		Model:         rm.Model,
		Thinking:      rm.Thinking,
		ProjectType:   task.ProjectType,
		Repository:    task.Repository,
		DefaultBranch: task.DefaultBranch,
		Issues:        task.Issues,
		MaxIssues:     task.MaxIssues,
		Person:        task.By,
		Progress:      c.Progress,
		Images:        imgs,
		RealHome:      realHome,
		Environ:       c.workerEnv(),
	}
	if prodDir != "" {
		if _, err := project.StagingConfig(prodDir); err == nil {
			opts.ProjectDir = prodDir
		}
	}
	return opts, nil
}

func (c workerConfig) runT12(tail *rollingTail, args ...string) error {
	cmd := exec.Command(c.T12Bin, args...)
	cmd.Env = c.workerEnv()
	w := io.MultiWriter(os.Stdout, tail)
	ew := io.MultiWriter(os.Stderr, tail)
	cmd.Stdout = w
	cmd.Stderr = ew
	return cmd.Run()
}

// runT12Live runs t12 like runT12 and, while it works, brings the project's issues in step with the run every
// kanbanSyncInterval: a task the Strategist has planned gets its issue at once, and its status label moves as its
// steps progress. The caller's own sync after the run settles whatever is left (the pull requests included).
func (c workerConfig) runT12Live(tail *rollingTail, client *ghapi.Client, home record.Home, reqID, repoSlug, prodDir string, args ...string) error {
	if client == nil || reqID == "" || repoSlug == "" {
		return c.runT12(tail, args...)
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(kanbanSyncInterval)
		defer tick.Stop()
		var lastWarning string
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				err := syncLaneIssues(ctx, client, home, reqID, repoSlug, prodDir, project.StagingBranchOf(prodDir), tail)
				if err != nil && ctx.Err() == nil && err.Error() != lastWarning {
					lastWarning = err.Error()
					_, _ = fmt.Fprintf(tail, "kanban sync warning: %v\n", err)
				}
			}
		}
	}()
	err := c.runT12(tail, args...)
	stop()
	<-done
	return err
}

func runMain() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	c, err := schema.Open(ctx)
	cancel()
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer startDBMeter(c)()
	defer metrics.StartFromEnv()()
	if err := os.MkdirAll(cfg.HomeDir, 0o700); err != nil {
		return err
	}
	home, err := record.Open(c, cfg.HomeDir)
	if err != nil {
		return err
	}
	home = home.WithLogCache()
	cfg.State = cloudstate.Open(home)
	rec, ok, _ := cfg.State.LoadJob(cfg.JobKey)
	if !ok {
		rec = cloudstate.JobRecord{
			Key:        cfg.JobKey,
			RequestID:  cfg.RequestID,
			Action:     cfg.Action,
			Project:    cfg.Project,
			Repository: cfg.Repository,
			Actor:      cfg.Acceptor,
			StartedAt:  time.Now().Unix(),
		}
	}
	rec.Status = "in_progress"
	if cfg.RunID > 0 {
		rec.RunID = cfg.RunID
	}
	if cfg.HTMLURL != "" {
		rec.HTMLURL = cfg.HTMLURL
	}
	_ = cfg.State.SaveJob(rec)

	tail := &rollingTail{}
	cfg.Progress = func(line string) {
		_, _ = fmt.Fprintln(io.MultiWriter(os.Stdout, tail), runner.Scrub(line))
	}
	// The first line is saved at once: a run that then goes quiet still shows where it stopped.
	cfg.Progress("Worker started: " + cmp.Or(cfg.Action, "?") + " (run " + strconv.FormatInt(cfg.RunID, 10) + ")")
	rec.Lines = tail.snapshot()
	_ = cfg.State.SaveJob(rec)
	// The run's credentials are the requesting person's own; a person who has not connected what the run needs
	// fails the job here with a message that says what to connect.
	credErr := cfg.resolveCredentials(context.Background(), home, os.Stdout)
	if credErr == nil {
		cfg.Progress("Credentials ready for " + cmp.Or(cfg.Person, "the factory"))
		askpass, cleanup, err := makeAskPass(cfg.Token)
		if err != nil {
			return err
		}
		defer cleanup()
		cfg.AskPass = askpass
	}
	stopTicker := make(chan struct{})
	var tickerWG sync.WaitGroup
	tickerWG.Add(1)
	go func() {
		defer tickerWG.Done()
		tk := time.NewTicker(jobLinesInterval)
		defer tk.Stop()
		for {
			select {
			case <-stopTicker:
				return
			case <-tk.C:
				if lines := tail.snapshot(); !slices.Equal(lines, rec.Lines) {
					rec.Lines = lines
					_ = cfg.State.SaveJob(rec)
				}
			}
		}
	}()

	execErr := credErr
	if execErr == nil {
		execErr = executeAction(cfg, home, &rec, tail)
	}
	close(stopTicker)
	tickerWG.Wait()

	rec.Lines = tail.snapshot()
	rec.EndedAt = time.Now().Unix()
	rec.Status = "completed"
	if execErr != nil {
		rec.Conclusion = "failure"
		rec.Error = execErr.Error()
	} else {
		rec.Conclusion = "success"
		rec.Error = ""
	}
	if serr := cfg.State.SaveJob(rec); serr != nil && execErr == nil {
		return serr
	}
	return execErr
}

func executeAction(cfg workerConfig, home record.Home, rec *cloudstate.JobRecord, tail *rollingTail) error {
	prodDir := ""
	if cfg.Project != "" {
		prodDir = record.ProjectDir(cfg.HomeDir, cfg.Project)
	}
	switch cfg.Action {
	case "ask":
		task, err := cfg.loadAskTask()
		if err != nil {
			return err
		}
		repoSlug := cmp.Or(task.Repository, cfg.Repository)
		prodName := task.Project
		if prodName == "" && repoSlug != "" {
			if cp, ok, perr := home.FindProjectByRepo(repoSlug); perr == nil && ok {
				prodName = cp.Name
				if cp.RepoDir != "" {
					prodDir = cp.RepoDir
				}
			}
		}
		if prodName != "" && repoSlug == "" {
			if cp, ok, perr := home.FindProjectByName(prodName); perr == nil && ok {
				repoSlug = cp.Repository
				if cp.RepoDir != "" {
					prodDir = cp.RepoDir
				}
			}
		}
		if prodDir == "" && prodName != "" {
			prodDir = record.ProjectDir(cfg.HomeDir, prodName)
		}
		if repoSlug != "" && prodDir != "" {
			cfg.Repository = repoSlug
			if err := cfg.prepareProjectRepo(prodDir); err != nil {
				return err
			}
		}
		opts, err := cfg.buildContextOptions(task, prodDir)
		if err != nil {
			return err
		}
		res, err := rolecontext.Start(home, task.RequestID, task.Text, opts)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(tail, "conversation: %s (turn %d)\n", res.Request, res.Turn)
		return cfg.State.ClearTask(cfg.JobKey)

	case "answer":
		task, err := cfg.loadAskTask()
		if err != nil {
			return err
		}
		if conv, verr := rolecontext.View(home, task.RequestID); verr == nil {
			prodDir, cfg.Repository = conversationRepo(home, conv, task, prodDir, cfg.Repository)
		}
		if cfg.Repository != "" && prodDir != "" {
			if err := cfg.prepareProjectRepo(prodDir); err != nil {
				return err
			}
		}
		opts, err := cfg.buildContextOptions(task, prodDir)
		if err != nil {
			return err
		}
		res, err := rolecontext.Answer(home, task.RequestID, task.Text, opts)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(tail, "conversation: %s (turn %d)\n", res.Request, res.Turn)
		return cfg.State.ClearTask(cfg.JobKey)

	case "issues":
		task, err := cfg.loadAskTask()
		if err != nil {
			return err
		}
		if conv, verr := rolecontext.View(home, task.RequestID); verr == nil {
			prodDir, cfg.Repository = conversationRepo(home, conv, task, prodDir, cfg.Repository)
		}
		if cfg.Repository != "" && prodDir != "" {
			if err := cfg.prepareProjectRepo(prodDir); err != nil {
				return err
			}
		}
		opts, err := cfg.buildContextOptions(task, prodDir)
		if err != nil {
			return err
		}
		res, err := rolecontext.UpdateIssues(home, task.RequestID, task.Issues, task.Note, opts)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(tail, "conversation: %s issues updated (turn %d)\n", res.Request, res.Turn)
		return cfg.State.ClearTask(cfg.JobKey)

	case "init-project", "init-product":
		t := cmp.Or(cfg.Args["project_type"], cfg.Args["product_type"], "web-app")
		if err := cfg.runT12(tail, "repo", "init", "--home", cfg.HomeDir, "--name", cfg.Project, "--type", t, "--repo", cfg.Repository, "--by", cfg.Acceptor); err != nil {
			return err
		}
		if _, err := runGit(cfg.gitEnv(), prodDir, "remote", "add", "origin", "https://github.com/"+cfg.Repository+".git"); err != nil {
			_, _ = runGit(cfg.gitEnv(), prodDir, "remote", "set-url", "origin", "https://github.com/"+cfg.Repository+".git")
		}
		if err := cfg.pushProjectRepo(prodDir); err != nil {
			return err
		}
		cfg.snapshotProject(cfg.Project, prodDir)
		return nil

	case "connect":
		t := cmp.Or(cfg.Args["project_type"], cfg.Args["product_type"])
		args := []string{"repo", "connect", "--home", cfg.HomeDir, "--repo", cfg.Repository, "--name", cfg.Project, "--by", cfg.Acceptor}
		if t != "" {
			args = append(args, "--type", t)
		}
		if err := cfg.runT12(tail, args...); err != nil {
			return err
		}
		if err := cfg.pushProjectRepo(prodDir); err != nil {
			return err
		}
		cfg.snapshotProject(cfg.Project, prodDir)
		return nil

	case "confirm":
		if cfg.Repository == "" && cfg.Project != "" {
			// A cloud project lives on GitHub: confirming into the runner's scratch disk alone would leave the
			// conversation bound to a path that vanishes with the runner.
			gh := &ghapi.Client{Token: cfg.Token}
			owner := cfg.repoOwner(home)
			created, err := gh.CreateRepo(context.Background(), owner, cfg.Project, true, false)
			if err != nil {
				return fmt.Errorf("creating the GitHub repository %s: %w", cmp.Or(owner, "(your account)")+"/"+cfg.Project, err)
			}
			cfg.Repository = created.FullName
			_, _ = fmt.Fprintf(tail, "Created GitHub repository %s\n", created.FullName)
		} else if cfg.Repository != "" {
			if err := cfg.prepareProjectRepo(prodDir); err != nil {
				return err
			}
		}
		args := []string{"confirm", "--home", cfg.HomeDir, "--conversation", cfg.RequestID, "--acceptor", cfg.Acceptor, "--name", cfg.Project, "--project-dir", prodDir}
		if cfg.Repository != "" {
			args = append(args, "--github", cfg.Repository)
		}
		if err := cfg.runT12(tail, args...); err != nil {
			return err
		}
		if cfg.Repository != "" {
			if _, err := runGit(cfg.gitEnv(), prodDir, "remote", "get-url", "origin"); err != nil {
				_, _ = runGit(cfg.gitEnv(), prodDir, "remote", "add", "origin", "https://github.com/"+cfg.Repository+".git")
			}
			if err := cfg.pushProjectRepo(prodDir); err != nil {
				return err
			}
		}
		if _, _, syncErr := backend.SyncPlanIssues(context.Background(), &ghapi.Client{Token: cfg.Token}, home, cfg.RequestID, cfg.Project, cfg.Repository, cfg.repoOwner(home), cfg.Acceptor); syncErr != nil {
			_, _ = fmt.Fprintf(tail, "github sync warning: %v\n", syncErr)
		}
		cfg.snapshotProject(cfg.Project, prodDir)
		if cfg.Args["autostart"] == "1" {
			rec.Action = "run"
			runRec := cloudstate.JobRecord{
				Key:        "run-" + cfg.RequestID,
				RequestID:  cfg.RequestID,
				Action:     "run",
				Project:    cfg.Project,
				Repository: cfg.Repository,
				Actor:      cfg.Acceptor,
				RunID:      cfg.RunID,
				HTMLURL:    cfg.HTMLURL,
				Status:     "in_progress",
				StartedAt:  time.Now().Unix(),
			}
			_ = cfg.State.SaveJob(runRec)
			runArgs := []string{"run", "--home", cfg.HomeDir, "--conversation", cfg.RequestID}
			if sprint := strings.TrimSpace(cfg.Args["sprint"]); sprint != "" {
				runArgs = append(runArgs, "--sprint", sprint)
			}
			err := cfg.runT12Live(tail, &ghapi.Client{Token: cfg.Token}, home, cfg.RequestID, cfg.Repository, prodDir, runArgs...)
			runRec.EndedAt = time.Now().Unix()
			runRec.Status = "completed"
			runRec.Lines = tail.snapshot()
			if err != nil {
				runRec.Conclusion = "failure"
				runRec.Error = err.Error()
			} else {
				runRec.Conclusion = "success"
			}
			_ = cfg.State.SaveJob(runRec)
			stagingBranch := project.StagingBranchOf(prodDir)
			if kerr := syncKanbanAndLanePRs(context.Background(), &ghapi.Client{Token: cfg.Token}, home, cfg.RequestID, cfg.Repository, prodDir, stagingBranch, cfg.gitEnv(), tail); kerr != nil {
				_, _ = fmt.Fprintf(tail, "kanban sync warning: %v\n", kerr)
			}
			perr := cfg.pushProjectRepo(prodDir)
			if perr != nil {
				_, _ = fmt.Fprintf(tail, "push failed: %v\n", perr)
				if err == nil {
					err = perr
					runRec.Conclusion = "failure"
					runRec.Error = perr.Error()
					runRec.Lines = tail.snapshot()
					_ = cfg.State.SaveJob(runRec)
				}
			}
			cfg.snapshotProject(cfg.Project, prodDir)
			opened, syncErr := syncNeedDecisionIssues(context.Background(), &ghapi.Client{Token: cfg.Token}, home, cfg.RequestID, cfg.Repository, prodDir, tail)
			if syncErr != nil {
				_, _ = fmt.Fprintf(tail, "need-decision sync warning: %v\n", syncErr)
			}
			if err != nil && opened > 0 && perr == nil {
				runRec.Conclusion = "success"
				runRec.Error = ""
				_ = cfg.State.SaveJob(runRec)
				_, _ = fmt.Fprintf(tail, "waiting for human decision on %d GitHub issue(s)\n", opened)
				return nil
			}
			return err
		}
		return nil

	case "run":
		if prodDir == "" && cfg.RequestID != "" {
			prodDir, cfg.Project, cfg.Repository = resolveFromBound(home, cfg.RequestID, cfg.Project, cfg.Repository)
		}
		if cfg.Repository == "" && cfg.RequestID != "" {
			_, _, cfg.Repository = resolveFromBound(home, cfg.RequestID, cfg.Project, "")
		}
		if cfg.Repository == "" && cfg.Project != "" {
			// Confirmed before its repository reached GitHub (it lived only on a runner's scratch disk): set the
			// project up again in a new GitHub repository, then build.
			_, _ = fmt.Fprintln(tail, "The project has no GitHub repository yet; creating it before the build...")
			args := map[string]string{"autostart": "1"}
			if sprint := cfg.Args["sprint"]; sprint != "" {
				args["sprint"] = sprint
			}
			cfg.Action, cfg.Args = "confirm", args
			return executeAction(cfg, home, rec, tail)
		}
		if err := cfg.prepareProjectRepo(prodDir); err != nil {
			return err
		}
		args := []string{"run", "--home", cfg.HomeDir, "--conversation", cfg.RequestID}
		if lane := cfg.Args["lane"]; lane != "" {
			args = append(args, "--lane", lane)
		}
		ans := cfg.Args["answer"]
		if ans == "" && cfg.Args["by"] != "observer" {
			// A person pressed Try again on a conversation whose lanes are paused as Problems: that is their
			// go-ahead, recorded as an answer so the paused lanes run again (a run with no answer stops at once).
			if paused, perr := orchestrator.Paused(home, cfg.RequestID); perr == nil && len(paused) > 0 {
				ans = "Try again."
			}
		}
		if ans != "" {
			args = append(args, "--answer", ans)
		}
		if by := cfg.Args["by"]; by != "" {
			args = append(args, "--by", by)
		}
		if sprint := strings.TrimSpace(cfg.Args["sprint"]); sprint != "" {
			args = append(args, "--sprint", sprint)
		}
		err := cfg.runT12Live(tail, &ghapi.Client{Token: cfg.Token}, home, cfg.RequestID, cfg.Repository, prodDir, args...)
		stagingBranch := project.StagingBranchOf(prodDir)
		if kerr := syncKanbanAndLanePRs(context.Background(), &ghapi.Client{Token: cfg.Token}, home, cfg.RequestID, cfg.Repository, prodDir, stagingBranch, cfg.gitEnv(), tail); kerr != nil {
			_, _ = fmt.Fprintf(tail, "kanban sync warning: %v\n", kerr)
		}
		perr := cfg.pushProjectRepo(prodDir)
		if perr != nil {
			_, _ = fmt.Fprintf(tail, "push failed: %v\n", perr)
			if err == nil {
				err = perr
			}
		}
		cfg.snapshotProject(cfg.Project, prodDir)
		opened, syncErr := syncNeedDecisionIssues(context.Background(), &ghapi.Client{Token: cfg.Token}, home, cfg.RequestID, cfg.Repository, prodDir, tail)
		if syncErr != nil {
			_, _ = fmt.Fprintf(tail, "need-decision sync warning: %v\n", syncErr)
		}
		if err != nil && opened > 0 && perr == nil {
			_, _ = fmt.Fprintf(tail, "waiting for human decision on %d GitHub issue(s)\n", opened)
			return nil
		}
		return err

	case "poll-decisions":
		return cfg.pollDecisions(context.Background(), &ghapi.Client{Token: cfg.Token}, home, tail)

	case "progress-report":
		return runProgressReport(context.Background(), &ghapi.Client{Token: cfg.Token}, cfg, home, tail)

	case "release-merge":
		if prodDir == "" && cfg.RequestID != "" {
			prodDir, cfg.Project, cfg.Repository = resolveFromBound(home, cfg.RequestID, cfg.Project, cfg.Repository)
		}
		if err := cfg.prepareProjectRepo(prodDir); err != nil {
			return err
		}
		mainBranch := project.DefaultMainBranch
		delivering := []string{cfg.RequestID}
		if b, berr := release.BoundOf(home, cfg.RequestID); berr == nil {
			mainBranch = cmp.Or(b.Project.Branches.Main, mainBranch)
			if cs, _, cerr := release.CarriedBy(home, b.Repo); cerr == nil {
				for _, c := range cs {
					if !slices.Contains(delivering, c.Request) {
						delivering = append(delivering, c.Request)
					}
				}
			}
		}
		if err := cfg.runT12(tail, "release", "merge", "--home", cfg.HomeDir, "--conversation", cfg.RequestID, "--by", cfg.Acceptor); err != nil {
			return err
		}
		if err := cfg.pushProjectRepo(prodDir); err != nil {
			return err
		}
		commit, _ := runGit(cfg.gitEnv(), prodDir, "rev-parse", "--short", "refs/heads/"+mainBranch)
		if cerr := closeDeliveredIssues(context.Background(), &ghapi.Client{Token: cfg.Token}, home, cfg.Repository, delivering, mainBranch, commit, tail); cerr != nil {
			_, _ = fmt.Fprintf(tail, "closing the delivered issues: %v\n", cerr)
		}
		cfg.snapshotProject(cfg.Project, prodDir)
		return nil

	case "try-publish":
		// A short-lived test site on the factory's own account. The publish records its own outcome (live, refused with
		// its reason, or failed) in the database, which the conversation reads; nothing is pushed.
		if prodDir == "" && cfg.RequestID != "" {
			prodDir, cfg.Project, cfg.Repository = resolveFromBound(home, cfg.RequestID, cfg.Project, cfg.Repository)
		}
		if err := cfg.prepareProjectRepo(prodDir); err != nil {
			return err
		}
		return cfg.runT12(tail, "try", "publish", "--home", cfg.HomeDir, "--conversation", cfg.RequestID, "--by", cfg.Acceptor)

	case "config-set":
		if err := cfg.prepareProjectRepo(prodDir); err != nil {
			return err
		}
		if err := cfg.runT12(tail, "config", "set", "--repo", prodDir, "--home", cfg.HomeDir,
			"--key", cfg.Args["key"], "--value", cfg.Args["value"], "--by", cfg.Acceptor, "--why", cfg.Args["why"]); err != nil {
			return err
		}
		if err := cfg.pushProjectRepo(prodDir); err != nil {
			return err
		}
		cfg.snapshotProject(cfg.Project, prodDir)
		return nil

	case "config-decide":
		if err := cfg.prepareProjectRepo(prodDir); err != nil {
			return err
		}
		verb := cfg.Args["verb"]
		if err := cfg.runT12(tail, "config", verb, "--home", cfg.HomeDir,
			"--proposal", cfg.Args["proposal"], "--by", cfg.Acceptor, "--why", cfg.Args["why"], "--operator-checked"); err != nil {
			return err
		}
		if err := cfg.pushProjectRepo(prodDir); err != nil {
			return err
		}
		cfg.snapshotProject(cfg.Project, prodDir)
		return nil

	default:
		return fmt.Errorf("unknown cloud worker action %q", cfg.Action)
	}
}

// conversationRepo is where a conversation's project lives and which GitHub repository it is. A conversation started
// on an existing project carries only the project's name until it is confirmed, so the repository comes from the
// project itself; without it the worker never fetches the project and every git command in it fails.
func conversationRepo(home record.Home, conv rolecontext.Conversation, task cloudstate.AskTask, prodDir, repo string) (string, string) {
	if conv.ProjectDir != "" {
		prodDir = conv.ProjectDir
	}
	repo = cmp.Or(conv.Repository, task.Repository, repo)
	name := cmp.Or(conv.Project, task.Project)
	if name == "" {
		return prodDir, repo
	}
	if cp, ok, err := home.FindProjectByName(name); err == nil && ok {
		repo = cmp.Or(repo, cp.Repository)
		if prodDir == "" {
			prodDir = cmp.Or(cp.RepoDir, record.ProjectDir(home.Dir, name))
		}
	}
	return prodDir, repo
}

func resolveFromBound(home record.Home, reqID, prodName, repoSlug string) (string, string, string) {
	evs, err := home.Events(reqID)
	if err != nil {
		return record.ProjectDir(home.Dir, prodName), prodName, repoSlug
	}
	var boundRepo, boundGH string
	for _, ev := range evs {
		if ev.Type == record.EvProjectBound {
			boundRepo, _ = ev.Detail["repo"].(string)
			boundGH, _ = ev.Detail["github"].(string)
		}
	}
	if prodName == "" && boundRepo != "" {
		prodName = filepath.Base(boundRepo)
	}
	if repoSlug == "" {
		repoSlug = boundGH
	}
	if prodName != "" {
		return record.ProjectDir(home.Dir, prodName), prodName, repoSlug
	}
	return boundRepo, prodName, repoSlug
}

func resolveDecisionAssignees(prodDir string) []string {
	if prodDir != "" {
		if cfg, err := project.StagingConfig(prodDir); err == nil && len(cfg.Preferences.Decisions.Assignees) > 0 {
			return decisions.ParseAssignees(strings.Join(cfg.Preferences.Decisions.Assignees, ","))
		}
	}
	return decisions.ParseAssignees(os.Getenv("T12_DECISION_ASSIGNEES"))
}

// syncNeedDecisionIssues keeps one need-decision issue per lane that waits for a person: a lane that asks again
// (each worker round records a new question) reuses its open issue, and an open issue whose lane was answered or moved
// on is closed. It returns how many lanes wait on an issue.
func syncNeedDecisionIssues(ctx context.Context, client *ghapi.Client, home record.Home, reqID, repoSlug, prodDir string, tail io.Writer) (int, error) {
	if client == nil || reqID == "" || repoSlug == "" {
		return 0, nil
	}
	events, err := home.Events(reqID)
	if err != nil {
		return 0, err
	}
	pending := decisions.PendingQuestions(reqID, events)
	asked := slices.ContainsFunc(events, func(ev record.Event) bool { return ev.Type == decisions.EvDecisionIssueOpened })
	if len(pending) == 0 && !asked {
		return 0, nil
	}
	open, err := client.ListBoardIssues(ctx, repoSlug, "open")
	if err != nil {
		return 0, err
	}
	assignees := resolveDecisionAssignees(prodDir)
	waiting := 0
	for _, q := range pending {
		title, body := decisions.FormatIssue(decisions.Metadata{
			RequestID:   reqID,
			Lane:        q.Lane,
			Step:        q.Step,
			QuestionSeq: q.QuestionSeq,
		}, q.TaskTitle, q.Role, q.Question, q.Options, q.Recommended)
		num, ref, url := 0, "", ""
		if cur, ok := openDecisionIssue(open, reqID, q.Lane); ok {
			if !decisions.SameQuestion(cur.Body, body) {
				if err := client.UpdateIssue(ctx, repoSlug, cur.Number, ghapi.IssueUpdateOptions{Title: title, Body: body}); err != nil {
					return waiting, err
				}
				_ = client.CreateIssueComment(ctx, repoSlug, cur.Number, decisions.BotMarker+"\nThe task asked again with a different question; this issue now carries it.")
			}
			num, ref, url, title = cur.Number, cur.Ref, cur.URL, cmp.Or(title, cur.Title)
		} else {
			iss, err := client.CreateIssueWithOptions(ctx, repoSlug, ghapi.IssueCreateOptions{
				Title:     title,
				Body:      body,
				Labels:    []string{decisions.LabelNeedDecision},
				Assignees: assignees,
			})
			if err != nil {
				return waiting, err
			}
			num, ref, url, title = iss.Number, iss.Ref, iss.URL, iss.Title
			if tail != nil {
				_, _ = fmt.Fprintf(tail, "need-decision issue opened: %s (lane %s)\n", iss.URL, q.Lane)
			}
		}
		if _, err := home.Append(reqID, record.Event{
			Lane: q.Lane,
			Step: q.Step,
			Type: decisions.EvDecisionIssueOpened,
			Detail: map[string]any{
				"repo":         repoSlug,
				"number":       num,
				"ref":          ref,
				"url":          url,
				"title":        title,
				"question_seq": q.QuestionSeq,
				"assignees":    assignees,
			},
		}); err != nil {
			return waiting, err
		}
		waiting++
	}
	if waiting > 0 {
		if events, err = home.Events(reqID); err != nil {
			return waiting, err
		}
	}
	keep := map[int]bool{}
	for _, iss := range decisions.OpenDecisionIssues(reqID, events) {
		keep[iss.Number] = true
	}
	for _, iss := range open {
		meta, ok := decisions.ParseMetadata(iss.Body)
		if !ok || meta.RequestID != reqID || keep[iss.Number] {
			continue
		}
		_ = client.CreateIssueComment(ctx, repoSlug, iss.Number, decisions.BotMarker+"\nClosing this: the question was answered, or the task moved on.")
		if err := client.CloseIssue(ctx, repoSlug, iss.Number); err != nil {
			return waiting, err
		}
		if tail != nil {
			_, _ = fmt.Fprintf(tail, "need-decision issue closed: %s (lane %s)\n", iss.URL, meta.Lane)
		}
	}
	return waiting, nil
}

// openDecisionIssue is the newest open need-decision issue of a lane of the conversation.
func openDecisionIssue(open []ghapi.BoardIssue, reqID, lane string) (ghapi.BoardIssue, bool) {
	var best ghapi.BoardIssue
	for _, iss := range open {
		if meta, ok := decisions.ParseMetadata(iss.Body); ok && meta.RequestID == reqID && meta.Lane == lane && iss.Number > best.Number {
			best = iss
		}
	}
	return best, best.Number > 0
}

// closeDeliveredIssues closes the open issues of conversations a release delivered (plan, feature, lane and
// need-decision issues, found by the records and by the markers in the issue bodies) with a note naming where the
// work went. GitHub closes them itself when it sees the release pull request merge; this covers what that misses.
func closeDeliveredIssues(ctx context.Context, client *ghapi.Client, home record.Home, repoSlug string, reqs []string, mainBranch, commit string, tail io.Writer) error {
	if client == nil || repoSlug == "" {
		return nil
	}
	var delivered []string
	numbers := map[int]bool{}
	var prURL string
	for _, req := range reqs {
		events, err := home.Events(req)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(events, func(ev record.Event) bool { return ev.Type == record.EvDelivered }) {
			continue
		}
		delivered = append(delivered, req)
		for _, n := range issuelink.Numbers(events) {
			numbers[n] = true
		}
		for _, ev := range events {
			if u, _ := ev.Detail["url"].(string); ev.Type == record.EvReleasePR && u != "" {
				prURL = u
			}
		}
	}
	if len(delivered) == 0 {
		return nil
	}
	open, err := client.ListBoardIssues(ctx, repoSlug, "open")
	if err != nil {
		return err
	}
	note := decisions.BotMarker + "\nDelivered: this work is released to `" + mainBranch + "`"
	if prURL != "" {
		note += " in " + prURL
	}
	if commit != "" {
		note += " (commit `" + commit + "`)"
	}
	note += "."
	var firstErr error
	for _, iss := range open {
		if !numbers[iss.Number] && !slices.ContainsFunc(delivered, func(req string) bool { return kanban.OwnsIssue(iss.Body, req) }) {
			continue
		}
		_ = client.CreateIssueComment(ctx, repoSlug, iss.Number, note)
		upd := ghapi.IssueUpdateOptions{State: "closed"}
		if slices.ContainsFunc(iss.Labels, func(l string) bool { return strings.HasPrefix(l, "status:") }) {
			upd.Labels = kanban.MergeLabels(iss.Labels, "", kanban.StatusDone)
		}
		if err := client.UpdateIssue(ctx, repoSlug, iss.Number, upd); err != nil {
			firstErr = errors.Join(firstErr, fmt.Errorf("issue #%d: %w", iss.Number, err))
			continue
		}
		if tail != nil {
			_, _ = fmt.Fprintf(tail, "delivered issue closed: %s\n", iss.URL)
		}
	}
	return firstErr
}

func (c workerConfig) pollDecisions(ctx context.Context, client *ghapi.Client, home record.Home, tail *rollingTail) error {
	if client == nil {
		return nil
	}
	var reqIDs []string
	if c.RequestID != "" {
		reqIDs = []string{c.RequestID}
	} else {
		var err error
		reqIDs, err = home.Requests()
		if err != nil {
			return err
		}
	}
	var pushErr error
	for _, reqID := range reqIDs {
		events, err := home.Events(reqID)
		if err != nil {
			continue
		}
		open := decisions.OpenDecisionIssues(reqID, events)
		if len(open) == 0 {
			continue
		}
		prodDir, prodName, repoSlug := resolveFromBound(home, reqID, c.Project, c.Repository)
		var answeredAny bool
		for _, iss := range open {
			ref := iss.Ref
			if ref == "" && iss.Repo != "" && iss.Number > 0 {
				ref = fmt.Sprintf("%s#%d", iss.Repo, iss.Number)
			}
			if ref == "" {
				continue
			}
			live, err := client.ReadIssue(ctx, ref)
			if err != nil {
				_, _ = fmt.Fprintf(tail, "poll-decisions: read %s: %v\n", ref, err)
				continue
			}
			var replyAuthor, replyBody string
			for _, cm := range live.Comments {
				if decisions.IsHumanReply(cm.Author, "", cm.Body) {
					replyAuthor = cm.Author
					replyBody = cm.Body
					break
				}
			}
			if replyBody == "" {
				continue
			}
			resolved := decisions.ResolveReply(live.Body, replyBody)
			ack := fmt.Sprintf("%s\nRecorded decision from @%s and resuming lane `%s`.", decisions.BotMarker, replyAuthor, iss.Lane)
			_ = client.CreateIssueComment(ctx, cmp.Or(iss.Repo, live.Repo, repoSlug), live.Number, ack)
			_ = client.CloseIssue(ctx, cmp.Or(iss.Repo, live.Repo, repoSlug), live.Number)
			if _, err := home.Append(reqID, record.Event{
				Lane: iss.Lane,
				Step: iss.Step,
				Type: decisions.EvDecisionIssueResolved,
				Detail: map[string]any{
					"ref":          ref,
					"number":       live.Number,
					"question_seq": iss.QuestionSeq,
					"by":           "github:" + replyAuthor,
					"answer":       resolved,
				},
			}); err != nil {
				return err
			}
			if prodDir != "" && cmp.Or(repoSlug, iss.Repo) != "" {
				c.Repository = cmp.Or(repoSlug, iss.Repo)
				if err := c.prepareProjectRepo(prodDir); err != nil {
					return err
				}
			}
			runErr := c.runT12Live(tail, client, home, reqID, cmp.Or(repoSlug, iss.Repo), prodDir, "run", "--home", c.HomeDir, "--conversation", reqID, "--lane", iss.Lane, "--answer", resolved, "--by", "github:"+replyAuthor)
			stagingBranch := project.StagingBranchOf(prodDir)
			if kerr := syncKanbanAndLanePRs(ctx, client, home, reqID, cmp.Or(repoSlug, iss.Repo), prodDir, stagingBranch, c.gitEnv(), tail); kerr != nil {
				_, _ = fmt.Fprintf(tail, "kanban sync warning: %v\n", kerr)
			}
			if perr := c.pushProjectRepo(prodDir); perr != nil {
				_, _ = fmt.Fprintf(tail, "push failed: %v\n", perr)
				pushErr = errors.Join(pushErr, perr)
			}
			c.snapshotProject(prodName, prodDir)
			opened, syncErr := syncNeedDecisionIssues(ctx, client, home, reqID, cmp.Or(repoSlug, iss.Repo), prodDir, tail)
			if syncErr != nil {
				_, _ = fmt.Fprintf(tail, "need-decision sync warning: %v\n", syncErr)
			}
			if runErr != nil && opened == 0 {
				return runErr
			}
			answeredAny = true
		}
		_ = answeredAny
	}
	return pushErr
}

// kanbanSyncMu serializes every kanban sync of this worker process: the live loop during a run and the sync after it
// must not both open the issue of a lane.
var kanbanSyncMu sync.Mutex

// kanbanMilestones remembers the milestone numbers GitHub gave this process, so a sync does not ask again.
var kanbanMilestones sync.Map

// kanbanSyncInterval is how often the live loop brings the project's issues in step with a running factory.
var kanbanSyncInterval = 20 * time.Second

func milestoneNumber(ctx context.Context, client *ghapi.Client, repoSlug string, sprint int) int {
	title := kanban.SprintMilestoneTitle(sprint)
	key := client.BaseURL + "\x00" + repoSlug + "\x00" + title
	if n, ok := kanbanMilestones.Load(key); ok {
		return n.(int)
	}
	ms, err := client.EnsureMilestone(ctx, repoSlug, title, "")
	if err != nil || ms.Number <= 0 {
		return 0
	}
	kanbanMilestones.Store(key, ms.Number)
	return ms.Number
}

func reasonHash(reason string) string {
	if reason == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(reason))
	return hex.EncodeToString(sum[:8])
}

func pausedComment(reason string) string {
	quoted := "> " + strings.ReplaceAll(strings.TrimSpace(reason), "\n", "\n> ")
	return decisions.BotMarker + "\nThis task is on hold until a person answers or tries it again.\n\n" + quoted
}

// syncLaneIssues opens the issue of every task the factory has planned and moves its status label as the lane works.
func syncLaneIssues(ctx context.Context, client *ghapi.Client, home record.Home, reqID, repoSlug, prodDir, stagingBranch string, tail io.Writer) error {
	return syncKanban(ctx, client, home, reqID, repoSlug, prodDir, stagingBranch, nil, tail, false)
}

func syncKanbanAndLanePRs(ctx context.Context, client *ghapi.Client, home record.Home, reqID, repoSlug, prodDir, stagingBranch string, gitEnv []string, tail io.Writer) error {
	return syncKanban(ctx, client, home, reqID, repoSlug, prodDir, stagingBranch, gitEnv, tail, true)
}

func syncKanban(ctx context.Context, client *ghapi.Client, home record.Home, reqID, repoSlug, prodDir, stagingBranch string, gitEnv []string, tail io.Writer, withPRs bool) error {
	if client == nil || reqID == "" || repoSlug == "" {
		return nil
	}
	kanbanSyncMu.Lock()
	defer kanbanSyncMu.Unlock()
	stagingBranch = cmp.Or(strings.TrimSpace(stagingBranch), project.DefaultStagingBranch)
	tasks, err := orchestrator.Tasks(home, reqID)
	if err != nil || len(tasks) == 0 {
		return err
	}
	events, err := home.Events(reqID)
	if err != nil {
		return err
	}
	paused, _ := orchestrator.Paused(home, reqID)
	reports, _ := home.Reports(reqID)

	var changeID string
	planNumber := 0
	laneIssue := map[string]int{}
	laneIssueStatus := map[string]string{}
	laneReason := map[string]string{}
	lanePR := map[string]int{}
	lanePRMerged := map[string]bool{}
	var mergedEvents []record.Event
	mergedSet := map[string]bool{}

	for _, ev := range events {
		switch ev.Type {
		case record.EvProjectBound:
			if c, _ := ev.Detail["change"].(string); c != "" {
				changeID = c
			}
		case issuelink.EvIssueSynced:
			if kind, _ := ev.Detail["kind"].(string); kind == "plan" {
				if n, ok := ev.Detail["number"].(float64); ok {
					planNumber = int(n)
				}
			}
		case kanban.EvLaneIssueSynced:
			if n, ok := ev.Detail["number"].(float64); ok && n > 0 {
				laneIssue[ev.Lane] = int(n)
			}
			if st, _ := ev.Detail["status"].(string); st != "" {
				laneIssueStatus[ev.Lane] = st
			}
			laneReason[ev.Lane], _ = ev.Detail["reason_hash"].(string)
		case kanban.EvLanePROpened:
			if n, ok := ev.Detail["number"].(float64); ok && n > 0 {
				lanePR[ev.Lane] = int(n)
			}
		case kanban.EvLanePRMerged:
			lanePRMerged[ev.Lane] = true
		case record.EvMerged:
			if ev.Lane != "" {
				mergedSet[ev.Lane] = true
				mergedEvents = append(mergedEvents, ev)
			}
		}
	}

	var changePtr *spec.Change
	if prodDir != "" && changeID != "" {
		if ch, cerr := spec.LoadAt(prodDir, stagingBranch, changeID); cerr == nil {
			changePtr = &ch
		}
	}

	// The project's issues are listed at most once per sync, and only when a lane needs one opened or moved: to find
	// the issue of a lane whose record was lost, and to keep the labels a person added when a status label moves.
	var listed []ghapi.BoardIssue
	var listErr error
	didList := false
	listIssues := func() ([]ghapi.BoardIssue, error) {
		if !didList {
			didList = true
			listed, listErr = client.ListBoardIssues(ctx, repoSlug, "all")
		}
		return listed, listErr
	}

	tmpl := kanban.LoadIssueTemplate(prodDir)
	assignees := resolveDecisionAssignees(prodDir)
	taskByID := make(map[string]strategist.Task, len(tasks))
	for _, t := range tasks {
		taskByID[t.ID] = t
		status := kanban.DeriveLaneStatus(t.ID, events)
		reason, isPaused := paused[t.ID]
		if isPaused && status != kanban.StatusDone {
			status = kanban.StatusBlocked
			reason = cmp.Or(strings.TrimSpace(reason), "A person needs to answer before it can go on.")
		} else {
			reason = ""
		}
		hash := reasonHash(reason)
		sprint := max(t.Sprint, 1)

		num := laneIssue[t.ID]
		if num == 0 {
			all, lerr := listIssues()
			if lerr != nil {
				return lerr
			}
			if found, ok := kanban.FindLaneIssue(all, reqID, t.ID); ok {
				// The issue exists but its record was lost: take it over instead of opening a second one.
				num = found.Number
				laneIssue[t.ID] = num
			} else {
				title, body := kanban.RenderTaskIssue(tmpl, reqID, t, changePtr, planNumber)
				iss, cerr := client.CreateIssueWithOptions(ctx, repoSlug, ghapi.IssueCreateOptions{
					Title:     title,
					Body:      body,
					Labels:    kanban.MergeLabels(nil, t.Type, status),
					Assignees: assignees,
					Milestone: milestoneNumber(ctx, client, repoSlug, sprint),
				})
				if cerr != nil {
					return cerr
				}
				if _, aerr := home.Append(reqID, record.Event{
					Lane: t.ID,
					Type: kanban.EvLaneIssueSynced,
					Detail: map[string]any{
						"repo":      repoSlug,
						"number":    iss.Number,
						"ref":       iss.Ref,
						"url":       iss.URL,
						"title":     iss.Title,
						"status":    status,
						"milestone": kanban.SprintMilestoneTitle(sprint),
					},
				}); aerr != nil {
					return aerr
				}
				num = iss.Number
				laneIssue[t.ID] = num
				laneIssueStatus[t.ID] = status
				laneReason[t.ID] = ""
				if status == kanban.StatusDone {
					_ = client.UpdateIssue(ctx, repoSlug, num, ghapi.IssueUpdateOptions{State: "closed", Labels: kanban.MergeLabels(nil, t.Type, status)})
				}
				if tail != nil {
					_, _ = fmt.Fprintf(tail, "kanban issue opened: %s (lane %s, %s)\n", iss.URL, t.ID, status)
				}
			}
		}

		statusChanged := laneIssueStatus[t.ID] != status
		if !statusChanged && hash == laneReason[t.ID] {
			continue
		}
		if statusChanged {
			var existing []string
			if all, lerr := listIssues(); lerr == nil {
				for _, iss := range all {
					if iss.Number == num {
						existing = iss.Labels
						break
					}
				}
			}
			upd := ghapi.IssueUpdateOptions{Labels: kanban.MergeLabels(existing, t.Type, status), Milestone: milestoneNumber(ctx, client, repoSlug, sprint)}
			if status == kanban.StatusDone {
				upd.State = "closed"
			}
			if uerr := client.UpdateIssue(ctx, repoSlug, num, upd); uerr != nil {
				if tail != nil {
					_, _ = fmt.Fprintf(tail, "kanban issue #%d not updated: %v\n", num, uerr)
				}
				continue
			}
		}
		recorded := hash
		if reason != "" && hash != laneReason[t.ID] {
			if cerr := client.CreateIssueComment(ctx, repoSlug, num, pausedComment(reason)); cerr != nil {
				recorded = laneReason[t.ID]
				if tail != nil {
					_, _ = fmt.Fprintf(tail, "kanban issue #%d comment not posted: %v\n", num, cerr)
				}
			}
		}
		if !statusChanged && recorded == laneReason[t.ID] {
			continue
		}
		detail := map[string]any{"repo": repoSlug, "number": num, "status": status}
		if recorded != "" {
			detail["reason_hash"] = recorded
		}
		if _, aerr := home.Append(reqID, record.Event{Lane: t.ID, Type: kanban.EvLaneIssueSynced, Detail: detail}); aerr != nil {
			return aerr
		}
		laneIssueStatus[t.ID] = status
		laneReason[t.ID] = recorded
	}

	if !withPRs {
		return nil
	}

	if prodDir == "" {
		return nil
	}
	if _, err := os.Stat(filepath.Join(prodDir, ".git")); err != nil {
		return nil
	}

	for _, mev := range mergedEvents {
		lane := mev.Lane
		if lanePRMerged[lane] {
			continue
		}
		commit, _ := mev.Detail["commit"].(string)
		previous, _ := mev.Detail["previous"].(string)
		if commit == "" {
			continue
		}
		task, ok := taskByID[lane]
		if !ok {
			task = strategist.Task{ID: lane, Title: lane, Sprint: 1}
		}
		branch := "t12/" + reqID + "/" + lane
		if _, lerr := runGit(gitEnv, prodDir, "ls-remote", "--exit-code", "--heads", "origin", stagingBranch); lerr != nil && previous != "" {
			if _, perr := runGit(gitEnv, prodDir, "push", "origin", previous+":refs/heads/"+stagingBranch); perr != nil {
				return perr
			}
		}
		if _, perr := runGit(gitEnv, prodDir, "push", "--force", "origin", commit+":refs/heads/"+branch); perr != nil {
			return perr
		}
		if lanePR[lane] == 0 {
			prTitle, prBody := kanban.RenderLanePR(reqID, task, changePtr, laneIssue[lane], reports, true)
			pr, prErr := ensureLanePR(ctx, client, repoSlug, prTitle, prBody, branch, stagingBranch, false)
			if prErr != nil && tail != nil {
				_, _ = fmt.Fprintf(tail, "lane PR not opened for lane %s: %v\n", lane, prErr)
			}
			if prErr == nil && pr.Number > 0 {
				if _, aerr := home.Append(reqID, record.Event{
					Lane: lane,
					Type: kanban.EvLanePROpened,
					Detail: map[string]any{
						"repo":   repoSlug,
						"number": pr.Number,
						"url":    pr.URL,
						"head":   branch,
						"base":   stagingBranch,
					},
				}); aerr != nil {
					return aerr
				}
				lanePR[lane] = pr.Number
				if tail != nil {
					_, _ = fmt.Fprintf(tail, "lane PR opened: %s (lane %s -> %s)\n", pr.URL, lane, stagingBranch)
				}
			}
		}
		if _, perr := runGit(gitEnv, prodDir, "push", "origin", commit+":refs/heads/"+stagingBranch); perr != nil {
			return perr
		}
		if _, aerr := home.Append(reqID, record.Event{
			Lane: lane,
			Type: kanban.EvLanePRMerged,
			Detail: map[string]any{
				"repo":   repoSlug,
				"number": lanePR[lane],
				"head":   branch,
				"base":   stagingBranch,
				"commit": commit,
			},
		}); aerr != nil {
			return aerr
		}
		lanePRMerged[lane] = true
		if n := laneIssue[lane]; n > 0 {
			note := decisions.BotMarker + "\nMerged into `" + stagingBranch + "` as `" + shortSHA(commit) + "`"
			if lanePR[lane] > 0 {
				note += " (pull request #" + strconv.Itoa(lanePR[lane]) + ")"
			}
			_ = client.CreateIssueComment(ctx, repoSlug, n, note+".")
		}
	}

	for _, t := range tasks {
		if lanePRMerged[t.ID] || mergedSet[t.ID] {
			continue
		}
		branch := "t12/" + reqID + "/" + t.ID
		if _, err := runGit(gitEnv, prodDir, "rev-parse", "--verify", "refs/heads/"+branch); err != nil {
			continue
		}
		cnt, err := runGit(gitEnv, prodDir, "rev-list", "--count", stagingBranch+"..refs/heads/"+branch)
		if err != nil || cnt == "" || cnt == "0" {
			continue
		}
		if _, lerr := runGit(gitEnv, prodDir, "ls-remote", "--exit-code", "--heads", "origin", stagingBranch); lerr != nil {
			_, _ = runGit(gitEnv, prodDir, "push", "origin", "refs/heads/"+stagingBranch)
		}
		if _, perr := runGit(gitEnv, prodDir, "push", "--force", "origin", "refs/heads/"+branch); perr != nil {
			continue
		}
		status := kanban.DeriveLaneStatus(t.ID, events)
		draft := status != kanban.StatusInReview && status != kanban.StatusInQC
		prTitle, prBody := kanban.RenderLanePR(reqID, t, changePtr, laneIssue[t.ID], reports, false)
		if prNum := lanePR[t.ID]; prNum > 0 {
			_ = client.UpdatePullRequest(ctx, repoSlug, prNum, "", prBody, "")
		} else {
			pr, prErr := ensureLanePR(ctx, client, repoSlug, prTitle, prBody, branch, stagingBranch, draft)
			if prErr != nil && tail != nil {
				_, _ = fmt.Fprintf(tail, "lane PR not opened for lane %s: %v\n", t.ID, prErr)
			}
			if prErr == nil && pr.Number > 0 {
				if _, aerr := home.Append(reqID, record.Event{
					Lane: t.ID,
					Type: kanban.EvLanePROpened,
					Detail: map[string]any{
						"repo":   repoSlug,
						"number": pr.Number,
						"url":    pr.URL,
						"head":   branch,
						"base":   stagingBranch,
						"draft":  draft,
					},
				}); aerr != nil {
					return aerr
				}
				lanePR[t.ID] = pr.Number
				if tail != nil {
					_, _ = fmt.Fprintf(tail, "lane PR opened: %s (lane %s -> %s)\n", pr.URL, t.ID, stagingBranch)
				}
			}
		}
	}
	return nil
}

// lanePRAttempts and lanePRRetryDelay: GitHub may refuse a pull request for a branch that was pushed a moment ago
// (the head is not yet visible, or a rate limit), so opening one is tried again before the lane goes without it.
var (
	lanePRAttempts   = 3
	lanePRRetryDelay = 2 * time.Second
)

func shortSHA(sha string) string {
	return sha[:min(len(sha), 12)]
}

func ensureLanePR(ctx context.Context, client *ghapi.Client, repoSlug, title, body, head, base string, draft bool) (ghapi.PullRequest, error) {
	var err error
	for attempt := range lanePRAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ghapi.PullRequest{}, ctx.Err()
			case <-time.After(lanePRRetryDelay * time.Duration(attempt)):
			}
		}
		var pr ghapi.PullRequest
		if pr, err = openLanePR(ctx, client, repoSlug, title, body, head, base, draft); err == nil {
			return pr, nil
		}
	}
	return ghapi.PullRequest{}, err
}

func openLanePR(ctx context.Context, client *ghapi.Client, repoSlug, title, body, head, base string, draft bool) (ghapi.PullRequest, error) {
	pr, err := client.CreatePullRequest(ctx, repoSlug, ghapi.PullRequestCreateOptions{
		Title: title,
		Body:  body,
		Head:  head,
		Base:  base,
		Draft: draft,
	})
	if err == nil {
		return pr, nil
	}
	var gerr *ghcli.Error
	if errors.As(err, &gerr) && gerr.Kind == ghcli.KindInvalid {
		existing, lerr := client.ListPullRequests(ctx, repoSlug, "open", head, base)
		if lerr == nil && len(existing) > 0 {
			_ = client.UpdatePullRequest(ctx, repoSlug, existing[0].Number, title, body, "")
			return existing[0], nil
		}
	}
	return ghapi.PullRequest{}, err
}

func runProgressReport(ctx context.Context, client *ghapi.Client, cfg workerConfig, home record.Home, tail io.Writer) error {
	if client == nil {
		return errors.New("github client is required for progress-report")
	}
	repoSlug := cfg.Repository
	if repoSlug == "" && cfg.RequestID != "" {
		_, _, repoSlug = resolveFromBound(home, cfg.RequestID, cfg.Project, cfg.Repository)
	}
	if repoSlug == "" && cfg.Project != "" {
		if cp, ok, perr := home.FindProjectByName(cfg.Project); perr == nil && ok {
			repoSlug = cp.Repository
		}
	}
	if repoSlug == "" {
		return errors.New("repository is required for progress-report")
	}
	issues, err := client.ListBoardIssues(ctx, repoSlug, "all")
	if err != nil {
		return err
	}
	prs, err := client.ListPullRequests(ctx, repoSlug, "all", "", "")
	if err != nil {
		return err
	}
	md := kanban.BuildProgressReport(repoSlug, issues, prs).RenderMarkdown()
	if tail != nil {
		_, _ = fmt.Fprint(tail, md)
	}
	safeRepo := strings.ReplaceAll(strings.TrimSpace(repoSlug), "/", "-")
	name := cmp.Or(cfg.RequestID, safeRepo, "latest") + ".md"
	if _, err := home.WriteFile("reports", name, []byte(md)); err != nil {
		return err
	}
	if numStr := strings.TrimSpace(cfg.Args["comment_issue"]); numStr != "" {
		if num, perr := strconv.Atoi(numStr); perr == nil && num > 0 {
			if cerr := client.CreateIssueComment(ctx, repoSlug, num, md); cerr != nil {
				return cerr
			}
		}
	}
	return nil
}
