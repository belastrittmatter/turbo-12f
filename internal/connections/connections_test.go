package connections

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func newStore(t *testing.T, emails ...string) Store {
	t.Helper()
	projectenvtest.UseKey(t)
	home := recordtest.New(t)
	for _, e := range emails {
		if _, err := home.DB.Exec(context.Background(), `INSERT INTO users (email) VALUES ($1)`, e); err != nil {
			t.Fatal(err)
		}
	}
	return Open(home)
}

func TestSecretsAreSealedAndBoundToTheirRow(t *testing.T) {
	s := newStore(t, "ada@x.test", "bob@x.test")
	const secret = "sk-ant-ada-very-secret"
	if err := s.Save("Ada@X.test", Claude, map[string]string{FieldAPIKey: secret}, "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	res, err := s.Home.DB.Query(context.Background(), `SELECT nonce, cipher, label FROM user_connections`)
	if err != nil || res.Len() != 1 {
		t.Fatalf("rows = %v, %v", res, err)
	}
	var nonce, cipher, label string
	if err := res.Row(0).Scan(&nonce, &cipher, &label); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(nonce+cipher+label, secret) || strings.Contains(nonce+cipher+label, "ant") {
		t.Fatalf("the stored row shows the secret: %s %s %s", nonce, cipher, label)
	}
	got, err := s.Load("ada@x.test")
	if err != nil || got.Get(Claude, FieldAPIKey) != secret {
		t.Fatalf("Load = %v, %v", got, err)
	}
	// The ciphertext copied to another person or kind does not open.
	if _, err := s.Home.DB.Exec(context.Background(), `UPDATE user_connections SET email = 'bob@x.test'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("bob@x.test"); err == nil {
		t.Fatal("a sealed value copied to another person opened")
	}
	if _, err := s.Home.DB.Exec(context.Background(), `UPDATE user_connections SET email = 'ada@x.test', kind = 'omp'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("ada@x.test"); err == nil {
		t.Fatal("a sealed value copied to another kind opened")
	}
}

func TestSealingNeedsTheMasterKey(t *testing.T) {
	s := newStore(t, "ada@x.test")
	t.Setenv("T12_PROJECT_ENV_KEY", "")
	if err := s.Save("ada@x.test", Claude, map[string]string{FieldAPIKey: "k"}, "", time.Time{}); err == nil {
		t.Fatal("saved without a master key")
	}
}

func TestEachPersonSeesOnlyTheirOwnConnections(t *testing.T) {
	s := newStore(t, "ada@x.test", "bob@x.test")
	must(t, s.Save("ada@x.test", Agy, map[string]string{FieldOAuthToken: "ada-agy"}, "", time.Time{}))
	must(t, s.Save("bob@x.test", Claude, map[string]string{FieldAPIKey: "bob-key"}, "", time.Time{}))

	ada, err := s.Load("ada@x.test")
	must(t, err)
	if !ada.Has(Agy) || ada.Has(Claude) || ada.Get(Agy, FieldOAuthToken) != "ada-agy" {
		t.Fatalf("ada = %+v", ada.Fields)
	}
	bob, err := s.Load("bob@x.test")
	must(t, err)
	if bob.Has(Agy) || bob.Get(Claude, FieldAPIKey) != "bob-key" {
		t.Fatalf("bob = %+v", bob.Fields)
	}

	list, err := s.List("ada@x.test")
	must(t, err)
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), "ada-agy") || strings.Contains(string(raw), "bob") {
		t.Fatalf("status shows a secret or another person: %s", raw)
	}
	if len(list) != len(Kinds) || !list[1].Connected || list[3].Connected {
		t.Fatalf("status = %+v", list)
	}
	if err := ada.Need(false, Agy); err != nil {
		t.Fatal(err)
	}
	var nc *NotConnectedError
	if err := ada.Need(false, Claude); !errors.As(err, &nc) || nc.Kind != Claude || !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Need(claude) = %v", err)
	}
	if err := ada.Need(true, Claude); err != nil {
		t.Fatalf("shared fallback should satisfy Need: %v", err)
	}
	if ok, err := s.Delete("ada@x.test", Agy); err != nil || !ok {
		t.Fatalf("Delete = %v, %v", ok, err)
	}
	if after, _ := s.Load("ada@x.test"); after.Has(Agy) {
		t.Fatal("deleted connection still there")
	}
	if err := s.Save("ada@x.test", Omp, map[string]string{}, "", time.Time{}); !errors.Is(err, ErrBadInput) {
		t.Fatalf("empty save = %v", err)
	}
	if err := s.Save("ada@x.test", "ssh", map[string]string{"k": "v"}, "", time.Time{}); !errors.Is(err, ErrBadInput) {
		t.Fatalf("unknown kind = %v", err)
	}
}

func TestCredentialsNeverPrintThemselves(t *testing.T) {
	c := Credentials{Email: "ada@x.test", Fields: map[string]map[string]string{Claude: {FieldAPIKey: "sk-secret"}}}
	for _, got := range []string{fmt.Sprint(c), fmt.Sprintf("%v", c), fmt.Sprintf("%+v", c), fmt.Sprintf("%#v", c)} {
		if strings.Contains(got, "sk-secret") {
			t.Fatalf("a formatted credential shows the secret: %s", got)
		}
	}
}

func TestGrantNamesNoSecretAndExpires(t *testing.T) {
	s := newStore(t, "ada@x.test")
	now := time.Now()
	s = s.WithClock(func() time.Time { return now })
	must(t, s.Save("ada@x.test", GitHub, map[string]string{FieldAccessToken: "ghu_secret"}, "ada", time.Time{}))
	ref, err := s.Grant("Ada@x.test", "req-1", time.Hour)
	must(t, err)
	if strings.Contains(ref, "ada") || strings.Contains(ref, "ghu_") {
		t.Fatalf("the reference carries a name or secret: %s", ref)
	}
	email, ok, err := s.Redeem(ref)
	if err != nil || !ok || email != "ada@x.test" {
		t.Fatalf("Redeem = %q %v %v", email, ok, err)
	}
	if _, ok, _ := s.Redeem("rc_unknown"); ok {
		t.Fatal("an unknown reference redeemed")
	}
	if _, ok, _ := s.Redeem("ada@x.test"); ok {
		t.Fatal("an email redeemed as a reference")
	}
	later := s.WithClock(func() time.Time { return now.Add(2 * time.Hour) })
	if _, ok, _ := later.Redeem(ref); ok {
		t.Fatal("an expired reference redeemed")
	}
	if _, err := s.Grant("", "req-1", time.Hour); !errors.Is(err, ErrBadInput) {
		t.Fatalf("Grant without a person = %v", err)
	}
	// The worker resolves the person's own token from the reference alone.
	email, _, _ = s.Redeem(ref)
	creds, err := s.Resolve(context.Background(), email, GitHubApp{})
	must(t, err)
	if creds.Get(GitHub, FieldAccessToken) != "ghu_secret" {
		t.Fatalf("worker resolution = %v", creds.Fields)
	}
}

type fakeGitHub struct {
	calls   atomic.Int32
	failing atomic.Bool
	server  *httptest.Server
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	f := &fakeGitHub{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		n := f.calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if f.failing.Load() || r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != "ghr_old" {
			fmt.Fprint(w, `{"error":"bad_refresh_token"}`)
			return
		}
		fmt.Fprintf(w, `{"access_token":"ghu_new%d","refresh_token":"ghr_new%d","expires_in":28800,"refresh_token_expires_in":15897600}`, n, n)
	}))
	t.Cleanup(f.server.Close)
	return f
}

func TestGitHubTokenRefreshesBeforeItExpires(t *testing.T) {
	s := newStore(t, "ada@x.test")
	now := time.Now()
	s = s.WithClock(func() time.Time { return now })
	gh := newFakeGitHub(t)
	app := GitHubApp{ClientID: "id", ClientSecret: "secret", TokenURL: gh.server.URL}
	must(t, s.SaveGitHub("ada@x.test", "ada", GitHubToken{AccessToken: "ghu_old", RefreshToken: "ghr_old", ExpiresIn: 8 * 3600, RefreshExpiresIn: 180 * 86400}))

	tok, err := s.GitHubToken(context.Background(), "ada@x.test", app)
	must(t, err)
	if tok != "ghu_old" || gh.calls.Load() != 0 {
		t.Fatalf("a fresh token was refreshed: %q after %d calls", tok, gh.calls.Load())
	}

	soon := s.WithClock(func() time.Time { return now.Add(7*time.Hour + 30*time.Minute) })
	tok, err = soon.GitHubToken(context.Background(), "ada@x.test", app)
	must(t, err)
	if tok != "ghu_new1" || gh.calls.Load() != 1 {
		t.Fatalf("token = %q after %d calls, want the refreshed one", tok, gh.calls.Load())
	}
	// The new token is stored: the next read does not call GitHub again.
	tok, err = soon.GitHubToken(context.Background(), "ada@x.test", app)
	must(t, err)
	if tok != "ghu_new1" || gh.calls.Load() != 1 {
		t.Fatalf("second read = %q after %d calls", tok, gh.calls.Load())
	}
	st, _ := s.List("ada@x.test")
	if st[0].Label != "ada" || st[0].ExpiresAt == "" {
		t.Fatalf("status = %+v", st[0])
	}
}

func TestGitHubReconnectWhenTheRefreshTokenIsGone(t *testing.T) {
	s := newStore(t, "ada@x.test")
	now := time.Now()
	s = s.WithClock(func() time.Time { return now })
	gh := newFakeGitHub(t)
	gh.failing.Store(true)
	app := GitHubApp{ClientID: "id", ClientSecret: "secret", TokenURL: gh.server.URL}
	must(t, s.SaveGitHub("ada@x.test", "ada", GitHubToken{AccessToken: "ghu_old", RefreshToken: "ghr_old", ExpiresIn: 8 * 3600}))
	late := s.WithClock(func() time.Time { return now.Add(7*time.Hour + 30*time.Minute) })
	if _, err := late.GitHubToken(context.Background(), "ada@x.test", app); !errors.Is(err, ErrReconnect) {
		t.Fatalf("err = %v, want ErrReconnect", err)
	}
	creds, err := late.Resolve(context.Background(), "ada@x.test", app)
	must(t, err)
	if creds.Has(GitHub) || !creds.Expired {
		t.Fatalf("an expired GitHub sign-in stayed usable: %+v", creds)
	}
	if _, err := s.GitHubToken(context.Background(), "bob@x.test", app); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("no connection = %v", err)
	}
}

func TestPrepareGivesARunOnlyItsPersonsCredentials(t *testing.T) {
	runner.RegisterSecret("ghu_ada_token_value")
	creds := Credentials{Email: "ada@x.test", Fields: map[string]map[string]string{
		GitHub: {FieldAccessToken: "ghu_ada_token_value"},
		Agy:    {FieldOAuthToken: "agy-oauth-json"},
		Omp:    {FieldAuthJSON: `{"anthropic":"x"}`},
	}}
	hostHome := t.TempDir()
	hostAgy := filepath.Join(hostHome, ".gemini", "antigravity-cli")
	must(t, os.MkdirAll(hostAgy, 0o700))
	must(t, os.WriteFile(filepath.Join(hostAgy, "antigravity-oauth-token"), []byte("OWNER-agy"), 0o600))
	must(t, os.WriteFile(filepath.Join(hostAgy, "settings.json"), []byte("{}"), 0o600))

	dir := filepath.Join(t.TempDir(), "run")
	re, err := creds.Prepare(dir, false, hostHome, "t12-worker")
	must(t, err)
	got, _ := os.ReadFile(filepath.Join(dir, ".gemini", "antigravity-cli", "antigravity-oauth-token"))
	if string(got) != "agy-oauth-json" {
		t.Fatalf("agy token file = %q, want the person's own (not the owner's)", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".omp", "profiles", "t12-worker", "auth.json")); !strings.Contains(string(b), "anthropic") {
		t.Fatalf("omp auth.json = %q", b)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gemini", "antigravity-cli", "settings.json")); err != nil {
		t.Fatalf("host settings are not linked: %v", err)
	}
	info, _ := os.Stat(filepath.Join(dir, ".gemini", "antigravity-cli", "antigravity-oauth-token"))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("token file mode = %v", info.Mode())
	}

	env := re.Apply([]string{
		"PATH=/bin", "GITHUB_TOKEN=OWNER-gh", "GH_TOKEN=OWNER-gh", "ANTHROPIC_API_KEY=OWNER-ant", "GEMINI_API_KEY=OWNER-gem",
		HomeEnv + "=/elsewhere",
	})
	joined := strings.Join(env, "\n")
	for _, bad := range []string{"OWNER-gh", "OWNER-ant", "OWNER-gem", "/elsewhere"} {
		if strings.Contains(joined, bad) {
			t.Fatalf("the owner's %s reached the run:\n%s", bad, joined)
		}
	}
	for _, want := range []string{"GITHUB_TOKEN=ghu_ada_token_value", "GH_TOKEN=ghu_ada_token_value", HomeEnv + "=" + dir, "PATH=/bin"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "ANTHROPIC_API_KEY") {
		t.Fatal("Ada has no Claude key: the run must not have one")
	}
	if runner.Scrub("push with ghu_ada_token_value") != "push with "+runner.Redacted {
		t.Fatal("the token is not scrubbed from command output")
	}
	re.Remove()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("credential home survived the run")
	}
}

func TestSharedFallbackKeepsTheFactorysCredentialsOnlyWhenEnabled(t *testing.T) {
	hostHome := t.TempDir()
	hostAgy := filepath.Join(hostHome, ".gemini", "antigravity-cli")
	must(t, os.MkdirAll(hostAgy, 0o700))
	must(t, os.WriteFile(filepath.Join(hostAgy, "antigravity-oauth-token"), []byte("OWNER-agy"), 0o600))
	none := Credentials{Email: "bob@x.test", Fields: map[string]map[string]string{}}

	re, err := none.Prepare(filepath.Join(t.TempDir(), "strict"), false, hostHome, "t12-worker")
	must(t, err)
	if _, err := os.Stat(filepath.Join(re.Dir, ".gemini", "antigravity-cli", "antigravity-oauth-token")); err == nil {
		t.Fatal("without the Operator's opt-in a person with no agy sign-in got the owner's")
	}
	if env := strings.Join(re.Apply([]string{"GITHUB_TOKEN=OWNER"}), "\n"); strings.Contains(env, "OWNER") {
		t.Fatalf("owner's GitHub token leaked: %s", env)
	}
	if err := none.NeedHarness(false, "agy"); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("NeedHarness = %v", err)
	}

	re, err = none.Prepare(filepath.Join(t.TempDir(), "shared"), true, hostHome, "t12-worker")
	must(t, err)
	if b, _ := os.ReadFile(filepath.Join(re.Dir, ".gemini", "antigravity-cli", "antigravity-oauth-token")); string(b) != "OWNER-agy" {
		t.Fatalf("shared fallback did not provide the factory's agy sign-in: %q", b)
	}
	if env := strings.Join(re.Apply([]string{"GITHUB_TOKEN=OWNER"}), "\n"); !strings.Contains(env, "GITHUB_TOKEN=OWNER") {
		t.Fatalf("shared fallback dropped the factory's GitHub token: %s", env)
	}
	if err := none.NeedHarness(true, "agy"); err != nil {
		t.Fatal(err)
	}

	t.Setenv(SharedEnv, "")
	if SharedAllowed() {
		t.Fatal("fallback is on by default")
	}
	t.Setenv(SharedEnv, "1")
	if !SharedAllowed() {
		t.Fatal("T12_SHARED_CREDENTIALS=1 did not enable fallback")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
