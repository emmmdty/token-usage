//go:build !windows

package codex

import (
	"context"
	"os/exec"
)

func newPlatformCodexCommand(ctx context.Context, bin string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, bin, args...)
}
