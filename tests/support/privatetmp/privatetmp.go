// Package privatetmp keeps a test binary's temp files in one folder of its own, removed when the
// tests end. The factory puts each task's verification temp dir in the host's temp dir
// (sandbox.TempDir); a test that prepares or steps a run with a temp state home would leave one
// behind per run of the suite, in the shared /tmp.
package privatetmp

import (
	"os"
	"path/filepath"
	"testing"
)

// Parent is the folder that holds the private folder: what the tests may share between test
// binaries (a seeded build cache, see gocacheseed) and hard link into the private folder. It is
// the temp dir the process started with, unless that is a disk (see memoryBacked), and empty
// until Run has made the private folder.
var Parent string

// Run is a TestMain body: `os.Exit(privatetmp.Run(m))`. It is Setup for the length of the tests.
func Run(m *testing.M) int {
	defer Setup()()
	return m.Run()
}

// Setup points TMPDIR, which every process the tests start inherits, at a fresh folder and returns
// the function that removes it. The folder is in memory (tmpfs) when the host's temp dir is a disk:
// the factory's own code fsyncs every record it writes, and thousands of fsyncs on a disk took the
// unit tier from 2 s to 16-40 s. The folder's name is short: tests bind unix sockets below it, and a
// socket path is limited to 107 bytes. A process that cannot make the folder (a test binary the cage
// runs as a child, whose TMPDIR is not writable) runs the tests as it is. A TestMain that builds
// files before the tests run, and hard links them into the tests' folders, calls Setup first: a hard
// link does not cross file systems.
func Setup() (cleanup func()) {
	for _, parent := range parents() {
		if dir, err := os.MkdirTemp(parent, "t12-"); err == nil {
			// A real path: tests compare it with what a tool prints, and macOS's /var/folders is a link to /private/var.
			if real, err := filepath.EvalSymlinks(dir); err == nil {
				dir = real
			}
			os.Setenv("TMPDIR", dir)
			Parent = parent
			return func() { os.RemoveAll(dir) }
		}
	}
	return func() {}
}

// parents are the folders to try, best first: the host's temp dir, or the memory-backed
// folder before it when the host's temp dir is a disk.
func parents() []string {
	host := os.TempDir()
	if shm := memoryFolder(); shm != "" && !memoryBacked(host) {
		return []string{shm, host}
	}
	return []string{host}
}
