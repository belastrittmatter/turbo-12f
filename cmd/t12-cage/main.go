// Command t12-cage runs a builder command in the run's cage and commits its
// edits from outside it.
//
//	t12-cage --home H --task-id ID [--read P] [--write P] [--network] -- COMMAND [ARG...]
//	t12-cage commit --home H --task-id ID --message M
package main

import (
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/cage"
)

func main() {
	os.Exit(cage.Main(os.Args[1:], os.Stdout, os.Stderr, cage.Real()))
}
