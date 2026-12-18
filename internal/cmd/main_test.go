package cmd

import (
	"os"
	"testing"
)

// TestMain keeps the cmd-layer tests off the real system keyring: probing
// it (SecItemAdd on macOS, Secret Service on Linux) can block or prompt in
// CI and on developer machines. With the variable set, credential
// operations deterministically use the encrypted-file backend.
func TestMain(m *testing.M) {
	_ = os.Setenv("TOKEN_USAGE_KEYRING_DISABLED", "1")
	// Default all external-CLI probes to "not installed" so tests are
	// deterministic on developer machines (which may have agy/codex/arkcli)
	// and on clean CI runners. Individual tests override these variables.
	antigravityAvailable = func() bool { return false }
	arkcliAvailable = func() bool { return false }
	bailianAvailable = func() bool { return false }
	os.Exit(m.Run())
}
