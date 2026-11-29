package cli

import (
	"fmt"
	"path"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

// formalNone is what a run and profile-check record when the project has no formal verification skill.
const formalNone = "none"

// verifySkills is what a project commits for verification: the verify skill folder, which it must
// have, and its formal verification skill folder, which is optional ("none" when absent). tracked
// lists the repo-relative files under the verify skill's parent folder.
func verifySkills(prof profile.Profile, projectPaths, tracked []string) (verify, formal string, err error) {
	verify = prof.VerifySkillDir(projectPaths)
	if !profile.HasVerifySkill(verify, tracked) {
		return "", "", fmt.Errorf("the project has no committed verify skill at %s/SKILL.md: run /create-verification-skill in the project "+
			"and commit the result (verify_skill in %s names another folder, relative to the project's root)", verify, profile.Path)
	}
	if formal = profile.FormalSkillDir(verify, tracked); formal == "" {
		formal = formalNone
	}
	return verify, formal, nil
}

// checkRepoVerifySkills is profile-check's half of D13: every started project (every project that
// has tiers; a declared project with none is not started), or the repo itself when the profile
// declares none, commits a verify skill: it is in HEAD, not only on disk. It returns one line per project.
func checkRepoVerifySkills(git gitio.Git, repo string, prof profile.Profile) ([]string, error) {
	type target struct {
		name  string
		paths []string
	}
	var targets []target
	if len(prof.Projects) == 0 {
		targets = append(targets, target{"repo", nil})
	}
	for _, name := range prof.ProjectNames() {
		if pr := prof.Projects[name]; len(pr.Tiers) > 0 {
			targets = append(targets, target{name, pr.Paths})
		}
	}
	var lines []string
	for _, t := range targets {
		tracked, err := git.Files(repo, "HEAD", path.Dir(prof.VerifySkillDir(t.paths)))
		if err != nil {
			return nil, err
		}
		verify, formal, err := verifySkills(prof, t.paths, tracked)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.name, err)
		}
		lines = append(lines, fmt.Sprintf("%s: verify skill %s; formal: %s", t.name, verify, formal))
	}
	return lines, nil
}
