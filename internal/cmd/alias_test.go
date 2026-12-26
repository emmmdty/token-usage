package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only the tool-installed alias line (plus its marker comment) may be
// removed; a user's own "alias tu=..." must survive an uninstall.
func TestRemoveAliasKeepsUserAlias(t *testing.T) {
	rc := filepath.Join(t.TempDir(), ".zshrc")
	original := "export EDITOR=vim\n" +
		"alias tu='my-custom-thing'\n" +
		"\n" +
		"# token-usage alias\n" +
		"alias tu='token-usage'\n"
	if err := os.WriteFile(rc, []byte(original), 0644); err != nil {
		t.Fatalf("failed to write rc file: %v", err)
	}

	if err := removeAlias(rc, "tu"); err != nil {
		t.Fatalf("removeAlias failed: %v", err)
	}

	data, err := os.ReadFile(rc)
	if err != nil {
		t.Fatalf("failed to read rc file: %v", err)
	}
	got := string(data)

	if !strings.Contains(got, "alias tu='my-custom-thing'") {
		t.Errorf("user's own alias line was removed; result:\n%s", got)
	}
	if !strings.Contains(got, "export EDITOR=vim") {
		t.Errorf("unrelated line lost; result:\n%s", got)
	}
	if strings.Contains(got, "alias tu='token-usage'") || strings.Contains(got, "# token-usage alias") {
		t.Errorf("tool-installed alias or marker comment remains; result:\n%s", got)
	}
}

// Uninstall modifies a user file: it must leave a backup of the original
// content next to the rc file.
func TestRemoveAliasWritesBackup(t *testing.T) {
	rc := filepath.Join(t.TempDir(), ".bashrc")
	original := "# token-usage alias\nalias tu='token-usage'\n"
	if err := os.WriteFile(rc, []byte(original), 0644); err != nil {
		t.Fatalf("failed to write rc file: %v", err)
	}

	if err := removeAlias(rc, "tu"); err != nil {
		t.Fatalf("removeAlias failed: %v", err)
	}

	backup, err := os.ReadFile(rc + ".tu-bak")
	if err != nil {
		t.Fatalf("expected a backup file next to the rc file: %v", err)
	}
	if string(backup) != original {
		t.Errorf("backup content mismatch: %q", string(backup))
	}
}

func TestAliasCommandsUnsupportedOnWindows(t *testing.T) {
	origGOOS := goos
	goos = "windows"
	t.Cleanup(func() { goos = origGOOS })
	t.Setenv("HOME", t.TempDir())

	if err := aliasInstallCmd.RunE(aliasInstallCmd, []string{}); err == nil {
		t.Error("install: expected a not-supported error on windows")
	}
	if err := aliasUninstallCmd.RunE(aliasUninstallCmd, []string{}); err == nil {
		t.Error("uninstall: expected a not-supported error on windows")
	}
}

func TestRcFileForShell(t *testing.T) {
	home := string(filepath.Separator) + filepath.Join("home", "u")
	tests := []struct {
		shell string
		want  string
	}{
		{"/usr/bin/zsh", filepath.Join(home, ".zshrc")},
		{"/bin/zsh", filepath.Join(home, ".zshrc")},
		{"/bin/bash", filepath.Join(home, ".bashrc")},
		{"/usr/bin/fish", filepath.Join(home, ".bashrc")},
		{"", filepath.Join(home, ".bashrc")},
	}
	for _, tt := range tests {
		if got := rcFileFor(tt.shell, home); got != tt.want {
			t.Errorf("rcFileFor(%q) = %q, want %q", tt.shell, got, tt.want)
		}
	}
}

func TestToolAliasExists(t *testing.T) {
	dir := t.TempDir()
	foreign := filepath.Join(dir, "foreign")
	if err := os.WriteFile(foreign, []byte("alias tu='my-custom-thing'\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if toolAliasExists(foreign, "tu") {
		t.Error("a user-owned alias must not be treated as a tool alias")
	}

	tool := filepath.Join(dir, "tool")
	if err := os.WriteFile(tool, []byte("# token-usage alias\nalias tu='token-usage'\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if !toolAliasExists(tool, "tu") {
		t.Error("expected the token-usage alias to be recognized")
	}
}

func TestRemoveAliasPreservesLongLines(t *testing.T) {
	rc := filepath.Join(t.TempDir(), ".bashrc")
	longLine := "#" + strings.Repeat("x", 70000)
	original := "# token-usage alias\nalias tu='token-usage'\n" + longLine + "\nexport KEEP_ME=1\n"
	if err := os.WriteFile(rc, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	if !toolAliasExists(rc, "tu") || !aliasExists(rc, "tu") {
		t.Fatal("alias detection failed with a long rc line")
	}
	if err := removeAlias(rc, "tu"); err != nil {
		t.Fatalf("removeAlias failed: %v", err)
	}
	data, err := os.ReadFile(rc)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.Contains(got, longLine) || !strings.Contains(got, "export KEEP_ME=1") {
		t.Fatalf("long line or trailing content was dropped (len=%d)", len(got))
	}
	if strings.Contains(got, "alias tu='token-usage'") || strings.Contains(got, "# token-usage alias") {
		t.Fatalf("tool alias was not removed: %q", got[:min(len(got), 80)])
	}
}

func TestRemoveAliasPreservesCommentsIfBlocksAndRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	rc := filepath.Join(dir, ".bashrc")
	original := "# alias tu='token-usage'\n" +
		"if command -v token-usage >/dev/null; then\n" +
		"  alias tu='token-usage'\n" +
		"fi\n" +
		"alias tu='token-usage' && export FOO=1\n" +
		"# token-usage alias\n" +
		"alias tu='token-usage'\n"
	if err := os.WriteFile(rc, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := removeAlias(rc, "tu"); err != nil {
		t.Fatalf("removeAlias: %v", err)
	}
	data, err := os.ReadFile(rc)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, keep := range []string{
		"# alias tu='token-usage'",
		"  alias tu='token-usage'",
		"alias tu='token-usage' && export FOO=1",
	} {
		if !strings.Contains(got, keep) {
			t.Errorf("unrelated shell line %q was unexpectedly removed:\n%s", keep, got)
		}
	}
	if strings.Contains(got, "# token-usage alias") {
		t.Errorf("marker comment was not removed:\n%s", got)
	}

	target := filepath.Join(dir, "real-rc")
	if err := os.WriteFile(target, []byte("export SAFE=1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link-rc")
	if err := os.Symlink(target, link); err == nil {
		if err := appendAliasAtomic(link, true); err == nil {
			t.Fatal("appendAliasAtomic must refuse symlink rcFile")
		}
		if err := removeAlias(link, "tu"); err == nil {
			t.Fatal("removeAlias must refuse symlink rcFile")
		}
	}
}
