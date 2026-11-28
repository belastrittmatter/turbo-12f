package spec_test

import (
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestSpecAndPlainLintRejectNarrationFiller(t *testing.T) {
	t.Parallel()
	c := bakery()
	c.Capabilities[0].Requirements[0].Text = "It is important to note that the blog SHALL list every published post."
	var rules []string
	for _, p := range spec.Lint(c) {
		rules = append(rules, p.Rule)
	}
	if !slices.Contains(rules, spec.RuleFiller) {
		t.Fatalf("expected spec.Lint to catch narration filler with %s, got %v", spec.RuleFiller, rules)
	}

	var plainRules []string
	for _, p := range spec.LintPlain("### Summary\n\nIn order to save time, we checked everything.\n") {
		plainRules = append(plainRules, p.Rule)
	}
	if !slices.Contains(plainRules, spec.RulePlainFiller) {
		t.Fatalf("expected spec.LintPlain to catch filler prose with %s, got %v", spec.RulePlainFiller, plainRules)
	}
}
