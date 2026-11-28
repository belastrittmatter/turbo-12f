// Command fakeomp is the fake `omp --mode rpc` as a program; the behaviour is in tests/support/fakeomp.
package main

import (
	"os"

	"github.com/huyle-gradion/turbo-12f/tests/support/fakeomp"
)

func main() {
	os.Exit(fakeomp.Main(os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr))
}
