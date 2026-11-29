package delivery_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/delivery"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/tests/support/forgecontract"
	"github.com/huyle-gradion/turbo-12f/tests/support/forgefake"
	"github.com/huyle-gradion/turbo-12f/tests/support/httpfake"
)

// harness runs the adapter in this process: the fake forge is served by httpfake (no socket)
// and `git remote get-url origin` is a map lookup. A create that the fake says would hang
// fails at once as a timeout does, so no test waits for a clock.
type harness struct {
	client  *http.Client
	origins map[string]string
}

func newHarness(t *testing.T) forgecontract.Harness {
	return &harness{
		client:  httpfake.Client(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("no fake was served") })),
		origins: map[string]string{},
	}
}

type hangingTransport struct {
	fake  forgefake.Fake
	inner http.RoundTripper
}

func (h hangingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if h.fake.Hangs(r) {
		return nil, context.DeadlineExceeded
	}
	return h.inner.RoundTrip(r)
}

func (h *harness) Serve(t *testing.T, fake forgefake.Fake) string {
	inner := httpfake.Client(fake)
	h.client = &http.Client{Transport: hangingTransport{fake: fake, inner: inner.Transport}}
	return "http://forge.test"
}

func (h *harness) SetOrigin(t *testing.T, repo, url string) { h.origins[repo] = url }

func (h *harness) Run(t *testing.T, adapter string, args []string, env map[string]string, home record.Home) forgecontract.Result {
	var stdout, stderr bytes.Buffer
	code := delivery.Main(adapter, args, common.Env{
		Stdout: &stdout, Stderr: &stderr,
		Open:   func(string) (record.Home, error) { return home, nil },
		Getenv: func(key string) string { return env[key] },
		HTTP:   h.client,
		Git: func(dir string, args ...string) (string, error) {
			origin, ok := h.origins[dir]
			if !ok || len(args) != 3 || args[0] != "remote" || args[1] != "get-url" || args[2] != "origin" {
				return "", errors.New("fatal: not a git repository")
			}
			return origin + "\n", nil
		},
		Now: func() time.Time { return time.Unix(1700000000, 0) },
	})
	return forgecontract.Result{Code: code, Stdout: stdout.String(), Stderr: stderr.String()}
}
