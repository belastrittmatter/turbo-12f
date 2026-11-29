// The cl_ and md_flow files are the command-level lane flows: `cli.Main` in this process with the
// real git, sandbox and timed runner on a shell project (a few files, a unit tier that runs
// tests/unit/*.sh). Every test brings a few seconds of real processes, which is why they are in
// this tier. The toy Go module and the built t12 of the other files are not used here.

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
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/toyrepo"
)

// The project is three modules a.sh, b.sh and c.sh, each with a function fa, fb, fc that prints 0.
// A unit's red test is tests/unit/<name>.sh, which wants the function to print 1; it fails with
// "FAIL <name>.sh:3: ..." at its third line. Green changes <name>.sh.

// clUnitCommand runs every tests/unit/*.sh and stops at the first that fails.
const clUnitCommand = `for f in tests/unit/*.sh; do [ -e "$f" ] || continue; sh "$f" || exit 1; done`

// clTestLine is the line of the failing assertion of a module test.
const clTestLine = 3

func clModule(name string) string { return fmt.Sprintf("f%s() { echo 0; }\n", name) }

// clModuleTest is the red test of module name.
func clModuleTest(name string) string {
	return fmt.Sprintf(". ./%[1]s.sh\n[ \"$(f%[1]s)\" = 1 ] && exit 0\necho \"FAIL %[1]s.sh:3: f%[1]s is not 1\" >&2\nexit 1\n", name)
}

func clTestFile(name string) string { return "tests/unit/" + name + ".sh" }

// clOptions shape a fixture: the task and profile keys merged over the defaults, lines for
// .git/info/exclude, and extra files committed on main.
type clOptions struct {
	task    map[string]any
	profile map[string]any
	exclude []string
	extra   map[string]string
}

// clFix is a prepared run of the three modules.
type clFix struct {
	*toyrepo.Repo
	t *testing.T
}

func clDeps(lock string, h record.Home) cli.Deps {
	return cli.Deps{DB: h.DB, Git: gitio.Exec, Host: sandbox.OSHost, Tiers: runner.Tiers{Lock: runner.TimedLock{Path: lock}},
		Run: runner.Run, Trees: cli.TreeOf}
}

// clNew makes the repo, prepares the run and leaves it ready for the analyzer.
func clNew(t *testing.T, o clOptions) *clFix {
	t.Helper()
	h := recordtest.New(t)
	deps := clDeps(filepath.Join(t.TempDir(), "timed.lock"), h)
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := cli.Main(args, &stdout, &stderr, deps)
		return code, stdout.String(), stderr.String()
	}
	task := map[string]any{"op_limit": 200, "attempt_limit": 20, "refactor_skip_max_lines": 100}
	maps.Copy(task, o.task)
	profile := map[string]any{"assertion_pattern": "FAIL"}
	maps.Copy(profile, o.profile)
	files := map[string]string{}
	for _, n := range []string{"a", "b", "c"} {
		files[n+".sh"] = clModule(n)
	}
	maps.Copy(files, o.extra)
	r := toyrepo.New(t, run, toyrepo.Options{Files: files, Tiers: map[string]any{"unit": toyrepo.Tier([]string{"tests/unit/**"}, "sh", "-c", clUnitCommand)},
		Profile: profile, Task: task, Exclude: o.exclude, Home: h, Criteria: []any{"fa returns 1", "fb returns 1", "fc returns 1"}})
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	return &clFix{Repo: r, t: t}
}

// clUnit is a unit that owns <name>.sh and tests tests/unit/<name>.sh.
func clUnit(id, name string, after ...string) map[string]any {
	deps := make([]any, len(after))
	for i, a := range after {
		deps[i] = a
	}
	return map[string]any{"id": id, "owns": []any{name + ".sh"}, "tests": []any{clTestFile(name)}, "after": deps, "needed": "owns its own module"}
}

// clItem is the item of a criterion that a unit takes.
func clItem(unit string, criterion int) map[string]any {
	item := toyrepo.Item(fmt.Sprintf("f%c returns 1", 'a'+criterion), "unit", criterion)
	item["unit"] = unit
	return item
}

func clThreeUnits() []any {
	return []any{clUnit("U1", "a"), clUnit("U2", "b"), clUnit("U3", "c", "U1", "U2")}
}

func clThreeItems() []map[string]any {
	return []map[string]any{clItem("U1", 0), clItem("U2", 1), clItem("U3", 2)}
}

// clAnalyze takes the analyzer's list of units and items; the run fans out.
func (f *clFix) clAnalyze(units []any, items ...map[string]any) toyrepo.Result {
	f.t.Helper()
	args := toyrepo.ListReady(items...)
	args["units"] = units
	return f.Call("analyzer", "test_list_ready", args)
}

// clFanOut is the usual start: three units, U3 after U1 and U2.
func (f *clFix) clFanOut() {
	f.t.Helper()
	clMust(f.t, f.clAnalyze(clThreeUnits(), clThreeItems()...))
}

func clMust(t *testing.T, res toyrepo.Result) toyrepo.Result {
	t.Helper()
	if res.Code != 0 {
		t.Fatalf("exited %d:\n%s", res.Code, res.Out())
	}
	return res
}

// clRefused expects a refusal: exit 1 and a message holding want.
func clRefused(t *testing.T, res toyrepo.Result, want string) {
	t.Helper()
	if res.Code != 1 || !strings.Contains(res.Out(), want) {
		t.Fatalf("want exit 1 naming %q, got exit %d:\n%s", want, res.Code, res.Out())
	}
}

func (f *clFix) clWT(unit string) string {
	return filepath.Join(f.Home, "worktrees", f.ID+"@"+unit)
}

func (f *clFix) clBranch(unit string) string { return "t12/" + f.ID + "/" + unit }

// clAct is an act call of a lane; unit "" is the run's. The session names the role and the lane.
func (f *clFix) clAct(unit, role, tool string, args map[string]any, patch *string) toyrepo.Result {
	f.t.Helper()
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

// clRed writes the module's test in the lane's worktree and takes it as the red of the lane's first item.
func (f *clFix) clRed(unit, name, text string) toyrepo.Result {
	f.t.Helper()
	toyrepo.WriteFile(f.t, f.clWT(unit), clTestFile(name), text)
	return f.clAct(unit, "red", "red_test_ready", clRedArgs(unit, name), nil)
}

// clRedArgs is red_test_ready for the unit's first item. The test name has no dot: the blame of a
// failing merge matches the part after the last dot, which for "a.sh" would be "sh" in every lane.
func clRedArgs(unit, name string) map[string]any {
	return toyrepo.RedArgs(unit+"-T1", clTestFile(name), "test_"+name, clTestLine)
}

func (f *clFix) clGreen(unit, patch string) toyrepo.Result {
	f.t.Helper()
	return f.clAct(unit, "green", "green_ready", map[string]any{"summary": "return one"}, &patch)
}

func (f *clFix) clNoCheat(unit string) toyrepo.Result {
	f.t.Helper()
	return f.clAct(unit, "red", "no_cheat_left", map[string]any{"reason": "every case is covered"}, nil)
}

// clGreenPatch makes module name print one: the real `git diff` of the change in the lane's worktree.
func (f *clFix) clGreenPatch(unit, name string) string {
	return f.clPatch(f.clWT(unit), map[string]string{name + ".sh": fmt.Sprintf("f%s() { echo 1; }\n", name)})
}

// clPatch is what a blind worker would send: the real `git diff` of the given tracked files in dir
// against its HEAD. The files are put back as they were.
func (f *clFix) clPatch(dir string, files map[string]string) string {
	f.t.Helper()
	var names []string
	for rel, text := range files {
		toyrepo.WriteFile(f.t, dir, rel, text)
		names = append(names, rel)
	}
	cmd := exec.Command("git", append([]string{"diff", "--binary", "HEAD", "--"}, names...)...)
	cmd.Dir = dir
	patch, err := cmd.Output()
	if err != nil {
		f.t.Fatalf("git diff: %v", err)
	}
	toyrepo.Git(f.t, dir, append([]string{"checkout", "-q", "HEAD", "--"}, names...)...)
	return string(patch)
}

// clFinish takes a lane through red, green and no_cheat_left.
func (f *clFix) clFinish(unit, name string) {
	f.t.Helper()
	clMust(f.t, f.clRed(unit, name, clModuleTest(name)))
	clMust(f.t, f.clGreen(unit, f.clGreenPatch(unit, name)))
	clMust(f.t, f.clNoCheat(unit))
}

// clIntegrate is `tdd-step --unit`.
func (f *clFix) clIntegrate(unit string) toyrepo.Result {
	f.t.Helper()
	return f.T12(append([]string{"tdd-step"}, append(f.Flags(), "--unit", unit)...)...)
}

func (f *clFix) clLane(unit string) map[string]any {
	f.t.Helper()
	lane, err := model.LoadLane(f.H, f.ID, unit)
	if err != nil {
		f.t.Fatal(err)
	}
	return lane
}

// clRewriteLane changes a lane record on disk, as the Python tests do for finished_at.
func (f *clFix) clRewriteLane(unit string, change func(lane map[string]any)) {
	f.t.Helper()
	lane := f.clLane(unit)
	change(lane)
	if err := model.SaveLane(f.H, f.ID, lane); err != nil {
		f.t.Fatal(err)
	}
}

// clCmd runs a t12 command with the run's --home and --task-id first.
func (f *clFix) clCmd(args ...string) toyrepo.Result {
	f.t.Helper()
	return f.T12(append([]string{args[0]}, append(f.Flags(), args[1:]...)...)...)
}

// clRead is the text of a file in a worktree.
func clRead(t *testing.T, dir, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// clEvents are the run's events.
func (f *clFix) clEvents() []map[string]any {
	f.t.Helper()
	events, err := model.ReadEvents(f.H, f.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	return events
}

// clDetails are the details of the events of one type.
func (f *clFix) clDetails(kind string) []map[string]any {
	var out []map[string]any
	for _, e := range f.clEvents() {
		if model.Str(e["type"]) == kind {
			out = append(out, model.Obj(e["detail"]))
		}
	}
	return out
}

// clVerifyChain fails the test when the run's event chain is broken.
func (f *clFix) clVerifyChain() {
	f.t.Helper()
	if problems := model.VerifyChain(f.H, f.Run()); len(problems) != 0 {
		f.t.Fatalf("event chain broken: %v", problems)
	}
}

// clNext is who acts next on a lane, from `status --unit`.
func (f *clFix) clNext(unit string) string {
	f.t.Helper()
	res := clMust(f.t, f.clCmd("status", "--unit", unit))
	var status map[string]any
	if err := json.Unmarshal([]byte(res.Stdout), &status); err != nil {
		f.t.Fatalf("status is not JSON: %v\n%s", err, res.Stdout)
	}
	return model.Str(status["next"])
}

// clRewriteRun changes the run record on disk (the run lock is not needed: no command runs).
func (f *clFix) clRewriteRun(change func(run model.Run)) {
	f.t.Helper()
	run := f.Run()
	change(run)
	if err := model.SaveRun(f.H, run); err != nil {
		f.t.Fatal(err)
	}
}
