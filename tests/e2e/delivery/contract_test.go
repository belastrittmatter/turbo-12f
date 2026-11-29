package delivery_test

import (
	"bytes"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/delivery"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/tests/support/forgecontract"
)

// The program contracts of the built binary: argv, exit codes, the report file and the
// stdout lines, for each forge, against a fake forge on a real port.

func TestForgeProgramContract(t *testing.T) {
	t.Parallel()
	forgecontract.Run(t, newHarness, true)
}

func TestAsanaProgramContract(t *testing.T) {
	t.Parallel()
	forgecontract.RunAsana(t, newHarness, true)
}

// inProcess runs the adapter in this process, the fake forge still behind a real listener and
// the origin remote in a real git checkout.
type inProcess struct{ harness }

func (inProcess) Run(t *testing.T, adapter string, args []string, env map[string]string, h record.Home) forgecontract.Result {
	var stdout, stderr bytes.Buffer
	real := common.OSEnv()
	code := delivery.Main(adapter, args, common.Env{
		Stdout: &stdout, Stderr: &stderr,
		Getenv: func(key string) string { return env[key] },
		Git:    real.Git,
		Now:    real.Now,
		Open:   func(string) (record.Home, error) { return h, nil },
	})
	return forgecontract.Result{Code: code, Stdout: stdout.String(), Stderr: stderr.String()}
}

// The shared table again with the adapter in this process. Every forge's timeout row waits for a
// real timeout, so the table takes seconds.
func TestForgeContract(t *testing.T) {
	t.Parallel()
	forgecontract.Run(t, func(*testing.T) forgecontract.Harness { return inProcess{} }, false)
}
