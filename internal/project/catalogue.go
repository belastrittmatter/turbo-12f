package project

import (
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/catalogue"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

var MustHaveIDs = []string{"goal", "users", "pages", "core-journey", "look", "out-of-scope"}

var SuggestedMustHaveIDs = []string{"pages", "look"}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

type MustHave struct {
	ID          string `json:"id"`
	Question    string `json:"question"`
	WhyAsk      string `json:"why_ask"`
	Recommended string `json:"recommended,omitempty"`
}

type Default struct {
	ID           string   `json:"id"`
	Topic        string   `json:"topic"`
	Question     string   `json:"question"`
	Default      string   `json:"default"`
	Alternatives []string `json:"alternatives"`
	Reason       string   `json:"reason"`
	Evidence     string   `json:"evidence"`
}

type ProjectSeed struct {
	Stack     string   `json:"stack"`
	CageImage string   `json:"cage_image"`
	ServeURL  string   `json:"serve_url,omitempty"`
	Delivery  Delivery `json:"delivery"`
	Commands  Commands `json:"commands"`
	Globs     Globs    `json:"globs"`
}

type Catalogue struct {
	Type       string      `json:"type"`
	Version    int         `json:"version"`
	Title      string      `json:"title"`
	Template   string      `json:"template"`
	ChooseWhen string      `json:"choose_when,omitempty"`
	Project    ProjectSeed `json:"project"`
	MustHaves  []MustHave  `json:"must_haves"`
	Defaults   []Default   `json:"defaults"`

	fsys fs.FS
}

func LoadCatalogue(fsys fs.FS, projectType string) (Catalogue, error) {
	if !idRe.MatchString(projectType) {
		return Catalogue{}, fmt.Errorf("bad project type %q", projectType)
	}
	data, err := fs.ReadFile(fsys, projectType+".json")
	if err != nil {
		return Catalogue{}, fmt.Errorf("no catalogue for project type %q: %v", projectType, err)
	}
	var c Catalogue
	if err := store.Decode(data, &c); err != nil {
		return Catalogue{}, fmt.Errorf("catalogue %s: %v", projectType, err)
	}
	c.fsys = fsys
	if problems := c.problems(projectType); len(problems) > 0 {
		return Catalogue{}, fmt.Errorf("catalogue %s is invalid:\n  %s", projectType, strings.Join(problems, "\n  "))
	}
	return c, nil
}

func Embedded(projectType string) (Catalogue, error) {
	return LoadCatalogue(catalogue.Files, projectType)
}

func (c Catalogue) problems(projectType string) []string {
	var out []string
	if c.Type != projectType {
		out = append(out, fmt.Sprintf("type is %q, the file is for %q", c.Type, projectType))
	}
	if c.Version < 1 {
		out = append(out, "version must be 1 or more")
	}
	var have []string
	for _, m := range c.MustHaves {
		have = append(have, m.ID)
		if m.Question == "" || m.WhyAsk == "" {
			out = append(out, fmt.Sprintf("must-have %q needs a question and a why_ask", m.ID))
		}
		if slices.Contains(SuggestedMustHaveIDs, m.ID) && m.Recommended == "" {
			out = append(out, fmt.Sprintf("must-have %q needs a recommended answer: a person who hands it back gets that", m.ID))
		}
	}
	if !slices.Equal(have, MustHaveIDs) {
		out = append(out, fmt.Sprintf("must_haves must be exactly %s in that order, got %s", strings.Join(MustHaveIDs, ", "), strings.Join(have, ", ")))
	}
	seen := map[string]bool{}
	for _, d := range c.Defaults {
		switch {
		case !idRe.MatchString(d.ID):
			out = append(out, fmt.Sprintf("default id %q is not a lowercase slug", d.ID))
		case seen[d.ID]:
			out = append(out, fmt.Sprintf("default id %q is used twice", d.ID))
		}
		seen[d.ID] = true
		if d.Question == "" || d.Default == "" || d.Reason == "" || d.Topic == "" {
			out = append(out, fmt.Sprintf("default %q needs topic, question, default and reason", d.ID))
		}
		if !slices.ContainsFunc(d.Alternatives, func(a string) bool { return a != d.Default }) {
			out = append(out, fmt.Sprintf("default %q needs at least one alternative besides its default", d.ID))
		}
	}
	if c.Template != "" {
		if sub, err := fs.Sub(c.fsys, c.Template); err != nil {
			out = append(out, fmt.Sprintf("template %q: %v", c.Template, err))
		} else if _, err := fs.Stat(sub, "package.json"); err != nil {
			out = append(out, fmt.Sprintf("template %q has no package.json", c.Template))
		}
	}
	return out
}

func (c Catalogue) Buildable() error {
	if c.Template == "" || len(c.Project.Commands.Build) == 0 {
		return fmt.Errorf("the factory can plan a %s with you but cannot build one yet: the %s catalogue has no starter template, commands or cage image", strings.ToLower(c.Title), c.Type)
	}
	return nil
}

func (c Catalogue) DefaultFor(id string) (Default, bool) {
	for _, d := range c.Defaults {
		if d.ID == id {
			return d, true
		}
	}
	return Default{}, false
}

func (c Catalogue) TemplateFS() (fs.FS, error) {
	if c.fsys == nil {
		return nil, fmt.Errorf("catalogue %s was not loaded with LoadCatalogue", c.Type)
	}
	return fs.Sub(c.fsys, c.Template)
}

func (c Catalogue) NewProject(name string) Project {
	p := defaultProject()
	p.Name, p.Type, p.Stack, p.CageImage, p.ServeURL = name, c.Type, c.Project.Stack, c.Project.CageImage, c.Project.ServeURL
	if c.Project.Delivery.Target != "" {
		p.Delivery = c.Project.Delivery
	}
	p.Commands, p.Globs = c.Project.Commands, c.Project.Globs
	return p
}
