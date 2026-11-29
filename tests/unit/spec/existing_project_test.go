package spec_test

import (
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestExistingProjectAndRepositoryRoundTripAndLintRules(t *testing.T) {
	t.Parallel()
	c := bakery()
	c.Capabilities = c.Capabilities[:1]
	c.Capabilities[0].Requirements[0].Keeps = true
	if probs := rules(spec.Lint(c)); !slices.Contains(probs, spec.RuleQuality) || !slices.Contains(probs, spec.RuleKeeps) {
		t.Fatalf("expected new project to require quality and reject keeps, got %v", probs)
	}

	c.ExistingProject = true
	c.Repository = "acme/bakery"
	if probs := rules(spec.Lint(c)); slices.Contains(probs, spec.RuleQuality) || slices.Contains(probs, spec.RuleKeeps) {
		t.Fatalf("expected existing project to allow keeps and optional quality, got %v", probs)
	}

	dir := t.TempDir()
	if _, err := spec.Write(dir, c); err != nil {
		t.Fatal(err)
	}
	loaded, err := spec.Load(dir, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.ExistingProject || loaded.Repository != "acme/bakery" {
		t.Fatalf("round-trip lost metadata: existing=%v repo=%q", loaded.ExistingProject, loaded.Repository)
	}
	if probs := rules(spec.Lint(loaded)); len(probs) != 0 {
		t.Fatalf("loaded change failed lint: %v", probs)
	}
}
