package contextcreator

import (
	"fmt"
	"strings"
)

// The options of a confirm are fixed by the factory, so every channel can offer them and the factory can tell a
// "yes" from anything else without asking the model: option 1 accepts, option 2 goes back to talking.
const (
	ConfirmYes    = "Yes, hand it over to be built"
	ConfirmChange = "No, I want to change something first"
	// HandoverMessage is what the person is told when they accept a confirm by picking its yes option: the
	// factory knows it without the model, so the message is the factory's.
	HandoverMessage = "Thank you. I am handing this over to be built."
	// confirmYes is the 1-based number of the yes option.
	confirmYes = 1
)

// ConfirmOptions are the options of every confirm move.
func ConfirmOptions() []string { return []string{ConfirmYes, ConfirmChange} }

// channelHasOptions says whether the person can pick an option on a channel: at the terminal they type its
// number. A GitHub comment and the benchmark's reply are free text, so options are shown as a list there and
// an answer is read as words.
func channelHasOptions(channel string) bool { return channel == ChannelTerminal }

// ContactText is a contact as a person reads it: the message, the answer the Context creator recommends, and the
// options (numbered when the person picks one by number).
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
