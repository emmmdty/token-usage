package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/emmmdty/token-usage/internal/config"
)

func TestRemoveAccount(t *testing.T) {
	cfg := config.DefaultTestConfig()
	p := cfg.Providers["opencode"]
	p.Accounts["work"] = config.Account{Source: config.SourceManual}
	p.DefaultAccount = "work"
	cfg.Providers["opencode"] = p
	cfg.Custom["my"] = config.CustomProvider{
		Enabled:        true,
		DefaultAccount: "one",
		Accounts: map[string]config.Account{
			"one": {Source: config.SourceManual},
			"two": {Source: config.SourceManual},
		},
	}

	// Removing one of several custom accounts keeps the provider.
	if removed := removeAccount(cfg, "my", "one"); removed {
		t.Error("provider should not be removed while another account remains")
	}
	if len(cfg.Custom["my"].Accounts) != 1 {
		t.Errorf("expected 1 account left, got %d", len(cfg.Custom["my"].Accounts))
	}
	if cfg.Custom["my"].DefaultAccount != "" {
		t.Error("default account marker should be cleared")
	}

	// Removing the last custom account also removes its provider.
	if removed := removeAccount(cfg, "my", "two"); !removed {
		t.Error("empty custom provider should be removed")
	}
	if _, ok := cfg.Custom["my"]; ok {
		t.Error("custom provider still present after its last account was removed")
	}

	// Presets are never removed, only emptied.
	if removed := removeAccount(cfg, "opencode", "work"); removed {
		t.Error("preset provider should never be removed")
	}
	if _, ok := cfg.Providers["opencode"].Accounts["work"]; ok {
		t.Error("account still present after removal")
	}
}

func TestTopLevelAccountCommands(t *testing.T) {
	for _, name := range []string{"add", "rm", "ls", "export", "import"} {
		c, _, err := rootCmd.Find([]string{name})
		if err != nil || c.Name() != name {
			t.Errorf("top-level command %q not registered (cmd=%v err=%v)", name, c, err)
		}
	}
	if c, _, err := rootCmd.Find([]string{"a"}); err != nil || c.Name() != "add" {
		t.Errorf("alias 'a' should resolve to add, got %v (err=%v)", c, err)
	}

	// Removed commands must be gone.
	for _, name := range []string{"account", "current", "models", "providers", "quota", "switch", "test"} {
		if c, _, err := rootCmd.Find([]string{name}); err == nil && c.Name() == name {
			t.Errorf("command %q should have been removed", name)
		}
	}
	if c, _, err := rootCmd.Find([]string{"provider", "add"}); err != nil || c.Name() != "add" {
		t.Errorf("provider add should be registered, got %v (err=%v)", c, err)
	}
}

func TestDisplayName(t *testing.T) {
	cases := []struct {
		id, plan string
		want     string
	}{
		{"opencode", "", "OpenCode Go"},
		{"claude", "", "Claude"},
		{"codex", "", "Codex"},
		{"antigravity", "", "Gemini (Antigravity)"},
		{"volcengine", "coding", "Volcano Engine (Coding Plan)"},
		{"volcengine", "agent", "Volcano Engine (Agent Plan)"},
		{"volcengine", "", "Volcano Engine (Coding Plan)"},
	}
	for _, c := range cases {
		if got := displayName(c.id, c.plan, nil); got != c.want {
			t.Errorf("displayName(%q, %q) = %q, want %q", c.id, c.plan, got, c.want)
		}
	}
	if got := displayName("my-glm", "", &config.CustomProvider{DisplayName: "GLM Coding"}); got != "GLM Coding" {
		t.Errorf("custom display name = %q", got)
	}
	if got := displayName("minimax", "", &config.CustomProvider{QueryType: "minimax"}); got != "MiniMax" {
		t.Errorf("minimax default display name = %q, want MiniMax", got)
	}
}

func TestResolveProviderAccountAcceptsMaskedName(t *testing.T) {
	cfg := config.DefaultTestConfig()
	cfg.Custom["kimi"] = config.CustomProvider{
		QueryType: "kimi",
		BaseURL:   "https://api.kimi.com",
		Accounts: map[string]config.Account{
			"13868182487": {Source: config.SourceManual},
		},
	}
	p, a, err := resolveProviderAccount(cfg, []string{"kimi", "138****2487"})
	if err != nil || p != "kimi" || a != "13868182487" {
		t.Errorf("masked resolution = (%q, %q, %v), want kimi/13868182487", p, a, err)
	}
}

func TestResolveProviderAccount(t *testing.T) {
	cfg := config.DefaultTestConfig()
	cfg.Providers["opencode"].Accounts["work"] = config.Account{Source: config.SourceManual}
	cfg.Providers["volcengine"].Accounts["coding"] = config.Account{Source: config.SourceLocal, Plan: "coding"}

	// explicit pair
	p, a, err := resolveProviderAccount(cfg, []string{"volcengine", "coding"})
	if err != nil || p != "volcengine" || a != "coding" {
		t.Errorf("explicit pair failed: %s/%s err=%v", p, a, err)
	}

	// slash form
	p, a, err = resolveProviderAccount(cfg, []string{"volcengine/coding"})
	if err != nil || p != "volcengine" || a != "coding" {
		t.Errorf("slash form failed: %s/%s err=%v", p, a, err)
	}

	// unique bare account name
	p, a, err = resolveProviderAccount(cfg, []string{"work"})
	if err != nil || p != "opencode" || a != "work" {
		t.Errorf("bare name failed: %s/%s err=%v", p, a, err)
	}

	// missing
	if _, _, err := resolveProviderAccount(cfg, []string{"nope"}); err == nil {
		t.Error("expected error for missing account")
	}
}

func TestBuildTargetsSkipsDisabledAndMissing(t *testing.T) {
	isolateHome(t)
	cfg := config.DefaultTestConfig()
	cfg.Providers["opencode"].Accounts["work"] = config.Account{Source: config.SourceManual}
	volc := cfg.Providers["volcengine"]
	volc.Enabled = true
	volc.Accounts = map[string]config.Account{
		"coding": {Source: config.SourceLocal, Plan: "coding"},
		"agent":  {Source: config.SourceLocal, Plan: "agent"},
	}
	cfg.Providers["volcengine"] = volc

	// With an isolated HOME no local credential files exist and no stored
	// keys are present, so every target must be skipped with a note.
	targets, notes, err := buildTargets(cfg, "", "")
	if err != nil {
		t.Fatalf("buildTargets failed: %v", err)
	}
	if len(targets) != 0 {
		t.Errorf("expected no queryable targets in isolated test env, got %d", len(targets))
	}
	if len(notes) == 0 {
		t.Error("expected notes explaining skipped targets")
	}
	for _, n := range notes {
		if !strings.Contains(n, "/") {
			t.Errorf("note should reference provider/account: %q", n)
		}
	}
}

func TestBuildTargetsHonorsFilters(t *testing.T) {
	isolateHome(t)
	cfg := config.DefaultTestConfig()
	volc := cfg.Providers["volcengine"]
	volc.Enabled = true
	volc.Accounts = map[string]config.Account{
		"coding": {Source: config.SourceLocal, Plan: "coding"},
		"agent":  {Source: config.SourceLocal, Plan: "agent"},
	}
	cfg.Providers["volcengine"] = volc

	_, notes, _ := buildTargets(cfg, "volcengine", "agent")
	if len(notes) != 1 || !strings.Contains(notes[0], "volcengine/agent") {
		t.Errorf("expected only volcengine/agent note, got %v", notes)
	}

	_, notes, _ = buildTargets(cfg, "volcengine", "")
	if len(notes) != 2 {
		t.Errorf("expected both volcengine accounts, got %v", notes)
	}
}

func TestVolcenginePlanProfile(t *testing.T) {
	cfg := config.DefaultTestConfig()
	volc := cfg.Providers["volcengine"]
	volc.Accounts = map[string]config.Account{
		"coding-plan": {Source: config.SourceLocal, Plan: "coding"},
		"phone2":      {Source: config.SourceArkcli, Plan: "agent", Profile: "p2"},
		"bare":        {Source: config.SourceArkcli},
	}
	cfg.Providers["volcengine"] = volc

	plan, profile := volcenginePlanProfile(cfg, "phone2")
	if plan != "agent" || profile != "p2" {
		t.Errorf("phone2 = (%q, %q), want (agent, p2)", plan, profile)
	}
	plan, profile = volcenginePlanProfile(cfg, "bare")
	if plan != "coding" || profile != "" {
		t.Errorf("bare = (%q, %q), want (coding, \"\")", plan, profile)
	}
	plan, profile = volcenginePlanProfile(cfg, "missing")
	if plan != "coding" || profile != "" {
		t.Errorf("missing = (%q, %q), want (coding, \"\")", plan, profile)
	}
}

func TestBuildTargetsVolcengineArkcliSource(t *testing.T) {
	isolateHome(t)
	origArkcli := arkcliAvailable
	arkcliAvailable = func() bool { return true }
	t.Cleanup(func() { arkcliAvailable = origArkcli })

	cfg := config.DefaultTestConfig()
	volc := cfg.Providers["volcengine"]
	volc.Enabled = true
	// arkcli-source accounts carry no stored key: the arkcli login state is
	// the credential, so both targets must build without any notes.
	volc.Accounts = map[string]config.Account{
		"phone1": {Source: config.SourceArkcli, Plan: "coding", Profile: "p1"},
		"phone2": {Source: config.SourceArkcli, Plan: "coding", Profile: "p2"},
	}
	cfg.Providers["volcengine"] = volc

	targets, notes, err := buildTargets(cfg, "volcengine", "")
	if err != nil {
		t.Fatalf("buildTargets failed: %v", err)
	}
	if len(notes) != 0 {
		t.Errorf("expected no notes for arkcli-source accounts, got %v", notes)
	}
	if len(targets) != 2 {
		t.Fatalf("expected 2 targets, got %d", len(targets))
	}
	for _, want := range []string{"phone1", "phone2"} {
		found := false
		for _, tg := range targets {
			if tg.Account == want {
				found = true
			}
		}
		if !found {
			t.Errorf("missing target for account %q in %+v", want, targets)
		}
	}
}

// isolateHome points the HOME/USERPROFILE env vars at a fresh temp dir so
// tests never read real user credentials.
func isolateHome(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	for _, key := range []string{
		"XDG_DATA_HOME", "XDG_CONFIG_HOME", "CLAUDE_CONFIG_DIR", "CODEX_HOME",
		"DSH_HOME", "KIMI_CODE_HOME", "KIMI_SHARE_DIR", "MINIMAX_DATA_DIR",
		"ZCODE_DATA_BASE_DIR", "OPENCODE_CONFIG", "TOKEN_USAGE_AGY_BIN",
		"TOKEN_USAGE_CODEX_BIN", "TOKEN_USAGE_REFRESH", "TOKEN_USAGE_LANG",
	} {
		t.Setenv(key, "")
	}
}

// Hand-edited configs may leave a custom provider's accounts map nil; the
// legacy JSON importer must initialize it instead of panicking.
func TestImportAccountsFileInitializesNilCustomAccounts(t *testing.T) {
	isolateHome(t)
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	cfg := &config.Config{
		Version:   config.CurrentVersion,
		Providers: map[string]config.PresetProvider{},
		Custom: map[string]config.CustomProvider{
			"foo": {
				QueryType: "deepseek",
				BaseURL:   "https://api.deepseek.com",
				Enabled:   true,
			},
		},
	}
	importPath := filepath.Join(t.TempDir(), "accounts.json")
	if err := os.WriteFile(importPath, []byte(`{"accounts":[{"provider":"foo","name":"a","api_key":"sk-test-123456"}]}`), 0600); err != nil {
		t.Fatal(err)
	}

	if err := importAccountsFile(cfg, cfgPath, importPath); err != nil {
		t.Fatalf("importAccountsFile failed: %v", err)
	}
	acc, ok := cfg.Custom["foo"].Accounts["a"]
	if !ok || acc.Source != config.SourceManual {
		t.Fatalf("imported account missing: %+v", cfg.Custom["foo"].Accounts)
	}
}
