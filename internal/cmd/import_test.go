package cmd

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/auth"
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
	if got := cfg.Providers["opencode"].DefaultAccount; got != "" {
		t.Fatalf("native preset import should not auto-pick a default account, got %q", got)
	}
	c.LocalRef = "cred:opencode-go:cred_2"
	c.Secret = "oc_sk_two"
	if _, err := importCandidate(cfg, c); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Providers["opencode"].Accounts) != 2 {
		t.Fatalf("expected second account, got %+v", cfg.Providers["opencode"].Accounts)
	}
}

func TestImportCandidateReusesExistingManualKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	key := "sk-manual-shared-4jBGAs"
	if err := auth.StoreAPIKey("token-usage", "minimax/13868182487", key); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Providers: map[string]config.PresetProvider{},
		Custom: map[string]config.CustomProvider{
			"minimax": {
				QueryType:      "minimax",
				BaseURL:        "https://api.minimaxi.com",
				Enabled:        true,
				DefaultAccount: "13868182487",
				Accounts: map[string]config.Account{
					"13868182487": {
						Source:    config.SourceManual,
						KeyID:     auth.ExtractKeyID(key),
						CreatedAt: time.Now().Add(-time.Hour),
					},
				},
			},
		},
	}
	c := localtools.Candidate{
		Tool: "opencode", ToolLabel: "OpenCode",
		Target: localtools.Target{
			ProviderID: "minimax",
			QueryType:  "minimax",
			BaseURL:    "https://api.minimaxi.com",
			Plan:       "token-plan",
		},
		LocalRef:  "cred:minimax-cn-coding-plan:cred_1",
		LocalHome: home,
		Secret:    key,
		Kind:      localtools.KindAPIKey,
		Supported: true,
	}
	wrote, err := importCandidate(cfg, c)
	if err != nil {
		t.Fatal(err)
	}
	if wrote {
		t.Fatal("same key already configured as a manual account must be reused, not added")
	}
	accounts := cfg.Custom["minimax"].Accounts
	if len(accounts) != 1 {
		t.Fatalf("expected one account after dedupe, got %+v", accounts)
	}
	acc, ok := accounts["13868182487"]
	if !ok || acc.Source != config.SourceManual {
		t.Fatalf("existing manual account was replaced: %+v", accounts)
	}
	if acc.LastVerified.IsZero() {
		t.Error("expected reused account to record the verification time")
	}
	if got := cfg.Custom["minimax"].DefaultAccount; got != "13868182487" {
		t.Errorf("default account changed to %q", got)
	}
}

func TestImportCandidateUpdatesRotatedLocalRefInPlace(t *testing.T) {
	created := time.Date(2026, 12, 18, 17, 22, 22, 0, time.UTC)
	cfg := &config.Config{
		Providers: map[string]config.PresetProvider{
			"opencode": {
				Enabled: true,
				Accounts: map[string]config.Account{
					"2318097078": {
						Source:    config.SourceLocal,
						KeyID:     "KQ9Jjl",
						LocalTool: "opencode",
						LocalRef:  "cred:opencode-go:cred_old",
						LocalHome: "/home/tester",
						CreatedAt: created,
					},
				},
			},
		},
		Custom: map[string]config.CustomProvider{},
	}
	c := localtools.Candidate{
		Tool: "opencode", ToolLabel: "OpenCode",
		Target:      localtools.Target{Preset: true, ProviderID: "opencode"},
		LocalRef:    "cred:opencode-go:cred_new",
		LocalHome:   "/home/tester",
		AccountHint: "2318097078",
		Secret:      "sk-rotated-ZihEFU",
		Kind:        localtools.KindAPIKey,
		Supported:   true,
	}
	wrote, err := importCandidate(cfg, c)
	if err != nil {
		t.Fatal(err)
	}
	if !wrote {
		t.Fatal("rotated local ref should update the existing account")
	}
	accounts := cfg.Providers["opencode"].Accounts
	if len(accounts) != 1 {
		t.Fatalf("expected one account, got %+v", accounts)
	}
	acc, ok := accounts["2318097078"]
	if !ok {
		t.Fatalf("expected original account name to be kept: %+v", accounts)
	}
	if acc.LocalRef != c.LocalRef || acc.KeyID != "ZihEFU" {
		t.Errorf("local ref/key not updated in place: %+v", acc)
	}
	if !acc.CreatedAt.Equal(created) {
		t.Errorf("created_at = %v, want %v", acc.CreatedAt, created)
	}
	if got := cfg.Providers["opencode"].DefaultAccount; got != "" {
		t.Errorf("native preset should not gain a default account, got %q", got)
	}
	if wrote, err := importCandidate(cfg, c); err != nil || wrote {
		t.Fatalf("re-import should be idempotent: wrote=%v err=%v", wrote, err)
	}
	if len(cfg.Providers["opencode"].Accounts) != 1 {
		t.Fatalf("re-import created duplicates: %+v", cfg.Providers["opencode"].Accounts)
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
