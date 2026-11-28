package skills

import (
	"errors"
	"flag"
	"io"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
)

// URLVariable names the environment variable that replaces URL, for the tests of the built
// program: a template with {repo} and {rev}. The real program never sets it.
const URLVariable = "T12_SKILLS_URL"

const usage = "usage: skills sync --profile-json FILE --cache DIR [--update-hashes]"

// Main is `skills sync --profile-json F --cache D [--update-hashes]`: it syncs the profile's
// pinned skills and prints one `synced|cached name@rev sha256=...` block per skill. Exit
// status 2 is a usage error, 1 a sync that failed, 0 a sync that succeeded.
func Main(args []string, env common.Env) int {
	if len(args) == 0 || args[0] != "sync" {
		env.Errorf("%s\nerror: a command is required: sync", usage)
		return 2
	}
	fs := flag.NewFlagSet("skills sync", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	profile := fs.String("profile-json", "", "")
	cache := fs.String("cache", "", "")
	update := fs.Bool("update-hashes", false, "")
	switch err := fs.Parse(args[1:]); {
	case errors.Is(err, flag.ErrHelp):
		env.Printf("%s", usage)
		return 0
	case err != nil:
		env.Errorf("%s\nerror: %v", usage, err)
		return 2
	case fs.NArg() > 0:
		env.Errorf("%s\nerror: unrecognized arguments: %v", usage, fs.Args())
		return 2
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if !given["profile-json"] || !given["cache"] {
		env.Errorf("%s\nerror: the following arguments are required: --profile-json, --cache", usage)
		return 2
	}
	opt := Options{URL: env.Getenv(URLVariable), HTTP: env.HTTP}
	results, err := Sync(*profile, *cache, *update, opt)
	if err != nil {
		env.Errorf("error: %v", err)
		return 1
	}
	for _, r := range results {
		state := "synced"
		if !r.Fetched {
			state = "cached"
		}
		env.Printf("%s %s@%s sha256=%s", state, r.Name, r.Rev, r.SHA256)
		for _, rel := range r.Files {
			env.Printf("  %s", rel)
		}
	}
	return 0
}
