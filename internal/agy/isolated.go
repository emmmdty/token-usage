package agy

import (
	"path/filepath"
	"runtime"
)

// IsolatedEnv returns environment overrides that keep the official agy CLI
// inside a caller-owned isolated home. On native Windows, the SSH marker
// forces the CLI's file-backed token mode (and manual code sign-in) instead of
// the user's global Windows Credential Manager.
func IsolatedEnv(home string) map[string]string {
	overrides := map[string]string{
		"HOME":            home,
		"USERPROFILE":     home,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_CACHE_HOME":  filepath.Join(home, ".cache"),
		"XDG_DATA_HOME":   filepath.Join(home, ".local", "share"),
	}
	if runtime.GOOS == "windows" {
		overrides["SSH_CONNECTION"] = "127.0.0.1 1 127.0.0.1 22"
		overrides["SSH_CLIENT"] = "127.0.0.1 1 22"
		overrides["SSH_TTY"] = "token-usage-agy-profile"
		overrides["APPDATA"] = filepath.Join(home, "AppData", "Roaming")
		overrides["LOCALAPPDATA"] = filepath.Join(home, "AppData", "Local")
	}
	return overrides
}
