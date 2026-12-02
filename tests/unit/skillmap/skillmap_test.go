package skillmap_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/integrations"
	"github.com/huyle-gradion/turbo-12f/internal/skillmap"
)

func TestTheFactorysSkillMapIsReady(t *testing.T) {
	m, err := skillmap.Load()
	if err != nil {
		t.Fatal(err)
	}
	if problems := m.Check(); len(problems) != 0 {
		t.Fatalf("the project gate would refuse the factory's own skills: %v", problems)
	}
	for _, role := range []string{"context-creator", "analyzer", "engineer", "code-review", "red-team", "deslop"} {
		text, items, err := skillmap.For(role)
		if err != nil || len(items) != len(m.Roles[role]) || len(items) == 0 {
			t.Fatalf("%s: %v %+v", role, err, items)
		}
		for _, name := range m.Roles[role] {
			if !strings.Contains(text, "### Skill: "+name) {
				t.Errorf("%s's prompt section lacks %s", role, name)
			}
		}
	}
	if text, items, err := skillmap.For("strategist"); err != nil || text != "" || items != nil {
		t.Fatalf("a role with no skills got some: %q %v %v", text, items, err)
	}
}

func TestTheReadinessCheckNamesAChangedPinAndAMissingSkill(t *testing.T) {
	m, err := skillmap.Load()
	if err != nil {
		t.Fatal(err)
	}
	s := m.Skills["grilling"]
	s.SHA256 = strings.Repeat("0", 64)
	m.Skills["grilling"] = s
	m.Roles["analyzer"] = append(m.Roles["analyzer"], "no-such-skill")
	problems := strings.Join(m.Check(), "\n")
	if !strings.Contains(problems, "skill grilling: its hash") || !strings.Contains(problems, "role analyzer: skill no-such-skill is not in the map") {
		t.Fatalf("problems:\n%s", problems)
	}
}

func TestForContextFiltersConditionalSkillsAndPreservesFor(t *testing.T) {
	allText, allItems, err := skillmap.For("engineer")
	if err != nil || len(allItems) != 5 || !strings.Contains(allText, "### Skill: frontend-design") || !strings.Contains(allText, "### Skill: pick-ui-library") || !strings.Contains(allText, "### Skill: integrations") {
		t.Fatalf("For(engineer) = %v, %d items, want all 5 including the UI and integrations skills", err, len(allItems))
	}

	nonUIText, nonUIItems, err := skillmap.ForContext("engineer", []string{"cli"})
	if err != nil || len(nonUIItems) != 2 {
		t.Fatalf("ForContext(engineer, cli) = %v, %d items, want 2 untagged skills", err, len(nonUIItems))
	}
	for _, omitted := range []string{"### Skill: frontend-design", "### Skill: pick-ui-library"} {
		if strings.Contains(nonUIText, omitted) {
			t.Errorf("non-UI prompt should omit %q", omitted)
		}
	}
	for _, kept := range []string{"### Skill: engineer", "### Skill: testing-principles"} {
		if !strings.Contains(nonUIText, kept) {
			t.Errorf("non-UI prompt missing %q", kept)
		}
	}

	uiText, uiItems, err := skillmap.ForContext("engineer", []string{"ui"})
	if err != nil || len(uiItems) != 4 || !strings.Contains(uiText, "### Skill: frontend-design") || !strings.Contains(uiText, "### Skill: pick-ui-library") {
		t.Fatalf("ForContext(engineer, ui) = %v, %d items, want all 4 including UI skills", err, len(uiItems))
	}

	intText, intItems, err := skillmap.ForContext("engineer", []string{integrations.Tag})
	if err != nil || len(intItems) != 3 || !strings.Contains(intText, "### Skill: integrations") || strings.Contains(intText, "### Skill: frontend-design") {
		t.Fatalf("ForContext(engineer, integrations) = %v, %d items, want the 2 untagged skills and integrations", err, len(intItems))
	}
	if strings.Contains(nonUIText, "### Skill: integrations") || strings.Contains(uiText, "### Skill: integrations") {
		t.Error("a lane whose spec has no integrations must not get the integrations skill")
	}
}
