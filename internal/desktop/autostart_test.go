//go:build linux

package desktop

import (
	"os"
	"strings"
	"testing"
)

func TestLinuxAutostartRoundTrip(t *testing.T) {
	dir := t.TempDir()
	orig := linuxAutostartDirOverride
	linuxAutostartDirOverride = dir
	t.Cleanup(func() { linuxAutostartDirOverride = orig })

	st := GetAutostartStatus()
	if !st.Supported || st.Enabled {
		t.Fatalf("initial status = %+v, want Supported=true Enabled=false", st)
	}

	st, err := platformSetAutostart(true, "/usr/bin/token-usage-desktop", []string{"--minimized"})
	if err != nil {
		t.Fatalf("enable autostart: %v", err)
	}
	if !st.Enabled {
		t.Fatalf("expected Enabled=true, got %+v", st)
	}
	raw, err := os.ReadFile(st.Path)
	if err != nil {
		t.Fatalf("read desktop file: %v", err)
	}
	if !strings.Contains(string(raw), "Exec=/usr/bin/token-usage-desktop --minimized") {
		t.Errorf("unexpected desktop file content:\n%s", raw)
	}

	st2, err := platformSetAutostart(false, "/usr/bin/token-usage-desktop", nil)
	if err != nil {
		t.Fatalf("disable autostart: %v", err)
	}
	if st2.Enabled {
		t.Fatalf("expected Enabled=false, got %+v", st2)
	}
}
