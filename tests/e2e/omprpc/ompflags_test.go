package omprpc_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagehost"
	"github.com/huyle-gradion/turbo-12f/tests/support/fakeomp"
)

// helpFlag is a flag line of `omp --help`: "  -e, --extension=<value>   Load ...".
var helpFlag = regexp.MustCompile(`(?m)^\s+(?:(-\w), )?(--[\w-]+)(=<value>)?\s`)

// realOmp is the installed omp, or the test is skipped: these tests compare the factory and the
// fake with it, and a machine without omp has nothing to compare with.
func realOmp(t *testing.T) string {
	t.Helper()
	cagehost.SkipInside(t, "the installed omp lives in the user's home, which a cage empties")
	path, err := exec.LookPath("omp")
	if err != nil {
		t.Skip("omp is not installed")
	}
	return path
}

// runOmp runs omp with stdin closed and returns its exit code, stdout and stderr.
func runOmp(t *testing.T, omp, dir string, args ...string) (int, string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, omp, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatalf("%s %q: %v", omp, args, err)
	}
	return code, stdout.String(), stderr.String()
}

func helpFlags(t *testing.T, omp string) map[string]bool {
	t.Helper()
	_, out, _ := runOmp(t, omp, t.TempDir(), "--help")
	flags := map[string]bool{}
	for _, m := range helpFlag.FindAllStringSubmatch(out, -1) {
		flags[m[2]] = m[3] != ""
		if m[1] != "" {
			flags[m[1]] = m[3] != ""
		}
	}
	if len(flags) < 20 {
		t.Fatalf("parsed only %d flags from `omp --help`:\n%s", len(flags), out)
	}
	return flags
}

func TestEveryFlagTheFactoryPassesIsOneTheInstalledOmpListsInItsHelp(t *testing.T) {
	t.Parallel()
	omp := realOmp(t)
	flags := helpFlags(t, omp)
	argv := omprpc.Argv(nil, omprpc.Options{
		Profile: "p", Model: "m", Thinking: "high", SystemPrompt: "s", SessionDir: "/s", MaxTime: "9",
		Tools: []string{"read"}, Extensions: []string{"g.ts"}, Overlay: "/s/o.yml"})
	argv = append(argv, omprpc.Argv(nil, omprpc.Options{SkillsEnabled: true})...)
	for _, arg := range argv {
		if strings.HasPrefix(arg, "-") {
			if _, known := flags[arg]; !known {
				t.Errorf("the factory passes %s, which `omp --help` does not list", arg)
			}
		}
	}
}

func TestTheFakeOmpTakesEveryFlagTheInstalledOmpListsAndRefusesThemTheSameWay(t *testing.T) {
	t.Parallel()
	omp := realOmp(t)
	for flag, takesValue := range helpFlags(t, omp) {
		args := []string{flag}
		if takesValue {
			args = append(args, "x")
		}
		if code := fakeomp.Main(args, func(string) string { return "" }, strings.NewReader(""), new(bytes.Buffer), new(bytes.Buffer)); code == 2 {
			t.Errorf("the fake refuses %s, which omp lists: update tests/support/fakeomp/flags.go", flag)
		}
	}
	bad := []string{"--mode", "rpc", "--no-context-files", "--max-cost", "2.5"}
	code, _, realErr := runOmp(t, omp, t.TempDir(), bad...)
	var fakeOut, fakeErr bytes.Buffer
	fakeCode := fakeomp.Main(bad, func(string) string { return "" }, strings.NewReader(""), &fakeOut, &fakeErr)
	if code != 2 || fakeCode != 2 || realErr != fakeErr.String() {
		t.Errorf("real omp: exit %d %q\nfake omp: exit %d %q", code, realErr, fakeCode, fakeErr.String())
	}
}

func TestTheInstalledOmpStartsASessionWithTheFactorysArgvAndTheOverlay(t *testing.T) {
	t.Parallel()
	omp := realOmp(t)
	dir := t.TempDir()
	overlay := filepath.Join(dir, "session.omp.yml")
	if err := omprpc.WriteOverlay(overlay, nil); err != nil {
		t.Fatal(err)
	}
	prompt := filepath.Join(dir, "system.md")
	if err := os.WriteFile(prompt, []byte("You are terse."), 0o644); err != nil {
		t.Fatal(err)
	}
	argv := omprpc.Argv(nil, omprpc.Options{SystemPrompt: prompt, SessionDir: filepath.Join(dir, "sessions"),
		MaxTime: "60", Overlay: overlay})
	code, stdout, stderr := runOmp(t, omp, dir, argv...)
	if code != 0 || !strings.Contains(stdout, `"type":"ready"`) {
		t.Errorf("omp %q: exit %d, stderr %q, stdout %.200q, want exit 0 and a ready frame", argv, code, stderr, stdout)
	}
}
