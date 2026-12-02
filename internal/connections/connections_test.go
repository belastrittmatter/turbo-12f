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
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/credhome"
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
	if err := s.Save("Ada@X.test", Omp, map[string]string{FieldAnthropicKey: secret}, "", time.Time{}); err != nil {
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
	if err != nil || got.Get(Omp, FieldAnthropicKey) != secret {
		t.Fatalf("Load = %v, %v", got, err)
	}
	if _, err := s.Home.DB.Exec(context.Background(), `UPDATE user_connections SET email = 'bob@x.test'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("bob@x.test"); err == nil {
		t.Fatal("a sealed value copied to another person opened")
	}
	if _, err := s.Home.DB.Exec(context.Background(), `UPDATE user_connections SET email = 'ada@x.test', kind = 'agy'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load("ada@x.test"); err == nil {
		t.Fatal("a sealed value copied to another kind opened")
	}
}

func TestSealingNeedsTheMasterKey(t *testing.T) {
	s := newStore(t, "ada@x.test")
	t.Setenv("T12_PROJECT_ENV_KEY", "")
	if err := s.Save("ada@x.test", Omp, map[string]string{FieldAnthropicKey: "k"}, "", time.Time{}); err == nil {
		t.Fatal("saved without a master key")
	}
}

func TestEachPersonSeesOnlyTheirOwnConnections(t *testing.T) {
	s := newStore(t, "ada@x.test", "bob@x.test")
	must(t, s.Save("ada@x.test", Agy, map[string]string{FieldOAuthToken: "YWRhLWFneQ=="}, "", time.Time{}))
	must(t, s.Save("bob@x.test", Omp, map[string]string{FieldAnthropicKey: "bob-key"}, "", time.Time{}))

	ada, err := s.Load("ada@x.test")
	must(t, err)
	if !ada.Has(Agy) || ada.Has(Omp) || ada.Get(Agy, FieldOAuthToken) != "YWRhLWFneQ==" {
		t.Fatalf("ada = %+v", ada.Fields)
	}
	bob, err := s.Load("bob@x.test")
	must(t, err)
	if bob.Has(Agy) || bob.Get(Omp, FieldAnthropicKey) != "bob-key" {
		t.Fatalf("bob = %+v", bob.Fields)
	}

	list, err := s.List("ada@x.test")
	must(t, err)
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), "YWRhLWFneQ") || strings.Contains(string(raw), "bob") {
		t.Fatalf("status shows a secret or another person: %s", raw)
	}
	if len(list) != len(Kinds) || !list[1].Connected || list[2].Connected {
		t.Fatalf("status = %+v", list)
	}
	if err := ada.Need(Agy); err != nil {
		t.Fatal(err)
	}
	var nc *NotConnectedError
	if err := ada.Need(Omp); !errors.As(err, &nc) || nc.Kind != Omp || !errors.Is(err, ErrNotConnected) {
		t.Fatalf("Need(omp) = %v", err)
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
	c := Credentials{Email: "ada@x.test", Fields: map[string]map[string]string{Omp: {FieldAnthropicKey: "sk-secret"}}}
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
	who, ok, err := s.Redeem(ref)
	if err != nil || !ok || who.Email != "ada@x.test" || who.Starter != "ada@x.test" {
		t.Fatalf("Redeem = %+v %v %v", who, ok, err)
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
	who, _, _ = s.Redeem(ref)
	creds, err := s.Resolve(context.Background(), who.Email, GitHubApp{})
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
		Agy:    {FieldOAuthToken: "YWdlbnQtb2F1dGgtanNvbg=="},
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
	if string(got) != "agent-oauth-json" {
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
		credhome.Env + "=/elsewhere",
	})
	joined := strings.Join(env, "\n")
	for _, bad := range []string{"OWNER-gh", "OWNER-ant", "OWNER-gem", "/elsewhere"} {
		if strings.Contains(joined, bad) {
			t.Fatalf("the owner's %s reached the run:\n%s", bad, joined)
		}
	}
	for _, want := range []string{"GITHUB_TOKEN=ghu_ada_token_value", "GH_TOKEN=ghu_ada_token_value", credhome.Env + "=" + dir, "PATH=/bin"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "ANTHROPIC_API_KEY=") && !strings.Contains(joined, "ANTHROPIC_API_KEY=sk-") {
		t.Fatal("the owner's Anthropic key reached the run")
	}
	if runner.Scrub("push with ghu_ada_token_value") != "push with "+runner.Redacted {
		t.Fatal("the token is not scrubbed from command output")
	}
	re.Remove()
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("credential home survived the run")
	}
}

func TestSharedFallbackCoversGitHubAndDeployNeverAgy(t *testing.T) {
	hostHome := t.TempDir()
	hostAgy := filepath.Join(hostHome, ".gemini", "antigravity-cli")
	must(t, os.MkdirAll(hostAgy, 0o700))
	must(t, os.WriteFile(filepath.Join(hostAgy, "antigravity-oauth-token"), []byte("OWNER-agy"), 0o600))
	none := Credentials{Email: "bob@x.test", Fields: map[string]map[string]string{}}
	agentVars := []string{"GITHUB_TOKEN=OWNER", "GEMINI_API_KEY=OWNER-gem", "ANTHROPIC_API_KEY=OWNER-ant", "AGY_ADC_AUTH=OWNER-adc"}

	re, err := none.Prepare(filepath.Join(t.TempDir(), "strict"), false, hostHome, "t12-worker")
	must(t, err)
	if _, err := os.Stat(filepath.Join(re.Dir, ".gemini", "antigravity-cli", "antigravity-oauth-token")); err == nil {
		t.Fatal("without the Operator's opt-in a person with no agy sign-in got the owner's")
	}
	if env := strings.Join(re.Apply(agentVars), "\n"); strings.Contains(env, "OWNER") {
		t.Fatalf("owner's credentials leaked: %s", env)
	}
	if err := none.NeedHarness("agy"); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("NeedHarness = %v", err)
	}

	re, err = none.Prepare(filepath.Join(t.TempDir(), "shared"), true, hostHome, "t12-worker")
	must(t, err)
	if _, err := os.Stat(filepath.Join(re.Dir, ".gemini", "antigravity-cli", "antigravity-oauth-token")); err == nil {
		t.Fatal("shared credentials gave a person the factory's agy sign-in")
	}
	env := strings.Join(re.Apply(agentVars), "\n")
	if !strings.Contains(env, "GITHUB_TOKEN=OWNER") {
		t.Fatalf("shared fallback dropped the factory's GitHub token: %s", env)
	}
	for _, leaked := range []string{"OWNER-gem", "OWNER-ant", "OWNER-adc"} {
		if strings.Contains(env, leaked) {
			t.Fatalf("shared credentials gave a person the factory's agent credential %s: %s", leaked, env)
		}
	}
	if err := none.NeedHarness("agy"); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("shared credentials satisfied agy: %v", err)
	}
	if err := none.NeedHarness("omp"); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("shared credentials satisfied omp: %v", err)
	}

	factory := Credentials{Fields: map[string]map[string]string{}}
	re, err = factory.Prepare(filepath.Join(t.TempDir(), "factory"), true, hostHome, "t12-worker")
	must(t, err)
	if b, _ := os.ReadFile(filepath.Join(re.Dir, ".gemini", "antigravity-cli", "antigravity-oauth-token")); string(b) != "OWNER-agy" {
		t.Fatalf("a run for no person lost the factory's own agy sign-in: %q", b)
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

func TestARetryKeepsTheStartersAgentConnections(t *testing.T) {
	s := newStore(t, "ada@x.test", "bob@x.test")
	must(t, s.Save("ada@x.test", Agy, map[string]string{FieldGeminiKey: "ada-gemini-key-0123456789"}, "", time.Time{}))
	must(t, s.Save("ada@x.test", GitHub, map[string]string{FieldAccessToken: "ghu_ada"}, "ada", time.Time{}))
	must(t, s.Save("bob@x.test", Omp, map[string]string{FieldAnthropicKey: "bob-anthropic-key-0123456789"}, "", time.Time{}))
	must(t, s.Save("bob@x.test", GitHub, map[string]string{FieldAccessToken: "ghu_bob"}, "bob", time.Time{}))
	_, err := s.Home.DB.Exec(context.Background(), `INSERT INTO conversations (request_id, created_by) VALUES ('r-1', 'ada@x.test')`)
	must(t, err)

	ref, err := s.Grant("bob@x.test", "r-1", time.Hour)
	must(t, err)
	who, ok, err := s.Redeem(ref)
	if err != nil || !ok || who.Email != "bob@x.test" || who.Starter != "ada@x.test" {
		t.Fatalf("Redeem = %+v %v %v", who, ok, err)
	}
	c, err := s.ResolveRun(context.Background(), who.Email, who.Starter, GitHubApp{})
	must(t, err)
	if c.Get(Agy, FieldGeminiKey) != "ada-gemini-key-0123456789" {
		t.Fatal("the retry did not run on the starter's agy")
	}
	if c.Has(Omp) {
		t.Fatal("the retry picked up the retrying member's omp connection")
	}
	if c.Get(GitHub, FieldAccessToken) != "ghu_bob" {
		t.Fatal("GitHub should stay the dispatching person's")
	}

	if c, err := s.ResolveRun(context.Background(), "bob@x.test", "", GitHubApp{}); err != nil || !c.Has(Omp) {
		t.Fatalf("without a starter the dispatcher's own connections apply: %v %v", c.Fields, err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestOmpHoldsSeveralKeysAndAKeyGoesOnItsOwn(t *testing.T) {
	s := newStore(t, "ada@x.test")
	must(t, s.Merge("ada@x.test", Omp, map[string]string{FieldAnthropicKey: "sk-ant-ada-0123456789"}))
	must(t, s.Merge("ada@x.test", Omp, map[string]string{FieldOpenAIKey: "sk-openai-ada-0123456789", FieldAnthropicKey: ""}))
	creds, err := s.Load("ada@x.test")
	must(t, err)
	if creds.Get(Omp, FieldAnthropicKey) == "" || creds.Get(Omp, FieldOpenAIKey) == "" {
		t.Fatalf("a second key cost the first: %v", creds.Fields[Omp])
	}
	list, _ := s.List("ada@x.test")
	if got := strings.Join(list[2].Provides, ","); got != FieldAnthropicKey+","+FieldOpenAIKey {
		t.Fatalf("provides = %s", got)
	}
	if ok, err := s.RemoveField("ada@x.test", Omp, FieldOpenAIKey); err != nil || !ok {
		t.Fatalf("RemoveField = %v %v", ok, err)
	}
	creds, _ = s.Load("ada@x.test")
	if creds.Get(Omp, FieldOpenAIKey) != "" || creds.Get(Omp, FieldAnthropicKey) == "" {
		t.Fatalf("removing the OpenAI key changed more than it: %v", creds.Fields[Omp])
	}
	if _, err := s.RemoveField("ada@x.test", Omp, FieldGeminiKey); !errors.Is(err, ErrBadInput) {
		t.Fatalf("a field omp cannot hold = %v", err)
	}
	if _, err := s.RemoveField("ada@x.test", Omp, FieldAnthropicKey); err != nil {
		t.Fatal(err)
	}
	if after, _ := s.Load("ada@x.test"); after.Has(Omp) {
		t.Fatal("a connection with nothing left stays")
	}
}

func TestAgyIsOneWayOrTheOther(t *testing.T) {
	s := newStore(t, "ada@x.test")
	err := s.Save("ada@x.test", Agy, map[string]string{FieldGeminiKey: "AIza-0123456789-0123456789", FieldOAuthToken: "dG9rZW4="}, "", time.Time{})
	if !errors.Is(err, ErrBadInput) {
		t.Fatalf("both ways = %v", err)
	}
	if err := s.Save("ada@x.test", Agy, map[string]string{FieldScope: "c2NvcGU="}, "", time.Time{}); !errors.Is(err, ErrBadInput) {
		t.Fatalf("a scope alone = %v", err)
	}
	if err := s.Save("ada@x.test", Omp, map[string]string{FieldGeminiKey: "AIza-0123456789-0123456789"}, "", time.Time{}); !errors.Is(err, ErrBadInput) {
		t.Fatalf("a Gemini key in omp = %v", err)
	}
}

func TestAGoogleCloudProjectIsChosenWithAGoogleSignInOnly(t *testing.T) {
	token := "dG9rZW4="
	ok := credential{FieldOAuthToken: token, FieldGCPProject: "my-proj-123", FieldGCPLocation: "europe-west4"}
	if err := ok.validate(Agy); err != nil {
		t.Fatalf("a project with a sign-in = %v", err)
	}
	if err := (credential{FieldOAuthToken: token, FieldGCPProject: "my-proj-123"}).validate(Agy); err != nil {
		t.Fatalf("a project without a location = %v", err)
	}
	for name, c := range map[string]credential{
		"api key":             {FieldGeminiKey: "AIza-0123456789-0123456789", FieldGCPProject: "my-proj-123"},
		"no sign-in":          {FieldGCPProject: "my-proj-123"},
		"location only":       {FieldOAuthToken: token, FieldGCPLocation: "global"},
		"uppercase":           {FieldOAuthToken: token, FieldGCPProject: "My-Proj-123"},
		"display name":        {FieldOAuthToken: token, FieldGCPProject: "My Project"},
		"project number":      {FieldOAuthToken: token, FieldGCPProject: "123456789012"},
		"too short":           {FieldOAuthToken: token, FieldGCPProject: "abc"},
		"trailing hyphen":     {FieldOAuthToken: token, FieldGCPProject: "my-proj-"},
		"too long":            {FieldOAuthToken: token, FieldGCPProject: "a" + strings.Repeat("b", 30)},
		"bad location":        {FieldOAuthToken: token, FieldGCPProject: "my-proj-123", FieldGCPLocation: "us central"},
		"location with caps":  {FieldOAuthToken: token, FieldGCPProject: "my-proj-123", FieldGCPLocation: "Global"},
		"location with slash": {FieldOAuthToken: token, FieldGCPProject: "my-proj-123", FieldGCPLocation: "us/central1"},
	} {
		if err := c.validate(Agy); !errors.Is(err, ErrBadInput) {
			t.Errorf("%s: validate = %v, want ErrBadInput", name, err)
		}
	}
	if err := (credential{FieldOAuthToken: token, FieldGCPProject: "my-proj-123"}).validate(Omp); !errors.Is(err, ErrBadInput) {
		t.Errorf("a project on omp = %v", err)
	}
}

func TestTheConnectionSaysWhichLicenceAgyRunsOn(t *testing.T) {
	s := newStore(t, "ada@x.test")
	licence := func() string {
		t.Helper()
		list, err := s.List("ada@x.test")
		must(t, err)
		return list[1].Licence
	}
	must(t, s.Save("ada@x.test", Agy, map[string]string{FieldOAuthToken: "dG9rZW4="}, "", time.Time{}))
	if got := licence(); got != "Personal Google account" {
		t.Fatalf("licence = %q", got)
	}
	must(t, s.Merge("ada@x.test", Agy, map[string]string{FieldGCPProject: "my-proj-123", FieldGCPLocation: "europe-west4"}))
	if got := licence(); got != "Google Cloud project my-proj-123 (europe-west4)" {
		t.Fatalf("licence = %q", got)
	}
	list, _ := s.List("ada@x.test")
	if got := strings.Join(list[1].Provides, ","); got != FieldOAuthToken+","+FieldGCPProject {
		t.Fatalf("provides = %s", got)
	}
	res, err := s.Test(context.Background(), "ada@x.test", Agy, GitHubApp{}, Verifier{})
	must(t, err)
	by := map[string]TestResult{}
	for _, r := range res {
		by[r.Field] = r
	}
	if p := by[FieldGCPProject]; !p.OK || p.Verified || !strings.Contains(p.Message, "my-proj-123") || !strings.Contains(p.Message, "europe-west4") || !by[FieldOAuthToken].OK {
		t.Fatalf("results = %+v", res)
	}
	must(t, s.Save("ada@x.test", Agy, map[string]string{FieldOAuthToken: "dG9rZW4=", FieldGCPProject: "my-proj-123"}, "", time.Time{}))
	if got := licence(); got != "Google Cloud project my-proj-123 (global)" {
		t.Fatalf("licence = %q", got)
	}
	if ok, err := s.RemoveField("ada@x.test", Agy, FieldGCPProject); err != nil || !ok {
		t.Fatalf("RemoveField = %v %v", ok, err)
	}
	if got := licence(); got != "Personal Google account" {
		t.Fatalf("licence after removing the project = %q", got)
	}
	creds, _ := s.Load("ada@x.test")
	if creds.Get(Agy, FieldGCPLocation) != "" || creds.Get(Agy, FieldOAuthToken) == "" {
		t.Fatalf("removing the project left %v", creds.Fields[Agy])
	}
	must(t, s.Merge("ada@x.test", Agy, map[string]string{FieldGCPProject: "my-proj-123"}))
	must(t, s.Save("ada@x.test", Agy, map[string]string{FieldOAuthToken: "dG9rZW4y"}, "", time.Time{}))
	if got := licence(); got != "Personal Google account" {
		t.Fatalf("licence after replacing the sign-in = %q", got)
	}
	must(t, s.Merge("ada@x.test", Agy, map[string]string{FieldGCPProject: "my-proj-123"}))
	if _, err := s.RemoveField("ada@x.test", Agy, FieldOAuthToken); err != nil {
		t.Fatal(err)
	}
	if after, _ := s.Load("ada@x.test"); after.Has(Agy) {
		t.Fatalf("a project outlived its sign-in: %v", after.Fields[Agy])
	}
	must(t, s.Save("ada@x.test", Agy, map[string]string{FieldGeminiKey: "AIza-0123456789-0123456789"}, "", time.Time{}))
	if err := s.Merge("ada@x.test", Agy, map[string]string{FieldGCPProject: "my-proj-123"}); !errors.Is(err, ErrBadInput) {
		t.Fatalf("a project on a key = %v", err)
	}
	if got := licence(); got != "Gemini API key" {
		t.Fatalf("licence = %q", got)
	}
}

func TestRunsMarkTheConnectionsTheyOpenAsUsed(t *testing.T) {
	s := newStore(t, "ada@x.test")
	now := time.Now().Truncate(time.Second)
	s = s.WithClock(func() time.Time { return now })
	must(t, s.Save("ada@x.test", Omp, map[string]string{FieldAnthropicKey: "sk-ant-ada-0123456789"}, "", time.Time{}))
	if list, _ := s.List("ada@x.test"); list[2].LastUsedAt != "" {
		t.Fatalf("a connection nobody used shows a last-used time: %q", list[2].LastUsedAt)
	}
	if _, err := s.Resolve(context.Background(), "ada@x.test", GitHubApp{}); err != nil {
		t.Fatal(err)
	}
	list, _ := s.List("ada@x.test")
	if list[2].LastUsedAt != now.UTC().Format(time.RFC3339) || list[1].LastUsedAt != "" {
		t.Fatalf("last used = %q / %q", list[2].LastUsedAt, list[1].LastUsedAt)
	}
}

func TestPrepareGivesAgyItsKeyAndTheSettingsThatAllowIt(t *testing.T) {
	hostHome := t.TempDir()
	hostAgy := filepath.Join(hostHome, ".gemini", "antigravity-cli")
	must(t, os.MkdirAll(hostAgy, 0o700))
	must(t, os.WriteFile(filepath.Join(hostAgy, "settings.json"), []byte(`{"theme":"dark","modelProvider":"gemini"}`), 0o600))

	key := Credentials{Email: "ada@x.test", Fields: map[string]map[string]string{Agy: {FieldGeminiKey: "AIza-ada-0123456789-key"}, Omp: {FieldAnthropicKey: "sk-ant-ada-0123456789", FieldOpenAIKey: "sk-openai-ada-0123456789"}}}
	re, err := key.Prepare(filepath.Join(t.TempDir(), "k"), false, hostHome, "t12-worker")
	must(t, err)
	env := strings.Join(re.Apply([]string{"GEMINI_API_KEY=OWNER", "OPENAI_API_KEY=OWNER", "ANTHROPIC_API_KEY=OWNER"}), "\n")
	for _, want := range []string{"GEMINI_API_KEY=AIza-ada-0123456789-key", "ANTHROPIC_API_KEY=sk-ant-ada-0123456789", "OPENAI_API_KEY=sk-openai-ada-0123456789"} {
		if !strings.Contains(env, want) {
			t.Fatalf("missing %s in\n%s", want, env)
		}
	}
	if strings.Contains(env, "OWNER") {
		t.Fatalf("the owner's key reached the run:\n%s", env)
	}
	raw, _ := os.ReadFile(filepath.Join(re.Dir, ".gemini", "antigravity-cli", "settings.json"))
	var cfg map[string]any
	must(t, json.Unmarshal(raw, &cfg))
	if cfg["modelProvider"] != "gemini" || cfg["theme"] != "dark" {
		t.Fatalf("settings = %s", raw)
	}

	oauth := Credentials{Email: "ada@x.test", Fields: map[string]map[string]string{Agy: {FieldOAuthToken: "dG9rZW4="}}}
	re, err = oauth.Prepare(filepath.Join(t.TempDir(), "o"), false, hostHome, "t12-worker")
	must(t, err)
	raw, _ = os.ReadFile(filepath.Join(re.Dir, ".gemini", "antigravity-cli", "settings.json"))
	if strings.Contains(string(raw), "modelProvider") {
		t.Fatalf("sign-in run inherited the API-key mode: %s", raw)
	}
}

func TestTestingAConnectionAsksTheProviderAndNeverShowsTheKey(t *testing.T) {
	s := newStore(t, "ada@x.test")
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path+" "+r.Header.Get("x-api-key")+r.Header.Get("Authorization")+r.Header.Get("x-goog-api-key"))
		switch {
		case r.URL.Path == "/v1/models" && r.Header.Get("x-api-key") != "":
			if r.Header.Get("x-api-key") == "sk-ant-good-0123456789" {
				w.WriteHeader(200)
				return
			}
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":"invalid key sk-ant-bad-0123456789"}`)
		case r.URL.Path == "/v1/models":
			w.WriteHeader(200)
		default:
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(srv.Close)
	v := Verifier{AnthropicURL: srv.URL, OpenAIURL: srv.URL, GeminiURL: srv.URL}

	must(t, s.Merge("ada@x.test", Omp, map[string]string{FieldAnthropicKey: "sk-ant-bad-0123456789", FieldOpenAIKey: "sk-openai-good-0123456789", FieldAuthJSON: `{"anthropic":{"refresh":"r"}}`}))
	res, err := s.Test(context.Background(), "ada@x.test", Omp, GitHubApp{}, v)
	must(t, err)
	if len(res) != 3 {
		t.Fatalf("results = %+v", res)
	}
	by := map[string]TestResult{}
	for _, r := range res {
		by[r.Field] = r
	}
	if by[FieldAnthropicKey].OK || !by[FieldAnthropicKey].Verified || !by[FieldOpenAIKey].OK || !by[FieldAuthJSON].OK || by[FieldAuthJSON].Verified {
		t.Fatalf("results = %+v", res)
	}
	raw, _ := json.Marshal(res)
	if strings.Contains(string(raw), "sk-") {
		t.Fatalf("a test result shows a key or an echoed body: %s", raw)
	}
	if _, err := s.Test(context.Background(), "ada@x.test", Agy, GitHubApp{}, v); !errors.Is(err, ErrNotConnected) {
		t.Fatalf("testing what is not connected = %v", err)
	}
}

func TestPrepareRunsAgyOnTheLicenceTheConnectionNames(t *testing.T) {
	hostHome := t.TempDir()
	hostAgy := filepath.Join(hostHome, ".gemini", "antigravity-cli")
	must(t, os.MkdirAll(hostAgy, 0o700))
	must(t, os.WriteFile(filepath.Join(hostAgy, "settings.json"), []byte(`{"theme":"dark","modelProvider":"gemini","gcp":{"project":"owner-project","location":"us"}}`), 0o600))
	settings := func(c Credentials) (map[string]any, RunEnv) {
		t.Helper()
		re, err := c.Prepare(filepath.Join(t.TempDir(), "run"), false, hostHome, "t12-worker")
		must(t, err)
		raw, err := os.ReadFile(filepath.Join(re.Dir, ".gemini", "antigravity-cli", "settings.json"))
		must(t, err)
		var cfg map[string]any
		must(t, json.Unmarshal(raw, &cfg))
		return cfg, re
	}
	person := func(f map[string]string) Credentials {
		return Credentials{Email: "ada@x.test", Fields: map[string]map[string]string{Agy: f}}
	}

	cfg, re := settings(person(map[string]string{FieldOAuthToken: "dG9rZW4=", FieldGCPProject: "ada-enterprise-1", FieldGCPLocation: "europe-west4"}))
	gcp, _ := cfg["gcp"].(map[string]any)
	if gcp["project"] != "ada-enterprise-1" || gcp["location"] != "europe-west4" || len(gcp) != 2 {
		t.Fatalf("gcp = %v", cfg["gcp"])
	}
	if _, ok := cfg["modelProvider"]; ok || cfg["theme"] != "dark" {
		t.Fatalf("a Google Cloud project run has settings %v", cfg)
	}
	if env := strings.Join(re.Apply([]string{"AGY_ADC_AUTH=true", "GEMINI_API_KEY=OWNER"}), "\n"); strings.Contains(env, "AGY_ADC_AUTH") || strings.Contains(env, "OWNER") {
		t.Fatalf("the host's application default credentials or key outrank the person's licence:\n%s", env)
	}

	cfg, _ = settings(person(map[string]string{FieldOAuthToken: "dG9rZW4=", FieldGCPProject: "ada-enterprise-1"}))
	if gcp, _ := cfg["gcp"].(map[string]any); gcp["location"] != DefaultGCPLocation {
		t.Fatalf("a project without a location runs in %v", cfg["gcp"])
	}

	for name, f := range map[string]map[string]string{
		"personal sign-in": {FieldOAuthToken: "dG9rZW4="},
		"api key":          {FieldGeminiKey: "AIza-ada-0123456789-key"},
	} {
		if cfg, _ := settings(person(f)); cfg["gcp"] != nil {
			t.Fatalf("%s inherited the host's Google Cloud project: %v", name, cfg["gcp"])
		}
	}

	if got := strings.Join(person(map[string]string{FieldOAuthToken: "dG9rZW4=", FieldGCPProject: "ada-enterprise-1", FieldGCPLocation: "europe-west4"}).Secrets(), ","); strings.Contains(got, "ada-enterprise-1") || strings.Contains(got, "europe-west4") {
		t.Fatalf("secrets = %s", got)
	}
}

const cfAccount = "0123456789abcdef0123456789abcdef"

func TestAHostingAccountIsSealedValidatedAndNeverReadBack(t *testing.T) {
	s := newStore(t, "ada@x.test")
	const token = "cf-very-secret-token-0123456789"
	must(t, s.Save("ada@x.test", Cloudflare, map[string]string{FieldCloudflareToken: token, FieldCloudflareAccount: cfAccount}, "", time.Time{}))
	res, err := s.Home.DB.Query(context.Background(), `SELECT nonce, cipher, label FROM user_connections WHERE kind = 'cloudflare'`)
	must(t, err)
	var nonce, cipher, label string
	must(t, res.Row(0).Scan(&nonce, &cipher, &label))
	if strings.Contains(nonce+cipher+label, token) || strings.Contains(nonce+cipher+label, cfAccount) {
		t.Fatal("the stored row shows the credential")
	}
	list, err := s.List("ada@x.test")
	must(t, err)
	var st Status
	for _, l := range list {
		if l.Kind == Cloudflare {
			st = l
		}
	}
	raw, _ := json.Marshal(st)
	if !st.Connected || strings.Contains(string(raw), token) || strings.Contains(string(raw), cfAccount) {
		t.Fatalf("status = %s", raw)
	}

	for name, fields := range map[string]map[string]string{
		"a token without its account":  {FieldCloudflareToken: token},
		"an account that is not an id": {FieldCloudflareToken: token, FieldCloudflareAccount: "my-account"},
	} {
		if err := s.Save("ada@x.test", Cloudflare, fields, "", time.Time{}); !errors.Is(err, ErrBadInput) {
			t.Errorf("%s was accepted: %v", name, err)
		}
	}
	if err := s.Save("ada@x.test", Vercel, map[string]string{FieldVercelToken: "vc-token-0123456789", FieldVercelTeam: "Cone Labs"}, "", time.Time{}); !errors.Is(err, ErrBadInput) {
		t.Errorf("a team display name was accepted: %v", err)
	}
	must(t, s.Save("ada@x.test", Vercel, map[string]string{FieldVercelToken: "vc-token-0123456789"}, "", time.Time{}))
	if err := s.Save("ada@x.test", Vercel, map[string]string{FieldCloudflareToken: "x"}, "", time.Time{}); !errors.Is(err, ErrBadInput) {
		t.Errorf("a Vercel connection took a Cloudflare field: %v", err)
	}
}

func TestOnlyAReleaseOpensTheHostingAccountsAndTheRunGetsWranglersVariables(t *testing.T) {
	s := newStore(t, "ada@x.test")
	must(t, s.Save("ada@x.test", Cloudflare, map[string]string{FieldCloudflareToken: "cf-token-0123456789", FieldCloudflareAccount: cfAccount}, "", time.Time{}))
	must(t, s.Save("ada@x.test", Vercel, map[string]string{FieldVercelToken: "vc-token-0123456789", FieldVercelTeam: "cone-labs"}, "", time.Time{}))

	other, err := s.Resolve(context.Background(), "ada@x.test", GitHubApp{}, DeployKinds...)
	must(t, err)
	if other.Has(Cloudflare) || other.Has(Vercel) {
		t.Fatal("a run that does not deploy must not hold the hosting accounts")
	}
	list, _ := s.List("ada@x.test")
	for _, l := range list {
		if (l.Kind == Cloudflare || l.Kind == Vercel) && l.LastUsedAt != "" {
			t.Fatalf("%s was marked used by a run that did not open it", l.Kind)
		}
	}
	re, err := other.Prepare(filepath.Join(t.TempDir(), "other"), false, "", "t12-worker")
	must(t, err)
	if strings.Contains(strings.Join(re.Set, "\n"), "cf-token") {
		t.Fatal("the token reached a run that does not deploy")
	}

	creds, err := s.Resolve(context.Background(), "ada@x.test", GitHubApp{})
	must(t, err)
	re, err = creds.Prepare(filepath.Join(t.TempDir(), "release"), false, "", "t12-worker")
	must(t, err)
	set := strings.Join(re.Set, "\n")
	for _, want := range []string{"CLOUDFLARE_API_TOKEN=cf-token-0123456789", "CLOUDFLARE_ACCOUNT_ID=" + cfAccount, "VERCEL_TOKEN=vc-token-0123456789", "VERCEL_TEAM=cone-labs"} {
		if !strings.Contains(set, want) {
			t.Errorf("the release's environment lacks %s", want)
		}
	}
	for _, name := range []string{"CLOUDFLARE_API_TOKEN", "VERCEL_TOKEN"} {
		if !slices.Contains(re.Drop, name) {
			t.Errorf("the host's own %s must be dropped before the person's is set", name)
		}
	}
	for _, v := range creds.Secrets() {
		if v == cfAccount || v == "cone-labs" {
			t.Errorf("%q is an identifier, not a secret to mask", v)
		}
	}
	if secrets := strings.Join(creds.Secrets(), " "); !strings.Contains(secrets, "cf-token-0123456789") {
		t.Fatalf("the token must be masked in logs: %s", secrets)
	}
	if err := (Credentials{Fields: map[string]map[string]string{}}).Need(Cloudflare); err == nil || !strings.Contains(err.Error(), "own Cloudflare account") {
		t.Fatalf("missing connection says %v", err)
	}
}

func TestTestingAHostingAccountAsksTheProviderForItsOwnAccount(t *testing.T) {
	s := newStore(t, "ada@x.test")
	var paths []string
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		auth = append(auth, r.Header.Get("Authorization"))
		if strings.Contains(r.URL.Path, "/accounts/") && r.Header.Get("Authorization") != "Bearer cf-good-token-0123" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"echo":"cf-good-token-0123"}`))
	}))
	t.Cleanup(srv.Close)
	v := Verifier{CloudflareURL: srv.URL, VercelURL: srv.URL}
	must(t, s.Save("ada@x.test", Cloudflare, map[string]string{FieldCloudflareToken: "cf-good-token-0123", FieldCloudflareAccount: cfAccount}, "", time.Time{}))
	must(t, s.Save("ada@x.test", Vercel, map[string]string{FieldVercelToken: "vc-token-0123456789", FieldVercelTeam: "cone-labs"}, "", time.Time{}))
	res, err := s.Test(context.Background(), "ada@x.test", Cloudflare, GitHubApp{}, v)
	must(t, err)
	if len(res) != 1 || !res[0].OK || !res[0].Verified {
		t.Fatalf("cloudflare = %+v", res)
	}
	res, err = s.Test(context.Background(), "ada@x.test", Vercel, GitHubApp{}, v)
	must(t, err)
	if len(res) != 1 || !res[0].OK {
		t.Fatalf("vercel = %+v", res)
	}
	if paths[0] != "/accounts/"+cfAccount || paths[1] != "/v2/teams?slug=cone-labs" || auth[1] != "Bearer vc-token-0123456789" {
		t.Fatalf("asked %v with %v", paths, auth)
	}
	must(t, s.Save("ada@x.test", Cloudflare, map[string]string{FieldCloudflareToken: "cf-bad-token-01234", FieldCloudflareAccount: cfAccount}, "", time.Time{}))
	res, _ = s.Test(context.Background(), "ada@x.test", Cloudflare, GitHubApp{}, v)
	raw, _ := json.Marshal(res)
	if res[0].OK || strings.Contains(string(raw), "cf-") || !strings.Contains(res[0].Message, "Account read") {
		t.Fatalf("a refused token must say what scopes it needs and show nothing secret: %s", raw)
	}
}
