package engineer

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/skillmap"
)

func TestOnlyALaneWhoseSpecHasIntegrationsGetsTheIntegrationsSkill(t *testing.T) {
	skills := func(in Input) string {
		text, _, err := skillmap.ForContext(Role, contextTags(in))
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	with := skills(Input{Integrations: true})
	if !strings.Contains(with, "### Skill: integrations") || strings.Contains(with, "### Skill: frontend-design") {
		t.Fatalf("a lane with integrations and no screens:\n%.400s", with)
	}
	both := skills(Input{Integrations: true, Screens: []string{"sign-in"}})
	if !strings.Contains(both, "### Skill: integrations") || !strings.Contains(both, "### Skill: frontend-design") {
		t.Fatal("a lane with integrations and a screen gets both skills")
	}
	if without := skills(Input{Screens: []string{"home"}}); strings.Contains(without, "### Skill: integrations") {
		t.Fatal("a lane without integrations got the skill")
	}
	if !slices.Equal(contextTags(Input{Integrations: true}), []string{"integrations"}) {
		t.Fatalf("tags %v", contextTags(Input{Integrations: true}))
	}
}
