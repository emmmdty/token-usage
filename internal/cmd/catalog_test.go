package cmd

import (
	"strings"
	"testing"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
)

func TestProviderModeOf(t *testing.T) {
	cfg := config.DefaultTestConfig()
	cases := []struct {
		queryType string
		want      providerMode
	}{
		{"zai-glm", providerModeTokenPlan},
		{"kimi", providerModeTokenPlan},
		{"minimax", providerModeTokenPlan},
		{"minimax-balance", providerModePayG},
		{"deepseek", providerModePayG},
		{"moonshot", providerModePayG},
		{"siliconflow", providerModePayG},
		{"openrouter", providerModePayG},
		{"openai-compatible", providerModeOther},
	}
	for _, tc := range cases {
		cfg.Custom["probe"] = config.CustomProvider{QueryType: tc.queryType, BaseURL: "https://example.com"}
		if got := providerModeOf(cfg, "probe"); got != tc.want {
			t.Errorf("providerModeOf(%q) = %q, want %q", tc.queryType, got, tc.want)
		}
	}
}

func TestAccountSourceLabel(t *testing.T) {
	cases := []struct {
		acc  config.Account
		want string
	}{
		{config.Account{Source: config.SourceManual}, i18n.T("output.account.list.source_manual")},
		{config.Account{Source: config.SourceLocal}, i18n.T("output.account.list.source_local")},
		{config.Account{Source: config.SourceLocal, OpencodeAuth: "minimax-cn"}, i18n.T("output.account.list.source_opencode_auth")},
	}
	for _, tc := range cases {
		if got := accountSourceLabel(tc.acc); got != tc.want {
			t.Errorf("accountSourceLabel(%+v) = %q, want %q", tc.acc, got, tc.want)
		}
	}
}

func TestProviderKeyHintsDisambiguatePlans(t *testing.T) {
	cfg := config.DefaultTestConfig()
	cfg.Custom["kimi"] = config.CustomProvider{QueryType: "kimi", BaseURL: "https://api.kimi.com"}
	if got := providerKeyHint(cfg, "kimi"); !strings.Contains(got, "Kimi For Coding") {
		t.Errorf("Kimi hint should name the subscription: %q", got)
	}
	cfg.Custom["mm-token"] = config.CustomProvider{QueryType: "minimax", BaseURL: "https://api.minimaxi.com"}
	if got := providerKeyHint(cfg, "mm-token"); !strings.Contains(got, "Token Plan") {
		t.Errorf("MiniMax Token Plan hint missing: %q", got)
	}
	cfg.Custom["mm-payg"] = config.CustomProvider{QueryType: "minimax-balance", BaseURL: "https://www.minimaxi.com"}
	if got := providerKeyHint(cfg, "mm-payg"); !strings.Contains(got, "pay-as-you-go") {
		t.Errorf("MiniMax pay-as-you-go hint missing: %q", got)
	}
}

func TestProviderListGroupsByMode(t *testing.T) {
	cfg := config.DefaultTestConfig()
	cfg.Custom["kimi"] = config.CustomProvider{
		QueryType: "kimi",
		BaseURL:   "https://api.kimi.com",
		Enabled:   true,
		Accounts:  map[string]config.Account{"main": {Source: config.SourceManual}},
	}
	cfg.Custom["deepseek"] = config.CustomProvider{
		QueryType: "deepseek",
		BaseURL:   "https://api.deepseek.com",
		Enabled:   true,
		Accounts:  map[string]config.Account{"main": {Source: config.SourceManual}},
	}
	output := renderProviderList(cfg)
	tokenHeading := i18n.T("provider.mode.token_plan.heading")
	paygHeading := i18n.T("provider.mode.payg.heading")
	tokenIdx := strings.Index(output, tokenHeading)
	paygIdx := strings.Index(output, paygHeading)
	if tokenIdx < 0 || paygIdx < 0 {
		t.Fatalf("mode headings missing:\n%s", output)
	}
	if tokenIdx > paygIdx {
		t.Errorf("Token Plan must come first:\n%s", output)
	}
	for _, name := range []string{"Kimi", "DeepSeek"} {
		if !strings.Contains(output, name) {
			t.Errorf("provider %q missing from list:\n%s", name, output)
		}
	}
}
