package main

import (
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
)

func main() {
	os.Exit(contextcreator.Main(os.Args[1:], contextcreator.Env{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr,
		Environ: os.Environ()}))
}
