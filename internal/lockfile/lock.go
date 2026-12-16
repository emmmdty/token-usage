// Package lockfile provides blocking cross-process advisory locks with a
// timeout. Unlike the fallback locks used for non-critical files, callers
// get an error when a lock cannot be acquired instead of silently continuing
// without mutual exclusion.
package lockfile

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// ErrTimeout is returned when the lock could not be acquired before the
// caller's deadline.
var ErrTimeout = errors.New("timed out waiting for lock")

// Lock is a held file lock.
type Lock struct {
	f *os.File
}

// Acquire locks path exclusively, waiting up to timeout. The lock file is
// created with 0600 permissions when missing.
func Acquire(path string, timeout time.Duration) (*Lock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}

	deadline := time.Now().Add(timeout)
	for {
		err = tryLock(f)
		if err == nil {
			return &Lock{f: f}, nil
		}
		if !isLocked(err) {
			_ = f.Close()
			return nil, err
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, ErrTimeout
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Release unlocks and closes the lock file.
func (l *Lock) Release() error {
	if l == nil || l.f == nil {
		return nil
	}
	unlockErr := unlockFile(l.f)
	closeErr := l.f.Close()
	l.f = nil
	if unlockErr != nil {
		return unlockErr
	}
	return closeErr
}
