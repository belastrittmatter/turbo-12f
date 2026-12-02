package cli

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/integrations"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestConfirmingASpecWithIntegrationsDeclaresTheirKeysAsRequiredForTheProject(t *testing.T) {
	projectenvtest.UseKey(t)
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "staging"}, {"config", "user.name", "t"}, {"config", "user.email", "t@t"}} {
		if _, err := gitio.Run(repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	change := spec.Change{ID: "sign-in", Title: "Sign in", Why: "People sign in.", Request: "Sign in with Google",
		Capabilities: []spec.Capability{{Name: "sign-in", Story: "As a visitor, I want to sign in, so that I can comment.",
			Requirements: []spec.Requirement{{ID: "SIGN-REQ-001", Title: "Sign in", Text: "The site SHALL sign a visitor in with Google.", Priority: spec.Must, Source: spec.Said, Turn: 1}}}},
		Integrations: []integrations.Integration{{Provider: "google", Use: "People sign in with Google", Auth: integrations.OAuthApp, EnvVars: []string{"GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET"}}},
	}
	if _, err := spec.Write(repo, change); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"-c", "commit.gpgsign=false", "commit", "-q", "-m", "spec"}} {
		if _, err := gitio.Run(repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	commit, err := gitio.Exec.RevParse(repo, "staging")
	if err != nil {
		t.Fatal(err)
	}
	h := recordtest.New(t)
	if err := recordIntegrations(h, repo, "bakery", "r-20261202-074418-705f", rolecontext.ConfirmResult{ChangeID: "sign-in", Commit: commit}); err != nil {
		t.Fatal(err)
	}
	got, err := projectenv.Open(h).Integrations("bakery")
	if err != nil || len(got) != 1 || got[0].Provider != "google" || got[0].Request != "r-20261202-074418-705f" || got[0].Ready() {
		t.Fatalf("declared %+v, %v", got, err)
	}
	if err := recordIntegrations(h, repo, "bakery", "r-other", rolecontext.ConfirmResult{ChangeID: "sign-in", Commit: commit}); err != nil {
		t.Fatal(err)
	}
}
