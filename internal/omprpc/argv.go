package omprpc

import (
	"slices"
	"strings"
)

// Argv is the command line that starts an isolated, headless omp RPC session after cmd (the omp
// command itself, e.g. {"omp"} or {"bunx", "omp"}). Every flag is one the installed omp knows
// (omp refuses an unknown flag with exit 2 before it does anything): tests/e2e/omprpc
// checks them against `omp --help`. Each optional flag appears only when set. `--no-skills` is
// there unless SkillsEnabled; `--config Overlay` is always there, and carries the providers that
// are off and, with skills, the pinned ones (see Overlay). The cost cap is not a flag: the
// driver enforces Spec.MaxCost.
func Argv(cmd []string, o Options) []string {
	argv := append(slices.Clone(cmd), "--mode", "rpc", "--no-ui")
	if !o.SkillsEnabled {
		argv = append(argv, "--no-skills")
	}
	argv = append(argv, "--no-rules", "--no-extensions")
	if len(o.Tools) > 0 {
		argv = append(argv, "--tools", strings.Join(o.Tools, ","))
	} else {
		argv = append(argv, "--no-tools")
	}
	for _, flag := range []struct{ name, value string }{
		{"--profile", o.Profile}, {"--model", o.Model}, {"--thinking", o.Thinking},
		{"--system-prompt", o.SystemPrompt}, {"--session-dir", o.SessionDir},
		{"--max-time", o.MaxTime}, {"--config", o.Overlay},
	} {
		if flag.value != "" {
			argv = append(argv, flag.name, flag.value)
		}
	}
	for _, path := range o.Extensions {
		argv = append(argv, "-e", path)
	}
	return argv
}
