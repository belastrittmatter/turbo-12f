package privatetmp

import (
	"os"
	"syscall"
)

const (
	wOK        = 2 // W_OK, which the standard syscall package lacks
	tmpfsMagic = 0x01021994
	ramfsMagic = 0x858458f6
)

// memoryBacked is true when dir is on tmpfs or ramfs.
func memoryBacked(dir string) bool {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return false
	}
	return int64(st.Type) == tmpfsMagic || int64(st.Type) == ramfsMagic
}

// minFree is the room the memory folder must have: a package of the e2e tier holds about 600 MB of
// fixtures at once and two run together, and a full tmpfs fails the tests it hosts with
// "disk quota exceeded".
const minFree = 2 << 30

// memoryFolder is a folder in memory that tests can write, or "": the user's runtime dir
// (XDG_RUNTIME_DIR, tmpfs under systemd) when it has minFree bytes free. Not /dev/shm: the Landlock
// cage lets a command read all of /dev, so a state home there is visible to the commands the cage
// runs, and the probe tests fail.
func memoryFolder() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	var st syscall.Statfs_t
	if dir == "" || !memoryBacked(dir) || syscall.Access(dir, wOK) != nil || syscall.Statfs(dir, &st) != nil {
		return ""
	}
	if uint64(st.Bavail)*uint64(st.Bsize) < minFree {
		return ""
	}
	return dir
}
