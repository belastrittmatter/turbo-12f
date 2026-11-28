package skillmap

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const MapFile = "skills/map.json"

type Map struct {
	Version     int                 `json:"version"`
	BudgetWords int                 `json:"budget_words"`
	Skills      map[string]Skill    `json:"skills"`
	Roles       map[string][]string `json:"roles"`
}

type Skill struct {
	Source string   `json:"source"`
	SHA256 string   `json:"sha256"`
	When   []string `json:"when,omitempty"`
}

func Load() (Map, error) {
	data, err := fs.ReadFile(factory.Files, MapFile)
	if err != nil {
		return Map{}, err
	}
	var m Map
	if err := json.Unmarshal(data, &m); err != nil {
		return Map{}, fmt.Errorf("%s: %w", MapFile, err)
	}
	return m, nil
}

func path(name string) string { return "skills/" + name + "/SKILL.md" }

var sourceLine = regexp.MustCompile(`(?m)^> \*\*Factory note[^\n]*SOURCE: `)

func (m Map) Check() []string {
	var problems []string
	words := 0
	names := make([]string, 0, len(m.Skills))
	for name := range m.Skills {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		data, err := fs.ReadFile(factory.Files, path(name))
		switch {
		case err != nil:
			problems = append(problems, fmt.Sprintf("skill %s: %v", name, err))
			continue
		case store.SHA256(data) != m.Skills[name].SHA256:
			problems = append(problems, fmt.Sprintf("skill %s: its hash %.12s is not the pinned %.12s", name, store.SHA256(data), m.Skills[name].SHA256))
		case !sourceLine.Match(data):
			problems = append(problems, fmt.Sprintf("skill %s: no SOURCE line in its factory note", name))
		}
		words += len(strings.Fields(string(data)))
	}
	roles := make([]string, 0, len(m.Roles))
	for r := range m.Roles {
		roles = append(roles, r)
	}
	slices.Sort(roles)
	for _, role := range roles {
		for _, name := range m.Roles[role] {
			if _, ok := m.Skills[name]; !ok {
				problems = append(problems, fmt.Sprintf("role %s: skill %s is not in the map", role, name))
			}
		}
	}
	if m.BudgetWords > 0 && words > m.BudgetWords {
		problems = append(problems, fmt.Sprintf("the skills are %d words, over the budget of %d", words, m.BudgetWords))
	}
	return problems
}

func For(role string) (string, []record.ContextItem, error) {
	m, err := Load()
	if err != nil {
		return "", nil, err
	}
	return m.loadFor(role, m.Roles[role])
}

func ForContext(role string, tags []string) (string, []record.ContextItem, error) {
	m, err := Load()
	if err != nil {
		return "", nil, err
	}
	return m.loadFor(role, filterByTags(m.Skills, m.Roles[role], tags))
}

func filterByTags(skills map[string]Skill, names, tags []string) []string {
	if len(names) == 0 {
		return nil
	}
	active := make(map[string]bool, len(tags))
	for _, t := range tags {
		if t != "" {
			active[t] = true
		}
	}
	var out []string
	for _, name := range names {
		when := skills[name].When
		if len(when) == 0 || slices.ContainsFunc(when, func(w string) bool { return active[w] }) {
			out = append(out, name)
		}
	}
	return out
}

func (m Map) loadFor(role string, names []string) (string, []record.ContextItem, error) {
	if len(names) == 0 {
		return "", nil, nil
	}
	var b strings.Builder
	var items []record.ContextItem
	b.WriteString("\n--- skills ---\n")
	for _, name := range names {
		data, err := fs.ReadFile(factory.Files, path(name))
		if err != nil {
			return "", nil, fmt.Errorf("the %s role's skill %s: %w", role, name, err)
		}
		if got := store.SHA256(data); got != m.Skills[name].SHA256 {
			return "", nil, fmt.Errorf("the %s role's skill %s changed: hash %.12s, pinned %.12s", role, name, got, m.Skills[name].SHA256)
		}
		fmt.Fprintf(&b, "\n### Skill: %s\n\n%s\n", name, strings.TrimSpace(string(data)))
		items = append(items, record.ContextOf("skill "+name, data))
	}
	return b.String(), items, nil
}
