package qc_test

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestEveryScenarioOfACapabilityGetsAFeatureFileOfItsOwn(t *testing.T) {
	t.Parallel()
	c := bakeryChange()
	req := &c.Capabilities[0].Requirements[0]
	req.Scenarios = append(req.Scenarios, spec.Scenario{ID: "BLOG-SC-002", Name: "Oldest last", Given: []string{"3 posts"}, When: []string{"a customer opens the archive"}, Then: []string{"the oldest is last"}})
	c.Capabilities[0].Requirements = append(c.Capabilities[0].Requirements, spec.Requirement{ID: "BLOG-REQ-002",
		Scenarios: []spec.Scenario{{ID: "BLOG-SC-003", Name: "Empty", Given: []string{"no posts"}, When: []string{"a customer opens the home page"}, Then: []string{"an empty notice shows"}}}})
	got := e2e.Features(c, nil)
	if len(got) != 3 {
		t.Fatalf("%d feature files for 3 scenarios of one capability: lanes writing different scenarios would write the same file: %v", len(got), got)
	}
	for _, id := range []string{"BLOG-SC-001", "BLOG-SC-002", "BLOG-SC-003"} {
		text, ok := got[e2e.FeaturePath("posts", id)]
		if !ok || !strings.Contains(text, "Scenario: "+id+" ") || strings.Count(text, "Scenario:") != 1 {
			t.Errorf("scenario %s has no file of its own: %v", id, got)
		}
	}
}

func TestTheBrowserClockOfEveryScenarioIsTheClockEachTemplateServesInE2E(t *testing.T) {
	t.Parallel()
	for _, projectType := range []string{"web-app", "web-blog"} {
		cat, err := project.Embedded(projectType)
		if err != nil {
			t.Fatal(err)
		}
		tpl, err := cat.TemplateFS()
		if err != nil {
			t.Fatal(err)
		}
		pkg, err := fs.ReadFile(tpl, "package.json")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(pkg), "--var T12_NOW:"+e2e.FrozenTime) {
			t.Errorf("the %s template's e2e:serve does not serve the clock %s the browser is frozen at", projectType, e2e.FrozenTime)
		}
	}
	for _, text := range e2e.Support(bakeryChange()) {
		if !strings.Contains(text, e2e.FrozenTime) {
			t.Errorf("the capture support file does not freeze the browser at %s", e2e.FrozenTime)
		}
	}
}
