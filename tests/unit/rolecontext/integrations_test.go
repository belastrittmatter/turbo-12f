package rolecontext_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/integrations"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func withIntegrations(list ...map[string]any) func(map[string]any) {
	return func(m map[string]any) {
		all := make([]any, len(list))
		for i, in := range list {
			all[i] = in
		}
		m["change"].(map[string]any)["integrations"] = all
	}
}

var googleSignIn = map[string]any{
	"provider": "google", "name": "Google", "use": "People sign in with their Google account",
	"auth": "oauth_app", "env_vars": []any{"GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET"},
}

func TestTheDraftNamesItsIntegrationsAndConfirmCommitsThem(t *testing.T) {
	repo := existingProject(t)
	h := newHome(t)
	badName := map[string]any{"provider": "stripe", "use": "Take payments", "auth": "api_key", "env_vars": []any{"stripe key"}}
	badAuth := map[string]any{"provider": "stripe", "use": "Take payments", "auth": "password", "env_vars": []any{"STRIPE_SECRET_KEY"}}
	twice := googleSignIn
	f := &fakeHarness{t: t, turns: [][]map[string]any{{
		args(t, comments, withIntegrations(badName)),
		args(t, comments, withIntegrations(badAuth)),
		args(t, comments, withIntegrations(googleSignIn, twice)),
		args(t, comments, withIntegrations(googleSignIn)),
	}}}
	opts := f.opts("omp")
	opts.ProjectDir = repo
	res, err := rolecontext.Start(h, "r-2", "Customers sign in with Google and comment on a post", opts)
	if err != nil {
		t.Fatal(err)
	}
	refusals := strings.Join(f.messages[0], "\n")
	for _, want := range []string{`"stripe key" must be upper-case`, "auth", "listed twice"} {
		if !strings.Contains(refusals, want) {
			t.Errorf("the refusals lack %q:\n%s", want, refusals)
		}
	}
	draft := loadDraft(t, h, res)
	if len(draft.Integrations) != 1 || draft.Integrations[0].Provider != "google" || draft.Integrations[0].Auth != integrations.OAuthApp {
		t.Fatalf("draft integrations %+v", draft.Integrations)
	}
	if _, err := rolecontext.Confirm(h, "r-2", "Rosa", repo); err != nil {
		t.Fatal(err)
	}
	committed, err := spec.LoadAt(repo, "staging", "bakery-comments")
	if err != nil {
		t.Fatal(err)
	}
	if len(committed.Integrations) != 1 || strings.Join(committed.Integrations[0].EnvVars, ",") != "GOOGLE_CLIENT_ID,GOOGLE_CLIENT_SECRET" {
		t.Fatalf("committed integrations %+v", committed.Integrations)
	}
	if file := git(t, repo, "show", "staging:openspec/changes/bakery-comments/integrations.json"); strings.Contains(file, "secret_value") {
		t.Fatalf("integrations.json:\n%s", file)
	}
}

func TestADraftThatAsksForScrapingIsRefusedWithTheAllowedWays(t *testing.T) {
	repo := existingProject(t)
	h := newHome(t)
	scrape := args(t, comments, func(m map[string]any) {
		r := m["change"].(map[string]any)["capabilities"].([]any)[0].(map[string]any)["requirements"].([]any)[0].(map[string]any)
		r["text"] = "The blog SHALL scrape the LinkedIn profile of every commenter."
	})
	f := &fakeHarness{t: t, turns: [][]map[string]any{{scrape, args(t, comments)}}}
	opts := f.opts("omp")
	opts.ProjectDir = repo
	if _, err := rolecontext.Start(h, "r-2", "Customers should be able to comment on a post", opts); err != nil {
		t.Fatal(err)
	}
	first := f.messages[0][0]
	if !strings.Contains(first, spec.RuleScraping) || !strings.Contains(first, "official API") {
		t.Fatalf("the scraping draft was not refused with the allowed ways:\n%s", first)
	}
}
