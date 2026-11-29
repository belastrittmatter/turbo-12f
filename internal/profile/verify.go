package profile

import (
	"path"
	"slices"
	"strings"
)

// DefaultVerifySkill is where a project commits its verify skill, relative to the project's root.
const DefaultVerifySkill = ".claude/skills/verify"

// VerifySkillDir is the repo-relative folder where the verify skill of a project with these paths
// must be committed: verify_skill under the project's root, the folder all its path globs start in
// (`factory/**` is `factory`; `app.py` and `tests/**` together are the repo root). A project that
// owns the whole repo, and a profile with no projects (nil paths), keep it under the repo root.
func (p Profile) VerifySkillDir(projectPaths []string) string {
	return path.Join(projectRoot(projectPaths), p.VerifySkill)
}

// projectRoot is the longest folder every glob starts in: its literal directory (`factory/**` is
// `factory`). A glob with no wildcard names one file, so its folder is the file's.
func projectRoot(globs []string) string {
	var common []string
	for i, glob := range globs {
		root := globRoot(glob)
		if !strings.ContainsAny(glob, "*?[") && len(root) > 0 {
			root = root[:len(root)-1]
		}
		if i == 0 {
			common = root
			continue
		}
		n := 0
		for n < len(common) && n < len(root) && common[n] == root[n] {
			n++
		}
		common = common[:n]
	}
	return strings.Join(common, "/")
}

// FormalSkillDir is the project's formal verification skill folder, "" when it has none. It is a
// sibling of the verify skill folder that holds a SKILL.md and a `model/` folder (the model checker's
// setup). tracked lists repo-relative file paths, at least those under the verify skill's parent.
func FormalSkillDir(verifyDir string, tracked []string) string {
	parent := path.Dir(verifyDir)
	prefix := ""
	if parent != "." {
		prefix = parent + "/"
	}
	skills, models := map[string]bool{}, map[string]bool{}
	for _, file := range tracked {
		rest, ok := strings.CutPrefix(file, prefix)
		if !ok {
			continue
		}
		name, tail, nested := strings.Cut(rest, "/")
		if !nested || prefix+name == verifyDir {
			continue
		}
		if tail == "SKILL.md" {
			skills[name] = true
		}
		if strings.HasPrefix(tail, "model/") {
			models[name] = true
		}
	}
	var found []string
	for name := range skills {
		if models[name] {
			found = append(found, prefix+name)
		}
	}
	slices.Sort(found)
	if len(found) == 0 {
		return ""
	}
	return found[0]
}

// HasVerifySkill says tracked holds the verify skill's SKILL.md.
func HasVerifySkill(verifyDir string, tracked []string) bool {
	want := verifyDir + "/SKILL.md"
	return slices.Contains(tracked, want)
}
