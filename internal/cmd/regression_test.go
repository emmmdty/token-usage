package cmd

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emmmdty/token-usage/internal/config"
)

func TestRunProviderAddNonInteractiveDoesNotPrintPickerOrCreateConfig(t *testing.T) {
	isolateHome(t)
	origGetConfigPath := getConfigPath
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	getConfigPath = func() (string, error) { return cfgPath, nil }
	t.Cleanup(func() { getConfigPath = origGetConfigPath })
	origTerm := stdinIsTerminal
	stdinIsTerminal = func() bool { return false }
	t.Cleanup(func() { stdinIsTerminal = origTerm })

	err := runProviderAdd(nil, nil, true)
	if err == nil || !strings.Contains(err.Error(), "target required") {
		t.Fatalf("runProviderAdd non-interactive err = %v, want target required", err)
	}
	if _, statErr := os.Stat(cfgPath); !os.IsNotExist(statErr) {
		t.Fatalf("failed non-interactive provider add created config: %v", statErr)
	}
}

func TestPickAddTargetNonInteractive(t *testing.T) {
	origTerm := stdinIsTerminal
	stdinIsTerminal = func() bool { return false }
	t.Cleanup(func() { stdinIsTerminal = origTerm })

	_, err := pickAddTarget(config.DefaultTestConfig(), bufio.NewReader(strings.NewReader("")))
	if err == nil || !strings.Contains(err.Error(), "target required") {
		t.Fatalf("pickAddTarget non-interactive err = %v, want target required", err)
	}
}

func TestRunAddNonInteractiveDoesNotCreateConfig(t *testing.T) {
	isolateHome(t)
	origGetConfigPath := getConfigPath
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	getConfigPath = func() (string, error) { return cfgPath, nil }
	t.Cleanup(func() { getConfigPath = origGetConfigPath })
	origTerm := stdinIsTerminal
	stdinIsTerminal = func() bool { return false }
	t.Cleanup(func() { stdinIsTerminal = origTerm })
	origProvider, origKey, origUseLocal, origAuth := acctProvider, acctKey, acctUseLocal, acctOpencodeAuth
	acctProvider, acctKey, acctUseLocal, acctOpencodeAuth = "", "", false, ""
	t.Cleanup(func() {
		acctProvider, acctKey, acctUseLocal, acctOpencodeAuth = origProvider, origKey, origUseLocal, origAuth
	})

	err := runAdd(nil, nil)
	if err == nil || !strings.Contains(err.Error(), "target required") {
		t.Fatalf("runAdd non-interactive err = %v, want target required", err)
	}
	if _, statErr := os.Stat(cfgPath); !os.IsNotExist(statErr) {
		t.Fatalf("failed non-interactive add created config: %v", statErr)
	}
}

func TestImportAccountsFileRollsBackMemoryOnSaveFailure(t *testing.T) {
	isolateHome(t)
	cfgPath := t.TempDir() // a directory path makes WriteFileAtomic fail
	cfg := &config.Config{
		Version:   config.CurrentVersion,
		Providers: map[string]config.PresetProvider{},
		Custom: map[string]config.CustomProvider{
			"foo": {
				QueryType: "deepseek",
				BaseURL:   "https://api.deepseek.com",
				Enabled:   true,
				Accounts:  map[string]config.Account{},
			},
		},
	}
	importPath := filepath.Join(t.TempDir(), "accounts.json")
	if err := os.WriteFile(importPath, []byte(`{"accounts":[{"provider":"foo","name":"a","api_key":"sk-test-123456"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := importAccountsFile(cfg, cfgPath, importPath); err != nil {
		t.Fatalf("importAccountsFile returned error: %v", err)
	}
	if _, ok := cfg.Custom["foo"].Accounts["a"]; ok {
		t.Fatal("failed import left the account in the in-memory config")
	}
}
