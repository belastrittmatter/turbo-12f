package main

import (
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/cage"
)

func main() {
	os.Exit(cage.Main(os.Args[1:], os.Stdout, os.Stderr, cage.Real()))
}
