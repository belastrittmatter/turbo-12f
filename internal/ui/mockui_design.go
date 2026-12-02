package ui

import (
	"fmt"

	"github.com/huyle-gradion/turbo-12f/design/tokens"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

const (
	designCircuit = "circuit"
	designPaddock = "paddock"
	designBrand   = "brand"
)

type mockDesign struct {
	ID    string
	Label string
	Brand bool
	pal   tokens.Palette
	dark  bool
}

var mockDesigns = []mockDesign{
	{ID: designCircuit, Label: "Dark", pal: tokens.Dark, dark: true},
	{ID: designPaddock, Label: "Light", pal: tokens.Light},
	{ID: designBrand, Label: "Project colours", Brand: true, pal: tokens.Light},
}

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
	return mockDesigns[0]
}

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

func (d mockDesign) statusVars(background string) string {
	p := d.pal
	if d.Brand && readableOn(background) == "#ffffff" {
		p = tokens.Dark
	}
	return fmt.Sprintf(`--ok:%s;--warn:%s;--bad:%s;--info:%s;--plum:%s;--on-ok:#0c0c0c`, p.Success, p.Warning, p.Danger, p.Info, p.PlumRule)
}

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
