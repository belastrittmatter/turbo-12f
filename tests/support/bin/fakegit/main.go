// Command fakegit stands in for `git` on PATH in the delivery tests: a port of FAKE_GIT in the
// Python tests/test_runner_delivery.py. A `push` is logged to FAKE_PUSH_LOG (argv and working
// directory) and answered with success without touching a remote, or with a failure when FAKE_FAIL
// is `push` and the arguments name demo-1 (the branch task/demo-1). Every other command runs the real git, REAL_GIT.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"syscall"
)

func main() {
	args := os.Args[1:]
	if slices.Contains(args, "push") {
		cwd, _ := os.Getwd()
		line, _ := json.Marshal(map[string]any{"argv": args, "cwd": cwd})
		log, err := os.OpenFile(os.Getenv("FAKE_PUSH_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fake git:", err)
			os.Exit(1)
		}
		log.Write(append(line, '\n'))
		log.Close()
		if os.Getenv("FAKE_FAIL") == "push" && strings.Contains(strings.Join(args, " "), "demo-1") {
			fmt.Fprintln(os.Stderr, "fatal: unable to access the remote")
			os.Exit(1)
		}
		return
	}
	real := os.Getenv("REAL_GIT")
	err := syscall.Exec(real, append([]string{real}, args...), os.Environ())
	fmt.Fprintf(os.Stderr, "fake git: cannot run %s: %v\n", real, err)
	os.Exit(127)
}
