// Command t12-job runs one profile job against the trunk tip and writes a findings file.
//
//	t12-job --home H --name JOB
package main

import (
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/jobrun"
)

func main() { os.Exit(jobrun.Main(os.Args[1:], common.OSEnv())) }
