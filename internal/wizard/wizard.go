// Package wizard is t12-wizard: guided setup and the everyday commands of a turbo-12f
// workspace. It runs only git, gh and the factory programs that sit beside its own
// executable (t12, t12-runner, t12-adapter), all through an Exec, and reads run records from the
// database through Env.LoadRun.
package wizard

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	WorkspaceFile  = "t12-workspace.json"
	Trunk          = "t12-trunk"
	Label          = "factory"
	DefaultFactory = "https://github.com/huyle-gradion/turbo-12f"
)

// Env is everything the wizard takes from outside itself.
type Env struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Getenv         func(string) string
	// Dir is the working directory: the workspace file is looked up here and a relative
	// --work-dir is resolved against it.
	Dir string
	// BinDir holds t12, t12-runner and t12-adapter.
	BinDir string
	Exec   Exec
	// Now is read by `run` to say how long a step has been running.
	Now func() time.Time
	// LoadRun is the run record of a task in the state home dir: nil with no error when the task has no run.
	LoadRun func(dir, taskID string) (map[string]any, error)
}

// osLoadRun reads the run from the database named by DATABASE_URL; dir is the state home's scratch directory.
func osLoadRun(dir, taskID string) (map[string]any, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	client, err := schema.Open(context.Background())
	if err != nil {
		return nil, err
	}
	home, err := record.Open(client, abs)
	if err != nil {
		return nil, err
	}
	exists, err := model.RunExists(home, taskID)
	if err != nil || !exists {
		return nil, err
	}
	return model.ReadRun(home, taskID)
}

// OSEnv is the real process: the factory programs are the ones beside this executable.
func OSEnv() (Env, error) {
	exe, err := os.Executable()
	if err != nil {
		return Env{}, err
	}
	dir, err := os.Getwd()
	if err != nil {
		return Env{}, err
	}
	return Env{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, Getenv: os.Getenv,
		Dir: dir, BinDir: filepath.Dir(exe), Exec: OSExec{}, Now: time.Now, LoadRun: osLoadRun}, nil
}

type wizard struct {
	Env
	in *bufio.Reader
}

// exit is an error that carries its own exit status; a blank message prints nothing.
type exit struct {
	code int
	msg  string
}

func (e exit) Error() string { return e.msg }

func fail(format string, args ...any) error { return exit{1, fmt.Sprintf(format, args...)} }

// Workspace is t12-workspace.json. The omp keys are read by `run`; setup does not write them.
type Workspace struct {
	ProjectRepo string `json:"project_repo"`
	WorkDir     string `json:"work_dir"`
	CommitName  string `json:"commit_name"`
	CommitEmail string `json:"commit_email"`
	RulesBranch string `json:"rules_branch"`
	TestCommand string `json:"test_command,omitempty"`
	OmpCmd      string `json:"omp_cmd,omitempty"`
	OmpProfile  string `json:"omp_profile,omitempty"`
	OmpModel    string `json:"omp_model,omitempty"`
}

// Main runs one wizard command and returns the exit status: 0 done, 1 refused or failed
// (the reason goes to stderr), 2 bad arguments.
func Main(args []string, env Env) int {
	w := &wizard{Env: env, in: bufio.NewReader(env.Stdin)}
	err := w.dispatch(args)
	var e exit
	switch {
	case err == nil:
		return 0
	case errors.As(err, &e):
		if e.msg != "" {
			fmt.Fprintln(env.Stderr, e.msg)
		}
		return e.code
	}
	fmt.Fprintln(env.Stderr, err)
	return 1
}

const usage = "usage: t12-wizard {setup,status,run,sync,answer,deliver,take} ..."

func (w *wizard) dispatch(args []string) error {
	if len(args) == 0 {
		return exit{2, usage + "\nt12-wizard: error: the following arguments are required: command"}
	}
	name, rest := args[0], args[1:]
	switch name {
	case "-h", "--help":
		fmt.Fprintln(w.Stdout, usage)
		return nil
	case "setup":
		return w.setup(rest, args)
	case "status", "run", "sync":
		if _, err := w.parse(name, rest, 0, 0, nil); err != nil {
			return err
		}
		ws, err := w.workspace()
		if err != nil {
			return err
		}
		return map[string]func(Workspace) error{"status": w.status, "run": w.run, "sync": w.sync}[name](ws)
	case "answer":
		var answer optString
		pos, err := w.parse(name, rest, 1, 1, func(set *flag.FlagSet) {
			set.Var(&answer, "answer", "the answer text; asked for when not given")
		})
		if err != nil {
			return err
		}
		return w.withIssues(pos, func(ws Workspace, issues []int) error { return w.answer(ws, issues[0], answer) })
	case "deliver":
		pos, err := w.parse(name, rest, 1, 1, nil)
		if err != nil {
			return err
		}
		return w.withIssues(pos, func(ws Workspace, issues []int) error { return w.deliver(ws, issues[0]) })
	case "take":
		pos, err := w.parse(name, rest, 1, -1, nil)
		if err != nil {
			return err
		}
		return w.withIssues(pos, w.take)
	}
	return exit{2, fmt.Sprintf("%s\nt12-wizard: error: invalid choice: %q", usage, name)}
}

// optString is a string flag that knows whether it was given.
type optString struct {
	value string
	set   bool
}

func (o *optString) String() string { return o.value }
func (o *optString) Set(v string) error {
	o.value, o.set = v, true
	return nil
}

// parse reads flags and positionals in any order, as argparse does, and checks that between
// min and max (no limit when negative) positionals are left.
func (w *wizard) parse(name string, args []string, min, max int, define func(*flag.FlagSet)) ([]string, error) {
	set := flag.NewFlagSet("t12-wizard "+name, flag.ContinueOnError)
	if define != nil {
		define(set)
	}
	var help bytes.Buffer
	set.SetOutput(&help)
	var pos []string
	for {
		if err := set.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				w.Stdout.Write(help.Bytes())
				return nil, exit{}
			}
			return nil, exit{2, strings.TrimSpace(help.String())}
		}
		rest := set.Args()
		if len(rest) == 0 {
			break
		}
		pos, args = append(pos, rest[0]), rest[1:]
	}
	if len(pos) < min || max >= 0 && len(pos) > max {
		return nil, exit{2, fmt.Sprintf("%s\nt12-wizard %s: error: wrong number of arguments: %q", usage, name, pos)}
	}
	return pos, nil
}

// withIssues reads issue numbers, then loads the workspace.
func (w *wizard) withIssues(pos []string, run func(Workspace, []int) error) error {
	issues := make([]int, len(pos))
	for i, p := range pos {
		n, err := strconv.Atoi(p)
		if err != nil {
			return exit{2, fmt.Sprintf("%s\nt12-wizard: error: invalid int value: %q", usage, p)}
		}
		issues[i] = n
	}
	ws, err := w.workspace()
	if err != nil {
		return err
	}
	return run(ws, issues)
}

// workspace is the workspace file here; without one every command but setup stops.
func (w *wizard) workspace() (Workspace, error) {
	if _, err := os.Stat(filepath.Join(w.Dir, WorkspaceFile)); err != nil {
		return Workspace{}, fail("no workspace here; run setup first (`t12-wizard setup`)")
	}
	return w.loadWorkspace()
}

func (w *wizard) loadWorkspace() (Workspace, error) {
	path := filepath.Join(w.Dir, WorkspaceFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return Workspace{}, fail("cannot read %s: %v", path, err)
	}
	data, err = migrateWorkspaceFile(path, data)
	if err != nil {
		return Workspace{}, fail("cannot update %s: %v", path, err)
	}
	var ws Workspace
	if err := json.Unmarshal(data, &ws); err != nil {
		return Workspace{}, fail("%s is not a valid workspace: %v", path, err)
	}
	if err := migrateWorkspaceClone(ws.WorkDir); err != nil {
		return Workspace{}, fail("cannot rename the project clone in %s: %v", ws.WorkDir, err)
	}
	for key, v := range map[string]string{"project_repo": ws.ProjectRepo, "work_dir": ws.WorkDir, "rules_branch": ws.RulesBranch} {
		if v == "" {
			return Workspace{}, fail("%s has no %s; run setup again", path, key)
		}
	}
	return ws, nil
}

// migrateWorkspaceFile renames the `product_repo` key a workspace file had before the project rename. It
// rewrites only that key, so the omp keys setup never wrote stay as they are; a file without it is returned untouched.
func migrateWorkspaceFile(path string, data []byte) ([]byte, error) {
	var doc map[string]json.RawMessage
	if json.Unmarshal(data, &doc) != nil {
		return data, nil // the caller reports a file that is not JSON
	}
	old, ok := doc["product_repo"]
	if !ok {
		return data, nil
	}
	if _, set := doc["project_repo"]; !set {
		doc["project_repo"] = old
	}
	delete(doc, "product_repo")
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	out = append(out, '\n')
	return out, store.AtomicWrite(path, out, 0o600)
}

// migrateWorkspaceClone renames the clone of the project repository from <work dir>/product to
// <work dir>/project, unless the new one exists already.
func migrateWorkspaceClone(workDir string) error {
	oldDir, newDir := filepath.Join(workDir, "product"), filepath.Join(workDir, "project")
	if _, err := os.Stat(oldDir); err != nil {
		return nil
	}
	if _, err := os.Stat(newDir); err == nil {
		return nil
	}
	return os.Rename(oldDir, newDir)
}

// tool is the path of a factory program beside the wizard.
func (w *wizard) tool(name string) string { return filepath.Join(w.BinDir, name) }

// exec runs one program in dir (the working directory when empty).
func (w *wizard) exec(dir string, env map[string]string, argv ...string) (Result, error) {
	if dir == "" {
		dir = w.Dir
	}
	r, err := w.Exec.Run(Cmd{Argv: argv, Dir: dir, Env: env})
	if err != nil {
		return Result{}, fail("could not run %s: %v", argv[0], err)
	}
	return r, nil
}

// loggedIn says whether gh has a forge login.
func (w *wizard) loggedIn() (bool, error) {
	r, err := w.exec("", nil, "gh", "auth", "status")
	return r.Code == 0, err
}

// ghToken is the login's token, "" when gh has none; it is never stored.
func (w *wizard) ghToken() (string, error) {
	r, err := w.exec("", nil, "gh", "auth", "token")
	return strings.TrimSpace(r.Stdout), err
}

// slug is owner/name of a clone URL.
func slug(repo string) string {
	parts := strings.Split(strings.ReplaceAll(strings.TrimSuffix(strings.TrimRight(repo, "/"), ".git"), ":", "/"), "/")
	return strings.Join(parts[max(0, len(parts)-2):], "/")
}

// input prints a prompt and reads one line; ok is false at end of input.
func (w *wizard) input(prompt string) (line string, ok bool) {
	fmt.Fprint(w.Stdout, prompt)
	line, err := w.in.ReadString('\n')
	if err != nil && line == "" {
		return "", false
	}
	return strings.TrimSpace(line), true
}

func (w *wizard) confirm(question string) bool {
	line, _ := w.input(question + " [y/N] ")
	return strings.EqualFold(line, "y") || strings.EqualFold(line, "yes")
}

func (w *wizard) printf(format string, args ...any) { fmt.Fprintf(w.Stdout, format+"\n", args...) }

func writeJSON(path string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}
