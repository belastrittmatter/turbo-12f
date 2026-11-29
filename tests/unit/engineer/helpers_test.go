package engineer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/roles/engineer"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const brief = `# Task: slugify

### Requirement: SLUG-1 The system SHALL turn a title into a url slug.

#### Scenario: SLUG-1-S1 plain title
- **GIVEN** the title "Hello World"
- **WHEN** it is slugified
- **THEN** the slug is "hello-world"
`

const slugTest = "// REQUIRES src/slug.ts\nimport { slugify } from './slug';\n"
const slugTestNoComment = "REQUIRES src/slug.ts\n"

type world struct {
	t        *testing.T
	Main     string
	Worktree string
	Base     string
	Home     record.Home
	Request  string
	execs    []runner.Spec
	mu       sync.Mutex
}

func newWorld(t *testing.T) *world {
	t.Helper()
	root := t.TempDir()
	main := filepath.Join(root, "repo")
	if err := os.MkdirAll(main, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, main, "init", "-q", "-b", "main")
	write(t, main, "package.json", "{}\n")
	write(t, main, "src/index.ts", "export const one = 1;\n")
	write(t, main, ".github/workflows/ci.yml", "name: ci\n")
	git(t, main, "add", "-A")
	git(t, main, "commit", "-qm", "base")
	wt := filepath.Join(root, "lane")
	git(t, main, "worktree", "add", "-q", "-b", "lane/one", wt, "main")
	home := recordtest.New(t)
	req := "r-test-0001"
	if _, err := home.Create(req, map[string]any{"title": "bakery"}); err != nil {
		t.Fatal(err)
	}
	return &world{t: t, Main: main, Worktree: wt, Base: git(t, main, "rev-parse", "main"), Home: home, Request: req}
}

func (w *world) exec(spec runner.Spec) (runner.Observation, error) {
	w.mu.Lock()
	w.execs = append(w.execs, spec)
	w.mu.Unlock()
	obs := runner.Observation{Argv: spec.Argv, Sandbox: "none"}
	switch spec.Argv[0] {
	case "build":
		if _, err := os.Stat(filepath.Join(spec.Dir, "BROKEN")); err == nil {
			obs.ExitCode, obs.Stderr = 1, "error TS2304: cannot find name 'x'\n"
		}
	case "unit":
		for _, f := range spec.Argv[1:] {
			body, err := os.ReadFile(filepath.Join(spec.Dir, f))
			if err != nil {
				obs.ExitCode, obs.Stderr = 1, "no such test file "+f+"\n"
				continue
			}
			for line := range strings.SplitSeq(string(body), "\n") {
				need, ok := strings.CutPrefix(strings.TrimPrefix(line, "// "), "REQUIRES ")
				if _, err := os.Stat(filepath.Join(spec.Dir, need)); ok && err != nil {
					obs.ExitCode, obs.Stderr = 1, "FAIL "+f+": cannot find "+need+"\n"
				}
			}
		}
	}
	return obs, nil
}

func (w *world) input(s ...func(spec omprpc.Spec) omprpc.Outcome) engineer.Input {
	n := 0
	return engineer.Input{
		Home: w.Home, Request: w.Request, Lane: "lane1", Worktree: w.Worktree, BaseCommit: w.Base, Brief: brief,
		Harness: "agy", Model: "fake-model", FixAttempts: 2, DiffCapLines: 200,
		Commands:    engineer.Commands{Build: []string{"build"}, Unit: []string{"unit", "src"}, UnitFiles: []string{"unit", "{files}"}},
		TestGlobs:   []string{"**/*.test.ts"},
		SourceGlobs: []string{"src/**"},
		Sandbox:     "none",
		Exec:        w.exec,
		Session: func(spec omprpc.Spec) omprpc.Outcome {
			if n >= len(s) {
				w.t.Fatalf("an unexpected session %d", n+1)
			}
			n++
			return s[n-1](spec)
		},
	}
}

func accepted(spec omprpc.Spec, args map[string]any) omprpc.Outcome {
	ok, msg, _ := spec.OnCall(engineer.ToolDone, args)
	status := omprpc.StatusAccepted
	if !ok {
		status = omprpc.StatusRejected
	}
	return omprpc.Outcome{Status: status, Detail: msg, Turns: 3,
		Usage: []omprpc.ModelUsage{{Model: "fake-model", Input: 100, Output: 50, CacheRead: 25}}}
}

func done(tests ...string) map[string]any {
	list := make([]any, len(tests))
	for i, v := range tests {
		list[i] = v
	}
	return map[string]any{"summary": "adds slugify", "tests": list, "requirements": []any{"SLUG-1"}, "scenarios": []any{"SLUG-1-S1"}}
}

func session(w *world, files map[string]string, tests ...string) func(omprpc.Spec) omprpc.Outcome {
	return func(spec omprpc.Spec) omprpc.Outcome {
		for rel, text := range files {
			write(w.t, spec.Dir, rel, text)
		}
		return accepted(spec, done(tests...))
	}
}
