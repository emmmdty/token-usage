//go:build windows

package auth

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/emmmdty/token-usage/internal/lockfile"
)

var secretsMu sync.Mutex

// withSecretsLock serializes secrets file access within this process and,
// via a lock file next to secrets.enc, across Windows processes too.
func withSecretsLock(fn func() error) error {
	secretsMu.Lock()
	defer secretsMu.Unlock()

	path, err := getEncryptedPath()
	if err != nil {
		return fn()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fn()
	}
	lock, err := lockfile.Acquire(path+".lock", 30*time.Second)
	if err != nil {
		return fn()
	}
	defer func() { _ = lock.Release() }()
	return fn()
}
