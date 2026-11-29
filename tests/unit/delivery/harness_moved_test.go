package delivery_test

import (
	"bytes"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/delivery"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagehost"
	"github.com/huyle-gradion/turbo-12f/tests/support/forgecontract"
	"github.com/huyle-gradion/turbo-12f/tests/support/forgefake"
)

// harness runs the adapter in this process with one real boundary at a time: the fake forge
// behind a real listener (a timeout is a real timeout) and the origin remote in a real git
// checkout.
type harnessIO struct{}

func newHarnessIO(t *testing.T) forgecontract.Harness { return harnessIO{} }

func (harnessIO) Serve(t *testing.T, fake forgefake.Fake) string {
	cagehost.SkipInside(t, "the fake forge listens on loopback")
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return server.URL
}

func (harnessIO) SetOrigin(t *testing.T, repo, url string) {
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

func (harnessIO) Run(t *testing.T, adapter string, args []string, env map[string]string, home record.Home) forgecontract.Result {
	var stdout, stderr bytes.Buffer
	real := common.OSEnv()
	code := delivery.Main(adapter, args, common.Env{
		Stdout: &stdout, Stderr: &stderr,
		Open:   func(string) (record.Home, error) { return home, nil },
		Getenv: func(key string) string { return env[key] },
		Git:    real.Git,
		Now:    real.Now,
	})
	return forgecontract.Result{Code: code, Stdout: stdout.String(), Stderr: stderr.String()}
}
