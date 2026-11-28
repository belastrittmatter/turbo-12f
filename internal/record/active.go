package record

import (
	"path/filepath"
	"syscall"
)

func (h Home) ActiveLockPath() string {
	return filepath.Join(h.Dir, "active.lock")
}

func (h Home) AcquireActivity() (func(), error) {
	return acquireFlock(h.ActiveLockPath(), syscall.LOCK_SH, true)
}

func (h Home) WithActivity(fn func() error) error {
	release, err := h.AcquireActivity()
	if err != nil {
		return err
	}
	defer release()
	return fn()
}

func (h Home) TryExclusiveActivity() (release func(), busy bool, err error) {
	return tryFlock(h.ActiveLockPath(), syscall.LOCK_EX)
}
