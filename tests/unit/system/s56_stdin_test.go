package system

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

// A command may read the changed paths on stdin.

func TestRunnerHandsSpecStdinToTheCommand(t *testing.T) {
	t.Parallel()
	obs, err := runner.Run(runner.Spec{Argv: []string{"cat"}, Stdin: "a.go\nb.go\n", Timeout: 10 * time.Second})
	if err != nil || obs.ExitCode != 0 || obs.Stdout != "a.go\nb.go\n" {
		t.Errorf("stdout %q, exit %d, err %v", obs.Stdout, obs.ExitCode, err)
	}
	obs, err = runner.Run(runner.Spec{Argv: []string{"cat"}, Timeout: 10 * time.Second})
	if err != nil || obs.Stdout != "" {
		t.Errorf("without Stdin the command reads nothing: stdout %q, err %v", obs.Stdout, err)
	}
}

// A fake docker that records its argv and what it read on stdin.
func s56FakeDocker(t *testing.T) (argvFile, stdinFile string) {
	t.Helper()
	bin := t.TempDir()
	argvFile, stdinFile = filepath.Join(bin, "argv.txt"), filepath.Join(bin, "stdin.txt")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > '" + argvFile + "'\ncat > '" + stdinFile + "'\n"
	if err := exefile.Write(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argvFile, stdinFile
}

func TestRunnerKeepsDockerStdinOpenOnlyWhenTheCommandReadsStdin(t *testing.T) {
	// Not parallel: the fake docker is found through the process PATH.
	argvFile, stdinFile := s56FakeDocker(t)
	root := t.TempDir()
	sandbox := &runner.Sandbox{Worktree: root, VerifyHome: root, Adapter: "docker", Image: "img"}
	if _, err := runner.Run(runner.Spec{Argv: []string{"select"}, Dir: root, Sandbox: sandbox, Stdin: "x.go\n"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(argvFile)
	argv := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if !slices.Equal(argv[:3], []string{"run", "-i", "--rm"}) {
		t.Errorf("docker args start %v, want run -i --rm", argv[:3])
	}
	if got, _ := os.ReadFile(stdinFile); string(got) != "x.go\n" {
		t.Errorf("docker read %q on stdin", got)
	}
	if _, err := runner.Run(runner.Spec{Argv: []string{"select"}, Dir: root, Sandbox: sandbox}); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(argvFile)
	if slices.Contains(strings.Split(strings.TrimSpace(string(raw)), "\n"), "-i") {
		t.Errorf("docker was asked to keep stdin open for a command that reads none: %s", raw)
	}
}
