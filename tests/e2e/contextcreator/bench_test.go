package contextcreator

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// FactoryBench's `cmd:` subject with the real binary: `<argv> bench-version` once, then `<argv> bench-turn --state
// DIR` each turn with one JSON object on stdin, one JSON object back on stdout, the log on stderr, and the whole
// conversation in DIR; the last reply is done with the change folder.
func TestBenchVersionAndBenchTurnsDriveOneConversationInOneStateFolderWithTheRealBinary(t *testing.T) {
	t.Parallel()
	p := newProject(t)
	// The subject argv is `t12-cc --omp-cmd ...`: its flags come before the command the benchmark appends.
	subject := []string{"--omp-cmd", bins.fakeomp}
	version := p.run(bins.cc, "", append(append([]string{}, subject...), "bench-version")...)
	if !regexp.MustCompile(`^t12-cc@[0-9a-f]{12}/default\n$`).MatchString(version.Stdout) {
		t.Fatalf("bench-version printed %q", version.Stdout)
	}
	again := p.run(bins.cc, "", append(append([]string{}, subject...), "--omp-model", "m1", "bench-version")...)
	if !strings.HasSuffix(again.Stdout, "/m1\n") || strings.TrimSuffix(again.Stdout, "/m1\n") != strings.TrimSuffix(version.Stdout, "/default\n") {
		t.Errorf("bench-version with a model: %q", again.Stdout)
	}

	state := filepath.Join(p.Root, "subject-state")
	input := func(turn, left int, final bool, reply string) string {
		b, err := json.Marshal(map[string]any{"version": 1, "turn": turn, "turns_left": left, "final": final, "brief": "Reps want to untick chats, so they stop reaching the CRM",
			"attachments": []any{map[string]any{"path": "a.md", "content": "# A\nreps use phones\n"}, map[string]any{"path": "b.png", "binary": true, "bytes": 2048}},
			"project":     "", "living_specs": []any{}, "person_reply": reply})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	var moves []string
	var last map[string]any
	for i, reply := range []string{"Reps want to untick chats, so they stop reaching the CRM", "Yes, and offline too.", "Right.", "Yes, drop them.", "Yes, hand it over."} {
		r := p.run(bins.cc, input(i+1, 8-i, false, reply), append(append([]string{}, subject...), "bench-turn", "--state", state)...)
		dec := json.NewDecoder(strings.NewReader(r.Stdout))
		last = nil
		if err := dec.Decode(&last); err != nil || dec.More() {
			t.Fatalf("turn %d stdout is not one JSON object: %v\n%s", i+1, err, r.Stdout)
		}
		usage := last["usage"].(map[string]any)
		if usage["cost_usd"].(float64) <= 0 || usage["input_tokens"].(float64) <= 0 {
			t.Errorf("turn %d usage %v", i+1, usage)
		}
		if !strings.Contains(r.Stderr, "bench turn: move") {
			t.Errorf("turn %d stderr:\n%s", i+1, r.Stderr)
		}
		moves = append(moves, last["move"].(string))
	}
	if strings.Join(moves, ",") != "capture,mirror,ask,confirm,confirm" || last["done"] != true {
		t.Fatalf("moves %v, last %v", moves, last)
	}
	var paths []string
	for _, f := range last["change"].(map[string]any)["files"].([]any) {
		paths = append(paths, f.(map[string]any)["path"].(string))
	}
	if strings.Join(paths, ",") != "decisions.md,map.md,project.md,proposal.md,specs/chat-picker/spec.md,specs/outbox/spec.md" {
		t.Errorf("change folder %v", paths)
	}
	var st map[string]any
	if err := json.Unmarshal([]byte(read(t, filepath.Join(state, "state.json"))), &st); err != nil {
		t.Fatal(err)
	}
	if st["status"] != "ready" || st["source"].(map[string]any)["kind"] != "bench" || st["turns"] != float64(5) {
		t.Errorf("state %v", st)
	}

	// A refused input exits 2 with nothing on stdout; a turn out of sequence is refused too.
	bad := p.exec(bins.cc, `{"version": 9}`, append(append([]string{}, subject...), "bench-turn", "--state", filepath.Join(p.Root, "other"))...)
	if bad.Code != 2 || bad.Stdout != "" || !strings.Contains(bad.Stderr, "version is 9") {
		t.Errorf("a bad version: %d %q\n%s", bad.Code, bad.Stdout, bad.Stderr)
	}
	late := p.exec(bins.cc, input(2, 5, false, "x"), append(append([]string{}, subject...), "bench-turn", "--state", filepath.Join(p.Root, "other2"))...)
	if late.Code != 2 || !strings.Contains(late.Stderr, "the state folder is new but this is turn 2") {
		t.Errorf("a late first turn: %d\n%s", late.Code, late.Stderr)
	}
}
