// Package wizard tests t12-wizard in this process: the programs it runs are the in-memory
// fakes of tests/support/wizardfake behind the wizard's Exec, the clock is a fake one, and
// stdin, stdout, stderr and the environment are values the test passes.
package wizard_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/wizard"
	"github.com/huyle-gradion/turbo-12f/tests/support/wizardfake"
)

const (
	factoryURL = "https://example.invalid/factory.git"
	projectURL = "https://example.invalid/acme/shop.git"
)

type world struct {
	t                         *testing.T
	root, bin, state, cwd, wd string
	env                       map[string]string
	exec                      *wizardfake.Exec
	clock                     *wizardfake.Clock
	// h is the state home's database, made by the first test step that stores a run.
	h record.Home
}

// home is the state home on its own test schema, made on first use.
func (w *world) home() record.Home {
	w.t.Helper()
	if w.h.DB == nil {
		w.h = recordtest.New(w.t)
	}
	return w.h
}

// loadRun is the wizard's way to read a run: from the database, nil when this test stored none.
func (w *world) loadRun(_, taskID string) (map[string]any, error) {
	if w.h.DB == nil {
		return nil, nil
	}
	if exists, err := model.RunExists(w.h, taskID); err != nil || !exists {
		return nil, err
	}
	return model.ReadRun(w.h, taskID)
}

type result struct {
	code        int
	out, errOut string
}

// all is both streams, as a person sees them.
func (r result) all() string { return r.out + r.errOut }

// newWorld is a machine with an empty install folder (bin), an empty folder to run setup in
// (cwd), a work folder (wd) and the folder the fake programs keep their state in.
func newWorld(t *testing.T) *world {
	t.Helper()
	root := t.TempDir()
	w := &world{t: t, root: root, bin: filepath.Join(root, "install"), state: filepath.Join(root, "fake"),
		cwd: filepath.Join(root, "cwd"), wd: filepath.Join(root, "work"), env: map[string]string{}, clock: wizardfake.NewClock()}
	for _, d := range []string{w.bin, w.state, w.cwd, w.wd} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w.exec = &wizardfake.Exec{State: w.state, Env: w.env, Clock: w.clock}
	return w
}

// wizard runs one command in dir with the given stdin.
func (w *world) wizardIn(dir, stdin string, args ...string) result {
	w.t.Helper()
	var out, errOut bytes.Buffer
	code := wizard.Main(args, wizard.Env{
		Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &errOut,
		Getenv: func(k string) string { return w.env[k] },
		Dir:    dir, BinDir: w.bin, Exec: w.exec, Now: w.clock.Now, LoadRun: w.loadRun,
	})
	return result{code, out.String(), errOut.String()}
}

// wizard runs a command in the work folder, where a set-up workspace is.
func (w *world) wizard(args ...string) result { return w.wizardIn(w.wd, "", args...) }

// setupFlags are all five answers as flags, so setup never asks.
func (w *world) setupFlags(name, rules string) []string {
	return []string{"setup", "--project-repo", projectURL, "--work-dir", w.wd, "--commit-name", name,
		"--commit-email", "ada@example.com", "--rules-branch", rules, "--factory-repo", factoryURL}
}

func (w *world) setup(extra ...string) result {
	w.t.Helper()
	return w.wizardIn(w.cwd, "", append(w.setupFlags("Ada Dev", "local"), extra...)...)
}

// workspace writes t12-workspace.json as a finished setup leaves it.
func (w *world) workspace(rules string, extra map[string]any) {
	w.t.Helper()
	ws := map[string]any{"project_repo": "https://github.com/acme/shop.git", "work_dir": w.wd,
		"commit_name": "Ada", "commit_email": "ada@example.com", "rules_branch": rules}
	for k, v := range extra {
		ws[k] = v
	}
	data, _ := json.Marshal(ws)
	if err := os.WriteFile(filepath.Join(w.wd, wizard.WorkspaceFile), data, 0o644); err != nil {
		w.t.Fatal(err)
	}
}

// run stores a run record of issue 7 in the state home.
func (w *world) run(phase string, extra map[string]any) {
	w.t.Helper()
	rec := map[string]any{"task_id": "gh-7", "phase": phase, "branch": "task/gh-7", "delivery_adapter": "github",
		"worktree": filepath.Join(w.wd, "state", "worktrees", "gh-7"), "escalations": []any{}}
	for k, v := range extra {
		rec[k] = v
	}
	if err := model.SaveRun(w.home(), rec); err != nil {
		w.t.Fatal(err)
	}
}

// board sets what `t12 board --json` prints.
func (w *world) board(rows ...map[string]any) {
	w.t.Helper()
	if rows == nil {
		rows = []map[string]any{}
	}
	data, _ := json.Marshal(rows)
	if err := os.WriteFile(filepath.Join(w.state, "board.json"), data, 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) log() []wizardfake.Call { return wizardfake.Log(w.state) }

// tool is the path of a factory program in the install folder.
func (w *world) tool(name string) string { return filepath.Join(w.bin, name) }

// flagValue is the argument after flag, "" when there is none.
func flagValue(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// callsOf are the logged calls of one program whose arguments start with the given words.
func callsOf(calls []wizardfake.Call, tool string, prefix ...string) []wizardfake.Call {
	var found []wizardfake.Call
	for _, c := range calls {
		if c.Tool == tool && len(c.Args) >= len(prefix) && strings.Join(c.Args[:len(prefix)], " ") == strings.Join(prefix, " ") {
			found = append(found, c)
		}
	}
	return found
}

// lines are the non-blank lines of text.
func lines(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
