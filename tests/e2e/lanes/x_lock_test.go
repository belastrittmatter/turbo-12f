package lanes

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// xActArgv is the argv of an act call of a lane, for a call that runs in a goroutine: the call
// file is written now, so nothing in the fixture is touched while the commands run.
func xActArgv(f *fixture, unit, role, tool string, args map[string]any) []string {
	f.t.Helper()
	dir := f.t.TempDir()
	toyrepo.WriteFile(f.t, dir, "call.json", xMustJSON(f.t, map[string]any{"tool": tool, "args": args}))
	argv := append([]string{"act"}, f.Flags()...)
	return append(argv, "--role", role, "--session", role+"-session-"+unit, "--input", filepath.Join(dir, "call.json"), "--unit", unit)
}

// Two lanes whose reds each run a 2 s test go through the machine-wide lock one after the other:
// each timed run measures its own 2 s (the wait is not inside it) and the two commands together
// take at least the 4 s of both runs.
func TestX_TwoLaneRedsAtTheSameTimeTakeTheMachineLockOneAfterTheOther(t *testing.T) {
	t.Parallel()
	f := newFixture(t, nil)
	must(t, f.analyzeUnits(pairUnits(), pairItems()...))
	argvs := map[string][]string{}
	for unit, name := range map[string]string{"U1": "A", "U2": "B"} {
		text, line := sleepingTest(name, "", 2)
		file := strings.ToLower(name) + "_test.go"
		toyrepo.WriteFile(t, f.laneWT(unit), file, text)
		argvs[unit] = xActArgv(f, unit, "red", "red_test_ready", toyrepo.RedArgs(unit+"-T1", file, "TestF"+name, line))
	}

	results := map[string]toyrepo.Result{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	started := time.Now()
	for unit, argv := range argvs {
		wg.Go(func() {
			res := f.T12(argv...)
			mu.Lock()
			results[unit] = res
			mu.Unlock()
		})
	}
	wg.Wait()
	wall := time.Since(started)

	for _, unit := range []string{"U1", "U2"} {
		res := results[unit]
		if res.Code != 0 {
			t.Fatalf("red of %s exited %d:\n%s", unit, res.Code, res.Out())
		}
		lane := f.lane(unit)
		if got := model.Str(lane["step"]); got != "green" {
			t.Errorf("lane %s is at %q after its red, want green:\n%s", unit, got, res.Out())
		}
		observation := model.Obj(model.Obj(model.Obj(lane["red"])["output"])["observation"])
		measured := model.Float(observation["duration_s"])
		if measured < 2 || measured > 3.5 {
			t.Errorf("the timed run of %s measured %.2fs; its test sleeps 2s, so a wait for the lock must not be inside it", unit, measured)
		}
	}
	if wall < 4*time.Second {
		t.Errorf("both reds took %.2fs together; two 2s timed runs behind one lock need at least 4s", wall.Seconds())
	}
	t.Logf("two concurrent reds: %.1fs wall", wall.Seconds())
}
