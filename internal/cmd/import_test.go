package cmd

import (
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
