package contextcreator

import (
	"fmt"
	"strings"
)

var (
	MapSections = []string{"Actors", "Journeys", "Data", "Rules", "Screens", "Failures", "Limits"}
	Tags        = []string{TagSaid, TagAccepted, TagAssumed, TagOpen}
	Stages      = []string{StageExplore, StageShape, StageSpecify, StageConfirm}
	Tiers       = []string{TierMustSettle, TierDefaultOffered, TierNeverRaise}
	GapStatuses = []string{GapOpen, GapSettled}
	Channels    = []string{ChannelTerminal, ChannelGitHub}
)

const (
	TagSaid     = "said"
	TagAccepted = "accepted"
	TagAssumed  = "assumed"
	TagOpen     = "open"
)

const (
	StageExplore = "explore"
	StageShape   = "shape"
	StageSpecify = "specify"
	StageConfirm = "confirm"
)

const (
	TierMustSettle     = "must-settle"
	TierDefaultOffered = "default-offered"
	TierNeverRaise     = "never-raise"
	GapOpen            = "open"
	GapSettled         = "settled"
)

const (
	ChannelTerminal = "terminal"
	ChannelGitHub   = "github"
)

type Bullet struct {
	ID      string `json:"id"`
	Section string `json:"section"`
	Text    string `json:"text"`
	Tag     string `json:"tag"`
	Quote   string `json:"quote,omitempty"`
	Turn    int    `json:"turn"`
}

type Gap struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	Tier       string `json:"tier"`
	Status     string `json:"status"`
	Default    string `json:"default,omitempty"`
	Resolution string `json:"resolution,omitempty"`
}

type GateError struct {
	Gate    string `json:"gate"`
	Rule    string `json:"rule"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

func (e GateError) String() string {
	label := "gate " + e.Gate
	if e.Gate == "call" {
		label = "call"
	}
	if e.Path == "" {
		return fmt.Sprintf("%s (%s): %s", label, e.Rule, e.Message)
	}
	return fmt.Sprintf("%s (%s, %s): %s", label, e.Rule, e.Path, e.Message)
}

type Problem struct {
	ID    int    `json:"id"`
	Gate  string `json:"gate"`
	Text  string `json:"text"`
	At    string `json:"at"`
	Shown bool   `json:"shown"`
}

const (
	PausedPerson      = "person-reply"
	PausedRateLimit   = "rate-limit"
	PausedGate4       = "gate4"
	PausedProblem     = "problem"
	PausedReady       = "ready"
	PausedInterrupted = "interrupted"
)

const (
	NextTurn  = "turn"
	NextSpec  = "spec"
	NextGate4 = "gate4"
)

func normalize(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func MapText(bullets []Bullet) string {
	var b strings.Builder
	for _, section := range MapSections {
		fmt.Fprintf(&b, "## %s\n", section)
		n := 0
		for _, bl := range bullets {
			if bl.Section != section {
				continue
			}
			n++
			fmt.Fprintf(&b, "- [%s] [%s] %s", bl.ID, bl.Tag, bl.Text)
			if bl.Tag == TagSaid {
				fmt.Fprintf(&b, " (turn %d: %q)", bl.Turn, bl.Quote)
			}
			b.WriteString("\n")
		}
		if n == 0 {
			b.WriteString("(nothing yet)\n")
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func MapMarkdown(bullets []Bullet) string {
	var b strings.Builder
	for i, section := range MapSections {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "## %s\n", section)
		n := 0
		for _, bl := range bullets {
			if bl.Section == section {
				n++
				fmt.Fprintf(&b, "- [%s] %s\n", bl.Tag, bl.Text)
			}
		}
		if n == 0 {
			b.WriteString("Nothing recorded.\n")
		}
	}
	return b.String()
}

func GapsText(gaps []Gap) string {
	var b strings.Builder
	for _, g := range gaps {
		if g.Status != GapOpen {
			continue
		}
		fmt.Fprintf(&b, "- [%s] %s: %s", g.ID, g.Tier, g.Text)
		if g.Default != "" {
			fmt.Fprintf(&b, " (default: %s)", g.Default)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func DecisionsText(gaps []Gap) string {
	var b strings.Builder
	for _, g := range gaps {
		fmt.Fprintf(&b, "- [%s] %s (%s, %s)", g.ID, g.Text, g.Tier, g.Status)
		if g.Default != "" {
			fmt.Fprintf(&b, "; default: %s", g.Default)
		}
		if g.Resolution != "" {
			fmt.Fprintf(&b, "; settled: %s", g.Resolution)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func openMustSettle(gaps []Gap) []Gap {
	var out []Gap
	for _, g := range gaps {
		if g.Status == GapOpen && g.Tier == TierMustSettle {
			out = append(out, g)
		}
	}
	return out
}
