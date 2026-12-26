package webui

import (
	"errors"
	"strings"
	"testing"
)

func TestAppWindowCommandWindowsAndLinux(t *testing.T) {
	url := "http://127.0.0.1:41234/#token=abc"

	// Windows prefers Edge --app when installed.
	winEnv := func(k string) string {
		if k == "ProgramFiles(x86)" {
			return `C:\Program Files (x86)`
		}
		return ""
	}
	winExists := func(p string) bool {
		return strings.Contains(p, "msedge.exe")
	}
	name, args := appWindowCommand("windows", url, winEnv, func(string) (string, error) {
		return "", errors.New("not found")
	}, winExists)
	if !strings.Contains(name, "msedge.exe") {
		t.Fatalf("expected msedge.exe, got %q", name)
	}
	if len(args) < 1 || args[0] != "--app="+url {
		t.Fatalf("expected --app=<url>, got %v", args)
	}

	// Linux native prefers google-chrome --app when available.
	linuxName, linuxArgs := appWindowCommand("linux", url, func(string) string { return "" }, func(bin string) (string, error) {
		if bin == "google-chrome" {
			return "/usr/bin/google-chrome", nil
		}
		return "", errors.New("missing")
	}, func(string) bool { return false })
	if linuxName != "/usr/bin/google-chrome" || len(linuxArgs) < 1 || linuxArgs[0] != "--app="+url {
		t.Fatalf("unexpected linux app window command: %q %v", linuxName, linuxArgs)
	}

	// Linux without Chromium falls back cleanly to xdg-open.
	fbName, fbArgs := appWindowCommand("linux", url, func(string) string { return "" }, func(string) (string, error) {
		return "", errors.New("missing")
	}, func(string) bool { return false })
	if fbName != "xdg-open" || len(fbArgs) != 1 || fbArgs[0] != url {
		t.Fatalf("unexpected fallback: %q %v", fbName, fbArgs)
	}
}
