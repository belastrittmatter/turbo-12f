package devops

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

const defaultCommandTimeout = 10 * time.Minute

// deployTargetStep is the step whose commands run with the project's production variables.
const deployTargetStep = "deploy-dry-run"

const InstallTimeoutRetries = 2

var toolEnv = map[string]string{
	"CI":                         "1",
	"NO_COLOR":                   "1",
	"WRANGLER_SEND_METRICS":      "false",
	"npm_config_update_notifier": "false",
	"npm_config_fund":            "false",
	"npm_config_audit":           "false",
}

type session struct {
	home         record.Home
	request      string
	lane         string
	taskID       string
	env          map[string]string
	adapter      string
	image        string
	timeout      time.Duration
	started      time.Time
	evidence     []record.Ref
	stamp        string
	step         string
	sandboxReady bool
	stepStarted  bool
}

func newHostSession(home record.Home, request, lane, step string, timeout time.Duration) *session {
	if timeout <= 0 {
		timeout = defaultCommandTimeout
	}
	taskID := "devops-" + step + "-" + request
	if lane != "" {
		taskID += "-" + lane
	}
	now := time.Now()
	return &session{home: home, request: request, lane: lane, step: step, taskID: taskID,
		timeout: timeout, started: now.UTC(), stamp: fmt.Sprintf("%s-%03d", now.UTC().Format("20060102-150405"), now.Nanosecond()/1e6)}
}

func (s *session) startStep() error {
	if s.stepStarted {
		return nil
	}
	if err := s.home.StepStarted(s.request, s.lane, s.step); err != nil {
		return err
	}
	s.stepStarted = true
	return nil
}

func progress(format string, args ...any) {
	if os.Getenv("T12_UI_PROGRESS") == "1" {
		fmt.Fprintf(os.Stdout, format+"\n", args...)
	}
}

func (s *session) initSandbox(adapter, image string) error {
	if s.sandboxReady {
		return nil
	}
	resolved, resolvedImage, err := sandbox.ResolveAdapter(sandbox.OSHost, adapter, image)
	if err != nil {
		return err
	}
	env, err := sandbox.VerificationEnv(s.home.Dir, s.taskID)
	if err != nil {
		return err
	}
	maps.Copy(env, toolEnv)
	if err := s.injectProjectEnv(env); err != nil {
		_ = sandbox.RemoveTempDir(s.home.Dir, s.taskID)
		return err
	}
	cache := filepath.Join(env["HOME"], ".npm")
	if resolved != "docker" {
		cache = filepath.Join(s.home.Dir, "cache", "npm")
	}
	if err := os.MkdirAll(cache, 0o700); err != nil {
		_ = sandbox.RemoveTempDir(s.home.Dir, s.taskID)
		return err
	}
	env["npm_config_cache"] = cache
	s.env = env
	s.adapter = resolved
	s.image = resolvedImage
	s.sandboxReady = true
	return nil
}

func newSession(home record.Home, request, lane, step, adapter, image string, timeout time.Duration) (*session, error) {
	s := newHostSession(home, request, lane, step, timeout)
	if err := s.initSandbox(adapter, image); err != nil {
		return nil, err
	}
	if err := s.startStep(); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

func (s *session) close() {
	if s.sandboxReady {
		_ = sandbox.RemoveTempDir(s.home.Dir, s.taskID)
	}
}

// injectProjectEnv puts the project's saved variables into the environment of this session's
// commands: the production ones for the deploy step, the development ones for every other step.
// The runner scrubs their values from the output it records, so they never reach the evidence.
func (s *session) injectProjectEnv(env map[string]string) error {
	environment := projectenv.Development
	if s.step == deployTargetStep {
		environment = projectenv.Production
	}
	return projectenv.Open(s.home).InjectForRequest(env, s.request, environment)
}

func (s *session) checkoutDir(step string) string {
	if s.lane != "" {
		step += "-" + s.lane
	}
	return filepath.Join(s.home.Dir, "checkouts", s.request, step)
}

func (s *session) checkout(repoDir, step, commit string) (string, func(), error) {
	dir := s.checkoutDir(step)
	remove, err := gitio.Exec.DetachedCheckout(repoDir, dir, commit)
	if err != nil {
		return "", nil, fmt.Errorf("cannot check out %s: %v", commit, err)
	}
	return dir, remove, nil
}

type ran struct {
	Name     string
	Obs      runner.Observation
	Ref      record.Ref
	Cached   bool
	Warnings []string
}

func (r ran) ok() bool { return r.Obs.ExitCode == 0 && !r.Obs.TimedOut }

func (s *session) host(name, dir string, argv []string) (ran, error) {
	obs, err := runner.Run(runner.Spec{Argv: argv, Dir: dir, Timeout: s.timeout, Env: s.env})
	return s.record(name, argv, obs, err)
}

func (s *session) install(dir string, argv []string, timeout time.Duration) (ran, error) {
	if timeout <= 0 {
		timeout = s.timeout
	}
	spec := runner.Spec{Argv: argv, Dir: dir, Timeout: timeout, Env: s.env}
	if s.adapter == "docker" {
		spec.Sandbox = &runner.Sandbox{Worktree: dir, VerifyHome: s.env["HOME"], TempDir: s.env["TMPDIR"], Adapter: s.adapter, Image: s.image, Network: true}
	} else {
		spec.Env = maps.Clone(s.env)
		spec.Env["npm_config_ignore_scripts"] = "true"
	}
	obs, err := runner.Run(spec)
	return s.record("install", argv, obs, err)
}

func (s *session) where() string {
	if s.adapter == "docker" {
		return "in the docker image " + s.image
	}
	return "on the host"
}

func (s *session) caged(name, dir string, argv []string) (ran, error) {
	obs, err := runner.Run(runner.Spec{Argv: argv, Dir: dir, Timeout: s.timeout, Env: s.env,
		Sandbox: &runner.Sandbox{Worktree: dir, VerifyHome: s.env["HOME"], TempDir: s.env["TMPDIR"], Adapter: s.adapter, Image: s.image}})
	return s.record(name, argv, obs, err)
}

func (s *session) record(name string, argv []string, obs runner.Observation, err error) (ran, error) {
	r := ran{Name: name, Obs: obs}
	if len(r.Obs.Argv) == 0 {
		r.Obs.Argv = append([]string(nil), argv...)
	}
	if err != nil {
		r.Obs.ExitCode = -1
		r.Obs.Stderr += "\ncannot run: " + err.Error()
	}
	ref, werr := s.home.Evidence(s.request, s.lane, role, fmt.Sprintf("devops-%s-%s.txt", s.stamp, name), []byte(formatObservation(r.Obs)))
	if werr != nil {
		return r, werr
	}
	r.Ref = ref
	s.evidence = append(s.evidence, ref)
	return r, nil
}

func formatObservation(o runner.Observation) string {
	var b strings.Builder
	fmt.Fprintf(&b, "$ %s\n", strings.Join(o.Argv, " "))
	fmt.Fprintf(&b, "exit: %d  timed_out: %t  duration: %.1fs  sandbox: %s\n", o.ExitCode, o.TimedOut, o.DurationS, o.Sandbox)
	fmt.Fprintf(&b, "--- stdout ---\n%s\n--- stderr ---\n%s\n", o.Stdout, o.Stderr)
	return b.String()
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "..." + s[len(s)-n:]
}

func (r ran) failure() string {
	switch {
	case r.Obs.TimedOut:
		return fmt.Sprintf("%s timed out after %.0fs", r.Name, r.Obs.DurationS)
	default:
		out := r.Obs.Stderr
		if strings.TrimSpace(out) == "" {
			out = r.Obs.Stdout
		}
		return fmt.Sprintf("%s exited %d: %s", r.Name, r.Obs.ExitCode, tail(out, 400))
	}
}
