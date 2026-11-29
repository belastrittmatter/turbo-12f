// Package wizard holds the end-to-end tests of t12-wizard: the built binary installed
// beside fake t12, t12-runner and t12-adapter programs, with fake git and gh on PATH. One
// test per user path. The fakes are tests/support/bin/wizardfake, built once.
package wizard_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
	"github.com/huyle-gradion/turbo-12f/tests/support/wizardfake"
)

const (
	factoryURL = "https://example.invalid/factory.git"
	projectURL = "https://example.invalid/acme/shop.git"
)

var wizardBin, fakeBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "t12-e2e-wizard-")
	if err != nil {
		panic(err)
	}
	wizardBin, fakeBin = filepath.Join(dir, "t12-wizard"), filepath.Join(dir, "wizardfake")
	for out, pkg := range map[string]string{wizardBin: "../../../cmd/t12-wizard", fakeBin: "../../support/bin/wizardfake"} {
		if msg, err := exec.Command("go", "build", "-o", out, pkg).CombinedOutput(); err != nil {
			panic(string(msg))
		}
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := exefile.Write(to, data, 0o755); err != nil {
		t.Fatal(err)
	}
}

type machine struct {
	t                          *testing.T
	root, install, path, state string
	cwd, work                  string
	env                        map[string]string
	// h is the state home's database, made by home when a test needs a run record in it.
	h record.Home
}

// home is the wizard's state home (<work>/state) on a test schema of its own; the wizard's commands reach the
// same schema once it exists.
func (m *machine) home() record.Home {
	m.t.Helper()
	if m.h.DB == nil {
		h, err := record.Open(dbtest.New(m.t), filepath.Join(m.work, "state"))
		if err != nil {
			m.t.Fatal(err)
		}
		m.h = h
	}
	return m.h
}

// newMachine installs the wizard with its sibling programs in one folder, puts fake git and
// gh on PATH, and puts a decoy t12 on PATH: a wizard that looked tools up there would fail.
func newMachine(t *testing.T) *machine {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir()) // the programs report real paths; macOS's /var is a link to /private/var
	if err != nil {
		t.Fatal(err)
	}
	m := &machine{t: t, root: root, install: filepath.Join(root, "install"), path: filepath.Join(root, "pathbin"),
		state: filepath.Join(root, "fake"), cwd: filepath.Join(root, "cwd"), work: filepath.Join(root, "work"),
		env: map[string]string{}}
	for _, d := range []string{m.install, m.path, m.state, m.cwd, m.work} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	copyFile(t, wizardBin, filepath.Join(m.install, "t12-wizard"))
	for _, name := range []string{"t12", "t12-runner", "t12-adapter"} {
		copyFile(t, fakeBin, filepath.Join(m.install, name))
	}
	for _, name := range []string{"git", "gh"} {
		copyFile(t, fakeBin, filepath.Join(m.path, name))
	}
	if err := exefile.Write(filepath.Join(m.path, "t12-adapter"), []byte("#!/bin/sh\nexit 99\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := exefile.Write(filepath.Join(m.path, "t12"), []byte("#!/bin/sh\nexit 99\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return m
}

type result struct {
	code        int
	out, errOut string
}

func (r result) all() string { return r.out + r.errOut }

func (m *machine) command(dir, stdin string, args ...string) *exec.Cmd {
	cmd := exec.Command(filepath.Join(m.install, "t12-wizard"), args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + m.path, "HOME=" + m.root, "FAKE_STATE=" + m.state}
	if m.h.DB != nil {
		cmd.Env = append(cmd.Env, recordtest.Env(m.h)...)
	}
	for k, v := range m.env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stdin = strings.NewReader(stdin)
	return cmd
}

func (m *machine) wizardIn(dir, stdin string, args ...string) result {
	m.t.Helper()
	var out, errOut bytes.Buffer
	cmd := m.command(dir, stdin, args...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		m.t.Fatal(err)
	}
	return result{cmd.ProcessState.ExitCode(), out.String(), errOut.String()}
}

func (m *machine) wizard(args ...string) result { return m.wizardIn(m.work, "", args...) }

func (m *machine) setup(extra ...string) result {
	args := []string{"setup", "--project-repo", projectURL, "--work-dir", m.work, "--commit-name", "Ada Dev",
		"--commit-email", "ada@example.com", "--rules-branch", "local", "--factory-repo", factoryURL}
	return m.wizardIn(m.cwd, "", append(args, extra...)...)
}

func (m *machine) log() []wizardfake.Call { return wizardfake.Log(m.state) }

func (m *machine) callsOf(tool string, prefix ...string) []wizardfake.Call {
	var found []wizardfake.Call
	for _, c := range m.log() {
		if c.Tool == tool && len(c.Args) >= len(prefix) && strings.Join(c.Args[:len(prefix)], " ") == strings.Join(prefix, " ") {
			found = append(found, c)
		}
	}
	return found
}

func (m *machine) write(rel string, v any) {
	m.t.Helper()
	data, _ := json.Marshal(v)
	path := filepath.Join(m.work, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) board(rows ...map[string]any) {
	m.t.Helper()
	data, _ := json.Marshal(rows)
	if err := os.WriteFile(filepath.Join(m.state, "board.json"), data, 0o644); err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) run(phase string, extra map[string]any) {
	rec := map[string]any{"task_id": "gh-7", "phase": phase, "branch": "task/gh-7", "delivery_adapter": "github",
		"worktree": filepath.Join(m.work, "state", "worktrees", "gh-7"), "escalations": []any{}}
	maps.Copy(rec, extra)
	if err := os.MkdirAll(rec["worktree"].(string), 0o755); err != nil {
		m.t.Fatal(err)
	}
	if err := model.SaveRun(m.home(), rec); err != nil {
		m.t.Fatal(err)
	}
}

func lines(text string) []string {
	var out []string
	for l := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

// TestSetupThenStatusTakeAndSyncOnARealBinary is the setup path (unit: TestSetupWith...,
// TestARerun...) and the take, status and sync paths through a built wizard.
func TestSetupThenStatusTakeAndSyncOnABuiltWizard(t *testing.T) {
	m := newMachine(t)
	r := m.setup()
	if r.code != 0 || !strings.HasPrefix(r.out, "workspace ready: "+filepath.Join(m.work, "t12-workspace.json")+"\n") {
		t.Fatalf("setup: code %d: %s", r.code, r.all())
	}
	if !strings.Contains(r.out, "note: the starter profile has no unit tier") {
		t.Fatalf("no note about the missing unit tier: %s", r.out)
	}
	for _, c := range m.callsOf("t12", "init") {
		if c.Exe != filepath.Join(m.install, "t12") {
			t.Fatalf("t12 init ran %s, not the t12 beside the wizard", c.Exe)
		}
	}
	if len(m.callsOf("t12", "init")) != 1 {
		t.Fatalf("t12 init ran %d times", len(m.callsOf("t12", "init")))
	}
	if raw, _ := os.ReadFile(filepath.Join(m.work, "t12-workspace.json")); strings.Contains(string(raw), "tok-123") {
		t.Fatal("a token reached the workspace file")
	}

	// A rerun with the same answers changes nothing.
	before := len(m.log())
	if r = m.setup(); r.code != 0 || !strings.Contains(r.out, "workspace already set up; nothing to change") || len(m.log()) != before {
		t.Fatalf("rerun: code %d: %s", r.code, r.all())
	}

	m.board()
	if r = m.wizard("status"); r.code != 0 || !strings.Contains(r.out, "No runs yet; start one with `t12-wizard take <issue number>`.") {
		t.Fatalf("status: code %d: %s", r.code, r.all())
	}

	r = m.wizard("take", "5", "6", "7", "8")
	state := filepath.Join(m.work, "state")
	want := []string{"issue 5: queued", "issue 6: skipped: no Acceptance criteria heading with a list",
		"issue 7: queued", "issue 8: skipped: left alone, a run exists in " + state}
	if got := lines(r.out); r.code != 0 || strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("take: code %d: %q", r.code, r.all())
	}
	intake := m.callsOf("t12-adapter", "github-issues", "intake")
	if len(intake) != 1 || intake[0].Exe != filepath.Join(m.install, "t12-adapter") || intake[0].Token != "tok-123" {
		t.Fatalf("intake = %+v (the decoy t12-adapter on PATH exits 99)", intake)
	}

	m.board(map[string]any{"task_id": "gh-5", "phase": "local-verified", "next": "human: merge"},
		map[string]any{"task_id": "gh-6", "phase": "tdd", "next": "red: red", "busy": true})
	r = m.wizard("status")
	want = []string{"gh-5: finished and verified; deliver it.", "gh-6: still in progress (tdd); rerun the factory to keep it moving."}
	if got := lines(r.out); r.code != 0 || strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("status: code %d: %q", r.code, r.all())
	}

	r = m.wizard("sync")
	if r.code != 0 || r.out != "synced\n" {
		t.Fatalf("sync: code %d: %s", r.code, r.all())
	}
	if rebases := m.callsOf("git", "rebase", "main"); len(rebases) != 1 || rebases[0].Cwd != filepath.Join(m.work, "project") {
		t.Fatalf("rebase calls = %v", rebases)
	}

	m.env["FAKE_CONFLICT"] = "1"
	r = m.wizard("sync")
	if r.code != 1 || !strings.Contains(r.errOut, "The rebase was aborted and the project clone is on main.") ||
		len(m.callsOf("git", "rebase", "--abort")) != 1 {
		t.Fatalf("conflicting sync: code %d: %s", r.code, r.all())
	}
}

// TestSetupFailureNamesTheRetryAndARerunConverges is the failed-setup path on real processes.
func TestSetupFailureNamesTheRetryAndARerunConverges(t *testing.T) {
	m := newMachine(t)
	m.env["FAKE_FAIL"] = "t12 init"
	r := m.setup()
	if r.code != 1 || !strings.Contains(r.errOut, "setup failed at step 't12 init'") ||
		!strings.Contains(r.errOut, "retry: t12-wizard setup --project-repo "+projectURL) {
		t.Fatalf("code %d: %s", r.code, r.all())
	}
	if _, err := os.Stat(filepath.Join(m.work, "t12-workspace.json")); err == nil {
		t.Fatal("a failed setup left a workspace file")
	}
	delete(m.env, "FAKE_FAIL")
	before := len(m.log())
	if r = m.setup(); r.code != 0 {
		t.Fatalf("rerun: %s", r.all())
	}
	for _, c := range m.log()[before:] {
		if c.Tool == "git" && (c.Args[0] == "clone" || c.Args[0] == "commit" || len(c.Args) > 1 && c.Args[1] == "-b") {
			t.Fatalf("the rerun repeated %v", c.Args)
		}
	}

	n := newMachine(t)
	n.env["FAKE_NO_AUTH"] = "1"
	if r = n.setup(); r.code != 1 || !strings.Contains(r.errOut, "gh auth login") {
		t.Fatalf("no login: code %d: %s", r.code, r.all())
	}
}

// TestRunPrintsProgressWhileTheRunnerIsStillRunning uses a fake runner that sleeps and a
// short progress interval: the first progress line must arrive before the runner exits.
func TestRunPrintsProgressWhileTheRunnerIsStillRunning(t *testing.T) {
	m := newMachine(t)
	if r := m.setup("--test-command", "go test ./..."); r.code != 0 {
		t.Fatal(r.all())
	}
	m.write("state/queue/gh-7.json", map[string]any{})
	m.board(map[string]any{"task_id": "gh-7", "phase": "tdd", "next": "red: red", "busy": true})
	m.env["FAKE_RUNNER_SLEEP"] = "1.5"
	m.env["T12_WIZARD_PROGRESS_SECS"] = "0.2"

	cmd := m.command(m.work, "", "run")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var got []string
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if len(got) == 0 {
			if _, err := os.Stat(filepath.Join(m.state, "runner-done")); err == nil {
				t.Fatal("the first progress line came only after the runner had finished")
			}
		}
		got = append(got, sc.Text())
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("run: %v: %s", err, errOut.String())
	}
	progress := regexp.MustCompile(`^gh-7: red: red, running for \d+s$`)
	if len(got) < 3 {
		t.Fatalf("only %d progress lines: %q", len(got), got)
	}
	for _, l := range got {
		if !progress.MatchString(l) {
			t.Fatalf("not a progress line: %q", l)
		}
	}
	runner := m.callsOf("t12-runner")
	if len(runner) != 1 || runner[0].Exe != filepath.Join(m.install, "t12-runner") {
		t.Fatalf("runner = %+v", runner)
	}

	m.env["FAKE_RUNNER_FAIL"] = "1"
	m.env["T12_WIZARD_PROGRESS_SECS"] = "60"
	m.env["FAKE_RUNNER_SLEEP"] = "0"
	r := m.wizard("run")
	if r.code != 1 || !strings.Contains(r.errOut, "the runner failed (exit 2):\ngh-7: red step failed: boom\nretry: t12-wizard run") {
		t.Fatalf("failing run: code %d: %s", r.code, r.all())
	}
}

// TestAnswerThenDeliverOnABuiltWizard is the answer and deliver paths: the wizard asks the
// person, pushes, opens the pull request, records it, and never merges.
func TestAnswerThenDeliverOnABuiltWizard(t *testing.T) {
	m := newMachine(t)
	if r := m.setup(); r.code != 0 {
		t.Fatal(r.all())
	}
	m.run("paused", map[string]any{"escalations": []any{map[string]any{"question": "Which currency?", "answer": nil}}})
	r := m.wizardIn(m.work, "euros\n", "answer", "7")
	if r.code != 0 || !strings.HasPrefix(r.out, "Which currency?\nYour answer: ") {
		t.Fatalf("answer: code %d: %s", r.code, r.all())
	}
	resume := m.callsOf("t12", "resume")
	if len(resume) != 1 || resume[0].Args[len(resume[0].Args)-1] != "euros" {
		t.Fatalf("resume = %+v", resume)
	}
	if r = m.wizardIn(m.work, "", "answer", "7"); r.code != 1 || len(m.callsOf("t12", "resume")) != 1 {
		t.Fatalf("answering without an answer recorded one: code %d: %s", r.code, r.all())
	}

	if r = m.wizard("deliver", "7"); r.code != 1 || !strings.Contains(r.errOut, "gh-7 is in phase 'paused', not local-verified; nothing was pushed") {
		t.Fatalf("deliver of a paused run: code %d: %s", r.code, r.all())
	}
	if len(m.callsOf("git", "push")) != 0 {
		t.Fatal("a run that is not local-verified was pushed")
	}

	m.run("local-verified", nil)
	r = m.wizard("deliver", "7")
	if r.code != 0 || r.out != "gh-7 delivered: "+wizardfake.PR+"\n" {
		t.Fatalf("deliver: code %d: %s", r.code, r.all())
	}
	var order []string
	for _, c := range m.log() {
		if c.Tool == "git" && c.Args[0] == "push" || c.Tool == "t12-adapter" || c.Tool == "t12" && c.Args[0] == "deliver" {
			order = append(order, c.Tool+" "+c.Args[0])
			if c.Cwd != filepath.Join(m.work, "state", "worktrees", "gh-7") {
				t.Fatalf("%s ran in %s", c.Tool, c.Cwd)
			}
		}
		if strings.Contains(strings.ToLower(strings.ReplaceAll(strings.Join(c.Args, " "), m.root, "")), "merge") {
			t.Fatalf("the wizard asked for a merge: %v", c)
		}
	}
	if strings.Join(order, ", ") != "git push, t12-adapter github, t12 deliver" {
		t.Fatalf("delivery steps = %v", order)
	}

	m.env["FAKE_FAIL"] = "create-pr"
	r = m.wizard("deliver", "7")
	if r.code != 1 || !strings.Contains(r.errOut, "delivery failed at step 'open pull request':") ||
		strings.Count(r.errOut, "retry: ") != 1 {
		t.Fatalf("failing deliver: code %d: %s", r.code, r.all())
	}
}

// TestACommandWithoutAWorkspaceSaysSetupFirst runs the built wizard where nothing is set up.
func TestACommandWithoutAWorkspaceSaysSetupFirst(t *testing.T) {
	m := newMachine(t)
	for _, args := range [][]string{{"status"}, {"take", "5"}, {"run"}, {"sync"}, {"answer", "5"}, {"deliver", "5"}} {
		r := m.wizardIn(m.cwd, "", args...)
		if r.code != 1 || !strings.Contains(r.errOut, "no workspace here; run setup first (`t12-wizard setup`)") {
			t.Fatalf("%v: code %d: %s", args, r.code, r.all())
		}
	}
	if len(m.log()) != 0 {
		t.Fatalf("programs ran: %v", m.log())
	}
	if r := m.wizardIn(m.cwd, "", "take", "abc"); r.code != 2 {
		t.Fatalf("a bad issue number must exit 2, got %d", r.code)
	}
}
