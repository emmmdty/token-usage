package config

import (
	"os"
	"path/filepath"
	"testing"
)

func isolateHome(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	return home
}

func TestClaudeCredentialPathHonorsConfigDir(t *testing.T) {
	home := isolateHome(t)
	if got, want := ClaudeCredentialPath(home), filepath.Join(home, ".claude", ".credentials.json"); got != want {
		t.Errorf("default = %q, want %q", got, want)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "/custom/claude")
	if got, want := ClaudeCredentialPath(home), filepath.Join("/custom/claude", ".credentials.json"); got != want {
		t.Errorf("CLAUDE_CONFIG_DIR = %q, want %q", got, want)
	}
	// A different (e.g. Windows) home must not inherit the current session's
	// override.
	if got, want := ClaudeCredentialPath("/mnt/c/Users/other"), filepath.Join("/mnt/c/Users/other", ".claude", ".credentials.json"); got != want {
		t.Errorf("other home = %q, want %q", got, want)
	}
}

func TestCodexAuthPathHonorsHome(t *testing.T) {
	home := isolateHome(t)
	if got, want := CodexAuthPath(home), filepath.Join(home, ".codex", "auth.json"); got != want {
		t.Errorf("default = %q, want %q", got, want)
	}
	t.Setenv("CODEX_HOME", "/custom/codex")
	if got, want := CodexAuthPath(home), filepath.Join("/custom/codex", "auth.json"); got != want {
		t.Errorf("CODEX_HOME = %q, want %q", got, want)
	}
	if got, want := CodexAuthPath("/mnt/c/Users/other"), filepath.Join("/mnt/c/Users/other", ".codex", "auth.json"); got != want {
		t.Errorf("other home = %q, want %q", got, want)
	}
}

func TestOpenCodeAuthPathPrefersXDGWhenFileExists(t *testing.T) {
	home := isolateHome(t)
	defaultPath := filepath.Join(home, ".local", "share", "opencode", "auth.json")
	xdgDir := filepath.Join(t.TempDir(), "xdg")
	xdgPath := filepath.Join(xdgDir, "opencode", "auth.json")
	t.Setenv("XDG_DATA_HOME", xdgDir)

	if err := os.MkdirAll(filepath.Dir(defaultPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(defaultPath, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := OpenCodeAuthPath(home); got != defaultPath {
		t.Errorf("without XDG file = %q, want default %q", got, defaultPath)
	}

	if err := os.MkdirAll(filepath.Dir(xdgPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(xdgPath, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := OpenCodeAuthPath(home); got != xdgPath {
		t.Errorf("with XDG file = %q, want %q", got, xdgPath)
	}
}
