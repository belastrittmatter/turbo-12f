// Package verifyskill is the smallest verify skill a fixture repo can commit: prepare refuses a
// product whose repo has none, and fixtures that prepare a run must not trip on that.
package verifyskill

// Path is the verify skill's SKILL.md, relative to a product's root.
const Path = ".claude/skills/verify/SKILL.md"

// Text is a skill that registers (frontmatter) and says how to verify the fixture.
const Text = "---\nname: verify\ndescription: Drive the fixture app the way a user does.\n---\n\n" +
	"# Verify\n\nLaunch: nothing to start. Drive: read the output of the fixture's command. Evidence: keep it.\n"
