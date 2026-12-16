package cmd

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/localtools"
)

func TestImportCandidateCreatesCustomProviderAndLocalPointer(t *testing.T) {
	cfg := &config.Config{
		Providers: map[string]config.PresetProvider{"opencode": {Enabled: true, Accounts: map[string]config.Account{}}},
		Custom:    map[string]config.CustomProvider{},
	}
	c := localtools.Candidate{
		Tool:      "opencode",
		ToolLabel: "OpenCode",
		Target: localtools.Target{
			ProviderID: "minimax-cn",
			QueryType:  "minimax",
			BaseURL:    "https://api.minimaxi.com",
			Plan:       "token-plan",
		},
		LocalRef:  "cred:minimax-cn-coding-plan:cred_1",
		LocalHome: "/tmp/home",
		Secret:    "sk-cp-secret",
		Kind:      localtools.KindAPIKey,
		Supported: true,
	}
	if _, err := importCandidate(cfg, c); err != nil {
		t.Fatal(err)
	}
	p, ok := cfg.Custom["minimax-cn"]
	if !ok {
		t.Fatal("custom provider not created")
	}
	acc, ok := p.Accounts["OpenCode"]
	if !ok {
		t.Fatalf("account not created: %+v", p.Accounts)
	}
	if acc.Source != config.SourceLocal || acc.LocalTool != "opencode" || acc.LocalRef != c.LocalRef {
		t.Fatalf("unexpected account: %+v", acc)
	}
	if acc.KeyID == "" {
		t.Fatal("expected masked key id")
	}
	if acc.LastVerified.IsZero() {
		t.Error("expected imported account to record the validation time")
	}
	if p.DisplayName != "" {
		t.Errorf("imported provider should inherit its template name, got DisplayName %q", p.DisplayName)
	}

	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage("en") })
	if got := providerDisplayName(cfg, "minimax-cn"); !strings.Contains(got, "China") {
		t.Errorf("imported MiniMax CN display name = %q, want the China template name", got)
	}
}

func TestImportCandidatePresetMultiAccountNaming(t *testing.T) {
	cfg := &config.Config{
		Providers: map[string]config.PresetProvider{"opencode": {Enabled: true, Accounts: map[string]config.Account{}}},
		Custom:    map[string]config.CustomProvider{},
	}
	c := localtools.Candidate{
		Tool: "opencode", ToolLabel: "OpenCode",
		Target:    localtools.Target{Preset: true, ProviderID: "opencode"},
		LocalRef:  "auth:opencode-go",
		Secret:    "oc_sk_one",
		Kind:      localtools.KindAPIKey,
		Supported: true,
	}
	for i := 0; i < 2; i++ {
		if _, err := importCandidate(cfg, c); err != nil {
			t.Fatal(err)
		}
	}
	if len(cfg.Providers["opencode"].Accounts) != 1 {
		t.Fatalf("re-importing the same ref should refresh, got %+v", cfg.Providers["opencode"].Accounts)
	}
	c.LocalRef = "cred:opencode-go:cred_2"
	if _, err := importCandidate(cfg, c); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers["opencode"].Accounts) != 2 {
		t.Fatalf("expected second account, got %+v", cfg.Providers["opencode"].Accounts)
	}
}

func TestImportNativeWindowsHomeCreatesSeparateAccount(t *testing.T) {
	currentHome := t.TempDir()
	otherHome := t.TempDir()
	t.Setenv("HOME", currentHome)
	t.Setenv("USERPROFILE", currentHome)
	cfg := &config.Config{
		Providers: map[string]config.PresetProvider{
			"claude": {Enabled: true, Accounts: map[string]config.Account{"local": {Source: config.SourceLocal}}},
		},
		Custom: map[string]config.CustomProvider{},
	}
	same := localtools.Candidate{
		Tool: "claude", ToolLabel: "Claude Code",
		Target:    localtools.Target{Preset: true, ProviderID: "claude"},
		LocalRef:  "file",
		LocalHome: currentHome,
		Secret:    "same-token",
		Kind:      localtools.KindOAuth,
		Supported: true,
	}
	if wrote, err := importCandidate(cfg, same); err != nil || wrote {
		t.Fatalf("same-home native import: wrote=%v err=%v", wrote, err)
	}
	if len(cfg.Providers["claude"].Accounts) != 1 {
		t.Fatalf("same-home import added duplicate: %+v", cfg.Providers["claude"].Accounts)
	}
	other := same
	other.LocalHome = otherHome
	other.Secret = "other-token"
	wrote, err := importCandidate(cfg, other)
	if err != nil || !wrote {
		t.Fatalf("other-home native import: wrote=%v err=%v", wrote, err)
	}
	accounts := cfg.Providers["claude"].Accounts
	if len(accounts) != 2 {
		t.Fatalf("other-home import did not add account: %+v", accounts)
	}
	var found bool
	for _, acc := range accounts {
		if acc.LocalHome == filepath.Clean(otherHome) || acc.LocalHome == otherHome {
			if acc.LocalTool != "claude" || acc.LocalRef != "file" {
				t.Fatalf("unexpected other-home account: %+v", acc)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("other-home account missing LocalHome: %+v", accounts)
	}
	// Implicit account must not be overwritten with another home's LocalHome.
	if acc := accounts["local"]; acc.LocalHome != "" {
		t.Fatalf("implicit local account was overwritten: %+v", acc)
	}
}

func TestNameValidationRejectsControlCharacters(t *testing.T) {
	for _, name := range []string{"ok", "work-1", "中文账号"} {
		if !validAccountName(name) || !validProviderID(name) {
			t.Errorf("valid name %q rejected", name)
		}
	}
	for _, name := range []string{"", "a/b", "a:b", "bad\x1bname", "bad\tname", "bad\rname", "bad\nname", "bad\x00name"} {
		if validAccountName(name) {
			t.Errorf("validAccountName(%q) = true, want false", name)
		}
	}
	for _, name := range []string{"", "a/b", "a:b", "a b", "bad\x1bname", "bad\tname", "bad\rname", "bad\nname", "bad\x00name"} {
		if validProviderID(name) {
			t.Errorf("validProviderID(%q) = true, want false", name)
		}
	}
}
