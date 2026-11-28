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

// The time limits of the fast tiers. They are core constants, not profile
// settings: a profile cannot buy itself a slower tier.
const UnitLimit = 10 * time.Second

// UnitLimitEnv is the one way to change the unit limit: an Operator's setting for the host, for a machine where
// starting the test runner alone takes most of the 10 s (Colima on an Intel Mac: npm and vitest start in 5-9 s,
// the tests in under one). It is read from the factory's own environment, never from a product, and the QC report
// names the limit it applied.
const UnitLimitEnv = "T12_UNIT_LIMIT_S"

// Limit is the time a run of the tier may take; false for a tier with no fixed limit.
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

// TimedLock lets one timed run at a time use the machine, so two lanes or two
// tasks never slow each other's tests past a limit. Waiting for it is not timed.
type TimedLock struct{ Path string }

// DefaultLock is the machine-wide lock file: /tmp/t12-timed-run.lock, or the file
// named by T12_TIMED_LOCK.
func DefaultLock() TimedLock {
	if path := os.Getenv("T12_TIMED_LOCK"); path != "" {
		return TimedLock{path}
	}
	return TimedLock{"/tmp/t12-timed-run.lock"}
}

// Hold runs fn while holding the lock, waiting as long as another timed run holds it.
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

// TierSpec is one run of a test tier: the untimed build first, then the timed test process.
type TierSpec struct {
	Tier          string
	Command       []string
	BuildCommand  []string
	BuildTimeoutS int
	Dir           string
	Env           map[string]string
	Sandbox       *Sandbox
	// Timeout is the e2e tier's limit (qc_timeout_s). The unit limit
	// are constants and ignore it.
	Timeout time.Duration
	// GoJSON is Spec.GoJSON for the test process (not for the build).
	GoJSON bool
	// GoCache is the product's shared Go build cache (sandbox.GoCache), or empty for none. Only the
	// untimed build steps get it, writable and as GOCACHE: `go list`, `go tool -n test2json` and
	// `go test -c`, which compile and run nothing of the product, and the build_command when it too
	// only compiles (CompilesOnly). A build_command that runs product code (`go test -run '^$'` runs
	// TestMain and every init, `make` anything), the timed test process and every command the factory
	// runs outside RunTier never see it, so product code cannot plant an entry a later build reads.
	// It needs a Sandbox.
	GoCache string
}

// buildSandbox is the sandbox of the steps the core itself runs to build (`go list`, `go tool`,
// `go test -c`): the tier's, with the shared build cache writable. The caller's Sandbox is not
// changed, so the timed run and everything else keeps the one without it. A GOFLAGS in the env with
// -toolexec, -vettool or -exec makes every go step run a program of the checkout, so none of them
// gets the cache then.
func (s TierSpec) buildSandbox() *Sandbox {
	if s.Sandbox == nil || s.GoCache == "" || RunsProgramFlag(strings.Fields(s.Env["GOFLAGS"])) {
		return s.Sandbox
	}
	build := *s.Sandbox
	build.GoCache = s.GoCache
	return &build
}

// buildCommandSandbox is the sandbox of the profile's build_command: the build one when the command
// only compiles, else the tier's own.
func (s TierSpec) buildCommandSandbox() *Sandbox {
	if !CompilesOnly(s.BuildCommand) {
		return s.Sandbox
	}
	return s.buildSandbox()
}

// TierResult is what a tier run observed. Build is nil when the profile has no build step.
type TierResult struct {
	Build *Observation
	Test  Observation
}

// BuildFailed is true when the build step ran and did not succeed; the tests were not run then.
func (r TierResult) BuildFailed() bool {
	return r.Build != nil && (r.Build.ExitCode != 0 || r.Build.TimedOut)
}

// Overran is true when the test process was killed at, or ran past, the tier's limit.
func (r TierResult) Overran(tier string) bool {
	limit, ok := Limit(tier)
	return ok && (r.Test.TimedOut || time.Duration(r.Test.DurationS*float64(time.Second)) > limit)
}

// Tiers runs test tiers under the time limits and the machine-wide lock.
type Tiers struct {
	Lock TimedLock
	// Exec runs one command; nil means Run. A test passes a fake to see the steps of a tier run.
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
// With spec.GoCache the build steps share the product's Go build cache and the timed run does not
// see it: the core's build is the only writer, so a cold cache (the first task of a product) costs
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

// emptiedTemp is the env of the timed test process: TMPDIR is a fresh, empty folder inside the
// task's temp dir (Sandbox.TempDir), so the files of earlier steps do not pile up and the process
// starts from the same state every time. It is a folder of its own, not the whole temp dir, because
// the untimed builds of the task's other lanes use that one, and only the timed runs (one at a time,
// under the machine lock) use this one. Without a Sandbox.TempDir the env is returned as it is.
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
