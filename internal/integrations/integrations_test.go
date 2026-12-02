package integrations

import (
	"strings"
	"testing"
)

func google() Integration {
	return Integration{Provider: "google", Use: "People sign in with Google", Auth: OAuthApp, EnvVars: []string{"GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET"}}
}

func TestCheckAcceptsAWellFormedListAndNamesEachProblem(t *testing.T) {
	if problems := Check([]Integration{google()}); len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
	for name, tc := range map[string]struct {
		edit func(*Integration)
		want string
	}{
		"a lower-case env var":         {func(i *Integration) { i.EnvVars = []string{"google_client_id"} }, "upper-case"},
		"no env vars":                  {func(i *Integration) { i.EnvVars = nil }, "env_vars"},
		"a variable the sandbox owns":  {func(i *Integration) { i.EnvVars = []string{"T12_TOKEN"} }, "reserved"},
		"an unknown auth":              {func(i *Integration) { i.Auth = "password" }, "oauth_app, api_key or webhook_secret"},
		"no use":                       {func(i *Integration) { i.Use = " " }, "what the project uses it for"},
		"a provider with spaces":       {func(i *Integration) { i.Provider = "Google Cloud" }, "lower-case words joined by dashes"},
		"a callback on an api key":     {func(i *Integration) { i.Auth = APIKey; i.CallbackPath = "/cb" }, "callback_path"},
		"a callback that climbs":       {func(i *Integration) { i.CallbackPath = "/a/../b" }, "callback_path"},
		"a callback to another origin": {func(i *Integration) { i.CallbackPath = "https://evil.test/cb" }, "callback_path"},
	} {
		in := google()
		tc.edit(&in)
		if got := strings.Join(Check([]Integration{in}), "\n"); !strings.Contains(got, tc.want) {
			t.Errorf("%s: problems %q lack %q", name, got, tc.want)
		}
	}
	other := google()
	other.Provider = "github"
	if got := strings.Join(Check([]Integration{google(), other}), "\n"); !strings.Contains(got, "already used by google") {
		t.Errorf("one variable for two providers: %q", got)
	}
	if got := strings.Join(Check([]Integration{google(), google()}), "\n"); !strings.Contains(got, "listed twice") {
		t.Errorf("one provider twice: %q", got)
	}
}

func TestEachAuthTypeHasItsOwnDefaultRoute(t *testing.T) {
	in := google()
	if got := in.Path(); got != "/api/auth/google/callback" {
		t.Fatalf("oauth route %q", got)
	}
	in.Auth, in.Provider = WebhookSecret, "stripe"
	if got := in.Path(); got != "/api/webhooks/stripe" {
		t.Fatalf("webhook route %q", got)
	}
	in.CallbackPath = "/hooks/stripe"
	if got := in.Path(); got != "/hooks/stripe" {
		t.Fatalf("the spec's own route is ignored: %q", got)
	}
	in.Auth, in.CallbackPath = APIKey, ""
	if got := in.Path(); got != "" {
		t.Fatalf("an API key needs no route: %q", got)
	}
}

func TestAnUnknownProviderStillHasAHowToAndAName(t *testing.T) {
	in := Integration{Provider: "acme-crm", Use: "Sync leads", Auth: APIKey, EnvVars: []string{"ACME_CRM_API_KEY"}}
	if in.Label() != "acme-crm" || in.KeysURL() != "" || in.KeysHint() == "" {
		t.Fatalf("label %q url %q hint %q", in.Label(), in.KeysURL(), in.KeysHint())
	}
	if google().Label() != "Google" || google().KeysURL() == "" {
		t.Fatal("a known provider lacks its name or keys link")
	}
}
