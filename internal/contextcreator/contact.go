package contextcreator

import (
	"fmt"
	"strings"
)

const (
	ConfirmYes      = "Yes, hand it over to be built"
	ConfirmChange   = "No, I want to change something first"
	HandoverMessage = "Thank you. I am handing this over to be built."
	confirmYes      = 1
)

func ConfirmOptions() []string { return []string{ConfirmYes, ConfirmChange} }

func channelHasOptions(channel string) bool { return channel == ChannelTerminal }

func ContactText(c Contact, numbered bool) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(c.Message, "\n"))
	if c.Recommended != "" {
		fmt.Fprintf(&b, "\n\nRecommended: %s", c.Recommended)
	}
	if len(c.Options) > 0 {
		b.WriteString("\n")
		for i, o := range c.Options {
			if numbered {
				fmt.Fprintf(&b, "\n  %d. %s", i+1, o)
			} else {
				fmt.Fprintf(&b, "\n- %s", o)
			}
		}
		if numbered {
			b.WriteString("\n\nType the number of an option, or answer in your own words.")
		} else {
			b.WriteString("\n\nAnswer with one of these or in your own words.")
		}
	}
	return b.String()
}
