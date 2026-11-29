// Command t12-cc is the factory's Context creator: it talks with a person, turns what they want into a change
// folder the rest of the factory can build without asking anyone, and on their confirmation writes the change
// branch and the task files for t12-queue.
//
//	t12-cc start --home H --repo PATH --project NAME --request TEXT [--file F ...]
//	t12-cc reply --home H --id ID --text TEXT
//	t12-cc chat --home H --repo PATH --project NAME --request TEXT
//	t12-cc status|show|confirm|archive --home H --id ID ...
package main

import (
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
)

func main() {
	os.Exit(contextcreator.Main(os.Args[1:], contextcreator.Env{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr,
		Environ: os.Environ()}))
}
