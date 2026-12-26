package cmd

import (
	"strings"
	"testing"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/models"
)

// A bare quota filter must select a whole provider when it names one
// (preset or custom) — README documents 'token-usage volcengine'.
// Anything else is treated as an account name.
func TestSplitQuotaFilter(t *testing.T) {
	cfg := config.DefaultTestConfig()
	cfg.Custom["my-glm"] = config.CustomProvider{QueryType: "zai-glm"}

	tests := []struct {
		arg      string
		provWant string
		acctWant string
	}{
		{"claude", "claude", ""},
		{"volcengine", "volcengine", ""},
		{"my-glm", "my-glm", ""},
		{"work", "", "work"},
		{"nosuchthing", "", "nosuchthing"},
		{"opencode/work", "opencode", "work"},
		{"", "", ""},
	}
	for _, tt := range tests {
		prov, acct := splitQuotaFilter(cfg, tt.arg)
		if prov != tt.provWant || acct != tt.acctWant {
			t.Errorf("splitQuotaFilter(%q) = (%q, %q), want (%q, %q)",
				tt.arg, prov, acct, tt.provWant, tt.acctWant)
		}
	}
}

func TestToTuiResultsMarksActiveMultiAccountWithStar(t *testing.T) {
	okUsage := &models.Usage{
		Rolling: models.QuotaWindow{Status: "ok", Percent: 20},
		Weekly:  models.QuotaWindow{Status: "ok", Percent: 10},
		Monthly: models.QuotaWindow{Status: "none"},
	}
	results := []accountResult{
		{
			Provider:       "codex",
			ProviderShort:  "Codex",
			Mode:           string(providerModeTokenPlan),
			Account:        "work",
			AccountDisplay: "work",
			Name:           "Codex · work",
			Active:         true,
			Usage:          okUsage,
		},
		{
			Provider:       "codex",
			ProviderShort:  "Codex",
			Mode:           string(providerModeTokenPlan),
			Account:        "personal",
			AccountDisplay: "personal",
			Name:           "Codex · personal",
			Active:         false,
			Usage:          okUsage,
		},
		{
			Provider:       "antigravity",
			ProviderShort:  "Antigravity",
			Mode:           string(providerModeTokenPlan),
			Account:        "studio",
			AccountDisplay: "studio",
			Name:           "Antigravity · studio",
			Active:         true,
			Usage:          okUsage,
		},
		{
			Provider:       "antigravity",
			ProviderShort:  "Antigravity",
			Mode:           string(providerModeTokenPlan),
			Account:        "alt",
			AccountDisplay: "alt",
			Name:           "Antigravity · alt",
			Active:         false,
			Usage:          okUsage,
		},
		{
			Provider:       "opencode",
			ProviderShort:  "OpenCode Go",
			Mode:           string(providerModeTokenPlan),
			Account:        "main",
			AccountDisplay: "main",
			Name:           "OpenCode Go · main",
			Active:         true,
			Usage:          okUsage,
		},
		{
			Provider:       "opencode",
			ProviderShort:  "OpenCode Go",
			Mode:           string(providerModeTokenPlan),
			Account:        "backup",
			AccountDisplay: "backup",
			Name:           "OpenCode Go · backup",
			Active:         false,
			Usage:          okUsage,
		},
		{
			Provider:       "claude",
			ProviderShort:  "Claude",
			Mode:           string(providerModeTokenPlan),
			Account:        "local",
			AccountDisplay: "local",
			Name:           "Claude",
			Active:         true,
			Usage:          okUsage,
		},
	}

	got := toTuiResults(results)
	if got[0].AccountDisplay != "work*" || got[0].Name != "Codex · work*" {
		t.Errorf("active codex = (%q, %q), want (* suffix)", got[0].AccountDisplay, got[0].Name)
	}
	if got[1].AccountDisplay != "personal" || got[1].Name != "Codex · personal" {
		t.Errorf("inactive codex = (%q, %q), want no *", got[1].AccountDisplay, got[1].Name)
	}
	if got[2].AccountDisplay != "studio*" || got[3].AccountDisplay != "alt" {
		t.Errorf("antigravity accounts = (%q, %q), want (studio*, alt)", got[2].AccountDisplay, got[3].AccountDisplay)
	}
	if got[4].AccountDisplay != "main*" || got[5].AccountDisplay != "backup" {
		t.Errorf("opencode accounts = (%q, %q), want (main*, backup)", got[4].AccountDisplay, got[5].AccountDisplay)
	}
	if got[6].AccountDisplay != "local" || got[6].Name != "Claude" {
		t.Errorf("single-account provider must not get *: (%q, %q)", got[6].AccountDisplay, got[6].Name)
	}

	rendered := renderQuotaTableString(results, config.DefaultTestConfig())
	for _, want := range []string{"work*", "studio*", "main*"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("rendered CLI table missing %q:\n%s", want, rendered)
		}
	}
	if strings.Contains(rendered, "local*") {
		t.Errorf("single-account claude should not have *:\n%s", rendered)
	}
}
