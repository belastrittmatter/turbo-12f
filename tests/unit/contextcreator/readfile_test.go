package contextcreator_test

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/ccfake"
)

// sessionsOf records every outcome of the fake model's sessions.
func recordOutcomes(g *rig) func() []omprpc.Outcome {
	var mu sync.Mutex
	var all []omprpc.Outcome
	inner := g.S.inner
	g.S.inner = func(spec omprpc.Spec) omprpc.Outcome {
		out := inner(spec)
		mu.Lock()
		all = append(all, out)
		mu.Unlock()
		return out
	}
	return func() []omprpc.Outcome {
		mu.Lock()
		defer mu.Unlock()
		return append([]omprpc.Outcome{}, all...)
	}
}

func TestReadFileBringsAnIndexedFileInAPieceAtATimeWithCapsAndExplicitRefusals(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	dir := filepath.Dir(g.Repo.Dir)
	write(t, dir, "big.md", "# Big notes\n"+strings.Repeat("word ", 8000))
	write(t, dir, "accents.txt", strings.Repeat("é", 100))
	calls := []map[string]any{
		{"path": "attachments/big.md"},
		{"path": "attachments/big.md", "offset": 16384, "limit": 100},
		{"path": "attachments/nope.md"},
		{"path": "attachments/big.md", "offset": 999999},
		{"path": "transcript.md"},
		{"path": "attachments/big.md", "limit": 0},
		{"path": "attachments/accents.txt", "offset": 1, "limit": 4},
	}
	n := 0
	decide := func(prompt, toolError string) ccfake.Step {
		if ccfake.KindOf(prompt) != ccfake.KindCreator {
			return ccfake.Decide(prompt, toolError, ccfake.Options{})
		}
		if n < len(calls) {
			n++
			return ccfake.Step{Tool: "read_file", Args: calls[n-1]}
		}
		return ccfake.Decide(prompt, toolError, ccfake.Options{})
	}
	g.S.inner = ccfake.Session(decide, ccfake.Options{Cost: 0.01})
	outcomes := recordOutcomes(g)
	// Three of the seven calls are refused: the session forgives three.
	g.start(filepath.Join(dir, "big.md"), filepath.Join(dir, "accents.txt"))
	first := outcomes()[0]
	if first.Status != omprpc.StatusAccepted || len(first.Calls) != 8 {
		t.Fatalf("session: %s %s, %d calls", first.Status, first.Detail, len(first.Calls))
	}
	msg := func(i int) string { return first.Calls[i].Message }
	if !first.Calls[0].OK || !strings.HasPrefix(msg(0), "=== attachments/big.md (bytes 0-16384 of 40012) ===\n# Big notes\nword word") ||
		!strings.HasSuffix(msg(0), "(more: call read_file again with path \"attachments/big.md\" and offset 16384)") || len(msg(0)) > 16384+200 {
		t.Errorf("the first piece: %.120q ... %q (%d)", msg(0), msg(0)[len(msg(0))-100:], len(msg(0)))
	}
	if !first.Calls[1].OK || !strings.HasPrefix(msg(1), "=== attachments/big.md (bytes 16384-16484 of 40012) ===\n") {
		t.Errorf("the second piece: %.100q", msg(1))
	}
	if first.Calls[2].OK || !strings.Contains(msg(2), `"attachments/nope.md" is not a file you can read: the files are attachments/big.md, attachments/accents.txt, transcript.md`) {
		t.Errorf("unknown path: %v %s", first.Calls[2].OK, msg(2))
	}
	if first.Calls[3].OK || !strings.Contains(msg(3), "offset 999999 is past the end of attachments/big.md, which has 40012 bytes") {
		t.Errorf("offset: %v %s", first.Calls[3].OK, msg(3))
	}
	if !first.Calls[4].OK || !strings.Contains(msg(4), "=== transcript.md (bytes 0-14 of 14) ===\n(nothing yet)") {
		t.Errorf("transcript: %s", msg(4))
	}
	if first.Calls[5].OK || !strings.Contains(msg(5), "limit: must be at least 1") {
		t.Errorf("limit 0: %v %s", first.Calls[5].OK, msg(5))
	}
	if !first.Calls[6].OK || !strings.HasPrefix(msg(6), "=== attachments/accents.txt (bytes 2-6 of 200) ===\néé\n") || !utf8.ValidString(msg(6)) {
		t.Errorf("a piece cut mid-character: %q", msg(6))
	}
	if !first.Calls[7].OK || first.Calls[7].Tool != "contact_person" {
		t.Errorf("the last call: %+v", first.Calls[7])
	}
}

func TestOnlyTheLastTurnsAreShownInFullAndTheWholeTranscriptIsReadWithReadFile(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{opts: func(o *contextcreator.Options) { o.RecentTurns = 2 }})
	read := false
	g.S.inner = ccfake.Session(func(prompt, toolError string) ccfake.Step {
		if ccfake.KindOf(prompt) == ccfake.KindCreator && strings.Contains(prompt, "are not shown here") && !strings.Contains(prompt, "<tool_result>") {
			read = true
			return ccfake.Step{Tool: "read_file", Args: map[string]any{"path": "transcript.md"}}
		}
		return ccfake.Decide(prompt, toolError, ccfake.Options{})
	}, ccfake.Options{Cost: 0.01})
	outcomes := recordOutcomes(g)
	id := g.start()
	g.toReady(id)
	if !read {
		t.Fatal("no turn was cut short")
	}
	turns := g.S.of("-turn")
	// Turn 5 starts after four turns: it shows turns 3 and 4 and says where the first two are.
	last := turns[4].Prompt
	for _, want := range []string{"(turns 1 to 2 are not shown here: read them with read_file, path transcript.md)", "[turn 3] CONTEXT CREATOR (ask)", "[turn 4] PERSON: yes, hand it over"} {
		if !strings.Contains(last, want) {
			t.Errorf("turn 5's input lacks %q:\n%s", want, last)
		}
	}
	for _, bad := range []string{"[turn 1]", "[turn 2]"} {
		if strings.Contains(strings.SplitN(last, "<turns_left>", 2)[0], bad) {
			t.Errorf("turn 5's input shows %q in full", bad)
		}
	}
	// The map, the gaps and the brief always show in full.
	for _, want := range []string{"[b1] [said]", "Reps want to untick chats"} {
		if !strings.Contains(last, want) {
			t.Errorf("turn 5's input lacks %q", want)
		}
	}
	var transcript string
	for _, o := range outcomes() {
		for _, c := range o.Calls {
			if c.Tool == "read_file" && c.OK {
				transcript = c.Message
			}
		}
	}
	for _, want := range []string{"=== transcript.md (bytes 0-", "[turn 1] CONTEXT CREATOR (capture)", "[turn 2] CONTEXT CREATOR (mirror)", "[turn 4] PERSON: yes, hand it over"} {
		if !strings.Contains(transcript, want) {
			t.Errorf("transcript.md lacks %q:\n%s", want, transcript)
		}
	}
	if st := g.state(id); st.Status != contextcreator.StatusReady {
		t.Errorf("state %+v", st)
	}
}
