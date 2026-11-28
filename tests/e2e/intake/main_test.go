package intake

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/intakefake"
	"github.com/huyle-gradion/turbo-12f/tests/support/privatetmp"
)

// adapterBin is the built cmd/t12-adapter, shared by every test of this package.
var adapterBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "t12-adapter-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	adapterBin = filepath.Join(dir, "t12-adapter")
	build := exec.Command("go", "build", "-o", adapterBin, "github.com/huyle-gradion/turbo-12f/cmd/t12-adapter")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "cannot build cmd/t12-adapter: %v\n%s", err, out)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := privatetmp.Run(m)
	os.RemoveAll(dir)
	os.Exit(code)
}

type result struct {
	code           int
	stdout, stderr string
}

func (r result) String() string {
	return fmt.Sprintf("exit %d\nstdout:\n%s\nstderr:\n%s", r.code, r.stdout, r.stderr)
}

// adapter runs `t12-adapter args...` with exactly the environment given, so no token of
// the machine reaches it.
func adapter(t *testing.T, stdin string, env []string, args ...string) result {
	t.Helper()
	cmd := exec.Command(adapterBin, args...)
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}, env...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	err := cmd.Run()
	var exit *exec.ExitError
	code := 0
	switch {
	case err == nil:
	case errors.As(err, &exit):
		code = exit.ExitCode()
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			code = -int(status.Signal())
		}
	default:
		t.Fatal(err)
	}
	return result{code, out.String(), errs.String()}
}

func serve(t *testing.T, handler http.Handler) string {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server.URL
}

const goodBody = `Greeting is wrong.

### Acceptance criteria
- [ ] greet('Ana') returns 'Hello, Ana!'
- [x] greet() returns 'Hello, world!'

### Notes
- not a criterion

Touches: greet.py
`

func issue(number int, body any) map[string]any {
	return map[string]any{"number": number, "title": "Fix greet", "body": body,
		"html_url": fmt.Sprintf("https://github.example/o/r/issues/%d", number),
		"labels":   []any{map[string]any{"name": "factory"}}}
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func newIssues(items ...map[string]any) *intakefake.Issues {
	forge := &intakefake.Issues{}
	for _, item := range items {
		forge.Items = append(forge.Items, item)
	}
	return forge
}

func newAsana(tasks ...map[string]any) *intakefake.Asana {
	forge := &intakefake.Asana{}
	for _, task := range tasks {
		forge.Tasks = append(forge.Tasks, task)
	}
	return forge
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
