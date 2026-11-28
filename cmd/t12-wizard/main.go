// Command t12-wizard is guided setup and the everyday commands of a turbo-12f workspace.
//
//	t12-wizard setup [--product-repo URL] [--work-dir DIR] [--commit-name N] [--commit-email E]
//	                 [--rules-branch main|local] [--test-command CMD] [--factory-repo URL] [--yes]
//	t12-wizard take ISSUE...
//	t12-wizard status | run | sync
//	t12-wizard answer ISSUE [--answer TEXT]
//	t12-wizard deliver ISSUE
//
// It runs git and gh from PATH and t12, t12-runner and t12-adapter from the folder it is
// installed in. Every command but setup reads t12-workspace.json in the working directory.
package main

import (
	"fmt"
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/wizard"
)

func main() {
	env, err := wizard.OSEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(wizard.Main(os.Args[1:], env))
}
