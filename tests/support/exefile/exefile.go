// Package exefile writes an executable that a test then runs. A file that any process holds open
// for writing cannot be executed: exec fails with ETXTBSY ("text file busy"). Go opens its files
// close-on-exec, but a child forked by another goroutine of the same test binary (a parallel test
// starting a process) gets a copy of every open descriptor until its own exec, so a write that
// overlaps such a fork leaves the child holding the file (25 of 300 exec calls failed in a loop
// with eight goroutines forking). Write holds syscall.ForkLock while the file is open, and
// os/exec takes that lock to fork, so no fork overlaps the write.
package exefile

import (
	"os"
	"syscall"
)

// Write is os.WriteFile for a file that will be executed.
func Write(path string, data []byte, perm os.FileMode) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, data, perm)
}
