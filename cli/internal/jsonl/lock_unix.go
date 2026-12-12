//go:build !windows

package jsonl

import (
	"os"
	"syscall"
)

// NoFollow makes os.OpenFile refuse a link.
const NoFollow = syscall.O_NOFOLLOW

func tryLockFile(f *os.File) error {
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if err == syscall.EWOULDBLOCK || err == syscall.EAGAIN {
			return errLockHeld
		}
		return err
	}
	return nil
}

func unlockFile(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
