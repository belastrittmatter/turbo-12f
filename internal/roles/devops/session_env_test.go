package devops

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv/projectenvtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func TestSessionInjectsTheProjectsVariablesOfItsEnvironment(t *testing.T) {
	projectenvtest.UseKey(t)
	home := recordtest.New(t)
	if _, err := home.Create("req-1", map[string]any{"text": "ship it"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append("req-1", record.Event{Type: record.EvProjectBound, Detail: map[string]any{"project": "bakery", "repo": "/x/bakery"}}); err != nil {
		t.Fatal(err)
	}
	store := projectenv.Open(home)
	if _, err := store.Set("bakery", "SITE_MODE", "staging-mode", []string{projectenv.Development}, "ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Set("bakery", "CDN_ORIGIN", "https://cdn.example.test", []string{projectenv.Production}, "ada"); err != nil {
		t.Fatal(err)
	}

	for step, want := range map[string]map[string]string{
		"install-deps":   {"SITE_MODE": "staging-mode"},
		"project-gate":   {"SITE_MODE": "staging-mode"},
		"deploy-dry-run": {"CDN_ORIGIN": "https://cdn.example.test"},
	} {
		s := newHostSession(home, "req-1", "", step, 0)
		env := map[string]string{"HOME": "/verify"}
		if err := s.injectProjectEnv(env); err != nil {
			t.Fatal(err)
		}
		if env["HOME"] != "/verify" || len(env) != 1+len(want) {
			t.Fatalf("%s: env = %v, want %v on top of HOME", step, env, want)
		}
		for k, v := range want {
			if env[k] != v {
				t.Fatalf("%s: %s = %q, want %q", step, k, env[k], v)
			}
		}
	}
}
