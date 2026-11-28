// Package wizardfake is the stand-in for every program t12-wizard runs: git, gh, t12,
// t12-runner and t12-adapter. One behaviour serves two tiers: the unit tier runs it in this
// process behind Exec (a wizard.Exec), the e2e tier builds it as one binary
// (tests/support/bin/wizardfake) that acts as the program it is called as.
//
// State lives in the folder FAKE_STATE names: log.jsonl (one Call per run), flag files for
// git's branch state, and board.json (what `t12 board --json` prints). Environment:
//
//	FAKE_STATE        folder for log and state (required)
//	FAKE_FAIL         a program whose "name arg arg..." contains this text exits 1, "boom from <text>"
//	FAKE_NO_AUTH      gh has no login
//	FAKE_CONFLICT     git rebase conflicts
//	FAKE_RUNNER_FAIL  t12-runner exits 2 with a message
//	FAKE_RUNNER_SLEEP seconds t12-runner takes (the caller's sleep decides what that means); the
//	flag file runner-done exists once it has slept
//	FAKE_INTAKE_FAIL  intake exits 1 with this text and prints nothing
//	FAKE_OUTCOME      the outcome of a delivery report (default confirmed)
package wizardfake

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// PR is the reference a confirmed delivery reports.
const PR = "https://example.invalid/acme/shop/pull/7"

// Call is one logged run of a fake program.
type Call struct {
	Tool  string   `json:"tool"`
	Exe   string   `json:"exe"`
	Args  []string `json:"args"`
	Cwd   string   `json:"cwd"`
	Token string   `json:"token"`
}

// Programs are the names the wizard may run.
var Programs = []string{"git", "gh", "t12", "t12-runner", "t12-adapter"}

// Log reads the calls made so far.
func Log(state string) []Call {
	f, err := os.Open(filepath.Join(state, "log.jsonl"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var calls []Call
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var c Call
		if json.Unmarshal(sc.Bytes(), &c) == nil {
			calls = append(calls, c)
		}
	}
	return calls
}

// Main acts as program name (git, gh, t12, ...) called with args from dir. exe is argv[0]
// as the caller wrote it. sleep waits for FAKE_RUNNER_SLEEP.
func Main(exe string, args []string, dir string, getenv func(string) string, stdout, stderr io.Writer, sleep func(time.Duration)) int {
	name := filepath.Base(exe)
	state := getenv("FAKE_STATE")
	line, _ := json.Marshal(Call{Tool: name, Exe: exe, Args: args, Cwd: dir, Token: getenv("GITHUB_TOKEN")})
	if f, err := os.OpenFile(filepath.Join(state, "log.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintf(f, "%s\n", line)
		f.Close()
	}
	s := &fake{name: name, args: args, dir: dir, state: state, getenv: getenv, out: stdout, err: stderr}
	if fail := getenv("FAKE_FAIL"); fail != "" && strings.Contains(strings.Join(append([]string{name}, args...), " "), fail) {
		return s.die(1, "boom from "+fail)
	}
	switch name {
	case "gh":
		return s.gh()
	case "git":
		return s.git()
	case "t12":
		return s.t12()
	case "t12-runner":
		if secs, err := strconv.ParseFloat(getenv("FAKE_RUNNER_SLEEP"), 64); err == nil {
			sleep(time.Duration(secs * float64(time.Second)))
		}
		s.setFlag("runner-done", true)
		if getenv("FAKE_RUNNER_FAIL") != "" {
			return s.die(2, "gh-7: red step failed: boom")
		}
		return 0
	case "t12-adapter":
		return s.adapter()
	}
	return s.die(127, name+": not a program the wizard runs")
}

type fake struct {
	name, dir, state string
	args             []string
	getenv           func(string) string
	out, err         io.Writer
}

func (s *fake) die(code int, msg string) int {
	fmt.Fprintln(s.err, msg)
	return code
}

func (s *fake) flag(name string) bool {
	_, err := os.Stat(filepath.Join(s.state, name))
	return err == nil
}

func (s *fake) setFlag(name string, on bool) {
	path := filepath.Join(s.state, name)
	if on {
		os.WriteFile(path, nil, 0o644)
	} else {
		os.Remove(path)
	}
}

func (s *fake) has(word string) bool {
	return slices.Contains(s.args, word)
}

func (s *fake) value(flag string) string {
	for i, a := range s.args {
		if a == flag && i+1 < len(s.args) {
			return s.args[i+1]
		}
	}
	return ""
}

func (s *fake) gh() int {
	if len(s.args) >= 2 && s.args[0] == "auth" {
		if s.getenv("FAKE_NO_AUTH") != "" {
			if s.args[1] == "status" {
				return s.die(1, "not logged in")
			}
			return 1
		}
		if s.args[1] == "token" {
			fmt.Fprintln(s.out, "tok-123")
		}
	}
	return 0
}

// git is the branch state the wizard cares about: whether the trunk branch exists, and
// whether a commit has anything staged.
func (s *fake) git() int {
	verb := ""
	if len(s.args) > 0 {
		verb = s.args[0]
	}
	switch {
	case verb == "clone":
		dest := s.args[len(s.args)-1]
		if !filepath.IsAbs(dest) {
			dest = filepath.Join(s.dir, dest)
		}
		if entries, _ := os.ReadDir(dest); len(entries) > 0 {
			return s.die(128, "destination path already exists and is not empty")
		}
		os.MkdirAll(filepath.Join(dest, ".git"), 0o755)
	case verb == "rev-parse" && s.has("--verify"):
		if strings.Contains(strings.Join(s.args, " "), "t12-trunk") && !s.flag("trunk") {
			return s.die(128, "fatal: Needed a single revision")
		}
	case (verb == "checkout" || verb == "switch") && (s.has("-b") || s.has("-c")):
		if s.flag("trunk") {
			return s.die(128, "fatal: a branch named 't12-trunk' already exists")
		}
		s.setFlag("trunk", true)
	case verb == "add":
		if !s.flag("committed") {
			s.setFlag("pending", true)
		}
	case verb == "commit":
		if !s.flag("pending") {
			return s.die(1, "nothing to commit")
		}
		s.setFlag("pending", false)
		s.setFlag("committed", true)
	case verb == "diff" && s.has("--cached"):
		if s.flag("pending") {
			return 1
		}
	case verb == "rebase" && !s.has("--abort") && s.getenv("FAKE_CONFLICT") != "":
		return s.die(1, "CONFLICT (content): Merge conflict in .t12/project.json")
	}
	return 0
}

func (s *fake) t12() int {
	if len(s.args) > 0 && s.args[0] == "board" {
		data, err := os.ReadFile(filepath.Join(s.state, "board.json"))
		if err != nil {
			data = []byte("[]")
		}
		s.out.Write(data)
	}
	return 0
}

func (s *fake) adapter() int {
	if len(s.args) < 2 {
		return s.die(2, "usage: t12-adapter NAME SUBCOMMAND ...")
	}
	adapter, sub := s.args[0], s.args[1]
	switch {
	case adapter == "github-issues" && sub == "intake":
		if msg := s.getenv("FAKE_INTAKE_FAIL"); msg != "" {
			return s.die(1, msg)
		}
		fmt.Fprintln(s.out, "wrote gh-5: "+filepath.Join(s.value("--out-dir"), "gh-5.json"))
		fmt.Fprintln(s.out, "skipped gh-6: no Acceptance criteria heading with a list")
		fmt.Fprintln(s.out, "unchanged gh-7: "+filepath.Join(s.value("--out-dir"), "gh-7.json"))
		fmt.Fprintln(s.out, "wrote gh-123: "+filepath.Join(s.value("--out-dir"), "gh-123.json"))
		fmt.Fprintln(s.out, "has-run gh-8: left alone, a run exists in "+s.value("--home"))
	case (adapter == "github" || adapter == "bitbucket") && sub == "create-pr", adapter == "gitlab" && sub == "create-mr":
		outcome := s.getenv("FAKE_OUTCOME")
		if outcome == "" {
			outcome = "confirmed"
		}
		report := map[string]any{"outcome": outcome, "ref": PR, "head": "abc", "detail": "the forge said so"}
		if outcome != "confirmed" {
			report["ref"] = nil
		}
		data, _ := json.Marshal(report)
		if err := os.WriteFile(s.value("--out"), data, 0o644); err != nil {
			return s.die(1, err.Error())
		}
		fmt.Fprintf(s.out, "%s %s ref=%s\n", adapter, outcome, PR)
	default:
		return s.die(2, "unknown adapter or subcommand: "+adapter+" "+sub)
	}
	return 0
}
