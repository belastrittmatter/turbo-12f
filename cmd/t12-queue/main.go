// Command t12-queue starts the queued tasks that cannot collide with the runs already going.
//
//	t12-queue --home H --queue DIR --max N
package main

import (
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/queue"
)

func main() { os.Exit(queue.Main(os.Args[1:], common.OSEnv())) }
