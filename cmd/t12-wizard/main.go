package main

import (
	"fmt"
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/wizard"
)

func main() {
	env, err := wizard.OSEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(wizard.Main(os.Args[1:], env))
}
