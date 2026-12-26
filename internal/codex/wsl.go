package codex

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/fsutil"
	"github.com/emmmdty/token-usage/internal/i18n"
)

const maxWindowsAuthFiles = 64

type localAuthRef struct {
	Name         string
	RefreshToken string
	Paths        []string
}

func isWSLEnv() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	return os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != ""
}

func isRegularDirNoFollow(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeSymlink == 0 && info.IsDir()
}

func isRegularFileNoFollow(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeSymlink == 0 && info.Mode().IsRegular() && info.Size() > 0 && info.Size() <= maxDiscoverFileSize
}

// defaultWindowsAuthSources returns Windows-side Codex auth file paths to
// inspect read-only when running inside WSL. Symlinks and system profiles are
// skipped and the result is bounded.
func defaultWindowsAuthSources() []string {
	if !isWSLEnv() {
		return nil
	}
	homes, err := filepath.Glob("/mnt/c/Users/*")
	if err != nil {
		return nil
	}
	sort.Strings(homes)
	var paths []string
	addIfRegular := func(p string) bool {
		if len(paths) >= maxWindowsAuthFiles {
			return false
		}
		if isRegularFileNoFollow(p) {
			paths = append(paths, p)
		}
		return len(paths) < maxWindowsAuthFiles
	}
	for _, home := range homes {
		base := strings.ToLower(filepath.Base(home))
		if base == "public" || base == "default" || base == "default user" || base == "all users" {
			continue
		}
		if !isRegularDirNoFollow(home) {
			continue
		}
		codexDir := filepath.Join(home, ".codex")
		if isRegularDirNoFollow(codexDir) {
			if !addIfRegular(filepath.Join(codexDir, "auth.json")) {
				return paths
			}
		}
		storeAccountsDir := filepath.Join(home, ".config", "token-usage", "codex", "accounts")
		if isRegularDirNoFollow(storeAccountsDir) {
			entries, readErr := os.ReadDir(storeAccountsDir)
			if readErr == nil {
				for _, entry := range entries {
					if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
						continue
					}
					if !strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
						continue
					}
					if !addIfRegular(filepath.Join(storeAccountsDir, entry.Name())) {
						return paths
					}
				}
			}
		}
	}
	return paths
}

// wslSharedRefreshWarnings checks Windows-side Codex auth files (read-only)
// for refresh tokens identical to local WSL accounts. OpenAI rotates refresh
// tokens on use and revokes the entire token family when a spent token is
// reused across environments.
func (m *Manager) wslSharedRefreshWarnings(local []localAuthRef) []string {
	if len(local) == 0 || m.WindowsAuthSources == nil {
		return nil
	}
	byRefresh := map[string][]string{}
	localPaths := map[string]bool{}
	if p := cleanAbs(m.ActivePath); p != "" {
		localPaths[p] = true
	}
	for _, ref := range local {
		for _, p := range ref.Paths {
			if cp := cleanAbs(p); cp != "" {
				localPaths[cp] = true
			}
		}
		if ref.RefreshToken == "" {
			continue
		}
		byRefresh[ref.RefreshToken] = append(byRefresh[ref.RefreshToken], ref.Name)
	}
	if len(byRefresh) == 0 {
		return nil
	}

	winPaths := m.WindowsAuthSources()
	if len(winPaths) == 0 {
		return nil
	}
	seenWin := map[string]bool{}
	seenWarn := map[string]bool{}
	var warnings []string
	for _, rawPath := range winPaths {
		winPath := cleanAbs(rawPath)
		if winPath == "" || seenWin[winPath] || localPaths[winPath] {
			continue
		}
		seenWin[winPath] = true
		data, err := fsutil.ReadRegularNoFollow(winPath, maxDiscoverFileSize)
		if err != nil {
			continue
		}
		doc, err := ParseAuth(data)
		if err != nil || !doc.HasRefreshToken() {
			continue
		}
		names, ok := byRefresh[doc.RefreshToken]
		if !ok {
			continue
		}
		for _, name := range names {
			key := name + "|" + winPath
			if seenWarn[key] {
				continue
			}
			seenWarn[key] = true
			warnings = append(warnings, i18n.T("codex.warning.wsl_shared_refresh", display.MaskAccount(name), winPath))
		}
	}
	sort.Strings(warnings)
	return warnings
}
