package main

import (
	"fmt"
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/container"
	"github.com/huyle-gradion/turbo-12f/internal/envfile"
)

func main() {
	if err := envfile.Load(envfile.Path()); err != nil {
		fmt.Fprintf(os.Stderr, "t12-container: %v\n", err)
		os.Exit(1)
	}
	deps, err := container.Real()
	if err != nil {
		fmt.Fprintf(os.Stderr, "t12-container: %v\n", err)
		os.Exit(1)
	}
	os.Exit(container.Main(os.Args[1:], os.Stderr, deps))
}
