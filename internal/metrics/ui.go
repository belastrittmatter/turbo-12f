package metrics

import (
	"bytes"
	"image"
	"image/png"
	"path"
	"regexp"
	"strings"
	"time"
)

const (
	UIAxeViolations     = "ui.axe_violations"
	UIAxeSerious        = "ui.axe_serious"
	UIVisualDiffRatio   = "ui.visual_diff_ratio"
	UIUnpredictedShots  = "ui.unpredicted_shots"
	UIDesignViolations  = "ui.design_violations"
	UIUnstyledScreens   = "ui.unstyled_screens"
	UIOverflowingScreen = "ui.overflowing_screens"
)

type UIStats struct {
	Conversation string
	Lane         string
	At           time.Time

	Compared    int
	Unpredicted int
	DiffRatio   float64
	DiffValid   bool

	Unstyled, Overflowing int

	Axe    map[string]int
	AxeRan bool

	Design        map[string]int
	DesignScanned bool
}

func (u UIStats) Samples() []Sample {
	at := u.At
	if at.IsZero() {
		at = time.Now()
	}
	key := func(metric string) string { return "u:" + u.Conversation + ":" + u.Lane + ":" + metric }
	mk := func(metric, unit string, v float64, dims map[string]any) Sample {
		return Sample{Key: key(metric), Scope: ScopeUI, Metric: metric, Value: v, Unit: unit, Conversation: u.Conversation,
			At: at, Source: "ui-check", Dims: dimsWithLane(dims, u.Lane)}
	}
	out := []Sample{
		mk(UIUnpredictedShots, "count", float64(u.Unpredicted), map[string]any{"compared": u.Compared}),
		mk(UIUnstyledScreens, "count", float64(u.Unstyled), nil),
		mk(UIOverflowingScreen, "count", float64(u.Overflowing), nil),
	}
	if u.DiffValid {
		out = append(out, mk(UIVisualDiffRatio, "ratio", u.DiffRatio, map[string]any{"compared": u.Compared, "unpredicted": u.Unpredicted}))
	}
	if u.AxeRan {
		total, serious := 0, u.Axe["critical"]+u.Axe["serious"]
		dims := map[string]any{}
		for impact, n := range u.Axe {
			total += n
			dims[impact] = n
		}
		out = append(out, mk(UIAxeViolations, "count", float64(total), dims), mk(UIAxeSerious, "count", float64(serious), nil))
	}
	if u.DesignScanned {
		total := 0
		dims := map[string]any{}
		for kind, n := range u.Design {
			total += n
			dims[kind] = n
		}
		out = append(out, mk(UIDesignViolations, "count", float64(total), dims))
	}
	return out
}

func dimsWithLane(dims map[string]any, lane string) map[string]any {
	out := map[string]any{"lane": lane}
	for k, v := range dims {
		out[k] = v
	}
	return out
}

func RecordUI(u UIStats) { Default().Samples(u.Samples()...) }

func PixelDiffRatio(before, after []byte) (float64, error) {
	a, err := png.Decode(bytes.NewReader(before))
	if err != nil {
		return 0, err
	}
	b, err := png.Decode(bytes.NewReader(after))
	if err != nil {
		return 0, err
	}
	return imageDiff(a, b), nil
}

func imageDiff(a, b image.Image) float64 {
	ab, bb := a.Bounds(), b.Bounds()
	w, h := max(ab.Dx(), bb.Dx()), max(ab.Dy(), bb.Dy())
	if w == 0 || h == 0 {
		return 0
	}
	diff := 0
	for y := range h {
		for x := range w {
			if x >= ab.Dx() || y >= ab.Dy() || x >= bb.Dx() || y >= bb.Dy() {
				diff++
				continue
			}
			ar, ag, abl, aa := a.At(ab.Min.X+x, ab.Min.Y+y).RGBA()
			br, bg, bbl, ba := b.At(bb.Min.X+x, bb.Min.Y+y).RGBA()
			if ar != br || ag != bg || abl != bbl || aa != ba {
				diff++
			}
		}
	}
	return float64(diff) / float64(w*h)
}

type AddedLine struct {
	Path string
	Text string
}

const (
	DesignInlineStyle = "inline-style"
	DesignHardColor   = "hard-coded-color"
	DesignArbitrary   = "arbitrary-value"
)

var (
	inlineStyle    = regexp.MustCompile(`\bstyle=\{\{|\bstyle="[^"]+"|\bstyle='[^']+'`)
	hexColor       = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	funcColor      = regexp.MustCompile(`\b(?:rgba?|hsla?|oklch|oklab)\(`)
	arbitraryClass = regexp.MustCompile(`\b[a-z-]+-\[[^\]]*(?:#[0-9a-fA-F]{3,8}|\d+(?:\.\d+)?(?:px|rem|em|vh|vw|%))[^\]]*\]`)
	tokenDef       = regexp.MustCompile(`^\s*--[A-Za-z0-9-]+\s*:`)
)

var uiSource = map[string]bool{".tsx": true, ".jsx": true, ".vue": true, ".svelte": true, ".html": true, ".css": true, ".scss": true}

func IsUISource(p string) bool { return uiSource[strings.ToLower(path.Ext(p))] }

func ScanDesign(added []AddedLine) (counts map[string]int, scanned bool) {
	counts = map[string]int{}
	for _, l := range added {
		if !IsUISource(l.Path) {
			continue
		}
		scanned = true
		if isTokenFile(l.Path) || tokenDef.MatchString(l.Text) {
			continue
		}
		if inlineStyle.MatchString(l.Text) {
			counts[DesignInlineStyle]++
		}
		colors := len(hexColor.FindAllString(l.Text, -1)) + len(funcColor.FindAllString(l.Text, -1))
		arbitrary := arbitraryClass.FindAllString(l.Text, -1)
		for _, a := range arbitrary {
			colors -= len(hexColor.FindAllString(a, -1))
		}
		if colors > 0 {
			counts[DesignHardColor] += colors
		}
		if len(arbitrary) > 0 {
			counts[DesignArbitrary] += len(arbitrary)
		}
	}
	return counts, scanned
}

func isTokenFile(p string) bool {
	base := strings.ToLower(path.Base(p))
	for _, n := range []string{"token", "theme", "variables", "palette"} {
		if strings.Contains(base, n) {
			return true
		}
	}
	return false
}
