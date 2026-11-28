package unit

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/instructions"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

func TestTheEmbeddedFactoryFilesCarryEveryPromptAndSkill(t *testing.T) {
	t.Parallel()
	for _, path := range []string{
		"prompts/tdd-red.md", "prompts/tdd-analyzer.md", "prompts/tdd-green.md", "prompts/tdd-refactor.md",
		"prompts/reviewer-bugs.md", "prompts/reviewer-quality.md", "skills/orchestrator/SKILL.md", "skills/reviewer/SKILL.md",
	} {
		text, err := fs.ReadFile(factory.Files, path)
		if err != nil || len(text) == 0 {
			t.Errorf("%s: %v (%d bytes)", path, err, len(text))
		}
	}
}

func TestEachBuiltInRolesPromptResolvesFromTheEmbeddedFiles(t *testing.T) {
	t.Parallel()
	roles := map[string]profile.Role{}
	for name, kind := range profile.BuiltinRoles {
		roles[name] = profile.Role{Kind: kind, Skills: []string{}}
	}
	want := map[string]string{"analyzer": "prompts/tdd-analyzer.md", "red": "prompts/tdd-red.md",
		"green": "prompts/tdd-green.md", "refactor": "prompts/tdd-refactor.md", "reviewer-bugs": "prompts/reviewer-bugs.md", "reviewer-quality": "prompts/reviewer-quality.md"}
	for role, path := range want {
		got, err := instructions.Resolve(newFakeGit("/repo", "main"), "/repo", instrTrunk, roles, role, factory.Files)
		if err != nil {
			t.Fatalf("%s: %v", role, err)
		}
		if len(got) != 1 || got[0].Source != "factory" || got[0].Path != path || got[0].Text == "" {
			t.Errorf("%s: got %+v", role, got)
		}
	}
}

func TestTheEmbeddedPromptsNameTheTierFields(t *testing.T) {
	t.Parallel()
	for path, words := range map[string][]string{
		"prompts/tdd-analyzer.md": {"`tiers`", "`tdd_suite_s`", "`suite-budget`", `"tier": "unit"`},
		"prompts/tdd-red.md":      {"`tiers`", "`red-slow`", "`red-timeout`", "`red-build`", "`red-not-red`", "`red-report`", "`red-test-file`"},
		"prompts/tdd-green.md":    {"`green-slow`"},
		"prompts/tdd-refactor.md": {"`refactor-slow`"},
	} {
		text, err := fs.ReadFile(factory.Files, path)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range words {
			if !strings.Contains(string(text), w) {
				t.Errorf("%s does not mention %s", path, w)
			}
		}
		if strings.Contains(string(text), "`test_command`") {
			t.Errorf("%s still names test_command", path)
		}
	}
}

func TestReviewPromptsDoNotAskForAWorkersSummary(t *testing.T) {
	t.Parallel()
	builder := regexp.MustCompile(`(?i)(builder|green)'?s?\W+(summary|claims)`)
	readSummary := regexp.MustCompile(`(?i)read the [\w' ]{0,20}summary`)
	for _, path := range []string{"prompts/reviewer-bugs.md", "prompts/reviewer-quality.md", "skills/reviewer/SKILL.md"} {
		raw, err := fs.ReadFile(factory.Files, path)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Join(strings.Fields(string(raw)), " ")
		if builder.MatchString(text) || readSummary.MatchString(text) {
			t.Errorf("%s asks for a worker's summary", path)
		}
	}
}
