package spec_test

import (
	"path"
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestAChangeToAnExistingProductMayLeaveTheQualityNumbersAsTheyAre(t *testing.T) {
	t.Parallel()
	c := bakery()
	c.Capabilities = c.Capabilities[:1]
	if !slices.Contains(rules(spec.Lint(c)), spec.RuleQuality) {
		t.Fatal("a first change with no quality capability is accepted")
	}
	c.BuildsOn = []string{"bakery-blog-v1"}
	if slices.Contains(rules(spec.Lint(c)), spec.RuleQuality) {
		t.Errorf("a later change must not repeat the product's numbers: %v", rules(spec.Lint(c)))
	}
}

func TestTheGeneratedViewsAreTheOnlyFilesTheSpecGateLeavesOut(t *testing.T) {
	t.Parallel()
	views := map[string]bool{}
	for _, f := range spec.Files(bakery()) {
		base := path.Base(f.Path)
		views[base] = spec.IsView(base)
	}
	for _, name := range []string{"srs.md", "plain.md"} {
		if v, ok := views[name]; !ok || !v {
			t.Errorf("%s is generated for people and never read back, but IsView says %v (present %v)", name, v, ok)
		}
	}
	for _, name := range []string{"proposal.md", "glossary.md", "decisions.md", "spec.md"} {
		if v, ok := views[name]; !ok || v {
			t.Errorf("%s is read back as the change, but IsView says %v (present %v)", name, v, ok)
		}
	}
}
