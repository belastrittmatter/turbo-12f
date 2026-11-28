// Package instructions is what a worker is told: its role's prompt and skills.
// A project's own files come from `.t12/` at the run's trunk commit, never the
// worktree, so a worker cannot rewrite its own instructions. Anything the
// project does not supply comes from the factory's embedded files.
package instructions

import (
	"fmt"
	"io/fs"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Entry is one instruction file a worker is given.
type Entry struct {
	Source string `json:"source"`
	Path   string `json:"path"`
	Text   string `json:"text"`
	SHA256 string `json:"sha256"`
}

// prompts maps a role kind to the factory prompt file's name.
var prompts = map[string]string{
	"analyzer": "tdd-analyzer",
	"red":      "tdd-red",
	"green":    "tdd-green",
	"refactor": "tdd-refactor",
	"review":   "reviewer-bugs",
	"verifier": "verifier",
	"engineer": "engineer",
}

func entry(source, path string, text []byte) *Entry {
	return &Entry{Source: source, Path: path, Text: string(text), SHA256: store.SHA256(text)}
}

func project(git gitio.Git, repo, commit, path string) (*Entry, error) {
	text, err := git.FileAt(repo, commit, path)
	if err != nil || text == nil {
		return nil, err
	}
	return entry("project", path, text), nil
}

func factoryFile(files fs.FS, path string) *Entry {
	text, err := fs.ReadFile(files, path)
	if err != nil {
		return nil
	}
	return entry("factory", path, text)
}

// Resolve is the role's prompt, then each of its skills, with project files
// read at commit.
func Resolve(git gitio.Git, repo, commit string, roles map[string]profile.Role, role string, factory fs.FS) ([]Entry, error) {
	spec, ok := roles[role]
	if !ok {
		return nil, fmt.Errorf("role %q is not in this run", role)
	}
	var prompt *Entry
	var path string
	var err error
	if spec.Prompt != "" {
		path = ".t12/prompts/" + spec.Prompt
		prompt, err = project(git, repo, commit, path)
	} else {
		// A built-in role may have a prompt of its own (the two reviewers); otherwise its kind's prompt.
		if prompt = factoryFile(factory, "prompts/"+role+".md"); prompt != nil {
			path = "prompts/" + role + ".md"
		} else {
			path = "prompts/" + prompts[spec.Kind] + ".md"
			prompt = factoryFile(factory, path)
		}
	}
	if err != nil {
		return nil, err
	}
	if prompt == nil {
		return nil, fmt.Errorf("the %s role's prompt %s is missing", role, path)
	}
	used := []Entry{*prompt}
	for _, name := range spec.Skills {
		skill, err := project(git, repo, commit, ".t12/skills/"+name+"/SKILL.md")
		if err != nil {
			return nil, err
		}
		if skill == nil {
			skill = factoryFile(factory, "skills/"+name+"/SKILL.md")
		}
		if skill == nil {
			return nil, fmt.Errorf("the %s role's skill %q is in neither .t12/skills/ on the trunk commit nor the factory's skills/", role, name)
		}
		used = append(used, *skill)
	}
	return used, nil
}
