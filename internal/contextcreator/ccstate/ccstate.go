package ccstate

import (
	"fmt"
	"strings"
)

const (
	StateKind = "context-creator"
)

func Scope(id string) string { return "context:" + id }

func TranscriptStream(id string) string { return "context:" + id + ":transcript" }

func EventsStream(id string) string { return "context:" + id + ":events" }

func CheckID(id string) error {
	if id == "" || strings.ContainsAny(id, "/\\") || id == "." || id == ".." || strings.HasPrefix(id, "-") {
		return fmt.Errorf("invalid conversation id %q", id)
	}
	return nil
}
