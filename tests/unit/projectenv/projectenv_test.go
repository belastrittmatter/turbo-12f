package projectenv_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// openHome is a home on its own database schema, with a master key in the environment.
func openHome(t *testing.T) record.Home {
	t.Helper()
	projectenvtest.UseKey(t)
	return recordtest.New(t)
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
	// What the database holds is the ciphertext: no column of the row carries the plaintext.
	res, err := h.DB.Query(context.Background(), `SELECT row_to_json(v)::text FROM project_env_vars v`)
	if err != nil || res.Len() != 1 {
		t.Fatalf("rows = %v, %v", res, err)
	}
	var row string
	if err := res.Row(0).Scan(&row); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row, secret) || !strings.Contains(row, `"cipher"`) {
		t.Fatalf("stored row = %s", row)
	}
}

func TestTheKeyComesFromTheEnvironmentAndTheWrongKeyOpensNothing(t *testing.T) {
	h := openHome(t)
	s := projectenv.Open(h)
	if _, err := s.Set("bakery", "STRIPE_KEY", "s3cr3t-value-abc123", nil, "ada"); err != nil {
		t.Fatal(err)
	}
	wrong := s.WithKey(projectenv.GenerateKey())
	if _, err := wrong.Resolve("bakery", projectenv.Production); err == nil || strings.Contains(err.Error(), "s3cr3t") {
		t.Fatalf("a wrong key must refuse, got %v", err)
	}
	t.Setenv(projectenv.KeyEnv, "")
	if _, err := s.Resolve("bakery", projectenv.Production); err == nil || !strings.Contains(err.Error(), projectenv.KeyEnv) {
		t.Fatalf("no key must say which variable to set, got %v", err)
	}
	if _, err := s.Set("bakery", "OTHER", "another-value", nil, "ada"); err == nil {
		t.Fatal("a variable was sealed without a key")
	}
	if got, err := s.Resolve("nobody", projectenv.Production); err != nil || len(got) != 0 {
		t.Fatalf("a project without variables needs no key: %v %v", got, err)
	}
	if _, err := projectenv.ParseKey("not a key"); err == nil {
		t.Fatal("a malformed key was accepted")
	}
}

func TestAProjectHoldsAtMostMaxVarsVariables(t *testing.T) {
	s := projectenv.Open(openHome(t))
	for i := 0; i < projectenv.MaxVars; i++ {
		if _, err := s.Set("bakery", fmt.Sprintf("VAR_%03d", i), "value-"+strings.Repeat("x", 3), nil, "ada"); err != nil {
			t.Fatalf("variable %d: %v", i, err)
		}
	}
	if _, err := s.Set("bakery", "ONE_TOO_MANY", "value-x", nil, "ada"); err == nil {
		t.Fatal("the limit was not enforced")
	}
	if _, err := s.Set("bakery", "VAR_000", "replaced-value", nil, "ada"); err != nil {
		t.Fatalf("replacing a variable at the limit must work: %v", err)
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
