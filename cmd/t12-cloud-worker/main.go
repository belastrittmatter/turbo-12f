package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghcli"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/backend"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/decisions"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghstate"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/kanban"
	"github.com/huyle-gradion/turbo-12f/internal/migrate"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type workerConfig struct {
	Token       string
	Environment string
	StateRepo   string
	StateBranch string
	HomeDir     string
	T12Bin      string
	Action      string
	RequestID   string
	Project     string
	Repository  string
	Acceptor    string
	JobKey      string
	Args        map[string]string
	RunID       int64
	HTMLURL     string
	AskPass     string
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
		r.lines = append(r.lines, line)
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

func main() {
	if err := runMain(); err != nil {
		fmt.Fprintln(os.Stderr, "t12-cloud-worker:", err)
		os.Exit(1)
	}
}

func loadConfig() (workerConfig, error) {
	token := strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
	stateRepo := strings.TrimSpace(os.Getenv("T12_STATE_REPO"))
	if token == "" || stateRepo == "" {
		return workerConfig{}, fmt.Errorf("GITHUB_TOKEN and T12_STATE_REPO are required")
	}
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
		Token:       token,
		Environment: cmp.Or(strings.TrimSpace(os.Getenv("T12_ENV")), "production"),
		StateRepo:   stateRepo,
		StateBranch: cmp.Or(strings.TrimSpace(os.Getenv("T12_STATE_BRANCH")), "main"),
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

func (c workerConfig) cloneStateRepo() error {
	env := c.gitEnv()
	url := "https://github.com/" + c.StateRepo + ".git"
	if err := os.RemoveAll(c.HomeDir); err != nil {
		return err
	}
	_, err := runGit(env, "", "clone", "--branch", c.StateBranch, "--single-branch", url, c.HomeDir)
	if err != nil {
		if err := os.MkdirAll(c.HomeDir, 0o700); err != nil {
			return err
		}
		if _, ierr := runGit(env, c.HomeDir, "init", "-b", c.StateBranch); ierr != nil {
			return ierr
		}
		if _, rerr := runGit(env, c.HomeDir, "remote", "add", "origin", url); rerr != nil {
			return rerr
		}
	}
	_, _ = runGit(env, c.HomeDir, "config", "user.name", "t12-cloud-worker")
	_, _ = runGit(env, c.HomeDir, "config", "user.email", "t12-cloud-worker@users.noreply.github.com")
	gi := filepath.Join(c.HomeDir, ".gitignore")
	if _, err := os.Stat(gi); os.IsNotExist(err) {
		if err := os.WriteFile(gi, []byte(ghstate.DefaultGitignore), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func (c workerConfig) syncStateRepo(mu *sync.Mutex, message string) error {
	mu.Lock()
	defer mu.Unlock()
	env := c.gitEnv()
	for _, dir := range []string{"requests", "access", "cloud", "projects", "release", "proposals", "decisions", "observer", "sre", "deslop", "reports"} {
		p := filepath.Join(c.HomeDir, dir)
		if _, err := os.Stat(p); err == nil {
			_, _ = runGit(env, c.HomeDir, "add", "-A", dir)
		}
	}
	for _, f := range []string{".gitignore", "projects.json", migrate.MarkerFile} {
		p := filepath.Join(c.HomeDir, f)
		if _, err := os.Stat(p); err == nil {
			_, _ = runGit(env, c.HomeDir, "add", f)
		}
	}
	// What the layout migration moved away is staged as a deletion; `add -A` of a path that is gone from the
	// tree records it, and of one that never was fails harmlessly.
	for _, gone := range migrate.LegacyPaths {
		_, _ = runGit(env, c.HomeDir, "add", "-A", "--", gone)
	}
	status, err := runGit(env, c.HomeDir, "status", "--porcelain")
	if err != nil {
		return err
	}
	if strings.TrimSpace(status) == "" {
		return nil
	}
	if _, err := runGit(env, c.HomeDir, "commit", "-m", message); err != nil {
		return err
	}
	for attempt := 0; attempt < 4; attempt++ {
		if _, err := runGit(env, c.HomeDir, "push", "origin", c.StateBranch); err == nil {
			return nil
		}
		if _, err := runGit(env, c.HomeDir, "pull", "--rebase", "-X", "ours", "origin", c.StateBranch); err != nil {
			_, _ = runGit(env, c.HomeDir, "rebase", "--abort")
			return err
		}
	}
	return fmt.Errorf("failed to push state repo after retries")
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
			return err
		}
	} else {
		if _, err := runGit(env, prodDir, "fetch", "--all", "--prune"); err != nil {
			return err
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

func (c workerConfig) pushProjectRepo(prodDir string) error {
	if c.Repository == "" || prodDir == "" {
		return nil
	}
	if _, err := os.Stat(filepath.Join(prodDir, ".git")); err != nil {
		return nil
	}
	env := c.gitEnv()
	var refs []string
	for _, b := range []string{"main", "master", "staging", "t12-staging"} {
		if _, err := runGit(env, prodDir, "rev-parse", "--verify", "refs/heads/"+b); err == nil {
			refs = append(refs, "refs/heads/"+b)
		}
	}
	if len(refs) == 0 {
		return nil
	}
	args := append([]string{"push", "origin"}, refs...)
	_, err := runGit(env, prodDir, args...)
	return err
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
	_ = backend.WriteProjectSnapshot(c.HomeDir, prodName, pj, pr, strings.TrimSpace(string(treeRaw)))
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

func (c workerConfig) workerEnv() []string {
	var mode struct {
		Mode string `json:"mode"`
	}
	_ = store.LoadJSON(filepath.Join(c.HomeDir, "access", "mode.json"), &mode)
	var rm project.RoleModel
	var rmPtr *project.RoleModel
	if store.LoadJSON(filepath.Join(c.HomeDir, "access", "agent.json"), &rm) == nil && rm.Harness != "" {
		rmPtr = &rm
	}
	return filterWorkerEnv(os.Environ(), c.HomeDir, c.AskPass, c.Token, rmPtr, mode.Mode)
}

func (c workerConfig) loadAskTaskWithRetry() (backend.AskTask, error) {
	task, ok, err := backend.LoadAskTask(c.HomeDir, c.JobKey)
	if err != nil {
		return backend.AskTask{}, err
	}
	if ok {
		return task, nil
	}
	time.Sleep(2 * time.Second)
	_, _ = runGit(c.gitEnv(), c.HomeDir, "pull", "--rebase", "origin", c.StateBranch)
	task, ok, err = backend.LoadAskTask(c.HomeDir, c.JobKey)
	if err != nil {
		return backend.AskTask{}, err
	}
	if !ok {
		return backend.AskTask{}, fmt.Errorf("missing cloud ask task %s", c.JobKey)
	}
	return task, nil
}

func (c workerConfig) buildContextOptions(task backend.AskTask, prodDir string) rolecontext.Options {
	rm := project.HostRoleModel()
	var accessAgent project.RoleModel
	if store.LoadJSON(filepath.Join(c.HomeDir, "access", "agent.json"), &accessAgent) == nil && accessAgent.Harness != "" {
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
	realHome, _ := os.UserHomeDir()
	imgs := make([]string, 0, len(task.Images))
	for _, rel := range task.Images {
		imgs = append(imgs, filepath.Join(c.HomeDir, filepath.FromSlash(rel)))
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
		Images:        imgs,
		RealHome:      realHome,
		Environ:       c.workerEnv(),
	}
	if prodDir != "" {
		if _, err := project.StagingConfig(prodDir); err == nil {
			opts.ProjectDir = prodDir
		}
	}
	return opts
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

func runMain() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	askpass, cleanup, err := makeAskPass(cfg.Token)
	if err != nil {
		return err
	}
	defer cleanup()
	cfg.AskPass = askpass

	if err := cfg.cloneStateRepo(); err != nil {
		return err
	}
	if err := migrate.Home(cfg.HomeDir); err != nil {
		return err
	}
	home, err := record.Open(cfg.HomeDir)
	if err != nil {
		return err
	}

	var syncMu sync.Mutex
	rec, ok, _ := backend.LoadJob(cfg.HomeDir, cfg.JobKey)
	if !ok {
		rec = backend.JobRecord{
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
	_ = backend.SaveJob(cfg.HomeDir, rec)
	_ = cfg.syncStateRepo(&syncMu, "t12-worker: start "+cfg.Action)

	tail := &rollingTail{}
	stopTicker := make(chan struct{})
	var tickerWG sync.WaitGroup
	tickerWG.Add(1)
	go func() {
		defer tickerWG.Done()
		tk := time.NewTicker(20 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-stopTicker:
				return
			case <-tk.C:
				rec.Lines = tail.snapshot()
				_ = backend.SaveJob(cfg.HomeDir, rec)
				_ = cfg.syncStateRepo(&syncMu, "t12-worker: checkpoint "+cfg.Action)
			}
		}
	}()

	execErr := executeAction(cfg, home, &rec, tail)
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
	_ = backend.SaveJob(cfg.HomeDir, rec)
	if serr := cfg.syncStateRepo(&syncMu, "t12-worker: finish "+cfg.Action); serr != nil && execErr == nil {
		return serr
	}
	return execErr
}

func executeAction(cfg workerConfig, home record.Home, rec *backend.JobRecord, tail *rollingTail) error {
	prodDir := ""
	if cfg.Project != "" {
		prodDir = record.ProjectDir(cfg.HomeDir, cfg.Project)
	}
	switch cfg.Action {
	case "ask":
		task, err := cfg.loadAskTaskWithRetry()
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
		if prodDir == "" && prodName != "" {
			prodDir = record.ProjectDir(cfg.HomeDir, prodName)
		}
		if repoSlug != "" && prodDir != "" {
			cfg.Repository = repoSlug
			if err := cfg.prepareProjectRepo(prodDir); err != nil {
				return err
			}
		}
		res, err := rolecontext.Start(home, task.RequestID, task.Text, cfg.buildContextOptions(task, prodDir))
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(tail, "conversation: %s (turn %d)\n", res.Request, res.Turn)
		return backend.ClearAskTask(cfg.HomeDir, cfg.JobKey)

	case "answer":
		task, err := cfg.loadAskTaskWithRetry()
		if err != nil {
			return err
		}
		if conv, verr := rolecontext.View(home, task.RequestID); verr == nil {
			if conv.ProjectDir != "" {
				prodDir = conv.ProjectDir
			}
			cfg.Repository = cmp.Or(conv.Repository, task.Repository, cfg.Repository)
		}
		if cfg.Repository != "" && prodDir != "" {
			if err := cfg.prepareProjectRepo(prodDir); err != nil {
				return err
			}
		}
		res, err := rolecontext.Answer(home, task.RequestID, task.Text, cfg.buildContextOptions(task, prodDir))
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(tail, "conversation: %s (turn %d)\n", res.Request, res.Turn)
		return backend.ClearAskTask(cfg.HomeDir, cfg.JobKey)

	case "issues":
		task, err := cfg.loadAskTaskWithRetry()
		if err != nil {
			return err
		}
		if conv, verr := rolecontext.View(home, task.RequestID); verr == nil {
			if conv.ProjectDir != "" {
				prodDir = conv.ProjectDir
			}
			cfg.Repository = cmp.Or(conv.Repository, task.Repository, cfg.Repository)
		}
		if cfg.Repository != "" && prodDir != "" {
			if err := cfg.prepareProjectRepo(prodDir); err != nil {
				return err
			}
		}
		res, err := rolecontext.UpdateIssues(home, task.RequestID, task.Issues, task.Note, cfg.buildContextOptions(task, prodDir))
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(tail, "conversation: %s issues updated (turn %d)\n", res.Request, res.Turn)
		return backend.ClearAskTask(cfg.HomeDir, cfg.JobKey)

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
		if cfg.Repository == "" && cfg.Project != "" && os.Getenv("T12_GITHUB_OWNER") != "" {
			gh := &ghapi.Client{Token: cfg.Token}
			created, err := gh.CreateRepo(context.Background(), os.Getenv("T12_GITHUB_OWNER"), cfg.Project, true, false)
			if err == nil {
				cfg.Repository = created.FullName
			}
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
		if _, _, syncErr := backend.SyncPlanIssues(context.Background(), &ghapi.Client{Token: cfg.Token}, home, cfg.RequestID, cfg.Project, cfg.Repository, os.Getenv("T12_GITHUB_OWNER"), cfg.Acceptor); syncErr != nil {
			_, _ = fmt.Fprintf(tail, "github sync warning: %v\n", syncErr)
		}
		cfg.snapshotProject(cfg.Project, prodDir)
		if cfg.Args["autostart"] == "1" {
			rec.Action = "run"
			runRec := backend.JobRecord{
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
			_ = backend.SaveJob(cfg.HomeDir, runRec)
			runArgs := []string{"run", "--home", cfg.HomeDir, "--conversation", cfg.RequestID}
			if sprint := strings.TrimSpace(cfg.Args["sprint"]); sprint != "" {
				runArgs = append(runArgs, "--sprint", sprint)
			}
			err := cfg.runT12(tail, runArgs...)
			runRec.EndedAt = time.Now().Unix()
			runRec.Status = "completed"
			runRec.Lines = tail.snapshot()
			if err != nil {
				runRec.Conclusion = "failure"
				runRec.Error = err.Error()
			} else {
				runRec.Conclusion = "success"
			}
			_ = backend.SaveJob(cfg.HomeDir, runRec)
			stagingBranch := project.StagingBranchOf(prodDir)
			if kerr := syncKanbanAndLanePRs(context.Background(), &ghapi.Client{Token: cfg.Token}, home, cfg.RequestID, cfg.Repository, prodDir, stagingBranch, cfg.gitEnv(), tail); kerr != nil {
				_, _ = fmt.Fprintf(tail, "kanban sync warning: %v\n", kerr)
			}
			_ = cfg.pushProjectRepo(prodDir)
			cfg.snapshotProject(cfg.Project, prodDir)
			opened, syncErr := syncNeedDecisionIssues(context.Background(), &ghapi.Client{Token: cfg.Token}, home, cfg.RequestID, cfg.Repository, prodDir, tail)
			if syncErr != nil {
				_, _ = fmt.Fprintf(tail, "need-decision sync warning: %v\n", syncErr)
			}
			if err != nil && opened > 0 {
				runRec.Conclusion = "success"
				runRec.Error = ""
				_ = backend.SaveJob(cfg.HomeDir, runRec)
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
		if err := cfg.prepareProjectRepo(prodDir); err != nil {
			return err
		}
		args := []string{"run", "--home", cfg.HomeDir, "--conversation", cfg.RequestID}
		if lane := cfg.Args["lane"]; lane != "" {
			args = append(args, "--lane", lane)
		}
		if ans := cfg.Args["answer"]; ans != "" {
			args = append(args, "--answer", ans)
		}
		if by := cfg.Args["by"]; by != "" {
			args = append(args, "--by", by)
		}
		if sprint := strings.TrimSpace(cfg.Args["sprint"]); sprint != "" {
			args = append(args, "--sprint", sprint)
		}
		err := cfg.runT12(tail, args...)
		stagingBranch := project.StagingBranchOf(prodDir)
		if kerr := syncKanbanAndLanePRs(context.Background(), &ghapi.Client{Token: cfg.Token}, home, cfg.RequestID, cfg.Repository, prodDir, stagingBranch, cfg.gitEnv(), tail); kerr != nil {
			_, _ = fmt.Fprintf(tail, "kanban sync warning: %v\n", kerr)
		}
		_ = cfg.pushProjectRepo(prodDir)
		cfg.snapshotProject(cfg.Project, prodDir)
		opened, syncErr := syncNeedDecisionIssues(context.Background(), &ghapi.Client{Token: cfg.Token}, home, cfg.RequestID, cfg.Repository, prodDir, tail)
		if syncErr != nil {
			_, _ = fmt.Fprintf(tail, "need-decision sync warning: %v\n", syncErr)
		}
		if err != nil && opened > 0 {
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
		if err := cfg.runT12(tail, "release", "merge", "--home", cfg.HomeDir, "--conversation", cfg.RequestID, "--by", cfg.Acceptor); err != nil {
			return err
		}
		if err := cfg.pushProjectRepo(prodDir); err != nil {
			return err
		}
		cfg.snapshotProject(cfg.Project, prodDir)
		return nil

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

func syncNeedDecisionIssues(ctx context.Context, client *ghapi.Client, home record.Home, reqID, repoSlug, prodDir string, tail io.Writer) (int, error) {
	if client == nil || reqID == "" || repoSlug == "" {
		return 0, nil
	}
	events, err := home.Events(reqID)
	if err != nil {
		return 0, err
	}
	pending := decisions.PendingQuestions(reqID, events)
	if len(pending) == 0 {
		return 0, nil
	}
	assignees := resolveDecisionAssignees(prodDir)
	opened := 0
	for _, q := range pending {
		title, body := decisions.FormatIssue(decisions.Metadata{
			RequestID:   reqID,
			Lane:        q.Lane,
			Step:        q.Step,
			QuestionSeq: q.QuestionSeq,
		}, q.TaskTitle, q.Role, q.Question, q.Options, q.Recommended)
		iss, err := client.CreateIssueWithOptions(ctx, repoSlug, ghapi.IssueCreateOptions{
			Title:     title,
			Body:      body,
			Labels:    []string{decisions.LabelNeedDecision},
			Assignees: assignees,
		})
		if err != nil {
			return opened, err
		}
		if _, err := home.Append(reqID, record.Event{
			Lane: q.Lane,
			Step: q.Step,
			Type: decisions.EvDecisionIssueOpened,
			Detail: map[string]any{
				"repo":         repoSlug,
				"number":       iss.Number,
				"ref":          iss.Ref,
				"url":          iss.URL,
				"title":        iss.Title,
				"question_seq": q.QuestionSeq,
				"assignees":    assignees,
			},
		}); err != nil {
			return opened, err
		}
		opened++
		if tail != nil {
			_, _ = fmt.Fprintf(tail, "need-decision issue opened: %s (lane %s)\n", iss.URL, q.Lane)
		}
	}
	return opened, nil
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
			runErr := c.runT12(tail, "run", "--home", c.HomeDir, "--conversation", reqID, "--lane", iss.Lane, "--answer", resolved, "--by", "github:"+replyAuthor)
			stagingBranch := project.StagingBranchOf(prodDir)
			if kerr := syncKanbanAndLanePRs(ctx, client, home, reqID, cmp.Or(repoSlug, iss.Repo), prodDir, stagingBranch, c.gitEnv(), tail); kerr != nil {
				_, _ = fmt.Fprintf(tail, "kanban sync warning: %v\n", kerr)
			}
			_ = c.pushProjectRepo(prodDir)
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
	return nil
}

func syncKanbanAndLanePRs(ctx context.Context, client *ghapi.Client, home record.Home, reqID, repoSlug, prodDir, stagingBranch string, gitEnv []string, tail io.Writer) error {
	if client == nil || reqID == "" || repoSlug == "" {
		return nil
	}
	stagingBranch = cmp.Or(strings.TrimSpace(stagingBranch), project.DefaultStagingBranch)
	tasks, err := orchestrator.Tasks(home, reqID)
	if err != nil || len(tasks) == 0 {
		return err
	}
	events, err := home.Events(reqID)
	if err != nil {
		return err
	}
	reports, _ := home.Reports(reqID)

	var changeID string
	planNumber := 0
	laneIssue := map[string]int{}
	laneIssueStatus := map[string]string{}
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
		case "github-issue-synced":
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

	milestones := map[int]int{}
	for _, t := range tasks {
		sp := max(t.Sprint, 1)
		if _, seen := milestones[sp]; seen {
			continue
		}
		ms, merr := client.EnsureMilestone(ctx, repoSlug, kanban.SprintMilestoneTitle(sp), "")
		if merr == nil && ms.Number > 0 {
			milestones[sp] = ms.Number
		}
	}

	tmpl := kanban.LoadIssueTemplate(prodDir)
	assignees := resolveDecisionAssignees(prodDir)
	taskByID := make(map[string]strategist.Task, len(tasks))
	for _, t := range tasks {
		taskByID[t.ID] = t
		status := kanban.DeriveLaneStatus(t.ID, events)
		labels := kanban.MergeLabels(nil, t.Type, status)
		msNum := milestones[max(t.Sprint, 1)]

		if num := laneIssue[t.ID]; num == 0 {
			title, body := kanban.RenderTaskIssue(tmpl, reqID, t, changePtr, planNumber)
			iss, cerr := client.CreateIssueWithOptions(ctx, repoSlug, ghapi.IssueCreateOptions{
				Title:     title,
				Body:      body,
				Labels:    labels,
				Assignees: assignees,
				Milestone: msNum,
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
					"milestone": kanban.SprintMilestoneTitle(max(t.Sprint, 1)),
				},
			}); aerr != nil {
				return aerr
			}
			laneIssue[t.ID] = iss.Number
			laneIssueStatus[t.ID] = status
			if status == kanban.StatusDone {
				_ = client.UpdateIssue(ctx, repoSlug, iss.Number, ghapi.IssueUpdateOptions{State: "closed", Labels: labels})
			}
			if tail != nil {
				_, _ = fmt.Fprintf(tail, "kanban issue opened: %s (lane %s, %s)\n", iss.URL, t.ID, status)
			}
		} else if laneIssueStatus[t.ID] != status {
			upd := ghapi.IssueUpdateOptions{Labels: labels, Milestone: msNum}
			if status == kanban.StatusDone {
				upd.State = "closed"
			}
			if uerr := client.UpdateIssue(ctx, repoSlug, num, upd); uerr == nil {
				if _, aerr := home.Append(reqID, record.Event{
					Lane: t.ID,
					Type: kanban.EvLaneIssueSynced,
					Detail: map[string]any{
						"repo":   repoSlug,
						"number": num,
						"status": status,
					},
				}); aerr != nil {
					return aerr
				}
				laneIssueStatus[t.ID] = status
			}
		}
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

func ensureLanePR(ctx context.Context, client *ghapi.Client, repoSlug, title, body, head, base string, draft bool) (ghapi.PullRequest, error) {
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
	reportsDir := filepath.Join(cfg.HomeDir, "reports")
	if err := os.MkdirAll(reportsDir, 0o700); err != nil {
		return err
	}
	safeRepo := strings.ReplaceAll(strings.TrimSpace(repoSlug), "/", "-")
	name := cmp.Or(cfg.RequestID, safeRepo, "latest") + ".md"
	if err := os.WriteFile(filepath.Join(reportsDir, name), []byte(md), 0o600); err != nil {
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
