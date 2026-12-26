package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOrCreateConfig(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	cfg, err := LoadOrCreateConfig(configPath)
	if err != nil {
		t.Fatalf("failed to create config: %v", err)
	}

	if cfg.Version != CurrentVersion {
		t.Errorf("expected version %s, got %s", CurrentVersion, cfg.Version)
	}

	if cfg.MaxConcurrentRequests != 5 {
		t.Errorf("expected max concurrent requests 5, got %d", cfg.MaxConcurrentRequests)
	}

	if _, ok := cfg.Providers["opencode"]; !ok {
		t.Error("expected opencode preset to exist")
	}
	if _, ok := cfg.Providers["volcengine"]; !ok {
		t.Error("expected volcengine preset to exist")
	}
	if _, ok := cfg.Providers["antigravity"]; !ok {
		t.Error("expected antigravity preset to exist")
	}
}

// The YAML encoder omits empty maps. Reloading such a config must still
// leave the maps writable, otherwise adding the first custom provider
// panics with "assignment to entry in nil map".
func TestLoadConfigInitializesEmptyMaps(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")

	if _, err := LoadOrCreateConfig(configPath); err != nil {
		t.Fatalf("failed to create config: %v", err)
	}
	cfg, err := LoadOrCreateConfig(configPath)
	if err != nil {
		t.Fatalf("failed to reload config: %v", err)
	}
	if cfg.Custom == nil {
		t.Fatal("expected Custom map to be initialized after reload")
	}
	if cfg.Providers == nil {
		t.Fatal("expected Providers map to be initialized after reload")
	}
	// The actual operation that used to panic.
	cfg.Custom["minimax"] = CustomProvider{QueryType: "minimax", Enabled: true, Accounts: map[string]Account{}}
}

// Older formats are not migrated: loading them must fail without touching
// the file instead of guessing and rewriting.
func TestLoadOrCreateConfigRejectsV2(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	original := `version: "2"
accounts:
    work:
        name: work
        key_id: "abc123"
`
	if err := os.WriteFile(configPath, []byte(original), 0600); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	if _, err := LoadOrCreateConfig(configPath); err == nil {
		t.Fatal("expected an error for a v2 config")
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("failed to re-read config: %v", err)
	}
	if string(data) != original {
		t.Error("v2 config must not be modified")
	}
}

// Hand-edited configs may omit a provider's accounts map; loading must leave
// it writable so later commands cannot panic on a nil-map assignment.
func TestLoadConfigInitializesProviderAccountMaps(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	raw := `version: "3"
providers:
    opencode:
        enabled: true
custom:
    my-glm:
        query_type: zai-glm
        base_url: https://api.z.ai
        enabled: true
`
	if err := os.WriteFile(configPath, []byte(raw), 0600); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	cfg, err := LoadOrCreateConfig(configPath)
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	if cfg.Providers["opencode"].Accounts == nil {
		t.Error("expected preset accounts map to be initialized")
	}
	if cfg.Custom["my-glm"].Accounts == nil {
		t.Error("expected custom accounts map to be initialized")
	}
}

func TestFindProvider(t *testing.T) {
	cfg := getDefaultConfig()
	cfg.Custom["my-glm"] = CustomProvider{
		QueryType: "zai-glm",
		BaseURL:   "https://api.z.ai",
		Enabled:   true,
		Accounts:  map[string]Account{"main": {Source: SourceManual}},
	}

	if _, enabled, err := cfg.FindProvider("opencode"); err != nil || !enabled {
		t.Errorf("opencode lookup failed: enabled=%v err=%v", enabled, err)
	}
	if _, enabled, err := cfg.FindProvider("my-glm"); err != nil || !enabled {
		t.Errorf("custom lookup failed: enabled=%v err=%v", enabled, err)
	}
	if _, _, err := cfg.FindProvider("nope"); err == nil {
		t.Error("expected error for unknown provider")
	}
}

func TestAccountProfilePersistence(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	cfg, err := LoadOrCreateConfig(configPath)
	if err != nil {
		t.Fatalf("failed to create config: %v", err)
	}

	volc := cfg.Providers["volcengine"]
	volc.Enabled = true
	volc.Accounts["phone2"] = Account{Source: SourceArkcli, Plan: "coding", Profile: "p2"}
	cfg.Providers["volcengine"] = volc
	cfg.Custom["minimax"] = CustomProvider{
		QueryType: "minimax",
		Enabled:   true,
		Accounts: map[string]Account{
			"main": {Source: SourceLocal, OpencodeAuth: "minimax-cn"},
		},
	}
	if err := SaveConfig(cfg, configPath); err != nil {
		t.Fatalf("failed to save config: %v", err)
	}

	loaded, err := LoadOrCreateConfig(configPath)
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	got := loaded.Providers["volcengine"].Accounts["phone2"]
	if got.Source != SourceArkcli || got.Plan != "coding" || got.Profile != "p2" {
		t.Errorf("account roundtrip mismatch: %+v", got)
	}
	mm := loaded.Custom["minimax"].Accounts["main"]
	if mm.Source != SourceLocal || mm.OpencodeAuth != "minimax-cn" {
		t.Errorf("opencode_auth roundtrip mismatch: %+v", mm)
	}
}

func TestLanguageFieldPersistence(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	cfg, err := LoadOrCreateConfig(configPath)
	if err != nil {
		t.Fatalf("failed to create config: %v", err)
	}

	cfg.Language = "zh"
	if err := SaveConfig(cfg, configPath); err != nil {
		t.Fatalf("failed to save config: %v", err)
	}

	loaded, err := LoadOrCreateConfig(configPath)
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}

	if loaded.Language != "zh" {
		t.Errorf("expected language 'zh', got %q", loaded.Language)
	}
}

func TestLanguageFieldDefaultEmpty(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	cfg, err := LoadOrCreateConfig(configPath)
	if err != nil {
		t.Fatalf("failed to create config: %v", err)
	}

	if cfg.Language != "" {
		t.Errorf("expected default language '', got %q", cfg.Language)
	}
}

// A config file whose "version" field is missing must never be silently
// reinterpreted and overwritten — that destroys the user's providers and
// accounts (regression: data loss).
func TestLoadOrCreateConfigMissingVersionDoesNotOverwrite(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	original := `providers:
    opencode:
        enabled: true
        default_account: work
        accounts:
            work:
                source: manual
                key_id: "abc123"
custom:
    my-glm:
        query_type: zai-glm
        base_url: https://api.z.ai
        enabled: true
        accounts:
            main:
                source: manual
`
	if err := os.WriteFile(configPath, []byte(original), 0600); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	if _, err := LoadOrCreateConfig(configPath); err == nil {
		t.Fatal("expected an error for a config file without a version field")
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("failed to re-read config: %v", err)
	}
	if string(data) != original {
		t.Error("config file must not be modified when its version cannot be determined")
	}
}

// An empty (or whitespace-only) config file is treated like a missing
// version: report it, never overwrite it with defaults behind the user's
// back.
func TestLoadOrCreateConfigEmptyFileNotOverwritten(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	if err := os.WriteFile(configPath, []byte("\n"), 0600); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	if _, err := LoadOrCreateConfig(configPath); err == nil {
		t.Fatal("expected an error for an empty config file")
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("failed to re-read config: %v", err)
	}
	if string(data) != "\n" {
		t.Errorf("empty config file must not be overwritten, got %q", string(data))
	}
}

// Loading a valid v3 config is a read operation: the file must be left
// byte-for-byte untouched (a forced rewrite makes read-only configs fail).
func TestLoadOrCreateConfigV3DoesNotRewriteFile(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	original := `# hand-tuned config
version: "3"
language: zh
max_concurrent_requests: 7
providers:
    opencode:
        enabled: true
        accounts:
            work:
                source: manual
                key_id: "abc123"
`
	if err := os.WriteFile(configPath, []byte(original), 0600); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	cfg, err := LoadOrCreateConfig(configPath)
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}
	if cfg.Language != "zh" || cfg.MaxConcurrentRequests != 7 {
		t.Fatalf("unexpected loaded config: %+v", cfg)
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("failed to re-read config: %v", err)
	}
	if string(data) != original {
		t.Error("a valid v3 config file must not be rewritten on load")
	}
}

// An explicitly unsupported version must fail without touching the file.
func TestLoadOrCreateConfigUnsupportedVersionKeepsFile(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.yaml")

	original := "version: \"1\"\n"
	if err := os.WriteFile(configPath, []byte(original), 0600); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}

	if _, err := LoadOrCreateConfig(configPath); err == nil {
		t.Fatal("expected an error for unsupported version")
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("failed to re-read config: %v", err)
	}
	if string(data) != original {
		t.Error("config file must not be modified for an unsupported version")
	}
}

func TestAllAccountsOrder(t *testing.T) {
	cfg := getDefaultConfig()
	cfg.Providers["opencode"].Accounts["b"] = Account{Source: SourceManual}
	cfg.Providers["opencode"].Accounts["a"] = Account{Source: SourceManual}
	cfg.Custom["z-provider"] = CustomProvider{Accounts: map[string]Account{"m": {Source: SourceManual}}}
	cfg.Providers["volcengine"].Accounts["agent-plan"] = Account{Source: SourceLocal, Plan: "agent"}

	got := cfg.AllAccounts()
	var ids []string
	for _, pa := range got {
		ids = append(ids, pa.ProviderID+"/"+pa.Account)
	}
	want := []string{"claude/local", "codex/local", "opencode/a", "opencode/b", "opencode/local", "volcengine/agent-plan", "z-provider/m"}
	if len(ids) != len(want) {
		t.Fatalf("expected %d accounts, got %d: %v", len(want), len(ids), ids)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Errorf("order mismatch at %d: got %s want %s", i, ids[i], want[i])
		}
	}
}

func TestLoadConfigMissingDoesNotCreateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg == nil || cfg.Version != CurrentVersion {
		t.Fatalf("default config = %+v", cfg)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("LoadConfig created config file: %v", err)
	}
}

func TestWorkspacePathMatchesRejectsWhitespaceOnlyPrefix(t *testing.T) {
	if workspacePathMatches("/home/user/proj", "   ") {
		t.Fatal("whitespace-only workspace binding path must not match")
	}
	if workspacePathMatches("   ", "/home/user") {
		t.Fatal("whitespace-only dir must not match")
	}
}
