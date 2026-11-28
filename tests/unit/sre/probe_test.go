package sre_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	adaptersre "github.com/huyle-gradion/turbo-12f/internal/adapters/sre"
	core "github.com/huyle-gradion/turbo-12f/internal/roles/sre"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type countingBody struct {
	remaining int
	readBytes int
	closed    bool
}

func (b *countingBody) Read(p []byte) (int, error) {
	if b.remaining <= 0 {
		return 0, io.EOF
	}
	n := min(len(p), b.remaining)
	for i := range n {
		p[i] = 'a'
	}
	b.remaining -= n
	b.readBytes += n
	return n, nil
}

func (b *countingBody) Close() error {
	b.closed = true
	return nil
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestAdapterProbeUsageAndArgumentValidation(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		args     []string
		wantText string
	}{
		{"no args", nil, "usage:"},
		{"bad subcommand", []string{"watch", "--url", "https://example.com"}, "usage:"},
		{"missing url", []string{"probe"}, "--url"},
		{"whitespace url", []string{"probe", "--url", "   \t  "}, "--url"},
		{"unknown flag", []string{"probe", "--bogus"}, "bogus"},
		{"unexpected positional args", []string{"probe", "--url", "https://example.com", "extra"}, "usage:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := adaptersre.Main(tc.args, common.Env{Stdout: &stdout, Stderr: &stderr})
			if code != 2 {
				t.Fatalf("exit code = %d, want 2 (stderr=%q)", code, stderr.String())
			}
			if stdout.Len() != 0 {
				t.Fatalf("unexpected stdout: %q", stdout.String())
			}
			if !strings.Contains(stderr.String(), tc.wantText) {
				t.Fatalf("stderr = %q, want substring %q", stderr.String(), tc.wantText)
			}
		})
	}
}

func TestAdapterProbeHTTPStatusesErrorsTruncationAndStdoutFailure(t *testing.T) {
	t.Parallel()

	t.Run("HTTP 200 and 500 report status and trimmed URL", func(t *testing.T) {
		t.Parallel()
		for _, status := range []int{200, 500} {
			var gotURL string
			body := &countingBody{remaining: 64}
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				gotURL = r.URL.String()
				return &http.Response{StatusCode: status, Body: body}, nil
			})}
			var stdout, stderr bytes.Buffer
			code := adaptersre.Main([]string{"probe", "--url", "  https://shop.example/healthz  "}, common.Env{
				Stdout: &stdout, Stderr: &stderr, HTTP: client,
			})
			if code != 0 {
				t.Fatalf("status %d: exit code = %d, stderr = %q", status, code, stderr.String())
			}
			var probe core.Probe
			if err := json.Unmarshal(stdout.Bytes(), &probe); err != nil {
				t.Fatalf("invalid json %q: %v", stdout.String(), err)
			}
			if gotURL != "https://shop.example/healthz" || probe.URL != "https://shop.example/healthz" || probe.Status != status || probe.Error != "" || probe.At.IsZero() {
				t.Fatalf("status %d: unexpected probe=%+v gotURL=%q", status, probe, gotURL)
			}
			if !body.closed || body.readBytes != 64 {
				t.Fatalf("body closed=%t read=%d, want true and 64", body.closed, body.readBytes)
			}
		}
	})

	t.Run("transport error records error string with status 0", func(t *testing.T) {
		t.Parallel()
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("connection refused")
		})}
		var stdout, stderr bytes.Buffer
		code := adaptersre.Main([]string{"probe", "--url", "https://down.example/healthz"}, common.Env{
			Stdout: &stdout, Stderr: &stderr, HTTP: client,
		})
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
		var probe core.Probe
		if err := json.Unmarshal(stdout.Bytes(), &probe); err != nil {
			t.Fatal(err)
		}
		if probe.Status != 0 || !strings.Contains(probe.Error, "connection refused") {
			t.Fatalf("unexpected probe: %+v", probe)
		}
	})

	t.Run("large response body is capped at 1 MiB and closed", func(t *testing.T) {
		t.Parallel()
		body := &countingBody{remaining: 2 << 20}
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: body}, nil
		})}
		var stdout, stderr bytes.Buffer
		code := adaptersre.Main([]string{"probe", "--url", "https://big.example/healthz"}, common.Env{
			Stdout: &stdout, Stderr: &stderr, HTTP: client,
		})
		if code != 0 {
			t.Fatalf("exit code = %d, want 0", code)
		}
		if !body.closed || body.readBytes != 1<<20 {
			t.Fatalf("body closed=%t read=%d, want true and %d", body.closed, body.readBytes, 1<<20)
		}
	})

	t.Run("stdout write failure returns exit code 1", func(t *testing.T) {
		t.Parallel()
		client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok"))}, nil
		})}
		var stderr bytes.Buffer
		code := adaptersre.Main([]string{"probe", "--url", "https://ok.example/healthz"}, common.Env{
			Stdout: failWriter{}, Stderr: &stderr, HTTP: client,
		})
		if code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
	})
}
