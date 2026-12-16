//go:build windows

package codex

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

func newPlatformCodexCommand(ctx context.Context, bin string, args ...string) *exec.Cmd {
	lower := strings.ToLower(bin)
	if strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat") {
		cmdExe := os.Getenv("ComSpec")
		if cmdExe == "" {
			cmdExe = "cmd.exe"
		}
		cmd := exec.CommandContext(ctx, cmdExe)
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: windowsCmdLine(cmdExe, bin, args)}
		return cmd
	}
	return exec.CommandContext(ctx, bin, args...)
}

// windowsCmdLine builds a command line for cmd.exe /d /s /c. Passing it
// through SysProcAttr.CmdLine avoids Go's CommandLineToArgvW double-escaping,
// which breaks quoted .cmd/.bat paths.
func windowsCmdLine(cmdExe, bin string, args []string) string {
	quote := func(s string) string {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	var b strings.Builder
	b.WriteString(quote(cmdExe))
	b.WriteString(" /d /s /c ")
	// cmd /S /C strips the outermost quote pair, so an extra pair wraps the
	// whole program + arguments command.
	b.WriteByte('"')
	b.WriteString(quote(bin))
	for _, a := range args {
		b.WriteByte(' ')
		b.WriteString(quote(a))
	}
	b.WriteByte('"')
	return b.String()
}
