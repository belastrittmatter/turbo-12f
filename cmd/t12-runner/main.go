// Command t12-runner drives runs to local-verified, or to a human, with no one in the inner loop.
// It finds t12, t12-queue and t12-adapter beside itself.
//
//	t12-runner --home H [--queue DIR --max N] [--omp-cmd CMD] ...
package main

import (
	"fmt"
	"os"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/drive"
)

func main() {
	env, err := drive.OSEnv(factory.Files)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	os.Exit(drive.Main(os.Args[1:], env))
}
