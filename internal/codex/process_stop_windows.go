//go:build windows

package codex

import (
	"context"
	"os/exec"
	"strconv"
	"time"

	"github.com/emmmdty/token-usage/internal/envutil"
)

func stopProcessGraceful(pid int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "taskkill", "/PID", strconv.Itoa(pid), "/T")
	cmd.Env = envutil.SanitizedEnv(nil)
	if err := cmd.Run(); err != nil {
		// Retry with /F only when graceful close is rejected by console apps.
		cmdForce := exec.CommandContext(ctx, "taskkill", "/PID", strconv.Itoa(pid), "/T", "/F")
		cmdForce.Env = envutil.SanitizedEnv(nil)
		return cmdForce.Run()
	}
	return nil
}
