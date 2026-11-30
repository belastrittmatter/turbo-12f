package drive

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

var pyRepr = common.PyRepr

// ThinkingLevels are the values `--role-thinking` takes.
var ThinkingLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max", "auto"}

// Harnesses are the worker harnesses `--harness` takes.
var Harnesses = []string{"omp", "agy"}

const usage = "usage: t12-runner --home DIR [--harness omp|agy] [--omp-cmd CMD] [--agy-cmd CMD] " +
	"[--omp-profile NAME] [--model MODEL] [--omp-model MODEL] [--role-model ROLE=MODEL] " +
	"[--role-thinking ROLE=LEVEL] [--omp-max-cost USD] [--skills-cache DIR] [--runs DIR] " +
	"[--queue DIR] [--max N] [--lane-cap N] [--backoff-base S] [--backoff-max S] [--notify-cmd CMD]"

// ParseRoleFlag reads `ROLE=VALUE` entries as a map; the error names the first bad one. Neither
// side may be empty, a role may appear once, and allowed (when given) lists the values the right
// side may take.
func ParseRoleFlag(entries []string, flagName string, allowed []string) (map[string]string, error) {
	parsed := map[string]string{}
	for _, entry := range entries {
		role, value, sep := strings.Cut(entry, "=")
		if !sep || role == "" || value == "" {
			return nil, fmt.Errorf("%s %s: expected ROLE=VALUE with both parts non-empty", flagName, pyRepr(entry))
		}
		if _, dup := parsed[role]; dup {
			return nil, fmt.Errorf("%s: role %s given more than once", flagName, pyRepr(role))
		}
		if len(allowed) > 0 && !contains(allowed, value) {
			return nil, fmt.Errorf("%s %s: %s is not one of %s", flagName, pyRepr(entry), pyRepr(value),
				strings.Join(allowed, ", "))
		}
		parsed[role] = value
	}
	return parsed, nil
}

func contains(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}

// Config is the command line of the runner.
type Config struct {
	Home      string
	Harness   string
	AgyCmd    []string
	RunsDir   string
	Omp       OmpConfig
	Queue     string
	MaxActive int
	LaneCap   int
	// BackoffBase and BackoffMax are seconds.
	BackoffBase, BackoffMax float64
	NotifyCmd               []string
}

// Settings returns the config-version suffixes for this runner configuration.
func (c Config) Settings() []string {
	if c.Harness == "agy" {
		return c.Omp.ModelSettings()
	}
	return c.Omp.Settings()
}

// UsageError is a command line the runner refuses; it exits 2.
type UsageError struct{ Msg string }

func (e *UsageError) Error() string { return e.Msg }

func usageErr(format string, args ...any) error { return &UsageError{fmt.Sprintf(format, args...)} }

type repeated []string

func (r *repeated) String() string { return strings.Join(*r, ",") }

func (r *repeated) Set(v string) error { *r = append(*r, v); return nil }

// Parse reads the command line. flag.ErrHelp is returned for -h.
func Parse(args []string) (Config, error) {
	set := flag.NewFlagSet("t12-runner", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	var (
		home        = set.String("home", "", "state home")
		harness     = set.String("harness", "omp", "worker harness ("+strings.Join(Harnesses, ", ")+")")
		ompCmd      = set.String("omp-cmd", "omp", "the omp command")
		agyCmd      = set.String("agy-cmd", "agy", "the agy command")
		ompProfile  = set.String("omp-profile", "t12-worker", "omp profile the workers run under")
		commonModel = set.String("model", "", "default --model for the workers")
		ompModel    = set.String("omp-model", "", "omp --model for the workers")
		roleModel   repeated
		roleThink   repeated
		maxCost     = set.String("omp-max-cost", "", "USD one worker session may spend; the runner aborts the session past it")
		skillsCache = set.String("skills-cache", "", "where `t12-adapter skills sync` put the pinned skills (default: <home>/skills)")
		runsDir     = set.String("runs", "", "directory where FactoryBench dispatch and worker logs are written")
		queue       = set.String("queue", "", "directory of task files to admit each pass")
		maxActive   = set.Int("max", 1, "most runs active at once")
		laneCap     = set.Int("lane-cap", LaneCap, "most lane steps one run may have in flight, whatever its max_lanes says")
		backoffBase = set.Float64("backoff-base", BackoffBaseS, "seconds to wait before running a rate-limited step again; doubles with each refusal of the same step")
		backoffMax  = set.Float64("backoff-max", BackoffMaxS, "longest such wait")
		notifyCmd   = set.String("notify-cmd", "", "command run with each waiting message as its last argument")
	)
	set.Var(&roleModel, "role-model", "omp --model for one role, e.g. reviewer-bugs=anthropic/claude-opus-5-5; repeatable; other roles use --omp-model")
	set.Var(&roleThink, "role-thinking", "omp --thinking for one role ("+strings.Join(ThinkingLevels, ", ")+"); repeatable")
	if err := set.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return Config{}, err
		}
		return Config{}, &UsageError{err.Error()}
	}
	if set.NArg() > 0 {
		return Config{}, usageErr("unrecognized arguments: %s", strings.Join(set.Args(), " "))
	}
	if *home == "" {
		return Config{}, usageErr("the following arguments are required: --home")
	}
	if !contains(Harnesses, *harness) {
		return Config{}, usageErr("--harness %s: %s is not one of %s", pyRepr(*harness), pyRepr(*harness),
			strings.Join(Harnesses, ", "))
	}
	if *commonModel != "" && *ompModel != "" && *commonModel != *ompModel {
		return Config{}, usageErr("conflicting --model and --omp-model: %s vs %s", pyRepr(*commonModel), pyRepr(*ompModel))
	}
	if *harness == "agy" && *maxCost != "" {
		return Config{}, usageErr("--omp-max-cost is not supported with --harness agy")
	}
	if *laneCap < 1 || *backoffBase < 0 || *backoffMax < *backoffBase {
		return Config{}, usageErr("--lane-cap must be at least 1 and --backoff-max at least --backoff-base, " +
			"which cannot be negative")
	}
	cfg := Config{Harness: *harness, Queue: *queue, MaxActive: *maxActive, LaneCap: *laneCap,
		BackoffBase: *backoffBase, BackoffMax: *backoffMax}
	var err error
	if cfg.Omp.RoleModels, err = ParseRoleFlag(roleModel, "--role-model", nil); err != nil {
		return Config{}, &UsageError{err.Error()}
	}
	if cfg.Omp.RoleThinking, err = ParseRoleFlag(roleThink, "--role-thinking", ThinkingLevels); err != nil {
		return Config{}, &UsageError{err.Error()}
	}
	if *maxCost != "" {
		cost, err := strconv.ParseFloat(*maxCost, 64)
		if err != nil {
			return Config{}, usageErr("argument --omp-max-cost: invalid float value: %s", pyRepr(*maxCost))
		}
		if !(cost > 0) {
			return Config{}, usageErr("argument --omp-max-cost: must be greater than 0: %s", pyRepr(*maxCost))
		}
		cfg.Omp.MaxCost = &cost
	}
	if cfg.Home, err = filepath.Abs(*home); err != nil {
		return Config{}, err
	}
	if cfg.Queue != "" {
		if cfg.Queue, err = filepath.Abs(cfg.Queue); err != nil {
			return Config{}, err
		}
	}
	if *runsDir != "" {
		if cfg.RunsDir, err = filepath.Abs(*runsDir); err != nil {
			return Config{}, err
		}
	}
	cache := *skillsCache
	if cache == "" {
		cache = filepath.Join(cfg.Home, "skills")
	}
	if cache, err = filepath.Abs(cache); err != nil {
		return Config{}, err
	}
	words, err := splitCommand("--omp-cmd", *ompCmd)
	if err != nil {
		return Config{}, err
	}
	agyWords, err := splitCommand("--agy-cmd", *agyCmd)
	if err != nil {
		return Config{}, err
	}
	selectedModel := *ompModel
	if selectedModel == "" {
		selectedModel = *commonModel
	}
	cfg.AgyCmd = agyWords
	cfg.Omp.Cmd, cfg.Omp.Profile, cfg.Omp.Model, cfg.Omp.SkillsCache = words, *ompProfile, selectedModel, cache
	if *notifyCmd != "" {
		if cfg.NotifyCmd, err = splitCommand("--notify-cmd", *notifyCmd); err != nil {
			return Config{}, err
		}
	}
	return cfg, nil
}

func splitCommand(flagName, line string) ([]string, error) {
	words, err := Split(line)
	if err != nil {
		return nil, usageErr("%s: %v", flagName, err)
	}
	if len(words) == 0 {
		return nil, usageErr("%s: expected a command", flagName)
	}
	return words, nil
}

// Env is everything Main takes from the process.
type Env struct {
	Stdout, Stderr io.Writer
	// BinDir is where t12, t12-queue and t12-adapter are.
	BinDir  string
	Getenv  func(string) string
	Environ []string
	// Files holds prompts/omp-worker.md and adapters/omp/guard.ts.
	Files fs.FS
}

// OSEnv is the process's own environment, with the programs beside the running executable.
func OSEnv(files fs.FS) (Env, error) {
	exe, err := os.Executable()
	if err != nil {
		return Env{}, err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return Env{Stdout: os.Stdout, Stderr: os.Stderr, BinDir: filepath.Dir(exe), Getenv: os.Getenv,
		Environ: os.Environ(), Files: files}, nil
}

// Main is the runner. It exits 0 when the pass is over (whatever waits for a person is reported),
// 1 when it cannot run (another runner holds the state home, the board cannot be read), and 2 for
// a command line it refuses.
func Main(args []string, env Env) int {
	cfg, err := Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(env.Stdout, usage)
		return 0
	}
	if err != nil {
		var u *UsageError
		if errors.As(err, &u) {
			fmt.Fprintf(env.Stderr, "%s\nt12-runner: error: %s\n", usage, err)
			return 2
		}
		fmt.Fprintf(env.Stderr, "error: %v\n", err)
		return 1
	}
	client, err := schema.Open(context.Background())
	if err != nil {
		fmt.Fprintf(env.Stderr, "error: %v\n", err)
		return 1
	}
	home, err := record.Open(client, cfg.Home)
	if err != nil {
		fmt.Fprintf(env.Stderr, "error: %v\n", err)
		return 1
	}
	host, err := os.Hostname()
	if err != nil {
		fmt.Fprintf(env.Stderr, "error: %v\n", err)
		return 1
	}
	code := 1
	err = home.WithLease(RunnerLease(host), runnerLeaseTTL, 0, func(context.Context) error {
		code = drivePass(cfg, env, home)
		return nil
	})
	if errors.Is(err, record.ErrBusy) {
		fmt.Fprintln(env.Stderr, "error: another runner is driving this state home")
		return 1
	}
	if err != nil {
		fmt.Fprintf(env.Stderr, "error: %v\n", err)
		return 1
	}
	return code
}

// runnerLeaseTTL is how long a runner that dies keeps the lease; a live one renews it.
const runnerLeaseTTL = time.Minute

// RunnerLease is the name of the lease that keeps two runners off one host's scratch home.
func RunnerLease(host string) string { return "runner:" + host }

// drivePass is one runner pass over home, started with the runner lease held.
func drivePass(cfg Config, env Env, home record.Home) int {
	scratch, err := os.MkdirTemp("", "t12-runner-")
	if err != nil {
		fmt.Fprintf(env.Stderr, "error: %v\n", err)
		return 1
	}
	defer os.RemoveAll(scratch)
	d := New(home, cfg.Omp, env.BinDir, scratch)
	d.Harness, d.AgyCmd, d.RunsDir = cfg.Harness, cfg.AgyCmd, cfg.RunsDir
	d.RealHome = cmp.Or(env.Getenv(connections.HomeEnv), env.Getenv("HOME"))
	if cfg.Harness == "agy" {
		bunBin, err := exec.LookPath("bun")
		if err != nil {
			fmt.Fprintf(env.Stderr, "error: --harness agy requires `bun` on PATH for the PreToolUse guard hook: %v\n", err)
			return 1
		}
		d.BunBin = bunBin
		d.Session = agyrpc.RunWorker
		ompDir := filepath.Join(scratch, "omp")
		agyDir := filepath.Join(scratch, "agy")
		if err := os.MkdirAll(ompDir, 0o700); err != nil {
			fmt.Fprintf(env.Stderr, "error: %v\n", err)
			return 1
		}
		if err := os.MkdirAll(agyDir, 0o700); err != nil {
			fmt.Fprintf(env.Stderr, "error: %v\n", err)
			return 1
		}
		d.Guard = filepath.Join(ompDir, "guard.ts")
		d.AgyGuardHook = filepath.Join(agyDir, "guard-hook.ts")
		for path, name := range map[string]string{
			d.Guard:        "adapters/omp/guard.ts",
			d.AgyGuardHook: "adapters/agy/guard-hook.ts",
		} {
			text, err := fs.ReadFile(env.Files, name)
			if err == nil {
				err = os.WriteFile(path, text, 0o600)
			}
			if err != nil {
				fmt.Fprintf(env.Stderr, "error: %v\n", err)
				return 1
			}
		}
		promptBytes, err := fs.ReadFile(env.Files, "prompts/agy-worker.md")
		if err != nil {
			fmt.Fprintf(env.Stderr, "error: %v\n", err)
			return 1
		}
		d.AgyPrompt = string(promptBytes)
		fmt.Fprintf(env.Stdout, "worker: agy; the final answer is a schema-checked finish call\n")
	} else {
		fmt.Fprintf(env.Stdout, "worker: omp profile %s; the final answer is a host tool call\n", cfg.Omp.Profile)
		d.Guard, d.Prompt = filepath.Join(scratch, "guard.ts"), filepath.Join(scratch, "omp-worker.md")
		for path, name := range map[string]string{d.Guard: "adapters/omp/guard.ts", d.Prompt: "prompts/omp-worker.md"} {
			text, err := fs.ReadFile(env.Files, name)
			if err == nil {
				err = os.WriteFile(path, text, 0o600)
			}
			if err != nil {
				fmt.Fprintf(env.Stderr, "error: %v\n", err)
				return 1
			}
		}
	}
	d.Queue, d.MaxActive, d.NotifyCmd = cfg.Queue, cfg.MaxActive, cfg.NotifyCmd
	d.LaneCap, d.BackoffBase, d.BackoffMax = cfg.LaneCap, cfg.BackoffBase, cfg.BackoffMax
	d.Getenv, d.Environ, d.Stdout, d.Stderr = env.Getenv, env.Environ, env.Stdout, env.Stderr
	if err := d.Drive(); err != nil {
		fmt.Fprintf(env.Stderr, "error: %v\n", err)
		return 1
	}
	return 0
}
