package cmd

import (
	"strings"
	"testing"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/provider"
)

func TestProviderTemplatesAreValid(t *testing.T) {
	seen := map[string]bool{}
	for _, tmpl := range customProviderTemplates {
		if tmpl.ID == "" || tmpl.Vendor == "" {
			t.Errorf("template %+v needs an id and vendor name", tmpl)
		}
		if seen[tmpl.ID] {
			t.Errorf("duplicate template id %q", tmpl.ID)
		}
		seen[tmpl.ID] = true
		if _, ok := provider.LookupKeyQuery(tmpl.QueryType); !ok {
			t.Errorf("template %q uses unknown query type %q", tmpl.ID, tmpl.QueryType)
		}
		if tmpl.BaseURL == "" {
			t.Errorf("template %q has no base URL", tmpl.ID)
		}
		if tmpl.Mode != providerModeTokenPlan && tmpl.Mode != providerModePayG {
			t.Errorf("template %q has invalid mode %q", tmpl.ID, tmpl.Mode)
		}
		if tmpl.DisplayName() == "" || tmpl.ShortName() == "" {
			t.Errorf("template %q has an empty display name", tmpl.ID)
		}
	}
}

func TestConfiguredProviderIDsSortedAlphabetically(t *testing.T) {
	cfg := config.DefaultTestConfig()
	cfg.Custom["zzz"] = config.CustomProvider{
		DisplayName: "Aardvark",
		QueryType:   "deepseek",
		BaseURL:     "https://example.com",
	}
	ids := configuredProviderIDs(cfg)
	if len(ids) == 0 || ids[0] != "zzz" {
		t.Fatalf("expected Aardvark first, got %v", ids)
	}
	for i := 1; i < len(ids); i++ {
		a := strings.ToLower(providerSortKey(cfg, ids[i-1]))
		b := strings.ToLower(providerSortKey(cfg, ids[i]))
		if a > b {
			t.Errorf("providers not sorted: %q before %q", a, b)
		}
	}
}

func TestAvailableTemplatesSortedByModeThenName(t *testing.T) {
	templates := availableTemplatesForAdd(config.DefaultTestConfig())
	for i := 1; i < len(templates); i++ {
		prev, cur := templates[i-1], templates[i]
		if prev.Mode.rank() > cur.Mode.rank() {
			t.Errorf("templates not grouped by mode: %q before %q", prev.ID, cur.ID)
		}
		if prev.Mode == cur.Mode {
			if strings.ToLower(prev.ShortName()) > strings.ToLower(cur.ShortName()) {
				t.Errorf("templates not sorted: %q before %q", prev.ShortName(), cur.ShortName())
			}
		}
	}
	if len(templates) > 0 && templates[0].Mode != providerModeTokenPlan {
		t.Errorf("token-plan templates must come first, got %q", templates[0].Mode)
	}
}

func TestFindTemplate(t *testing.T) {
	tmpl, ok := findTemplate("deepseek", "https://api.deepseek.com/")
	if !ok || tmpl.ID != "deepseek" {
		t.Errorf("deepseek template = %+v, ok=%v", tmpl, ok)
	}
	if _, ok := findTemplate("deepseek", "https://example.com"); ok {
		t.Error("unknown base URL should not match a template")
	}
	if tmpl, ok := findTemplateByID("openrouter"); !ok || tmpl.QueryType != "openrouter" {
		t.Errorf("openrouter template = %+v, ok=%v", tmpl, ok)
	}
}

func TestAvailableTemplatesForAdd(t *testing.T) {
	cfg := config.DefaultTestConfig()
	cfg.Custom["deepseek"] = config.CustomProvider{QueryType: "deepseek"}

	available := availableTemplatesForAdd(cfg)
	for _, tmpl := range available {
		if tmpl.ID == "deepseek" {
			t.Error("template whose id is already configured should be hidden")
		}
	}
	if len(available) != len(customProviderTemplates)-1 {
		t.Errorf("expected %d templates, got %d", len(customProviderTemplates)-1, len(available))
	}
}

func TestFindEquivalentProvider(t *testing.T) {
	cfg := config.DefaultTestConfig()
	cfg.Custom["old-minimax"] = config.CustomProvider{
		QueryType: "minimax",
		BaseURL:   "https://api.minimaxi.com/",
	}
	tmpl, ok := findTemplateByID("minimax-cn")
	if !ok {
		t.Fatal("minimax-cn template missing")
	}
	if id, ok := findEquivalentProvider(cfg, tmpl); !ok || id != "old-minimax" {
		t.Errorf("findEquivalentProvider = (%q, %v), want old-minimax", id, ok)
	}
}

func TestTemplateDedupByIdentity(t *testing.T) {
	cfg := config.DefaultTestConfig()
	cfg.Custom["mm"] = config.CustomProvider{
		QueryType: "minimax",
		BaseURL:   "https://api.minimaxi.com/",
	}

	for _, tmpl := range availableTemplatesForAdd(cfg) {
		if tmpl.ID == "minimax-cn" {
			t.Error("template with the same query implementation and base URL should be hidden")
		}
	}
	if got := providerDisplayName(cfg, "mm"); got != "MiniMax · Token Plan (China)" {
		t.Errorf("existing Minimax should inherit the template name, got %q", got)
	}
}

func TestLegacyTemplateDisplayNameIsUpdated(t *testing.T) {
	cfg := config.DefaultTestConfig()
	cfg.Custom["old-kimi"] = config.CustomProvider{
		QueryType:   "kimi",
		BaseURL:     "https://api.kimi.com",
		DisplayName: "Kimi (Coding Plan)",
	}
	if got := providerDisplayName(cfg, "old-kimi"); got != "Kimi · Token Plan" {
		t.Errorf("legacy display name = %q, want Kimi · Token Plan", got)
	}
	if got := providerShortName(cfg, "old-kimi"); got != "Kimi" {
		t.Errorf("short display name = %q, want Kimi", got)
	}
}

func TestProviderGroupsPutTokenPlanFirst(t *testing.T) {
	cfg := config.DefaultTestConfig()
	cfg.Custom["kimi"] = config.CustomProvider{QueryType: "kimi", BaseURL: "https://api.kimi.com", Enabled: true}
	cfg.Custom["deepseek"] = config.CustomProvider{QueryType: "deepseek", BaseURL: "https://api.deepseek.com", Enabled: true}
	groups := groupProviderIDs(cfg, configuredProviderIDs(cfg))
	if len(groups) != 3 {
		t.Fatalf("expected 3 mode groups, got %+v", groups)
	}
	if groups[0].Mode != providerModeCodingPlan || groups[1].Mode != providerModeTokenPlan || groups[2].Mode != providerModePayG {
		t.Errorf("groups out of order: %+v", groups)
	}
	for _, id := range groups[1].IDs {
		if providerModeOf(cfg, id) != providerModeTokenPlan {
			t.Errorf("token-plan group contains %q", id)
		}
	}
}
