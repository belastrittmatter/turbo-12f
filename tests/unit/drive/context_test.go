package drive_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/drive"
)

func indented(t *testing.T, v any) string {
	t.Helper()
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(data) + "\n"
}

func TestAContextStringHoldingTheMarkerTextDoesNotBreakTheSplit(t *testing.T) {
	t.Parallel()
	quoted := "print(\"--- context (JSON) ---\")\n# and again: --- context (JSON) ---"
	stdout := "prompt text\n--- context (JSON) ---\n" +
		indented(t, obj{"worktree": "/w", "carried_patch": obj{"text": quoted}})
	ctx, err := drive.ContextJSON(stdout)
	if err != nil {
		t.Fatal(err)
	}
	if ctx["worktree"] != "/w" {
		t.Errorf("worktree = %v", ctx["worktree"])
	}
	if got := ctx["carried_patch"].(map[string]any)["text"]; got != quoted {
		t.Errorf("carried text = %q", got)
	}
}

func TestABlindPromptDropsWhereTheTestsAreAndKeepsTheRest(t *testing.T) {
	t.Parallel()
	context := drive.Context{"worktree": "/w", "test_globs": []any{"tests/**"}, "protected_paths": []any{".t12"},
		"current_item": obj{"id": "T1"}, "note": "naïve"}
	stdout := "do the work\n--- context (JSON) ---\n" + indented(t, context)
	prompt, err := drive.BlindPrompt(stdout, context)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(prompt, "do the work\n--- context (JSON) ---\n") {
		t.Errorf("prompt = %q", prompt)
	}
	for _, hidden := range []string{"test_globs", "protected_paths", "worktree", "tests/**", ".t12"} {
		if strings.Contains(prompt, hidden) {
			t.Errorf("the blind prompt shows %q:\n%s", hidden, prompt)
		}
	}
	shown, err := drive.ContextJSON(prompt)
	if err != nil {
		t.Fatal(err)
	}
	if want := (drive.Context{"current_item": obj{"id": "T1"}, "note": "naïve"}); !reflect.DeepEqual(shown, want) {
		t.Errorf("shown = %v, want %v", shown, want)
	}
	if !strings.Contains(prompt, `na\u00efve`) || !strings.HasSuffix(prompt, "}\n") {
		t.Errorf("prompt is not written as Python's json.dumps: %q", prompt)
	}
}

func TestContextOutputWithoutAMarkerOrWithBadJSONIsAnError(t *testing.T) {
	t.Parallel()
	for _, stdout := range []string{"", "no marker\n{}", "--- context (JSON) ---\nnot json", "--- context (JSON) ---\n[1]\n"} {
		if ctx, err := drive.ContextJSON(stdout); err == nil {
			t.Errorf("ContextJSON(%q) = %v, want an error", stdout, ctx)
		}
	}
}

func TestAPromptThatQuotesTheMarkerLineIsSplitAtTheLastOne(t *testing.T) {
	t.Parallel()
	head := "the prompt shows a context like this:\n--- context (JSON) ---\n{\"example\": true}\nand then the real one:\n"
	context := drive.Context{"worktree": "/w", "current_item": obj{"id": "T1"}}
	stdout := head + "--- context (JSON) ---\n" + indented(t, context)
	got, err := drive.ContextJSON(stdout)
	if err != nil || got["worktree"] != "/w" {
		t.Fatalf("ContextJSON = %v, %v", got, err)
	}
	prompt, err := drive.BlindPrompt(stdout, context)
	if err != nil || !strings.HasPrefix(prompt, head+"--- context (JSON) ---\n{") {
		t.Errorf("the blind prompt lost the text before the real marker: %q, %v", prompt, err)
	}
}
