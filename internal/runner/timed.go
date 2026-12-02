package runner

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const UnitLimit = 10 * time.Second

const UnitLimitEnv = "T12_UNIT_LIMIT_S"

func Limit(tier string) (time.Duration, bool) {
	switch tier {
	case "unit":
		return unitLimit(), true
	}
	return 0, false
}

func LimitSource(tier string) string {
	if tier == "unit" && unitLimit() != UnitLimit {
		return "set for this host by " + UnitLimitEnv
	}
	return "the factory's default"
}

func unitLimit() time.Duration {
	var s int
	if _, err := fmt.Sscanf(os.Getenv(UnitLimitEnv), "%d", &s); err == nil && s >= 1 && s <= 300 {
		return time.Duration(s) * time.Second
	}
	return UnitLimit
}

type TimedLock struct{ Path string }

func DefaultLock() TimedLock {
	if path := os.Getenv("T12_TIMED_LOCK"); path != "" {
		return TimedLock{path}
	}
	return TimedLock{"/tmp/t12-timed-run.lock"}
}

func (l TimedLock) Hold(fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(l.Path), 0o755); err != nil {
		return err
	}
	// Open an existing file without O_CREAT first: a shared sticky /tmp refuses O_CREAT on a file another user made.
	f, err := os.OpenFile(l.Path, os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		if f, err = os.OpenFile(l.Path, os.O_RDWR|os.O_CREATE, 0o666); err == nil {
			_ = f.Chmod(0o666)
		}
	}
	if err != nil {
		return fmt.Errorf("timed-run lock %s: %w", l.Path, err)
	}
	defer f.Close()
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EINTR) {
			return fmt.Errorf("timed-run lock %s: %w", l.Path, err)
		}
	}
	// The timed test process is forked under this lock; release it explicitly, not by Close.
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return fn()
}

type TierSpec struct {
	Tier          string
	Command       []string
	BuildCommand  []string
	BuildTimeoutS int
	Dir           string
	Env           map[string]string
	Sandbox       *Sandbox
	Timeout       time.Duration
	GoJSON        bool
	GoCache       string
}

func (s TierSpec) buildSandbox() *Sandbox {
	if s.Sandbox == nil || s.GoCache == "" || RunsProgramFlag(strings.Fields(s.Env["GOFLAGS"])) {
		return s.Sandbox
	}
	build := *s.Sandbox
	build.GoCache = s.GoCache
	return &build
}

func (s TierSpec) buildCommandSandbox() *Sandbox {
	if !CompilesOnly(s.BuildCommand) {
		return s.Sandbox
	}
	return s.buildSandbox()
}

type TierResult struct {
	Build *Observation
	Test  Observation
}

func (r TierResult) BuildFailed() bool {
	return r.Build != nil && (r.Build.ExitCode != 0 || r.Build.TimedOut)
}

func (r TierResult) Overran(tier string) bool {
	limit, ok := Limit(tier)
	return ok && (r.Test.TimedOut || time.Duration(r.Test.DurationS*float64(time.Second)) > limit)
}

type Tiers struct {
	Lock TimedLock
	Exec func(Spec) (Observation, error)
}

// RunTier runs the build untimed (build_timeout_s), then the tier's test process
// alone under its limit: 10 s for unit, spec.Timeout for e2e.
// Any other tier, or an e2e run without a timeout, is refused.
//
// A `go test` tier command whose flags the binary run reproduces is not timed as `go test`: `go test`
// links each package's test binary inside the timed run (Go does not cache linked test binaries), so
// the untimed build also builds those binaries (`go test -c`, one per package, in the verify home, then moved beside it, read-only to the timed run) and
// the timed run only runs them, in each package's directory and in the cage, as `go test` would. The
// observation reads like the output of the command; the build observation holds what the extra steps
// printed when one failed. Any other command is run as it is.
//
// With spec.GoCache the build steps share the project's Go build cache and the timed run does not
// see it: the core's build is the only writer, so a cold cache (the first task of a project) costs
// a full build once and the next task starts warm.
func (t Tiers) RunTier(spec TierSpec) (TierResult, error) {
	limit, ok := Limit(spec.Tier)
	if spec.Tier == "e2e" && spec.Timeout > 0 {
		limit, ok = spec.Timeout, true
	}
	if !ok {
		return TierResult{}, fmt.Errorf("tier %q has no fixed time limit", spec.Tier)
	}
	exec := t.exec()
	plan, planned := planGoTest(spec.Command)
	var result TierResult
	started := time.Now()
	if len(spec.BuildCommand) > 0 {
		build, err := exec(Spec{Argv: spec.BuildCommand, Dir: spec.Dir, Env: spec.Env, Sandbox: spec.buildCommandSandbox(),
			Timeout: time.Duration(spec.BuildTimeoutS) * time.Second})
		if err != nil {
			return result, err
		}
		result.Build = &build
		if result.BuildFailed() {
			return result, nil
		}
	}
	var built *goBuilt
	if planned {
		if result.Build == nil {
			result.Build = &Observation{Argv: plan.argv("test", "-c"), Sandbox: "none"}
		}
		var err error
		built, err = t.buildGoTests(spec, plan, result.Build, started)
		defer built.cleanup()
		result.Build.DurationS = math.Round(time.Since(started).Seconds()*1000) / 1000
		if err != nil || result.BuildFailed() {
			return result, err
		}
	}
	err := t.Lock.Hold(func() (err error) {
		timed := spec
		if timed.Env, err = emptiedTemp(spec); err != nil {
			return err
		}
		if built != nil {
			result.Test, err = t.goTestRun(timed, plan, built, limit)
			return err
		}
		result.Test, err = exec(Spec{Argv: spec.Command, Dir: spec.Dir, Env: timed.Env, Sandbox: spec.Sandbox, Timeout: limit,
			GoJSON: spec.GoJSON, TimeInCage: true})
		return err
	})
	return result, err
}

func emptiedTemp(spec TierSpec) (map[string]string, error) {
	if spec.Sandbox == nil || spec.Sandbox.TempDir == "" {
		return spec.Env, nil
	}
	dir := filepath.Join(spec.Sandbox.TempDir, "timed")
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return nil, err
	}
	env := map[string]string{"TMPDIR": dir}
	for k, v := range spec.Env {
		if k != "TMPDIR" {
			env[k] = v
		}
	}
	return env, nil
}
