package spec_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestARequirementThatKeepsExistingBehaviorIsMarkedAndOnlyOnAnExistingProject(t *testing.T) {
	t.Parallel()
	c := bakery()
	c.Capabilities[0].Requirements[0].Keeps = true
	dir := t.TempDir()
	if _, err := spec.Write(dir, c); err != nil {
		t.Fatal(err)
	}
	got, err := spec.Load(dir, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Capabilities[0].Requirements[0].Keeps || got.Capabilities[0].Requirements[1].Keeps {
		t.Fatalf("keeps after the files: %+v", got.Capabilities[0].Requirements)
	}
	if srs := spec.SRS(got); !strings.Contains(srs, "keeps existing behavior") {
		t.Errorf("the SRS does not say the requirement keeps existing behavior:\n%s", srs)
	}
	if plain := spec.Plain(got); !strings.Contains(plain, "this keeps working as it does today") {
		t.Errorf("the plain view does not say it keeps working:\n%s", plain)
	}
	if ids := spec.GuardScenarios(got); !slices.Equal(ids, []string{"BLOG-SC-001", "BLOG-SC-002"}) {
		t.Errorf("keeps scenarios %v", ids)
	}
	if !slices.Contains(rules(spec.Lint(got)), spec.RuleKeeps) {
		t.Error("a first change keeps existing behavior, and the lint allows it")
	}
	got.BuildsOn = []string{"bakery-blog-v1"}
	if slices.Contains(rules(spec.Lint(got)), spec.RuleKeeps) {
		t.Error("a change to an existing project may keep existing behavior, but the lint refuses it")
	}
}
