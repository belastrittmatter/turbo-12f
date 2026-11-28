// Command t12-mutate measures how well the unit tier notices
// small changes to the code, and lists tests that look redundant.
//
//	t12-mutate -pkg ./internal/store -report mutation-report.json
//	t12-mutate prune -report mutation-report.json
package main

import (
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/mutate"
)

func main() { os.Exit(mutate.Main(os.Args[1:], os.Stdout, os.Stderr)) }
