package delivery_test

import (
	"bytes"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/tests/support/forgecontract"
	"github.com/huyle-gradion/turbo-12f/tests/support/forgefake"
)

// adapterBin is the built multiplexer: `adapterBin <adapter> <command> flags...`.
var adapterBin, t12Bin string

// TestMain builds the t12-adapter and t12 binaries.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "t12-delivery-e2e-")
	if err != nil {
		panic(err)
	}
	adapterBin = filepath.Join(dir, "t12-adapter")
	t12Bin = filepath.Join(dir, "t12")
	for bin, src := range map[string]string{adapterBin: "../../../cmd/t12-adapter", t12Bin: "../../../cmd/t12"} {
		if out, err := exec.Command("go", "build", "-o", bin, src).CombinedOutput(); err != nil {
			panic(string(out))
		}
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// harness runs the built binary against the fake forge behind a real listener.
type harness struct{}

func newHarness(t *testing.T) forgecontract.Harness { return harness{} }

func (harness) Serve(t *testing.T, fake forgefake.Fake) string {
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return server.URL
}

func (harness) SetOrigin(t *testing.T, repo, url string) {
	t.Helper()
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", repo}, {"-C", repo, "remote", "add", "origin", url}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// credentials are variables the adapters read; none leaks in from the machine running the test.
var credentials = []string{"GITHUB_TOKEN", "GITLAB_TOKEN", "GITLAB_URL", "BITBUCKET_TOKEN", "BITBUCKET_URL", "ASANA_TOKEN"}

func (harness) Run(t *testing.T, adapter string, args []string, env map[string]string, _ record.Home) forgecontract.Result {
	t.Helper()
	cmd := exec.Command(adapterBin, append([]string{adapter}, args...)...)
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		leak := false
		for _, c := range credentials {
			leak = leak || name == c
		}
		if !leak {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("%s %v: %v", adapter, args, err)
		}
		code = exit.ExitCode()
	}
	return forgecontract.Result{Code: code, Stdout: stdout.String(), Stderr: stderr.String()}
}
