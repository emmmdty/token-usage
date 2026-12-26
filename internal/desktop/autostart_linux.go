//go:build linux

package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/emmmdty/token-usage/internal/fsutil"
)

var linuxAutostartDirOverride string

func linuxAutostartPath() (string, error) {
	if linuxAutostartDirOverride != "" {
		return filepath.Join(linuxAutostartDirOverride, "token-usage.desktop"), nil
	}
	cfgDir := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if cfgDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		cfgDir = filepath.Join(home, ".config")
	}
	return filepath.Join(cfgDir, "autostart", "token-usage.desktop"), nil
}

func platformGetAutostart() AutostartStatus {
	p, err := linuxAutostartPath()
	if err != nil {
		return AutostartStatus{Supported: false}
	}
	_, statErr := os.Stat(p)
	return AutostartStatus{
		Supported: true,
		Enabled:   statErr == nil,
		Path:      p,
	}
}

func platformSetAutostart(enabled bool, exePath string, extraArgs []string) (AutostartStatus, error) {
	p, err := linuxAutostartPath()
	if err != nil {
		return AutostartStatus{Supported: false}, err
	}
	if !enabled {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return AutostartStatus{Supported: true, Path: p}, err
		}
		return AutostartStatus{Supported: true, Enabled: false, Path: p}, nil
	}

	execParts := []string{quoteDesktopArg(exePath)}
	for _, a := range extraArgs {
		if strings.TrimSpace(a) != "" {
			execParts = append(execParts, quoteDesktopArg(a))
		}
	}
	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Version=1.0
Name=Token Usage
Comment=AI coding quota dashboard and safe multi-account manager
Exec=%s
Icon=token-usage
Terminal=false
Categories=Development;Utility;
X-GNOME-Autostart-enabled=true
`, strings.Join(execParts, " "))

	if err := fsutil.WriteFileAtomic(p, []byte(content), 0600); err != nil {
		return AutostartStatus{Supported: true, Path: p}, err
	}
	return AutostartStatus{Supported: true, Enabled: true, Path: p}, nil
}

func quoteDesktopArg(s string) string {
	if strings.ContainsAny(s, " \t\"\\") {
		escaped := strings.ReplaceAll(s, `\`, `\\`)
		escaped = strings.ReplaceAll(escaped, `"`, `\"`)
		return `"` + escaped + `"`
	}
	return s
}
