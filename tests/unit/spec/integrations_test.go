package spec_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/integrations"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func withGoogleAndStripe() spec.Change {
	c := bakery()
	c.Integrations = []integrations.Integration{
		{Provider: "google", Name: "Google", Use: "People sign in with their Google account", Auth: integrations.OAuthApp, EnvVars: []string{"GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET"}},
		{Provider: "stripe", Use: "Take card payments", Auth: integrations.WebhookSecret, EnvVars: []string{"STRIPE_SECRET_KEY", "STRIPE_WEBHOOK_SECRET"}, CallbackPath: "/api/stripe/events"},
	}
	return c
}

func TestIntegrationsRoundTripThroughTheChangeFolder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := withGoogleAndStripe()
	written, err := spec.Write(dir, c)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(written, spec.ChangeDir(c.ID)+"/integrations.json") {
		t.Fatalf("written %v lacks integrations.json", written)
	}
	got, err := spec.Load(dir, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Integrations) != 2 || got.Integrations[1].CallbackPath != "/api/stripe/events" || got.Integrations[0].Auth != integrations.OAuthApp ||
		strings.Join(got.Integrations[0].EnvVars, ",") != "GOOGLE_CLIENT_ID,GOOGLE_CLIENT_SECRET" {
		t.Fatalf("loaded %+v", got.Integrations)
	}
	if problems := spec.Lint(got); len(problems) != 0 {
		t.Fatalf("lint: %v", problems)
	}
	none := bakery()
	files := spec.Files(none)
	if slices.ContainsFunc(files, func(f spec.File) bool { return f.Path == "integrations.json" }) {
		t.Fatal("a change with no integrations writes an integrations file")
	}
}

func TestTheBriefNamesEachIntegrationsVariablesAndThePlainViewStaysPlain(t *testing.T) {
	t.Parallel()
	c := withGoogleAndStripe()
	brief := spec.Brief(c)
	for _, want := range []string{"## Integrations", "`GOOGLE_CLIENT_ID`", "`STRIPE_WEBHOOK_SECRET`", "/api/auth/google/callback", "/api/stripe/events", "`integrations` skill"} {
		if !strings.Contains(brief, want) {
			t.Errorf("the brief lacks %q", want)
		}
	}
	plain := spec.Plain(c)
	if !strings.Contains(plain, "## What it connects to") || !strings.Contains(plain, "- Google: People sign in with their Google account") {
		t.Fatalf("the plain view does not say what the project connects to:\n%s", plain)
	}
	if strings.Contains(plain, "GOOGLE_CLIENT_ID") || strings.Contains(plain, "oauth_app") {
		t.Fatalf("the plain view shows variable names or auth jargon:\n%s", plain)
	}
	if problems := spec.LintPlain(plain); len(problems) != 0 {
		t.Fatalf("plain lint: %v", problems)
	}
	if strings.Contains(spec.Plain(bakery()), "What it connects to") || strings.Contains(spec.Brief(bakery()), "## Integrations") {
		t.Fatal("a change with no integrations mentions them")
	}
}

func TestLintRefusesBadIntegrationsAndAnyRequestToScrape(t *testing.T) {
	t.Parallel()
	rules := func(c spec.Change) string {
		var out []string
		for _, p := range spec.Lint(c) {
			out = append(out, p.Rule+": "+p.Message)
		}
		return strings.Join(out, "\n")
	}
	bad := bakery()
	bad.Integrations = []integrations.Integration{{Provider: "google", Use: "Sign in", Auth: "magic", EnvVars: []string{"client id"}}}
	if got := rules(bad); !strings.Contains(got, spec.RuleIntegration+": integration google.auth") || !strings.Contains(got, `"client id" must be upper-case`) {
		t.Fatalf("lint:\n%s", got)
	}
	for name, edit := range map[string]func(*spec.Change){
		"a requirement": func(c *spec.Change) {
			c.Capabilities[0].Requirements[0].Text = "The blog SHALL scrape every commenter's LinkedIn profile."
		},
		"a scenario": func(c *spec.Change) {
			c.Capabilities[0].Requirements[0].Scenarios[0].When = []string{"a bot crawls LinkedIn for leads"}
		},
		"an integration": func(c *spec.Change) {
			c.Integrations = []integrations.Integration{{Provider: "linkedin", Use: "Scraping profiles for leads", Auth: integrations.OAuthApp, EnvVars: []string{"LINKEDIN_CLIENT_ID"}}}
		},
	} {
		c := bakery()
		edit(&c)
		if got := rules(c); !strings.Contains(got, spec.RuleScraping) {
			t.Errorf("%s asking for scraping passed lint:\n%s", name, got)
		}
	}
	official := bakery()
	official.Integrations = []integrations.Integration{{Provider: "linkedin", Use: "Sign in with LinkedIn using OpenID Connect", Auth: integrations.OAuthApp, EnvVars: []string{"LINKEDIN_CLIENT_ID", "LINKEDIN_CLIENT_SECRET"}}}
	if got := rules(official); got != "" {
		t.Fatalf("an official sign-in was refused:\n%s", got)
	}
}
