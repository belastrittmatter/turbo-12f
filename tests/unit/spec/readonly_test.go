package spec_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func readOnlyBakery(given, when []string) spec.Change {
	c := bakery()
	s := &c.Capabilities[0].Requirements[0].Scenarios[0]
	s.Given, s.When, s.ReadOnly = given, when, true
	return c
}

func TestAReadOnlyScenarioMayNotSignInOrWrite(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		given, when []string
		bad         bool
	}{
		"reads":         {[]string{"the live blog"}, []string{"a customer opens the home page"}, false},
		"signs in":      {[]string{"Rosa is signed in"}, []string{"she opens the editor"}, true},
		"writes":        {[]string{"the live blog"}, []string{"Rosa publishes a post"}, true},
		"seeds content": {[]string{"Rosa added 3 posts"}, []string{"a customer opens the home page"}, true},
	} {
		if got := slices.Contains(rules(spec.Lint(readOnlyBakery(c.given, c.when))), spec.RuleReadOnly); got != c.bad {
			t.Errorf("%s: readonly problem %t, want %t", name, got, c.bad)
		}
	}
}

func TestReadOnlySurvivesTheFilesAndTagsTheFeature(t *testing.T) {
	t.Parallel()
	c := readOnlyBakery([]string{"the live blog"}, []string{"a customer opens the home page"})
	dir := t.TempDir()
	if _, err := spec.Write(dir, c); err != nil {
		t.Fatal(err)
	}
	got, err := spec.Load(dir, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Capabilities[0].Requirements[0].Scenarios[0].ReadOnly || got.Capabilities[0].Requirements[1].Scenarios != nil {
		t.Fatalf("read-only lost: %+v", got.Capabilities[0].Requirements)
	}
	feature := e2e.Features(got, []string{"BLOG-SC-001"})["e2e/features/posts/BLOG-SC-001.feature"]
	if want := "  @BLOG-REQ-001 @BLOG-SC-001 @readonly\n"; !strings.Contains(feature, want) {
		t.Fatalf("feature %q has no %q", feature, want)
	}
}
