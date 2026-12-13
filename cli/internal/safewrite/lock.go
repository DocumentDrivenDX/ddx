package safewrite

import (
	"errors"
	"os"
)

var errLockHeld = errors.New("file lock held")

// TryLock takes the advisory lock on f without waiting. It reports held when
// another process or open file has it. Closing f releases the lock.
func TryLock(f *os.File) (held bool, err error) {
	err = tryLockFile(f)
	if errors.Is(err, errLockHeld) {
		return true, nil
	}
	return false, err
}
