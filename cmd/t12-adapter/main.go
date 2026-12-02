package main

import (
	"fmt"
	"os"
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/delivery"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/docs"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/hosting"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/intake"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/jobs"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/sre"
	"github.com/huyle-gradion/turbo-12f/internal/envfile"
	"github.com/huyle-gradion/turbo-12f/internal/skills"
)

const usage = "usage: t12-adapter NAME ARGS...\n" +
	"  NAME: github gitlab bitbucket asana | github-issues gitlab-issues asana-tasks | cubic sentry sonarqube | skills | spec-check | context7 | sre | hosting"

func main() {
	if err := envfile.Load(envfile.Path()); err != nil {
		fmt.Fprintln(os.Stderr, "t12-adapter:", err)
		os.Exit(1)
	}
	os.Exit(run(os.Args[1:], common.OSEnv()))
}

func run(args []string, env common.Env) int {
	if len(args) == 0 {
		fmt.Fprintln(env.Stderr, usage)
		return 2
	}
	name, rest := args[0], args[1:]
	switch {
	case slices.Contains([]string{"github", "gitlab", "bitbucket", "asana"}, name):
		return delivery.Main(name, rest, env)
	case slices.Contains([]string{"github-issues", "gitlab-issues", "asana-tasks"}, name):
		return intake.Main(name, rest, env)
	case slices.Contains([]string{"cubic", "sentry", "sonarqube"}, name):
		return jobs.Main(name, rest, env)
	case name == "skills":
		return skills.Main(rest, env)
	case name == "spec-check":
		return intake.SpecCheckMain(rest, env)
	case name == "context7":
		return docs.Main(rest, env)
	case name == "hosting":
		return hosting.Main(rest, env)
	case name == "sre":
		return sre.Main(rest, env)
	}
	fmt.Fprintf(env.Stderr, "unknown adapter %q\n%s\n", name, usage)
	return 2
}
