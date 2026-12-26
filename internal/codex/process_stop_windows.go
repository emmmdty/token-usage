//go:build windows

package codex

import (
	"context"
	"errors"
	"os/exec"
	"strconv"
	"time"

	"github.com/emmmdty/token-usage/internal/envutil"
)

func isTaskkillNotFound(err error) bool {
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && exitErr.ExitCode() == 128
}

func stopProcessGraceful(pid int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "taskkill", "/PID", strconv.Itoa(pid), "/T")
	cmd.Env = envutil.SanitizedEnv(nil)
	if err := cmd.Run(); err != nil {
		if isTaskkillNotFound(err) {
			return nil
		}
		// Give the forced fallback its own fresh timeout context.
		ctxForce, cancelForce := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelForce()
		cmdForce := exec.CommandContext(ctxForce, "taskkill", "/PID", strconv.Itoa(pid), "/T", "/F")
		cmdForce.Env = envutil.SanitizedEnv(nil)
		if ferr := cmdForce.Run(); ferr != nil && !isTaskkillNotFound(ferr) {
			return ferr
		}
	}
	return nil
}
