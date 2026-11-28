// Command wizardfake acts as git, gh, t12, t12-runner or t12-adapter, whichever name it is run as.
// The e2e tests copy it under those names. See tests/support/wizardfake.
package main

import (
	"os"
	"time"

	"github.com/huyle-gradion/turbo-12f/tests/support/wizardfake"
)

func main() {
	dir, _ := os.Getwd()
	os.Exit(wizardfake.Main(os.Args[0], os.Args[1:], dir, os.Getenv, os.Stdout, os.Stderr, time.Sleep))
}
