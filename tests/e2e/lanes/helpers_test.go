package lanes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

var (
	goRootOnce sync.Once
	goRoot     string
)

func toolchainDir(t *testing.T) string {
	t.Helper()
	goRootOnce.Do(func() {
		out, err := exec.Command("go", "env", "GOROOT").Output()
		if err != nil {
			t.Fatalf("go env GOROOT: %v", err)
		}
		goRoot = strings.TrimSpace(string(out))
	})
	return goRoot
}

// warmTest imports what the lane tests import, so the untimed build at prepare fills the task's
// build cache with it: a red must not pay for compiling those packages inside the timed run.
const warmTest = "package toy\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestWarm(t *testing.T) {\n\t_ = time.Second\n}\n"

// moduleFile is the file of one unit: Fx returns zero until its lane makes it return one.
func moduleFile(name string) string {
	return fmt.Sprintf("package toy\n\nfunc F%s() int {\n\treturn 0\n}\n", name)
}

// moduleTest is the red test of a unit; the failing assertion is on line 8.
func moduleTest(name string) string {
	return fmt.Sprintf("package toy\n\nimport \"testing\"\n\nfunc TestF%[1]s(t *testing.T) {\n\tgot := F%[1]s()\n\tif got != 1 {\n\t\tt.Errorf(\"F%[1]s() = %%d, want 1\", got)\n\t}\n}\n", name)
}

const testLine = 8

// makeGreen is the green patch of a unit's file.
func makeGreen(name string) string {
	return fmt.Sprintf("diff --git a/%[1]s.go b/%[1]s.go\n--- a/%[1]s.go\n+++ b/%[1]s.go\n@@ -1,5 +1,5 @@\n package toy\n \n func F%[2]s() int {\n-\treturn 0\n+\treturn 1\n }\n", strings.ToLower(name), name)
}

// fixture is a toy repo of three modules A, B and C with a prepared run.
type fixture struct {
	*toyrepo.Repo
	t       *testing.T
	counter int
}

func newFixture(t *testing.T, task map[string]any) *fixture {
	t.Helper()
	lock := filepath.Join(t.TempDir(), "timed.lock")
	h := recordtest.New(t)
	toolchain := toolchainDir(t)
	run := func(args ...string) (int, string, string) {
		cmd := exec.Command(t12Bin, args...)
		cmd.Env = append(append(os.Environ(), recordtest.Env(h)...), "T12_TIMED_LOCK="+lock, "T12_TOOLCHAIN_DIRS="+toolchain)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		code := 0
		if err := cmd.Run(); err != nil {
			exit, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatalf("t12 %v: %v", args, err)
			}
			code = exit.ExitCode()
		}
		return code, stdout.String(), stderr.String()
	}
	extra := map[string]string{"warm_test.go": warmTest}
	for _, n := range []string{"A", "B", "C"} {
		extra[strings.ToLower(n)+".go"] = moduleFile(n)
	}
	merged := map[string]any{"refactor_skip_max_lines": 100, "op_limit": 200, "attempt_limit": 20}
	maps.Copy(merged, task)
	r := toyrepo.New(t, run, toyrepo.Options{Home: h, Extra: extra, Task: merged,
		Criteria: []any{"FA returns 1", "FB returns 1", "FC returns 1"}})
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	return &fixture{Repo: r, t: t}
}

func unitSpec(id, name string, after ...string) map[string]any {
	lower := strings.ToLower(name)
	return map[string]any{"id": id, "owns": []any{lower + ".go"}, "tests": []any{lower + "_test.go"},
		"after": stringsToAny(after), "needed": "owns its own file"}
}

func stringsToAny(in []string) []any {
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}

func unitItem(id string, criterion int) map[string]any {
	item := toyrepo.Item(fmt.Sprintf("F%c returns 1", 'A'+criterion), "unit", criterion)
	item["unit"] = id
	return item
}

// units is the three units of the usual run: C follows A and B.
func units() []any {
	return []any{unitSpec("U1", "A"), unitSpec("U2", "B"), unitSpec("U3", "C", "U1", "U2")}
}

func (f *fixture) analyzeUnits(units []any, items ...map[string]any) toyrepo.Result {
	f.t.Helper()
	args := toyrepo.ListReady(items...)
	args["units"] = units
	return f.Call("analyzer", "test_list_ready", args)
}

func (f *fixture) laneWT(unit string) string {
	return filepath.Join(f.Home, "worktrees", f.ID+"@"+unit)
}

// act is an act call of a lane (unit "" is the run's).
func (f *fixture) act(unit, role, tool string, args map[string]any, patch *string) toyrepo.Result {
	f.t.Helper()
	f.counter++
	dir := f.t.TempDir()
	data, err := json.Marshal(map[string]any{"tool": tool, "args": args})
	if err != nil {
		f.t.Fatal(err)
	}
	toyrepo.WriteFile(f.t, dir, "call.json", string(data))
	argv := append([]string{"act"}, f.Flags()...)
	argv = append(argv, "--role", role, "--session", role+"-session-"+unit, "--input", filepath.Join(dir, "call.json"))
	if unit != "" {
		argv = append(argv, "--unit", unit)
	}
	if patch != nil {
		toyrepo.WriteFile(f.t, dir, "work.patch", *patch)
		argv = append(argv, "--patch", filepath.Join(dir, "work.patch"))
	}
	return f.T12(argv...)
}

func must(t *testing.T, res toyrepo.Result) toyrepo.Result {
	t.Helper()
	if res.Code != 0 {
		t.Fatalf("exited %d:\n%s", res.Code, res.Out())
	}
	return res
}

func (f *fixture) red(unit, name string, text string) toyrepo.Result {
	f.t.Helper()
	file := strings.ToLower(name) + "_test.go"
	toyrepo.WriteFile(f.t, f.laneWT(unit), file, text)
	return f.act(unit, "red", "red_test_ready", toyrepo.RedArgs(unit+"-T1", file, "TestF"+name, testLine), nil)
}

func (f *fixture) green(unit, patch string) toyrepo.Result {
	f.t.Helper()
	return f.act(unit, "green", "green_ready", map[string]any{"summary": "return one"}, &patch)
}

func (f *fixture) noCheat(unit string) toyrepo.Result {
	f.t.Helper()
	return f.act(unit, "red", "no_cheat_left", map[string]any{"reason": "every case is covered"}, nil)
}

// finish takes a lane through red, green and no_cheat_left.
func (f *fixture) finish(unit, name string) {
	f.t.Helper()
	must(f.t, f.red(unit, name, moduleTest(name)))
	must(f.t, f.green(unit, makeGreen(name)))
	must(f.t, f.noCheat(unit))
}

func (f *fixture) integrate(unit string) toyrepo.Result {
	f.t.Helper()
	return f.T12(append([]string{"tdd-step"}, append(f.Flags(), "--unit", unit)...)...)
}

func (f *fixture) lane(unit string) map[string]any {
	f.t.Helper()
	lane, err := model.LoadLane(f.H, f.ID, unit)
	if err != nil {
		f.t.Fatal(err)
	}
	return lane
}

func jsonDecode(data []byte, v any) error { return store.Decode(data, v) }
