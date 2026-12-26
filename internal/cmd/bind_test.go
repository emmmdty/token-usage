package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
)

func TestWorkspaceBindingMatchAndCLI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cfgPath := filepath.Join(home, ".config", "token-usage", "config.yaml")
	origGetCfg := getConfigPath
	getConfigPath = func() (string, error) { return cfgPath, nil }
	t.Cleanup(func() { getConfigPath = origGetCfg })

	// Create a valid managed Codex account in the isolated store.
	cfg := config.DefaultTestConfig()
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		t.Fatal(err)
	}
	mgr, err := codex.NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	authPath := filepath.Join(t.TempDir(), "work.json")
	rawAuth := `{"auth_mode":"chatgpt","tokens":{"access_token":"eyJhbGciOiJub25lIn0.eyJleHAiOjQ3MDAwMDAwMDB9.","refresh_token":"rt-test-work","id_token":"eyJhbGciOiJub25lIn0.eyJlbWFpbCI6IndvcmtAZXhhbXBsZS5jb20iLCJodHRwczovL2FwaS5vcGVuYWkuY29tL2F1dGgiOnsiY2hhdGdwdF9hY2NvdW50X2lkIjoiYWNjdF93b3JrIiwiY2hhdGdwdF9wbGFuX3R5cGUiOiJwbHVzIn19.","account_id":"acct_work"}}`
	if err := os.WriteFile(authPath, []byte(rawAuth), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Adopt(authPath, "work"); err != nil {
		t.Fatalf("Adopt failed: %v", err)
	}

	rootDir := filepath.Join(t.TempDir(), "projects")
	subDir := filepath.Join(rootDir, "backend", "api")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatal(err)
	}

	outFile := filepath.Join(t.TempDir(), "out.txt")
	origOut := outputFile
	outputFile = outFile
	t.Cleanup(func() { outputFile = origOut })

	if err := runBindSet("codex", "work", rootDir); err != nil {
		t.Fatalf("runBindSet failed: %v", err)
	}

	// Subdirectory must inherit ancestor binding.
	loaded, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	matched, ok := loaded.MatchWorkspaceBinding(subDir)
	if !ok || matched == nil || matched.Accounts["codex"] != "work" {
		t.Fatalf("expected ancestor binding codex=work for %s, got ok=%v matched=%+v", subDir, ok, matched)
	}

	// Show command renders the matched binding.
	if err := runBindShow(subDir, false, false); err != nil {
		t.Fatalf("runBindShow failed: %v", err)
	}
	shown, _ := os.ReadFile(outFile)
	if !strings.Contains(string(shown), "codex=") {
		t.Errorf("unexpected bind show output: %q", string(shown))
	}

	// Remove binding cleanly.
	if err := runBindRemove(rootDir, "codex"); err != nil {
		t.Fatalf("runBindRemove failed: %v", err)
	}
	loaded2, _ := config.LoadConfig(cfgPath)
	if _, ok := loaded2.MatchWorkspaceBinding(subDir); ok {
		t.Error("expected binding to be removed")
	}
}
