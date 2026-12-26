// Package webui serves the embedded local browser UI and mounts the
// application's JSON API behind loopback, host, origin and token checks.
package webui

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/emmmdty/token-usage/internal/envutil"
)

// OpenBrowser launches the user's default browser for url without waiting for
// the browser process to exit. It returns only process-start errors.
func OpenBrowser(url string) error {
	name, args := browserCommand(runtime.GOOS, url, os.Getenv, exec.LookPath)
	return startDetached(name, args)
}

// OpenAppWindow launches url in a standalone chromeless browser app window
// (Edge/Chrome --app=<url>) when available on Windows or Linux, falling back
// to the default browser otherwise.
func OpenAppWindow(url string) error {
	name, args := appWindowCommand(runtime.GOOS, url, os.Getenv, exec.LookPath, fileExists)
	return startDetached(name, args)
}

func startDetached(name string, args []string) error {
	cmd := exec.Command(name, args...)
	cmd.Env = envutil.SanitizedEnv(nil)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// appWindowCommand prefers a Chromium-based browser in standalone --app mode
// so the local dashboard feels like a native desktop window, falling back to
// browserCommand when no compatible browser binary is found.
func appWindowCommand(
	goos, url string,
	getenv func(string) string,
	findExec func(string) (string, error),
	exists func(string) bool,
) (string, []string) {
	switch goos {
	case "windows":
		for _, p := range windowsAppBrowserCandidates(getenv) {
			if exists(p) {
				return p, []string{"--app=" + url, "--new-window"}
			}
		}
		for _, bin := range []string{"msedge.exe", "chrome.exe"} {
			if p, err := findExec(bin); err == nil && p != "" {
				return p, []string{"--app=" + url, "--new-window"}
			}
		}
		return browserCommand(goos, url, getenv, findExec)
	case "linux":
		if getenv("WSL_DISTRO_NAME") == "" && getenv("WSL_INTEROP") == "" {
			for _, bin := range []string{
				"google-chrome",
				"google-chrome-stable",
				"chromium",
				"chromium-browser",
				"microsoft-edge",
				"microsoft-edge-stable",
				"brave-browser",
			} {
				if p, err := findExec(bin); err == nil && p != "" {
					return p, []string{"--app=" + url, "--new-window"}
				}
			}
		}
		return browserCommand(goos, url, getenv, findExec)
	default:
		return browserCommand(goos, url, getenv, findExec)
	}
}

func windowsAppBrowserCandidates(getenv func(string) string) []string {
	var out []string
	add := func(base string, rel ...string) {
		if base == "" {
			return
		}
		parts := append([]string{base}, rel...)
		out = append(out, filepath.Join(parts...))
	}
	pf86 := getenv("ProgramFiles(x86)")
	pf := getenv("ProgramFiles")
	localApp := getenv("LOCALAPPDATA")
	add(pf86, "Microsoft", "Edge", "Application", "msedge.exe")
	add(pf, "Microsoft", "Edge", "Application", "msedge.exe")
	add(pf, "Google", "Chrome", "Application", "chrome.exe")
	add(pf86, "Google", "Chrome", "Application", "chrome.exe")
	add(localApp, "Google", "Chrome", "Application", "chrome.exe")
	return out
}

// browserCommand selects the platform launcher. It is kept separate from
// OpenBrowser so tests can verify command construction without starting a
// process or opening a real browser.
func browserCommand(
	goos, url string,
	getenv func(string) string,
	findExec func(string) (string, error),
) (string, []string) {
	switch goos {
	case "windows":
		return "rundll32.exe", []string{"url.dll,FileProtocolHandler", url}
	case "darwin":
		return "open", []string{url}
	}

	if getenv("WSL_DISTRO_NAME") != "" || getenv("WSL_INTEROP") != "" {
		if _, err := findExec("wslview"); err == nil {
			return "wslview", []string{url}
		}
		if _, err := findExec("cmd.exe"); err == nil {
			return "cmd.exe", []string{"/c", "start", "", url}
		}
	}
	return "xdg-open", []string{url}
}
