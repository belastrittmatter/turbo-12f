package projectenv_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func openHome(t *testing.T) record.Home {
	t.Helper()
	h, err := record.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestSetSealsValueAndListNeverReturnsIt(t *testing.T) {
	h := openHome(t)
	s := projectenv.Open(h)
	const secret = "s3cr3t-value-abc123"
	if _, err := s.Set("bakery", "STRIPE_KEY", secret, []string{"production"}, "ada@example.com"); err != nil {
		t.Fatal(err)
	}
	entries, err := s.List("bakery")
	if err != nil || len(entries) != 1 {
		t.Fatalf("list = %+v, %v", entries, err)
	}
	if e := entries[0]; e.Name != "STRIPE_KEY" || len(e.Environments) != 1 || e.Environments[0] != "production" || e.UpdatedBy != "ada@example.com" {
		t.Fatalf("entry = %+v", e)
	}
	_ = filepath.Walk(h.Dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		raw, _ := os.ReadFile(path)
		if bytes.Contains(raw, []byte(secret)) {
			t.Errorf("%s holds the plaintext value", path)
		}
		return nil
	})
	key, err := os.Stat(filepath.Join(h.Dir, "project-env", "key"))
	if err != nil || key.Mode().Perm() != 0o600 {
		t.Fatalf("key file: %v %v", key, err)
	}
	data, err := os.Stat(filepath.Join(h.Dir, "project-env", "bakery.json"))
	if err != nil || data.Mode().Perm() != 0o600 {
		t.Fatalf("data file: %v %v", data, err)
	}
}

func TestInjectSeamHandsVariablesToTheMatchingEnvironmentOnly(t *testing.T) {
	h := openHome(t)
	s := projectenv.Open(h)
	if _, err := s.Set("bakery", "API_BASE", "https://dev.example.test", []string{"development", "preview"}, "ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set("bakery", "DEPLOY_KEY", "prod-only-value", []string{"production"}, "ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set("other", "API_BASE", "https://other.example.test", nil, "ada"); err != nil {
		t.Fatal(err)
	}

	dev := map[string]string{"HOME": "/verify"}
	if err := s.Inject(dev, "bakery", projectenv.Development); err != nil {
		t.Fatal(err)
	}
	if dev["API_BASE"] != "https://dev.example.test" || dev["HOME"] != "/verify" {
		t.Fatalf("development env = %v", dev)
	}
	if _, leaked := dev["DEPLOY_KEY"]; leaked {
		t.Fatal("a production-only variable reached a development process")
	}
	prod := map[string]string{}
	if err := s.Inject(prod, "bakery", projectenv.Production); err != nil {
		t.Fatal(err)
	}
	if prod["DEPLOY_KEY"] != "prod-only-value" || len(prod) != 1 {
		t.Fatalf("production env = %v", prod)
	}
}

func TestInjectForRequestFindsTheProjectOfTheConversation(t *testing.T) {
	h := openHome(t)
	if _, err := h.Create("req-1", map[string]any{"text": "go"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append("req-1", record.Event{Type: record.EvProjectBound, Detail: map[string]any{"project": "bakery", "repo": "/x/bakery"}}); err != nil {
		t.Fatal(err)
	}
	if got := projectenv.ProjectOf(h, "req-1"); got != "bakery" {
		t.Fatalf("ProjectOf = %q", got)
	}
	s := projectenv.Open(h)
	if _, err := s.Set("bakery", "FEATURE_FLAG", "enabled-for-run", nil, "ada"); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	if err := s.InjectForRequest(env, "req-1", projectenv.Development); err != nil {
		t.Fatal(err)
	}
	if env["FEATURE_FLAG"] != "enabled-for-run" {
		t.Fatalf("env = %v", env)
	}
	if err := s.InjectForRequest(env, "no-such-request", projectenv.Development); err != nil {
		t.Fatalf("a conversation without a project must inject nothing, got %v", err)
	}
}

func TestInjectedValueReachesTheProcessAndNeverTheRecordedOutput(t *testing.T) {
	h := openHome(t)
	s := projectenv.Open(h)
	const secret = "tok-live-9f8e7d6c"
	if _, err := s.Set("bakery", "WIDGET_CONFIG", secret, nil, "ada"); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	if err := s.Inject(env, "bakery", projectenv.Development); err != nil {
		t.Fatal(err)
	}
	obs, err := runner.Run(runner.Spec{
		Argv: []string{"sh", "-c", `test "$WIDGET_CONFIG" = '` + secret + `' && echo "has=$WIDGET_CONFIG" && echo "err=$WIDGET_CONFIG" >&2`},
		Env:  env,
	})
	if err != nil {
		t.Fatal(err)
	}
	if obs.ExitCode != 0 {
		t.Fatalf("the process did not see the variable: exit %d %s%s", obs.ExitCode, obs.Stdout, obs.Stderr)
	}
	if strings.Contains(obs.Stdout+obs.Stderr, secret) {
		t.Fatalf("the secret reached the observation: %q %q", obs.Stdout, obs.Stderr)
	}
	if !strings.Contains(obs.Stdout, "has="+runner.Redacted) || !strings.Contains(obs.Stderr, "err="+runner.Redacted) {
		t.Fatalf("output = %q %q", obs.Stdout, obs.Stderr)
	}
}

func TestScrubWriterRemovesValuesAcrossWrites(t *testing.T) {
	runner.RegisterSecret("writer-secret-42")
	var out bytes.Buffer
	w := runner.NewScrubWriter(&out)
	_, _ = w.Write([]byte("hello writer-sec"))
	_, _ = w.Write([]byte("ret-42 world\nnext writer-secret-42"))
	_ = w.Close()
	if strings.Contains(out.String(), "writer-secret-42") || strings.Count(out.String(), runner.Redacted) != 2 {
		t.Fatalf("out = %q", out.String())
	}
}

func TestSetRefusesBadInput(t *testing.T) {
	s := projectenv.Open(openHome(t))
	for name, call := range map[string]func() error{
		"bad name":     func() error { _, err := s.Set("p", "1BAD", "v", nil, ""); return err },
		"reserved":     func() error { _, err := s.Set("p", "HOME", "v", nil, ""); return err },
		"reserved git": func() error { _, err := s.Set("p", "GIT_DIR", "v", nil, ""); return err },
		"empty value":  func() error { _, err := s.Set("p", "OK", "", nil, ""); return err },
		"bad env":      func() error { _, err := s.Set("p", "OK", "v", []string{"staging"}, ""); return err },
		"bad project":  func() error { _, err := s.Set("../x", "OK", "v", nil, ""); return err },
	} {
		if call() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSetReplacesValueDeleteRemovesIt(t *testing.T) {
	s := projectenv.Open(openHome(t))
	if _, err := s.Set("p", "MODE", "first-value", nil, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set("p", "MODE", "second-value", []string{"preview"}, "b"); err != nil {
		t.Fatal(err)
	}
	entries, _ := s.List("p")
	if len(entries) != 1 || entries[0].UpdatedBy != "b" || len(entries[0].Environments) != 1 {
		t.Fatalf("entries = %+v", entries)
	}
	got, _ := s.Resolve("p", projectenv.Preview)
	if got["MODE"] != "second-value" {
		t.Fatalf("resolve = %v", got)
	}
	if found, err := s.Delete("p", "MODE"); err != nil || !found {
		t.Fatalf("delete = %v %v", found, err)
	}
	if found, _ := s.Delete("p", "MODE"); found {
		t.Fatal("deleted twice")
	}
	if got, _ := s.Resolve("p", projectenv.Preview); len(got) != 0 {
		t.Fatalf("resolve after delete = %v", got)
	}
}
