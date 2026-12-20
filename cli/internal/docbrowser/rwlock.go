package docbrowser

import (
	"context"
	"sync"
)

// rwLock is a writer-preferring read/write lock whose blocking Lock and RLock
// calls honor context cancellation and deadlines.
type rwLock struct {
	mu      sync.Mutex
	readers int
	writer  bool
	waiting int
	changed chan struct{}
}

func (l *rwLock) signalLocked() chan struct{} {
	if l.changed == nil {
		l.changed = make(chan struct{})
	}
	return l.changed
}

func (l *rwLock) broadcastLocked() {
	if l.changed != nil {
		close(l.changed)
		l.changed = nil
	}
}

func (l *rwLock) RLock(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	l.mu.Lock()
	for l.writer || l.waiting > 0 {
		if err := ctx.Err(); err != nil {
			l.mu.Unlock()
			return err
		}
		ch := l.signalLocked()
		l.mu.Unlock()
		select {
		case <-ch:
			l.mu.Lock()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		l.mu.Unlock()
		return err
	}
	l.readers++
	l.mu.Unlock()
	return nil
}

func (l *rwLock) RUnlock() {
	l.mu.Lock()
	l.readers--
	if l.readers == 0 {
		l.broadcastLocked()
	}
	l.mu.Unlock()
}

func (l *rwLock) Lock(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	l.mu.Lock()
	l.waiting++
	for l.writer || l.readers > 0 {
		if err := ctx.Err(); err != nil {
			l.waiting--
			if l.waiting == 0 && !l.writer {
				l.broadcastLocked()
			}
			l.mu.Unlock()
			return err
		}
		ch := l.signalLocked()
		l.mu.Unlock()
		select {
		case <-ch:
			l.mu.Lock()
		case <-ctx.Done():
			l.mu.Lock()
			l.waiting--
			if l.waiting == 0 && !l.writer {
				l.broadcastLocked()
			}
			l.mu.Unlock()
			return ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		l.waiting--
		if l.waiting == 0 && !l.writer {
			l.broadcastLocked()
		}
		l.mu.Unlock()
		return err
	}
	l.waiting--
	l.writer = true
	l.mu.Unlock()
	return nil
}

func (l *rwLock) Unlock() {
	l.mu.Lock()
	l.writer = false
	l.broadcastLocked()
	l.mu.Unlock()
}

func (l *rwLock) TryLock() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.writer || l.readers > 0 {
		return false
	}
	l.writer = true
	return true
}
