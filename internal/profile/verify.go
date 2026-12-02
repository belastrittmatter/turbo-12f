package profile

import (
	"path"
	"slices"
	"strings"
)

const DefaultVerifySkill = ".claude/skills/verify"

func (p Profile) VerifySkillDir(projectPaths []string) string {
	return path.Join(projectRoot(projectPaths), p.VerifySkill)
}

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

func HasVerifySkill(verifyDir string, tracked []string) bool {
	want := verifyDir + "/SKILL.md"
	return slices.Contains(tracked, want)
}
