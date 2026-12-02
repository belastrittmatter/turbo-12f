package main

import (
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/mutate"
)

func main() { os.Exit(mutate.Main(os.Args[1:], os.Stdout, os.Stderr)) }
