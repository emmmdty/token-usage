//go:build !windows

package codex

import (
	"errors"
	"syscall"
)

func stopProcessGraceful(pid int) error {
	err := syscall.Kill(pid, syscall.SIGTERM)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
