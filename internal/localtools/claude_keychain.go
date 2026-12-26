package localtools

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"runtime"
	"time"

	"github.com/emmmdty/token-usage/internal/envutil"
)

// readClaudeKeychain is a variable so tests can disable the macOS Keychain
// probe without touching a developer's real login.
var readClaudeKeychain = readClaudeKeychainImpl

// readClaudeKeychainImpl reads the Claude Code credential item from the macOS
// login Keychain. The item stores the same JSON shape as
// ~/.claude/.credentials.json.
func readClaudeKeychainImpl() ([]byte, error) {
	if runtime.GOOS != "darwin" {
		return nil, errors.New("macOS Keychain is only available on darwin")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(
		ctx,
		"security", "find-generic-password",
		"-s", "Claude Code-credentials",
		"-w",
	)
	cmd.Env = envutil.SanitizedEnv(nil)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return bytes.TrimSpace(out), nil
}
