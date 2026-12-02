package rolecontext

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"

	"github.com/huyle-gradion/turbo-12f/catalogue"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

type stockMustHave struct {
	ID          string `json:"id"`
	Question    string `json:"question"`
	WhyAsk      string `json:"why_ask"`
	Recommended string `json:"recommended"`
}

type catalogueDefault struct {
	ID           string   `json:"id"`
	Question     string   `json:"question"`
	Default      string   `json:"default"`
	Alternatives []string `json:"alternatives"`
	Reason       string   `json:"reason"`
}

type loadedCatalogue struct {
	Type       string             `json:"type"`
	Version    int                `json:"version"`
	ChooseWhen string             `json:"choose_when"`
	MustHaves  []stockMustHave    `json:"must_haves"`
	Defaults   []catalogueDefault `json:"defaults"`
	SHA256     string             `json:"-"`
}

func loadCatalogue(opts Options) (loadedCatalogue, error) {
	typ := opts.ProjectType
	if typ == "" {
		typ = DefaultProjectType
	}
	var fsys fs.FS = catalogue.Files
	if opts.Catalogue != nil {
		fsys = opts.Catalogue
	}
	data, err := fs.ReadFile(fsys, typ+".json")
	if err != nil {
		return loadedCatalogue{}, fmt.Errorf("no catalogue for project type %q: %v", typ, err)
	}
	var c loadedCatalogue
	if err := json.Unmarshal(data, &c); err != nil {
		return loadedCatalogue{}, fmt.Errorf("catalogue %s: %v", typ, err)
	}
	if c.Version < 1 {
		return loadedCatalogue{}, fmt.Errorf("catalogue %s has no version", typ)
	}
	sum := sha256.Sum256(data)
	c.SHA256 = hex.EncodeToString(sum[:])
	return c, nil
}

// kindsPrompt lists every project kind with the rule that says when to choose it, in the order the rules are tried.
func kindsPrompt(opts Options) string {
	var b strings.Builder
	for _, kind := range project.ProjectTypes {
		c, err := loadCatalogue(Options{ProjectType: kind, Catalogue: opts.Catalogue})
		if err != nil || c.ChooseWhen == "" {
			fmt.Fprintf(&b, "- %s\n", kind)
			continue
		}
		fmt.Fprintf(&b, "- %s: %s\n", kind, c.ChooseWhen)
	}
	return b.String()
}

func (c loadedCatalogue) defaultFor(id string) (catalogueDefault, bool) {
	for _, d := range c.Defaults {
		if d.ID == id {
			return d, true
		}
	}
	return catalogueDefault{}, false
}

func catalogueMustHaveID(key string) string { return strings.ReplaceAll(key, "_", "-") }

func (c loadedCatalogue) stockQuestion(key string) Question {
	id := catalogueMustHaveID(key)
	for _, m := range c.MustHaves {
		if m.ID == id {
			return Question{MustHave: key, Text: m.Question, Why: m.WhyAsk, Recommended: m.Recommended}
		}
	}
	return Question{MustHave: key, Text: "Please tell us: " + strings.ToLower(spec.MustHaveLabels[key]) + ".", Why: "Only you know this, so we cannot decide it for you."}
}

func (c loadedCatalogue) suggested(key string) bool { return c.stockQuestion(key).Recommended != "" }

func (c loadedCatalogue) prompt() string {
	var b strings.Builder
	for _, d := range c.Defaults {
		fmt.Fprintf(&b, "- %s | %s | default: %s | other options: %s | reason: %s\n", d.ID, d.Question, d.Default, strings.Join(d.options()[1:], "; "), d.Reason)
	}
	return b.String()
}

func decisionID(defaultID string) string { return "dy-" + defaultID }

func (d catalogueDefault) options() []string {
	out := []string{d.Default}
	for _, a := range d.Alternatives {
		if a != d.Default {
			out = append(out, a)
		}
	}
	return out
}
