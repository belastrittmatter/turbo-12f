package access_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestCLIAccessAndDefaultHomeEnv(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv(record.HomeEnv, home)
	c := dbtest.New(t)
	deps := cli.Real()
	deps.DB = c

	var out, errOut bytes.Buffer
	if code := cli.Main([]string{"request", "list"}, &out, &errOut, deps); code != 0 {
		t.Fatalf("request list without --home: code=%d err=%s", code, errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := cli.Main([]string{"access", "set-password", "--email", "lan@example.com", "--password", "cli-secret-123", "--operator"}, &out, &errOut, deps); code != 0 {
		t.Fatalf("access set-password: code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "lan@example.com") {
		t.Fatalf("unexpected set-password output: %q", out.String())
	}

	out.Reset()
	errOut.Reset()
	if code := cli.Main([]string{"access", "set-tailscale", "--email", "lan@example.com", "--login", "lan@github"}, &out, &errOut, deps); code != 0 {
		t.Fatalf("access set-tailscale: code=%d err=%s", code, errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := cli.Main([]string{"access", "list"}, &out, &errOut, deps); code != 0 {
		t.Fatalf("access list: code=%d err=%s", code, errOut.String())
	}
	got := out.String()
	if !strings.Contains(got, "lan@example.com\toperator\tpassword:yes\ttailscale:lan@github") {
		t.Fatalf("access list = %q", got)
	}

	store := access.Open(c)
	if _, u, err := store.SignInPassword("lan@example.com", "cli-secret-123"); err != nil || !u.Operator {
		t.Fatalf("SignInPassword after CLI set-password: u=%+v err=%v", u, err)
	}
	if _, u, ok, err := store.SignInTailscale("lan@github"); err != nil || !ok || u.Email != "lan@example.com" {
		t.Fatalf("SignInTailscale after CLI set-tailscale: ok=%v u=%+v err=%v", ok, u, err)
	}

	out.Reset()
	errOut.Reset()
	piped := deps
	piped.Stdin = strings.NewReader("piped-secret-99\n")
	if code := cli.Main([]string{"access", "set-password", "--email", "lan@example.com"}, &out, &errOut, piped); code != 0 {
		t.Fatalf("access set-password via stdin: code=%d err=%s", code, errOut.String())
	}
	if _, _, err := store.SignInPassword("lan@example.com", "piped-secret-99"); err != nil {
		t.Fatalf("SignInPassword after stdin set-password: %v", err)
	}

	out.Reset()
	errOut.Reset()
	if code := cli.Main([]string{"access", "set-tailscale", "--email", "lan@example.com", "--login", ""}, &out, &errOut, deps); code != 0 {
		t.Fatalf("access clear tailscale: code=%d err=%s", code, errOut.String())
	}
	if _, _, ok, err := store.SignInTailscale("lan@github"); err != nil || ok {
		t.Fatalf("cleared tailscale still signed in: ok=%v err=%v", ok, err)
	}

	out.Reset()
	errOut.Reset()
	if code := cli.Main([]string{"access", "bootstrap", "--url", "https://factory.example.com/"}, &out, &errOut, deps); code != 0 {
		t.Fatalf("access bootstrap: code=%d err=%s", code, errOut.String())
	}
	if !strings.HasPrefix(out.String(), "https://factory.example.com/link?b=1&t=") {
		t.Fatalf("unexpected bootstrap output: %q", out.String())
	}
}
