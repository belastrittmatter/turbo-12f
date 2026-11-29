package main

import (
	"fmt"
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/envfile"
	"github.com/huyle-gradion/turbo-12f/internal/metrics"
)

func main() {
	if err := envfile.Load(envfile.Path()); err != nil {
		fmt.Fprintln(os.Stderr, "t12:", err)
		os.Exit(1)
	}
	stop := metrics.StartFromEnv()
	code := cli.Main(os.Args[1:], os.Stdout, os.Stderr, cli.Real())
	stop()
	os.Exit(code)
}
