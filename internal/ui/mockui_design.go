package ui

import (
	"fmt"

	"github.com/huyle-gradion/turbo-12f/design/tokens"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// A design is the skin the person puts on the mock in the viewer: the turbo-12f design system dark or light, or the
// palette the factory drew for the project. The factory decides what each screen contains and how it is composed;
// the design decides how it looks. Every design draws the same minimal frame.

const (
	designCircuit = "circuit" // turbo-12f, dark
	designPaddock = "paddock" // turbo-12f, light
	designBrand   = "brand"   // the project's own colours and type
)

type mockDesign struct {
	ID    string
	Label string
	Brand bool // the factory's own palette and font, not the turbo-12f tokens
	pal   tokens.Palette
	dark  bool
}

var mockDesigns = []mockDesign{
	{ID: designCircuit, Label: "Dark", pal: tokens.Dark, dark: true},
	{ID: designPaddock, Label: "Light", pal: tokens.Light},
	{ID: designBrand, Label: "Project colours", Brand: true, pal: tokens.Light},
}

// designFor is the design the page is drawn in: the one asked for, or the one that suits the template.
func designFor(spec rolecontext.MockUISpec, id string) mockDesign {
	for _, d := range mockDesigns {
		if d.ID == id {
			return d
		}
	}
	switch spec.Template {
	case rolecontext.TemplateDashboard, rolecontext.TemplateMobileApp:
		return mockDesigns[0]
	case rolecontext.TemplateCountdown, rolecontext.TemplateLanding, rolecontext.TemplateGame, rolecontext.TemplatePortfolio,
		rolecontext.TemplateBlog, rolecontext.TemplateEcommerce:
		return mockDesigns[2]
	}
	return mockDesigns[0] // an unknown template draws as an app
}

// theme is the seven colours the page is drawn with.
func (d mockDesign) theme(factory rolecontext.MockTheme) rolecontext.MockTheme {
	if d.Brand {
		return safeTheme(factory)
	}
	secondary := "#a78bfa"
	if !d.dark {
		secondary = "#6d28d9"
	}
	p := d.pal
	return rolecontext.MockTheme{
		Background: p.Background, Surface: p.Card, Text: p.Foreground, Muted: p.MutedForeground,
		Primary: p.Primary, Secondary: secondary, Accent: p.Warning,
	}
}

// statusVars are the four status colours and the plum rule every design shares, so a done,
// failed or urgent row reads the same in every skin.
func (d mockDesign) statusVars(background string) string {
	p := d.pal
	if d.Brand && readableOn(background) == "#ffffff" {
		p = tokens.Dark
	}
	return fmt.Sprintf(`--ok:%s;--warn:%s;--bad:%s;--info:%s;--plum:%s;--on-ok:#0c0c0c`, p.Success, p.Warning, p.Danger, p.Info, p.PlumRule)
}

// font is the type stack: Geist where the viewer has it, the system's otherwise (a mock loads nothing).
func (d mockDesign) font(factory string) string {
	if d.Brand {
		if f, ok := fontStacks[factory]; ok {
			return f
		}
		return fontStacks["sans"]
	}
	return `"Geist","Geist Variable",` + fontStacks["sans"]
}

const monoStack = `"Geist Mono","Geist Mono Variable",ui-monospace,"SF Mono",Menlo,Consolas,monospace`
