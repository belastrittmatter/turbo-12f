package fakeomp

import (
	"fmt"
	"io"
	"slices"
	"strings"
)

// The command line the real omp (18.12.6) parses, copied from its src/cli/flag-tables.ts
// (STRING_SETTERS, OPTIONAL_FLAGS, VALUELESS_FLAGS) and the arms of parseArgs in src/cli/args.ts.
// The real omp refuses any other flag with exit 2 before it does anything, so the fake does too:
// a flag the factory passes that the installed omp has dropped fails a test here, not in a live
// run. When omp changes its flags, update these lists from those two files;
// tests/integration/omprpc checks the factory's argv against the installed `omp --help` as well.
var (
	// stringFlags take the next token as their value, even a flag-looking one.
	stringFlags = []string{
		"--cwd", "--config", "--add-dir", "--mode", "--fork", "--provider", "--model", "--smol", "--slow",
		"--goal", "--plan", "--prewalk-into", "--plan-yolo-into", "--max-time", "--service-tier", "--api-key",
		"--system-prompt", "--system-prompt-template", "--append-system-prompt", "--provider-session-id",
		"--prompt-cache-key", "--session-dir", "--models", "--tools", "--thinking", "--export", "--hook",
		"--extension", "-e", "--trusted-extension", "--plugin-dir", "--skills", "--approval-mode",
		"--profile", "--alias",
	}
	// optionalFlags take the next token only when it does not start with "-".
	optionalFlags = []string{"--resume", "-r", "--restore", "--session"}
	// booleanFlags take no value.
	booleanFlags = []string{
		"--help", "-h", "--version", "-v", "--allow-home", "--continue", "-c", "--from-claude", "--from-codex",
		"--no-session", "--no-tools", "--no-lsp", "--no-pty", "--hide-thinking", "--advisor",
		"--external-thinking", "--prewalk", "--no-prewalk", "--plan-yolo", "--print", "-p", "--print-thoughts",
		"--no-extensions", "--no-skills", "--no-rules", "--no-title", "--no-ui", "--auto-approve", "--yolo",
	}
)

// unknownFlags are the flag-shaped arguments of args that omp does not know, in order. `--flag=value`
// is read as `--flag`; everything after a bare `--` is a message.
func unknownFlags(args []string) []string {
	var unknown []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if strings.HasPrefix(arg, "--") {
			if name, _, ok := strings.Cut(arg, "="); ok {
				arg = name
			}
		}
		switch {
		case slices.Contains(stringFlags, arg):
			i++
		case slices.Contains(optionalFlags, arg):
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") && args[i+1] != "" {
				i++
			}
		case slices.Contains(booleanFlags, arg), !strings.HasPrefix(arg, "-"), arg == "-":
		default:
			unknown = append(unknown, arg)
		}
	}
	return unknown
}

// rejectUnknownFlags prints omp's error for unknown flags and returns true.
func rejectUnknownFlags(args []string, errw io.Writer) bool {
	unknown := unknownFlags(args)
	if len(unknown) == 0 {
		return false
	}
	plural := "s"
	if len(unknown) == 1 {
		plural = ""
	}
	fmt.Fprintf(errw, "Error: unknown flag%s: %s\nRun `omp --help` for available flags.\n", plural, strings.Join(unknown, ", "))
	return true
}
