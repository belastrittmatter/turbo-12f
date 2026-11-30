// Package ccstate names where the standalone Context creator keeps a conversation in the database, and imports the
// conversations of an old state home. It links no network code, so `t12 db import` can carry the import step
// without the Context creator's GitHub client.
package ccstate

import (
	"fmt"
	"strings"
)

// The conversations live in the database: the state is a document (kind StateKind, key the conversation id), the
// transcript and the event log are log streams, and the converted inputs, the draft and the benchmark's frame are
// files of the scope "context:<id>". Only the scratch folder of a conversation (omp sessions, the working
// directory) is on disk.
const (
	// StateKind is the documents kind of a conversation's state.
	StateKind = "context-creator"
)

// Scope is the files scope of a conversation.
func Scope(id string) string { return "context:" + id }

// TranscriptStream is the log stream of a conversation's transcript.
func TranscriptStream(id string) string { return "context:" + id + ":transcript" }

// EventsStream is the log stream of a conversation's event log.
func EventsStream(id string) string { return "context:" + id + ":events" }

// CheckID refuses a conversation id that is not a plain folder name.
func CheckID(id string) error {
	if id == "" || strings.ContainsAny(id, "/\\") || id == "." || id == ".." || strings.HasPrefix(id, "-") {
		return fmt.Errorf("invalid conversation id %q", id)
	}
	return nil
}
