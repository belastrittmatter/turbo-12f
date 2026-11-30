package ui

import (
	"fmt"

	"github.com/huyle-gradion/turbo-12f/design/tokens"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// A design is the skin the person puts on the mock in the viewer: the turbo-12f design system in its dark and light
// polarities, a dense "pit wall" variant, or the palette the factory drew for the project. The factory decides
// what each screen contains and how it is composed; the design decides how it looks.

const (
	designCircuit = "circuit"
	designPaddock = "paddock"
	designPitWall = "pitwall"
	designBrand   = "brand"
)

// Shells are the page frames a design draws around a screen.
const (
	shellSide  = "side"  // a sidebar of screens, the content to its right
	shellTop   = "top"   // a top bar with tabs, the content centred
	shellTrack = "track" // a dense track of numbered sectors above the content
)

type mockDesign struct {
	ID    string
	Label string
	Shell string
	Brand bool // the factory's own palette and font, not the turbo-12f tokens
	pal   tokens.Palette
	dark  bool
}

var mockDesigns = []mockDesign{
	{ID: designCircuit, Label: "Circuit", Shell: shellSide, pal: tokens.Dark, dark: true},
	{ID: designPaddock, Label: "Paddock", Shell: shellTop, pal: tokens.Light},
	{ID: designPitWall, Label: "Pit wall", Shell: shellTrack, pal: tokens.Dark, dark: true},
	{ID: designBrand, Label: "Brand colours", Shell: shellSide, Brand: true, pal: tokens.Light},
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
		return mockDesigns[3]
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

// statusVars are the four status colours, the plum rule and the field colours every design shares, so a done,
// failed or urgent row reads the same in every skin.
func (d mockDesign) statusVars(background string) string {
	p := d.pal
	if d.Brand && readableOn(background) == "#ffffff" {
		p = tokens.Dark
	}
	return fmt.Sprintf(`--ok:%s;--warn:%s;--bad:%s;--info:%s;--plum:%s;--field:%s;--on-ok:#0c0c0c`, p.Success, p.Warning, p.Danger, p.Info, p.PlumRule, p.Muted)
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
