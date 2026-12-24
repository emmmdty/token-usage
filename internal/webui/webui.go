// Package webui serves the embedded local browser UI and mounts the
// application's JSON API behind loopback, host, origin and token checks.
package webui

import (
	"os"
	"os/exec"
	"runtime"

	"github.com/emmmdty/token-usage/internal/envutil"
)

// OpenBrowser launches the user's default browser for url without waiting for
// the browser process to exit. It returns only process-start errors.
func OpenBrowser(url string) error {
	name, args := browserCommand(runtime.GOOS, url, os.Getenv, exec.LookPath)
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
