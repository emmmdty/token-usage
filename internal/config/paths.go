package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// expandUserPath expands a leading ~/ (or ~\) to the user's home directory.
func expandUserPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return path
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// sameHome reports whether home is the current user's home directory. Env
// overrides (CLAUDE_CONFIG_DIR, CODEX_HOME, XDG_DATA_HOME) only apply to the
// current home: a Windows profile scanned from WSL must resolve its own files.
func sameHome(home string) bool {
	current, err := os.UserHomeDir()
	if err != nil || current == "" || home == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(current), filepath.Clean(home))
	}
	return filepath.Clean(current) == filepath.Clean(home)
}

func envDirForHome(home, key string) string {
	if !sameHome(home) {
		return ""
	}
	return os.Getenv(key)
}

// ClaudeCredentialPath returns the Claude Code credentials file, honoring
// CLAUDE_CONFIG_DIR for the current home.
func ClaudeCredentialPath(home string) string {
	if dir := envDirForHome(home, "CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, ".credentials.json")
	}
	return filepath.Join(home, ".claude", ".credentials.json")
}

// CodexAuthPath returns the Codex CLI auth file, honoring CODEX_HOME for the
// current home.
func CodexAuthPath(home string) string {
	if dir := envDirForHome(home, "CODEX_HOME"); dir != "" {
		return filepath.Join(dir, "auth.json")
	}
	return filepath.Join(home, ".codex", "auth.json")
}

// OpenCodeAuthPaths returns every location OpenCode may store auth.json in,
// most specific first (XDG_DATA_HOME, then the default data dir).
func OpenCodeAuthPaths(home string) []string {
	var paths []string
	if dir := envDirForHome(home, "XDG_DATA_HOME"); dir != "" {
		paths = append(paths, filepath.Join(dir, "opencode", "auth.json"))
	}
	paths = append(paths, filepath.Join(home, ".local", "share", "opencode", "auth.json"))
	return paths
}

// OpenCodeAuthPath returns the auth.json path that exists, falling back to the
// most specific candidate so error messages point at the expected location.
func OpenCodeAuthPath(home string) string {
	paths := OpenCodeAuthPaths(home)
	for _, path := range paths {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return paths[0]
}
