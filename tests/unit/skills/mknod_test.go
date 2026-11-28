package skills

import (
	"runtime"
	"syscall"
)

func mkfifo(path string) error { return syscall.Mkfifo(path, 0o600) }

// mknodChar makes a character device node (/dev/null's numbers), which needs privilege.
func mknodChar(path string) error {
	dev := 1<<8 | 3 // major 1, minor 3, as Linux encodes a device number
	if runtime.GOOS == "darwin" {
		dev = 1<<24 | 3
	}
	return syscall.Mknod(path, syscall.S_IFCHR|0o600, dev)
}
