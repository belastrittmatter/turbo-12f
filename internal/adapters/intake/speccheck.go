package intake

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
)

// nativeDependencies is whether a forge has "blocked by" relations; where it has not, a
// `Depends on:` line is how an issue states its order.
var nativeDependencies = map[string]bool{"github": true, "gitlab": false, "asana": false}

// SpecCheckMain is `spec-check [BODY] [--forge F] [--repo-root DIR]`: the body-only rules,
// for an issue before it is filed. It prints JSON {ok, refusals, warnings, new_files}; exit 0
// when the issue would pass intake, 1 when refused, 2 on bad arguments. Relations
// (sub-issues, blocked by) are checked at intake, once they exist.
func SpecCheckMain(args []string, env common.Env) int {
	set := flag.NewFlagSet("spec-check", flag.ContinueOnError)
	forgeName := set.String("forge", "github", "github, gitlab or asana")
	repoRoot := set.String("repo-root", "", "checkout to report Touches paths that do not exist yet")
	// argparse takes the one positional anywhere among the flags; flag stops at the first word.
	var words []string
	for {
		if code, done := parseFlags(set, args, env.Stderr); done {
			return code
		}
		if set.NArg() == 0 {
			break
		}
		words = append(words, set.Arg(0))
		args = set.Args()[1:]
	}
	if len(words) > 1 {
		env.Errorf("usage: spec-check [BODY] [--forge F] [--repo-root DIR]\nspec-check: error: unrecognized arguments: %v", words[1:])
		return 2
	}
	native, known := nativeDependencies[*forgeName]
	if !known {
		env.Errorf("usage: spec-check [BODY] [--forge F] [--repo-root DIR]\nspec-check: error: argument --forge: invalid choice: %s (choose from github, gitlab, asana)", common.PyRepr(*forgeName))
		return 2
	}
	source := "-"
	if len(words) == 1 {
		source = words[0]
	}
	var data []byte
	var err error
	if source == "-" {
		data, err = io.ReadAll(env.Stdin)
	} else {
		data, err = os.ReadFile(source)
	}
	if err != nil {
		return env.Exit(common.Die("error: cannot read the issue body: %v", err))
	}
	fields, refusals, warnings := SpecCheck(string(data), "x", !native)
	newFiles := []string{}
	if fields != nil && *repoRoot != "" {
		for _, t := range fields.Touches {
			if _, err := os.Stat(filepath.Join(*repoRoot, t)); err != nil {
				newFiles = append(newFiles, t)
			}
		}
	}
	report := struct {
		OK       bool     `json:"ok"`
		Refusals []string `json:"refusals"`
		Warnings []string `json:"warnings"`
		NewFiles []string `json:"new_files"`
	}{len(refusals) == 0, append([]string{}, refusals...), append([]string{}, warnings...), newFiles}
	text, err := common.IndentASCII(report)
	if err != nil {
		return env.Exit(err)
	}
	env.Printf("%s", text)
	if len(refusals) > 0 {
		return 1
	}
	return 0
}

// parseFlags is flag parsing with argparse's exit status: 2 for a usage error, 0 for -h.
func parseFlags(set *flag.FlagSet, args []string, stderr io.Writer) (code int, done bool) {
	set.SetOutput(io.Discard)
	err := set.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(stderr, "usage: spec-check [BODY] [--forge F] [--repo-root DIR]")
		return 0, true
	}
	if err != nil {
		fmt.Fprintf(stderr, "usage: spec-check [BODY] [--forge F] [--repo-root DIR]\nspec-check: error: %v\n", err)
		return 2, true
	}
	return 0, false
}
