package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/cloudstate"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/credhome"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

func workerWithPeople(t *testing.T) (workerConfig, record.Home, connections.Store) {
	t.Helper()
	projectenvtest.UseKey(t)
	home := recordtest.New(t)
	for _, e := range []string{"ada@x.test", "bob@x.test"} {
		if _, err := home.DB.Exec(context.Background(), `INSERT INTO users (email) VALUES ($1)`, e); err != nil {
			t.Fatal(err)
		}
	}
	store := connections.Open(home)
	if err := store.SaveGitHub("ada@x.test", "ada", connections.GitHubToken{AccessToken: "ghu_ada_worker_token", RefreshToken: "ghr_a", ExpiresIn: 8 * 3600}); err != nil {
		t.Fatal(err)
	}
	if err := store.Save("ada@x.test", connections.Agy, map[string]string{connections.FieldOAuthToken: `{"token":"ada-agy-oauth-json"}`}, "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	// The environment the workflow hands the worker: the factory's own credentials.
	for k, v := range map[string]string{
		"GITHUB_TOKEN": "FACTORY-GH", "ANTHROPIC_API_KEY": "FACTORY-ANT", "GEMINI_API_KEY": "FACTORY-GEM",
		connections.SharedEnv: "", credentialsEnv: "", credhome.Env: "",
	} {
		t.Setenv(k, v)
	}
	t.Setenv("HOME", t.TempDir())
	if err := uistate.Open(home.DB).SetAgent(context.Background(), project.RoleModel{Harness: "agy", Model: "gemini-4-neon"}); err != nil {
		t.Fatal(err)
	}
	return workerConfig{HomeDir: t.TempDir(), State: cloudstate.Open(home), Repository: "ada/shop"}, home, store
}

func TestWorkerRunsWithTheRequestingPersonsCredentials(t *testing.T) {
	cfg, home, store := workerWithPeople(t)
	ref, err := store.Grant("ada@x.test", "r-1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(credentialsEnv, ref)

	var masks bytes.Buffer
	if err := cfg.resolveCredentials(context.Background(), home, &masks); err != nil {
		t.Fatal(err)
	}
	if cfg.Token != "ghu_ada_worker_token" || cfg.Person != "ada@x.test" {
		t.Fatalf("token/person = %q / %q", cfg.Token, cfg.Person)
	}
	env := strings.Join(cfg.workerEnv(), "\n")
	for _, bad := range []string{"FACTORY-GH", "FACTORY-ANT", "FACTORY-GEM"} {
		if strings.Contains(env, bad) {
			t.Fatalf("the factory's %s reached the run environment", bad)
		}
	}
	if !strings.Contains(env, "GITHUB_TOKEN=ghu_ada_worker_token") {
		t.Fatal("the run does not have the person's GitHub token")
	}
	dir := os.Getenv(credhome.Env)
	if tok, _ := os.ReadFile(filepath.Join(dir, ".gemini", "antigravity-cli", "antigravity-oauth-token")); !strings.Contains(string(tok), "ada-agy-oauth-json") {
		t.Fatalf("agy sign-in file = %q", tok)
	}
	if credhome.Dir() != dir {
		t.Fatalf("the harnesses read sign-ins from %q, want the person's credential home %q", credhome.Dir(), dir)
	}
	if !strings.Contains(masks.String(), "::add-mask::ghu_ada_worker_token") {
		t.Fatalf("the token is not masked in the Actions log:\n%s", masks.String())
	}
	// The job's log lines, which land in the database, never show a token.
	var tail rollingTail
	_, _ = tail.Write([]byte("remote: using ghu_ada_worker_token for push\n"))
	if got := strings.Join(tail.snapshot(), "\n"); strings.Contains(got, "ghu_ada_worker_token") {
		t.Fatalf("job log shows the token: %s", got)
	}
}

func TestWorkerRefusesARunWithoutItsPerson(t *testing.T) {
	cfg, home, store := workerWithPeople(t)
	if err := cfg.resolveCredentials(context.Background(), home, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "no person") {
		t.Fatalf("a run with no reference and no shared credentials = %v", err)
	}
	t.Setenv(credentialsEnv, "rc_unknown")
	if err := cfg.resolveCredentials(context.Background(), home, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("an unknown reference = %v", err)
	}
	// Bob has connected nothing: the run says what to connect and never borrows Ada's or the factory's.
	ref, _ := store.Grant("bob@x.test", "r-2", time.Hour)
	t.Setenv(credentialsEnv, ref)
	err := cfg.resolveCredentials(context.Background(), home, &bytes.Buffer{})
	var nc *connections.NotConnectedError
	if !errors.As(err, &nc) || nc.Kind != connections.Agy {
		t.Fatalf("Bob's run = %v, want agy not connected", err)
	}
	if os.Getenv("GITHUB_TOKEN") != "FACTORY-GH" && cfg.Token != "" {
		t.Fatal("Bob's run picked up a token")
	}
}

func TestWorkerFallsBackToTheFactoryOnlyWhenTheOperatorAllowsIt(t *testing.T) {
	cfg, home, _ := workerWithPeople(t)
	t.Setenv(connections.SharedEnv, "1")
	if err := cfg.resolveCredentials(context.Background(), home, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if cfg.Token != "FACTORY-GH" || os.Getenv("ANTHROPIC_API_KEY") != "FACTORY-ANT" {
		t.Fatalf("shared fallback token=%q anthropic=%q", cfg.Token, os.Getenv("ANTHROPIC_API_KEY"))
	}
}

func TestWorkerRunsAgyOnTheGoogleCloudProjectThePersonChose(t *testing.T) {
	cfg, home, store := workerWithPeople(t)
	if err := store.Save("ada@x.test", connections.Agy, map[string]string{
		connections.FieldOAuthToken: `{"token":"ada-agy-oauth-json"}`, connections.FieldGCPProject: "ada-enterprise-1", connections.FieldGCPLocation: "europe-west4",
	}, "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	// The factory's own application default credentials must not outrank the person's licence.
	t.Setenv("AGY_ADC_AUTH", "true")
	ref, err := store.Grant("ada@x.test", "r-gcp", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(credentialsEnv, ref)
	var masks bytes.Buffer
	if err := cfg.resolveCredentials(context.Background(), home, &masks); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(os.Getenv(credhome.Env), ".gemini", "antigravity-cli", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"gcp":{"location":"europe-west4","project":"ada-enterprise-1"}`) {
		t.Fatalf("agy settings = %s", raw)
	}
	if os.Getenv("AGY_ADC_AUTH") != "" {
		t.Fatal("the factory's application default credentials reached a run with its person's own licence")
	}
	if strings.Contains(masks.String(), "ada-enterprise-1") {
		t.Fatalf("the project, which is no secret, is masked in the log:\n%s", masks.String())
	}
}
