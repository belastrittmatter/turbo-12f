package projectenv_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/integrations"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

const (
	sentinelKey    = "sentinel-google-secret-92b7e1"
	sentinelPlain  = "feature-flag-value-1"
	sentinelSecret = "sentinel-stripe-secret-44ca03"
)

func declare(t *testing.T, s projectenv.Store) {
	t.Helper()
	list := []integrations.Integration{
		{Provider: "google", Use: "People sign in with Google", Auth: integrations.OAuthApp, EnvVars: []string{"GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET"}},
		{Provider: "stripe", Use: "Take payments", Auth: integrations.APIKey, EnvVars: []string{"STRIPE_SECRET_KEY"}},
	}
	if err := s.SetIntegrations("bakery", "r-20261202-074418-705f", list); err != nil {
		t.Fatal(err)
	}
}

func TestADeclaredKeyIsMissingUntilItHasAValueInTheTestAndLiveEnvironments(t *testing.T) {
	s := projectenv.Open(openHome(t))
	declare(t, s)
	got, err := s.Integrations("bakery")
	if err != nil || len(got) != 2 || got[0].Provider != "google" || got[0].Ready() || got[1].Ready() {
		t.Fatalf("declared %+v, %v", got, err)
	}
	if _, err := s.Set("bakery", "GOOGLE_CLIENT_ID", "client-id-value", []string{"preview"}, "ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set("bakery", "GOOGLE_CLIENT_SECRET", sentinelKey, nil, "ada"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Integrations("bakery")
	id := got[0].Vars[0]
	if got[0].Ready() || strings.Join(id.MissingIn(), ",") != "production" || strings.Join(got[0].Missing(), ",") != "GOOGLE_CLIENT_ID" {
		t.Fatalf("a key set for the test site only is still missing for the live site: %+v", got[0])
	}
	own, err := s.IntegrationsOf("bakery", "r-20261202-074418-705f")
	if err != nil || len(own) != 2 {
		t.Fatalf("the declaring conversation sees %+v, %v", own, err)
	}
	if other, _ := s.IntegrationsOf("bakery", "r-20261202-000000-0000"); len(other) != 0 {
		t.Fatalf("another conversation sees %+v", other)
	}
	if _, err := s.Set("bakery", "GOOGLE_CLIENT_ID", "client-id-value", nil, "ada"); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.Integrations("bakery"); !got[0].Ready() || got[1].Ready() {
		t.Fatalf("google is ready, stripe is not: %+v", got)
	}
	if ok, _ := s.Delete("bakery", "GOOGLE_CLIENT_ID"); !ok {
		t.Fatal("not deleted")
	}
	if got, _ = s.Integrations("bakery"); got[0].Ready() {
		t.Fatal("deleting a key must make it missing again")
	}
}

func TestBuildAndTestRunsNeverGetAnIntegrationKeyButTheDeployedSiteDoes(t *testing.T) {
	s := projectenv.Open(openHome(t))
	declare(t, s)
	for name, value := range map[string]string{"GOOGLE_CLIENT_ID": "client-id-value", "GOOGLE_CLIENT_SECRET": sentinelKey, "FEATURE_FLAG": sentinelPlain} {
		if _, err := s.Set("bakery", name, value, nil, "ada"); err != nil {
			t.Fatal(err)
		}
	}
	for _, environment := range projectenv.Environments {
		lane := map[string]string{}
		if err := s.Inject(lane, "bakery", environment); err != nil {
			t.Fatal(err)
		}
		if len(lane) != 1 || lane["FEATURE_FLAG"] != sentinelPlain {
			t.Fatalf("%s: a run of the factory got %v; only variables that are not integration keys may reach it", environment, lane)
		}
	}
	local := map[string]string{}
	if err := s.InjectWithKeys(local, "bakery", projectenv.Preview); err != nil || local["GOOGLE_CLIENT_SECRET"] != sentinelKey {
		t.Fatalf("the local preview serves the project to a person and needs its keys: %v %v", local, err)
	}

	secrets, missing, err := s.Runtime("bakery", projectenv.Production)
	if err != nil {
		t.Fatal(err)
	}
	if len(secrets) != 2 || secrets["GOOGLE_CLIENT_SECRET"] != sentinelKey || secrets["FEATURE_FLAG"] != "" {
		t.Fatalf("the deployed site gets exactly the integration keys: %v", secrets)
	}
	if len(missing) != 1 || missing[0].Provider != "stripe" || strings.Join(missing[0].Missing(), ",") != "STRIPE_SECRET_KEY" {
		t.Fatalf("missing %+v", missing)
	}
	if advice := projectenv.AddKeyAdvice(missing, "Production"); !strings.Contains(advice, "Add your Stripe key (STRIPE_SECRET_KEY)") || strings.Contains(advice, sentinelKey) {
		t.Fatalf("advice %q", advice)
	}
	if out := runner.Scrub("the log said " + sentinelKey + " here"); strings.Contains(out, sentinelKey) {
		t.Fatalf("a key handed to a deploy is not scrubbed from recorded output: %q", out)
	}
}

func TestDeletingAProjectForgetsItsIntegrations(t *testing.T) {
	s := projectenv.Open(openHome(t))
	declare(t, s)
	if err := s.DeleteProject("bakery"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Integrations("bakery"); err != nil || len(got) != 0 {
		t.Fatalf("after delete: %+v, %v", got, err)
	}
	if err := s.SetIntegrations("bakery", "r-1", []integrations.Integration{{Provider: "x", Use: "u", Auth: "none", EnvVars: []string{"X_KEY"}}}); err == nil {
		t.Fatal("an invalid integration was stored")
	}
}
