package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
)

func TestPreScanLangFlag(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--lang", "zh", "provider", "list"}, "zh"},
		{[]string{"provider", "list", "--lang=zh"}, "zh"},
		{[]string{"--lang=en", "--help"}, "en"},
		{[]string{"--", "--lang", "zh"}, ""},
		{[]string{"provider", "list"}, ""},
		{[]string{"--lang"}, ""},
	}
	for _, tc := range cases {
		if got := preScanLangFlag(tc.args); got != tc.want {
			t.Errorf("preScanLangFlag(%v) = %q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestLangCmd_NoArgs(t *testing.T) {
	t.Setenv("LANG", "en_US.UTF-8")
	i18n.SetLanguage("en")

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")
	_, _ = config.LoadOrCreateConfig(configPath)

	origGetConfigPath := getConfigPath
	getConfigPath = func() (string, error) { return configPath, nil }
	defer func() {
		getConfigPath = origGetConfigPath
		i18n.SetLanguage("en")
	}()

	rootCmd.SetArgs([]string{"lang"})
	buf := captureOutput(t, func() {
		_ = rootCmd.Execute()
	})
	if !strings.Contains(buf, "Current language: en") {
		t.Errorf("expected 'Current language: en', got: %s", buf)
	}
}

func TestLangCmd_SetZh(t *testing.T) {
	t.Setenv("LANG", "en_US.UTF-8")
	i18n.SetLanguage("en")

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")
	_, _ = config.LoadOrCreateConfig(configPath)

	origGetConfigPath := getConfigPath
	getConfigPath = func() (string, error) { return configPath, nil }
	defer func() {
		getConfigPath = origGetConfigPath
		i18n.SetLanguage("en")
	}()

	rootCmd.SetArgs([]string{"lang", "zh"})
	buf := captureOutput(t, func() {
		_ = rootCmd.Execute()
	})

	cfg, err := config.LoadOrCreateConfig(configPath)
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	if cfg.Language != "zh" {
		t.Errorf("expected config language 'zh', got %q", cfg.Language)
	}
	if !strings.Contains(buf, "中文") {
		t.Errorf("expected Chinese confirmation, got: %s", buf)
	}
}

func TestLangCmd_SetEn(t *testing.T) {
	t.Setenv("LANG", "en_US.UTF-8")
	i18n.SetLanguage("en")

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")
	cfg, _ := config.LoadOrCreateConfig(configPath)
	cfg.Language = "zh"
	_ = config.SaveConfig(cfg, configPath)

	origGetConfigPath := getConfigPath
	getConfigPath = func() (string, error) { return configPath, nil }
	defer func() {
		getConfigPath = origGetConfigPath
		i18n.SetLanguage("en")
	}()

	rootCmd.SetArgs([]string{"lang", "en"})
	buf := captureOutput(t, func() {
		_ = rootCmd.Execute()
	})

	cfg, err := config.LoadOrCreateConfig(configPath)
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	if cfg.Language != "en" {
		t.Errorf("expected config language 'en', got %q", cfg.Language)
	}
	if !strings.Contains(buf, "Language switched to English") {
		t.Errorf("expected English confirmation, got: %s", buf)
	}
}

func TestLangCmd_InvalidLang(t *testing.T) {
	t.Setenv("LANG", "en_US.UTF-8")
	i18n.SetLanguage("en")

	rootCmd.SetArgs([]string{"lang", "fr"})
	err := rootCmd.Execute()
	if err == nil {
		t.Error("expected error for invalid language")
	}
	if !strings.Contains(err.Error(), "unsupported language") && !strings.Contains(err.Error(), "不支持的语言") {
		t.Errorf("expected 'unsupported language' error, got: %v", err)
	}
}

func TestLangCmd_Alias(t *testing.T) {
	t.Setenv("LANG", "en_US.UTF-8")
	i18n.SetLanguage("en")

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")
	_, _ = config.LoadOrCreateConfig(configPath)

	origGetConfigPath := getConfigPath
	getConfigPath = func() (string, error) { return configPath, nil }
	defer func() {
		getConfigPath = origGetConfigPath
		i18n.SetLanguage("en")
	}()

	rootCmd.SetArgs([]string{"language"})
	buf := captureOutput(t, func() {
		_ = rootCmd.Execute()
	})
	if !strings.Contains(buf, "Current language: en") {
		t.Errorf("expected 'Current language: en' via alias, got: %s", buf)
	}
}

// Subcommand help must use its full command path key (cmd.provider.list),
// not just the leaf name (cmd.list). This used to replace every nested
// command's help with the literal missing-key string.
func TestRefreshCmdUsesFullCommandPath(t *testing.T) {
	i18n.SetLanguage("en")
	defer i18n.SetLanguage("en")

	refreshCmd(providerListCmd)
	if strings.Contains(providerListCmd.Long, "cmd.list.long") {
		t.Fatalf("nested help still rendered the literal key: %q", providerListCmd.Long)
	}
	if !strings.Contains(providerListCmd.Long, "List configured providers") {
		t.Errorf("provider list help not translated: %q", providerListCmd.Long)
	}

	// Commands without a .long translation keep their hardcoded text
	// instead of showing a missing-key placeholder.
	before := versionCmd.Long
	refreshCmd(versionCmd)
	if versionCmd.Long != before {
		t.Errorf("version long help changed from %q to %q", before, versionCmd.Long)
	}
}

func captureOutput(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	fn()

	_ = w.Close()
	os.Stdout = old

	var buf strings.Builder
	b := make([]byte, 4096)
	for {
		n, err := r.Read(b)
		if n > 0 {
			buf.Write(b[:n])
		}
		if err != nil {
			break
		}
	}
	return buf.String()
}

func TestSystemLanguagePrecedence(t *testing.T) {
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANG", "en_US.UTF-8")
	if got := systemLanguage(); got != "en_US.UTF-8" {
		t.Fatalf("LANG fallback = %q", got)
	}
	t.Setenv("LC_MESSAGES", "zh_CN.UTF-8")
	if got := systemLanguage(); got != "zh_CN.UTF-8" {
		t.Fatalf("LC_MESSAGES = %q", got)
	}
	t.Setenv("LC_ALL", "en_US.UTF-8")
	if got := systemLanguage(); got != "en_US.UTF-8" {
		t.Fatalf("LC_ALL = %q", got)
	}
}
