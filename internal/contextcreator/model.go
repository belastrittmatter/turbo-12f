package contextcreator

import (
	"fmt"
	"strings"
)

// The vocabulary the conversation agent's call and the state share. The same lists are the enums of the tool
// schemas (tools.go), so the model, the validation and the state cannot drift apart.
var (
	// MapSections are the sections of the product map, in the order map.md has them.
	MapSections = []string{"Actors", "Journeys", "Data", "Rules", "Screens", "Failures", "Limits"}
	// Tags are the sources of a map bullet.
	Tags = []string{TagSaid, TagAccepted, TagAssumed, TagOpen}
	// Stages are where the conversation stands, as the agent sees it. No order is forced: the person can go back.
	Stages = []string{StageExplore, StageShape, StageSpecify, StageConfirm}
	// Tiers sort a gap: must settle with the person, settle with a default offered, never raise.
	Tiers = []string{TierMustSettle, TierDefaultOffered, TierNeverRaise}
	// GapStatuses are the two states of a gap.
	GapStatuses = []string{GapOpen, GapSettled}
	// Channels are where a person's words come from: the terminal, a GitHub issue, the benchmark.
	Channels = []string{ChannelTerminal, ChannelGitHub, ChannelBench}
)

// Tags of a map bullet.
const (
	TagSaid     = "said"
	TagAccepted = "accepted"
	TagAssumed  = "assumed"
	TagOpen     = "open"
)

// Stages of a conversation.
const (
	StageExplore = "explore"
	StageShape   = "shape"
	StageSpecify = "specify"
	StageConfirm = "confirm"
)

// Tiers and statuses of a gap.
const (
	TierMustSettle     = "must-settle"
	TierDefaultOffered = "default-offered"
	TierNeverRaise     = "never-raise"
	GapOpen            = "open"
	GapSettled         = "settled"
)

// Channels a person speaks on.
const (
	ChannelTerminal = "terminal"
	ChannelGitHub   = "github"
	ChannelBench    = "bench"
)

// Bullet is one line of the product map. ID is given by the factory when the bullet is added (`b1`, `b2` ...) and
// names it in later updates. A `said` bullet keeps the person's own words (Quote) and the turn they were said in
// (Turn 0 is the brief and the attachments), so the claim can be checked and later read back.
type Bullet struct {
	ID      string `json:"id"`
	Section string `json:"section"`
	Text    string `json:"text"`
	Tag     string `json:"tag"`
	Quote   string `json:"quote,omitempty"`
	Turn    int    `json:"turn"`
}

// Gap is one thing that is not yet known or settled, as the agent keeps it. A must-settle gap blocks `confirm`
// while it is open; a default-offered one carries the default that is used when the person skips it; Resolution
// is how a settled gap was settled (it feeds decisions.md).
type Gap struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	Tier       string `json:"tier"`
	Status     string `json:"status"`
	Default    string `json:"default,omitempty"`
	Resolution string `json:"resolution,omitempty"`
}

// GateError is one short structured error: a check that failed or a call that was refused. Gate is `1`, `2` or `3`
// for the script gates, `4` for the builders, `call` for a refused tool call; Rule names the rule; Path says where
// (a file, or the call's own field such as `map_delta.add[0].quote`); Message is a sentence.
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

// Problem is something the agent could not solve and the person must hear about, in plain language. It is shown
// once, in front of the first message of the next run (Shown).
type Problem struct {
	ID    int    `json:"id"`
	Gate  string `json:"gate"`
	Text  string `json:"text"`
	At    string `json:"at"`
	Shown bool   `json:"shown"`
}

// Paused says why a drafting or ready conversation is not running (state.paused_for).
const (
	// PausedPerson: the conversation waits for the person's reply.
	PausedPerson = "person-reply"
	// PausedRateLimit: a session ended because the model provider is busy; resume runs the step again.
	PausedRateLimit = "rate-limit"
	// PausedGate4: gate 4 could not finish (a builder or the comparison failed); resume runs it again.
	PausedGate4 = "gate4"
	// PausedProblem: the retry tokens ran out; a problem is filed and the next run shows it to the person.
	PausedProblem = "problem"
	// PausedReady: the change folder passed the four gates and waits for the opener's `confirm`.
	PausedReady = "ready"
	// PausedInterrupted: a session ended another way (timeout, cost cap, no call, calls refused); resume runs it
	// again.
	PausedInterrupted = "interrupted"
)

// Steps a conversation runs next (state.next).
const (
	NextTurn  = "turn"
	NextSpec  = "spec"
	NextGate4 = "gate4"
)

// normalize is text as the quote check compares it: lower case, every run of white space one space.
func normalize(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// MapText is the map as the agent reads it: one block per section, one line per bullet with its id, tag and, for
// a said bullet, the person's words and the turn.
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

// MapMarkdown is the map as map.md has it: the sections in order, each bullet starting with its tag.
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

// GapsText is the open gaps as the agent reads them.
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

// DecisionsText is every gap that was settled or has a default, as the spec writer reads them: the material of
// decisions.md.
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
