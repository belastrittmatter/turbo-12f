package ui_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
)

// These tests are about what the app does once a person may start work, not about whether they may. The gates
// (a conversation needs a connected AI, a new project needs the person's own GitHub) are tested in
// internal/ui/capabilities_test.go; here every account that signs in has connected both, with fake credentials.
func TestMain(m *testing.M) {
	_ = os.Setenv(projectenv.KeyEnv, projectenv.GenerateKey())
	_ = os.Setenv("T12_SHARED_CREDENTIALS", "1")
	os.Exit(m.Run())
}

// connectFake gives an account its own fake agy and omp connections, so it may start conversations. GitHub is connected only
// where a test is about creating a project (connectGitHub): the fake GitHub these tests talk to is the host's, which
// an account with a real token of its own would bypass.
func (a *app) connectFake(session string) {
	a.t.Helper()
	u, ok, err := a.acc.User(session)
	if err != nil || !ok {
		a.t.Fatalf("no account behind session: %v %v", ok, err)
	}
	store := connections.Open(a.home)
	if err := store.Save(u.Email, connections.Agy, map[string]string{connections.FieldGeminiKey: "AIza-fake-" + strings.Repeat("k", 20)}, "", time.Time{}); err != nil {
		a.t.Fatal(err)
	}
	if err := store.Save(u.Email, connections.Omp, map[string]string{connections.FieldAnthropicKey: "sk-ant-fake-" + strings.Repeat("k", 20)}, "", time.Time{}); err != nil {
		a.t.Fatal(err)
	}
}

// disconnectAI takes both agents away from an account, so it may not start conversations.
func (a *app) disconnectAI(email string) {
	a.t.Helper()
	for _, kind := range []string{connections.Agy, connections.Omp} {
		if _, err := connections.Open(a.home).Delete(email, kind); err != nil {
			a.t.Fatal(err)
		}
	}
}

// connectGitHub gives an account its own GitHub connection, so it may create a project.
func (a *app) connectGitHub(session string) {
	a.t.Helper()
	u, ok, err := a.acc.User(session)
	if err != nil || !ok {
		a.t.Fatalf("no account behind session: %v %v", ok, err)
	}
	if err := connections.Open(a.home).SaveGitHub(u.Email, strings.Split(u.Email, "@")[0], connections.GitHubToken{AccessToken: "ghu_fake_" + strings.Repeat("x", 20)}); err != nil {
		a.t.Fatal(err)
	}
}
