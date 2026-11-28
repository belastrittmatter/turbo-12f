package omprpc_test

import (
	"slices"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

// after is the word following flag in argv, or "" when the flag is absent.
func after(argv []string, flag string) string {
	if i := slices.Index(argv, flag); i >= 0 && i+1 < len(argv) {
		return argv[i+1]
	}
	return ""
}

func TestTheBaseFlagsIsolateAndGoHeadless(t *testing.T) {
	t.Parallel()
	got := omprpc.Argv([]string{"omp"}, omprpc.Options{Overlay: "/s/o.yml"})
	want := []string{"omp", "--mode", "rpc", "--no-ui", "--no-skills", "--no-rules",
		"--no-extensions", "--no-tools", "--config", "/s/o.yml"}
	if !slices.Equal(got, want) {
		t.Errorf("argv = %q, want %q", got, want)
	}
}

func TestNoFlagThatOmp18DroppedIsPassed(t *testing.T) {
	t.Parallel()
	every := omprpc.Argv([]string{"omp"}, omprpc.Options{
		Profile: "p", Model: "m", Thinking: "high", SystemPrompt: "s", SessionDir: "/s", MaxTime: "9",
		Tools: []string{"read"}, Extensions: []string{"g.ts"}, Overlay: "/s/o.yml", SkillsEnabled: true})
	bare := omprpc.Argv([]string{"omp"}, omprpc.Options{})
	for _, flag := range []string{"--no-context-files", "--max-cost"} {
		for _, argv := range [][]string{every, bare} {
			if slices.Contains(argv, flag) {
				t.Errorf("argv = %q, want no %s: omp 18 refuses it with exit 2", argv, flag)
			}
		}
	}
}

func TestNoToolsMeansNoToolsFlagAndNoToolsList(t *testing.T) {
	t.Parallel()
	argv := omprpc.Argv([]string{"omp"}, omprpc.Options{})
	if !slices.Contains(argv, "--no-tools") || slices.Contains(argv, "--tools") {
		t.Errorf("argv = %q, want --no-tools and no --tools", argv)
	}
}

func TestToolsAreACommaListAndReplaceNoTools(t *testing.T) {
	t.Parallel()
	argv := omprpc.Argv([]string{"omp"}, omprpc.Options{Tools: []string{"read", "grep"}})
	if got := after(argv, "--tools"); got != "read,grep" {
		t.Errorf("--tools = %q, want read,grep", got)
	}
	if slices.Contains(argv, "--no-tools") {
		t.Errorf("argv = %q, want no --no-tools", argv)
	}
}

func TestEveryOptionalFlagAppearsWhenSet(t *testing.T) {
	t.Parallel()
	argv := omprpc.Argv([]string{"bunx", "omp"}, omprpc.Options{
		Profile: "t12", Model: "m-1", Thinking: "high", SystemPrompt: "You build.",
		Extensions: []string{"a.ts", "b.ts"}, SessionDir: "/s", MaxTime: "10m", Overlay: "/s/o.yml",
	})
	if !slices.Equal(argv[:2], []string{"bunx", "omp"}) {
		t.Errorf("argv starts %q, want the omp command first", argv[:2])
	}
	for flag, want := range map[string]string{
		"--profile": "t12", "--model": "m-1", "--thinking": "high", "--system-prompt": "You build.",
		"--session-dir": "/s", "--max-time": "10m", "--config": "/s/o.yml",
	} {
		if got := after(argv, flag); got != want {
			t.Errorf("%s = %q, want %q", flag, got, want)
		}
	}
	var extensions []string
	for i, a := range argv {
		if a == "-e" {
			extensions = append(extensions, argv[i+1])
		}
	}
	if !slices.Equal(extensions, []string{"a.ts", "b.ts"}) {
		t.Errorf("-e values = %q, want a.ts b.ts in order", extensions)
	}
}

func TestMountedSkillsDropNoSkillsAndKeepTheIsolationFlags(t *testing.T) {
	t.Parallel()
	argv := omprpc.Argv([]string{"omp"}, omprpc.Options{
		Tools: []string{"read"}, Overlay: "/s/a.yml", SkillsEnabled: true})
	if slices.Contains(argv, "--no-skills") {
		t.Errorf("argv = %q, want no --no-skills", argv)
	}
	if got := after(argv, "--config"); got != "/s/a.yml" {
		t.Errorf("--config = %q, want /s/a.yml", got)
	}
	for _, flag := range []string{"--no-rules", "--no-extensions"} {
		if !slices.Contains(argv, flag) {
			t.Errorf("argv = %q, want %s", argv, flag)
		}
	}
}

func TestSkillsStayOffWithoutTheSwitchAndTheOverlayIsThereAnyway(t *testing.T) {
	t.Parallel()
	argv := omprpc.Argv([]string{"omp"}, omprpc.Options{Tools: []string{"read"}, Overlay: "/s/o.yml"})
	if !slices.Contains(argv, "--no-skills") || after(argv, "--config") != "/s/o.yml" {
		t.Errorf("argv = %q, want --no-skills and --config /s/o.yml", argv)
	}
	if n := slices.Index(argv, "--config"); slices.Contains(argv[n+2:], "--config") {
		t.Errorf("argv = %q, want one --config: omp replaces an array a second overlay sets", argv)
	}
}

func TestUnsetOptionsAddNoFlags(t *testing.T) {
	t.Parallel()
	argv := omprpc.Argv([]string{"omp"}, omprpc.Options{Tools: []string{"read"}})
	for _, flag := range []string{"--profile", "--model", "--thinking", "--system-prompt",
		"--session-dir", "--max-time", "--config", "-e"} {
		if slices.Contains(argv, flag) {
			t.Errorf("argv = %q, want no %s", argv, flag)
		}
	}
}

func TestArgvDoesNotWriteIntoTheCommandItIsGiven(t *testing.T) {
	t.Parallel()
	command := make([]string, 1, 20)
	command[0] = "omp"
	first := omprpc.Argv(command, omprpc.Options{Model: "a"})
	second := omprpc.Argv(command, omprpc.Options{Model: "b"})
	if got := after(first, "--model"); got != "a" {
		t.Errorf("--model of the first argv = %q after a second call, want a", got)
	}
	if got := after(second, "--model"); got != "b" {
		t.Errorf("--model of the second argv = %q, want b", got)
	}
}
