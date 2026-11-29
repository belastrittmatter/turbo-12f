package lanes

import (
	"bytes"
	"encoding/json"
	"fmt"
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

// The flow project is the modules a.sh, b.sh and c.sh, each with a function fa, fb, fc that
// prints 0, and the base test tests/unit/z_pair.sh, which passes unless a.sh and b.sh both carry
// the marker "tag=same". A unit's red test is tests/unit/<name>.sh: it wants the function to
// print 1 and fails with "FAIL <name>.sh:3: ..." on its third line. A green that keeps the
// marker passes in its own lane; two such greens together fail z_pair on the merge, and no lane's
// test names it, so the failure goes to the integration green.

const mdUnitCommand = `for f in tests/unit/*.sh; do [ -e "$f" ] || continue; sh "$f" || exit 1; done`

const mdPairTest = "n=$(cat a.sh b.sh | grep -c 'tag=same')\n[ \"$n\" -lt 2 ] && exit 0\necho \"FAIL z_pair.sh:3: the tags clash\" >&2\nexit 1\n"

func mdDeps(lock string, h record.Home) cli.Deps {
	return cli.Deps{DB: h.DB, Git: gitio.Exec, Host: sandbox.OSHost, Tiers: runner.Tiers{Lock: runner.TimedLock{Path: lock}},
		Run: runner.Run, Trees: cli.TreeOf}
}

// mdFix is a prepared run of the three modules, ready for the analyzer.
type mdFix struct {
	*toyrepo.Repo
	t *testing.T
}

func mdNewFix(t *testing.T) *mdFix {
	t.Helper()
	h := recordtest.New(t)
	deps := mdDeps(filepath.Join(t.TempDir(), "timed.lock"), h)
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := cli.Main(args, &stdout, &stderr, deps)
		return code, stdout.String(), stderr.String()
	}
	files := map[string]string{"tests/unit/z_pair.sh": mdPairTest}
	for _, n := range []string{"a", "b", "c"} {
		files[n+".sh"] = fmt.Sprintf("f%s() { echo 0; }\n", n)
	}
	r := toyrepo.New(t, run, toyrepo.Options{Files: files,
		Tiers:   map[string]any{"unit": toyrepo.Tier([]string{"tests/unit/**"}, "sh", "-c", mdUnitCommand)},
		Profile: map[string]any{"assertion_pattern": "FAIL"},
		Task:    map[string]any{"op_limit": 200, "attempt_limit": 20, "refactor_skip_max_lines": 100}, Home: h,
		Criteria: []any{"fa returns 1", "fb returns 1", "fc returns 1"}})
	if res := r.Prepare(); res.Code != 0 {
		t.Fatalf("prepare exited %d:\n%s", res.Code, res.Out())
	}
	return &mdFix{Repo: r, t: t}
}

func mdUnit(id, name string, after ...string) map[string]any {
	deps := make([]any, len(after))
	for i, a := range after {
		deps[i] = a
	}
	return map[string]any{"id": id, "owns": []any{name + ".sh"}, "tests": []any{"tests/unit/" + name + ".sh"},
		"after": deps, "needed": "owns its own module"}
}

func mdItem(unit string, criterion int) map[string]any {
	item := toyrepo.Item(fmt.Sprintf("f%c returns 1", 'a'+criterion), "unit", criterion)
	item["unit"] = unit
	return item
}

// mdFanOut is the analyzer's list of units and items; the run fans out. With three units U3
// follows U1 and U2.
func (f *mdFix) mdFanOut(units int) {
	f.t.Helper()
	list := []any{mdUnit("U1", "a"), mdUnit("U2", "b")}
	items := []map[string]any{mdItem("U1", 0), mdItem("U2", 1)}
	if units == 2 {
		items[0]["criteria"] = []any{0, 2}
	}
	if units == 3 {
		list = append(list, mdUnit("U3", "c", "U1", "U2"))
		items = append(items, mdItem("U3", 2))
	}
	args := toyrepo.ListReady(items...)
	args["units"] = list
	mdMust(f.t, f.Call("analyzer", "test_list_ready", args))
}

func mdMust(t *testing.T, res toyrepo.Result) toyrepo.Result {
	t.Helper()
	if res.Code != 0 {
		t.Fatalf("exited %d:\n%s", res.Code, res.Out())
	}
	return res
}

func (f *mdFix) mdWT(unit string) string { return filepath.Join(f.Home, "worktrees", f.ID+"@"+unit) }

// mdAct is an act call of a lane; unit "" is the run's.
func (f *mdFix) mdAct(unit, role, tool string, args map[string]any, patch string) toyrepo.Result {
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
	if patch != "" {
		toyrepo.WriteFile(f.t, dir, "work.patch", patch)
		argv = append(argv, "--patch", filepath.Join(dir, "work.patch"))
	}
	return f.T12(argv...)
}

// mdPatch is the real `git diff` of one tracked file of a worktree changed to text; the file is put back.
func (f *mdFix) mdPatch(dir, file, text string) string {
	f.t.Helper()
	toyrepo.WriteFile(f.t, dir, file, text)
	cmd := exec.Command("git", "diff", "--binary", "HEAD", "--", file)
	cmd.Dir = dir
	patch, err := cmd.Output()
	if err != nil {
		f.t.Fatalf("git diff: %v", err)
	}
	toyrepo.Git(f.t, dir, "checkout", "-q", "HEAD", "--", file)
	return string(patch)
}

func (f *mdFix) mdRed(unit, name string) toyrepo.Result {
	f.t.Helper()
	file := "tests/unit/" + name + ".sh"
	test := fmt.Sprintf(". ./%[1]s.sh\n[ \"$(f%[1]s)\" = 1 ] && exit 0\necho \"FAIL %[1]s.sh:3: f%[1]s is not 1\" >&2\nexit 1\n", name)
	toyrepo.WriteFile(f.t, f.mdWT(unit), file, test)
	return f.mdAct(unit, "red", "red_test_ready", toyrepo.RedArgs(unit+"-T1", file, name+".sh", 3), "")
}

// mdGreen makes the module print one; tagged keeps the marker z_pair looks for.
func (f *mdFix) mdGreen(unit, name string, tagged bool) toyrepo.Result {
	f.t.Helper()
	text := fmt.Sprintf("f%s() { echo 1; }", name)
	if tagged {
		text += " # tag=same"
	}
	patch := f.mdPatch(f.mdWT(unit), name+".sh", text+"\n")
	return f.mdAct(unit, "green", "green_ready", map[string]any{"summary": "return one"}, patch)
}

func (f *mdFix) mdNoCheat(unit string) toyrepo.Result {
	f.t.Helper()
	return f.mdAct(unit, "red", "no_cheat_left", map[string]any{"reason": "every case is covered"}, "")
}

// mdFinish takes a lane through red, green and no_cheat_left.
func (f *mdFix) mdFinish(unit, name string, tagged bool) {
	f.t.Helper()
	mdMust(f.t, f.mdRed(unit, name))
	mdMust(f.t, f.mdGreen(unit, name, tagged))
	mdMust(f.t, f.mdNoCheat(unit))
}

func (f *mdFix) mdIntegrate(unit string) toyrepo.Result {
	f.t.Helper()
	return f.T12(append([]string{"tdd-step"}, append(f.Flags(), "--unit", unit)...)...)
}

func (f *mdFix) mdLane(unit string) map[string]any {
	f.t.Helper()
	lane, err := model.LoadLane(f.H, f.ID, unit)
	if err != nil {
		f.t.Fatal(err)
	}
	return lane
}

// mdCmd runs a t12 command with the run's --home and --task-id after its name.
func (f *mdFix) mdCmd(args ...string) toyrepo.Result {
	f.t.Helper()
	return f.T12(append([]string{args[0]}, append(f.Flags(), args[1:]...)...)...)
}

// mdJSONOf decodes a command's stdout.
func (f *mdFix) mdJSONOf(res toyrepo.Result) map[string]any {
	f.t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Stdout), &out); err != nil {
		f.t.Fatalf("not JSON: %v\n%s", err, res.Stdout)
	}
	return out
}

// mdVerified runs `verify` and fails the test unless every check passes.
func (f *mdFix) mdVerified(when string) {
	f.t.Helper()
	res := f.mdCmd("verify")
	if res.Code != 0 || strings.Contains(res.Stdout, "FAIL") {
		f.t.Fatalf("verify %s exited %d:\n%s", when, res.Code, res.Out())
	}
	for _, check := range []string{"event-chain", "evidence-refs", "exit-codes", "worktree", "manifest"} {
		if !strings.Contains(res.Stdout, "PASS "+check) {
			f.t.Fatalf("verify %s did not report %s:\n%s", when, check, res.Stdout)
		}
	}
}
