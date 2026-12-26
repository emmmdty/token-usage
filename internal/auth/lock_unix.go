//go:build !windows

package auth

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/emmmdty/token-usage/internal/lockfile"
)

var secretsMu sync.Mutex

// withSecretsLock runs fn while holding an in-process mutex and a cross-process
// exclusive lock file next to secrets.enc. Lock errors are propagated rather
// than silently running unlocked and risking clobbered secrets.
func withSecretsLock(fn func() error) error {
	secretsMu.Lock()
	defer secretsMu.Unlock()

	path, err := getEncryptedPath()
	if err != nil {
		return err
	}

	lockPath := path + ".lock"
	if err := os.MkdirAll(filepath.Dir(lockPath), 0700); err != nil {
		return err
	}

	lock, err := lockfile.Acquire(lockPath, 30*time.Second)
	if err != nil {
		return fmt.Errorf("acquire secrets lock: %w", err)
	}
	defer func() { _ = lock.Release() }()

	return fn()
}
