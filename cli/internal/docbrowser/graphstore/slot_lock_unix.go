//go:build unix

package graphstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

type slotLock struct {
	file *os.File
}

// acquireSlotLock acquires a non-blocking advisory flock in a loop honoring
// ctx so overlapping OpenTruss calls wait cleanly without touching live slots.
func acquireSlotLock(ctx context.Context, path string) (*slotLock, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for {
		fd, err := unix.Open(path, unix.O_RDWR|unix.O_CREAT|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0o600)
		if err != nil {
			return nil, fmt.Errorf("open Truss slot lock %s: %w", path, err)
		}
		f := os.NewFile(uintptr(fd), path)
		st, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("stat Truss slot lock %s: %w", path, err)
		}
		if !st.Mode().IsRegular() {
			_ = f.Close()
			return nil, fmt.Errorf("invalid Truss slot lock %s: expected regular file", path)
		}
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
			_ = f.Close()
			timer := time.NewTimer(25 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
			continue
		}
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("lock Truss slot lock %s: %w", path, err)
		}
		cur, err := os.Lstat(path)
		if err != nil || !os.SameFile(st, cur) {
			_ = f.Close()
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("verify Truss slot lock %s: %w", path, err)
			}
			continue
		}
		return &slotLock{file: f}, nil
	}
}

func (l *slotLock) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	f := l.file
	l.file = nil
	return f.Close()
}
