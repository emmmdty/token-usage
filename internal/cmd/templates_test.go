package cmd

import (
	"testing"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/provider"
)

func TestProviderTemplatesAreValid(t *testing.T) {
	seen := map[string]bool{}
	for _, tmpl := range customProviderTemplates {
		if tmpl.ID == "" || tmpl.DisplayName == "" {
			t.Errorf("template %+v needs an id and display name", tmpl)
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
	if got := providerDisplayName(cfg, "mm"); got != "MiniMax M Plan (China)" {
		t.Errorf("existing Minimax should inherit the template name, got %q", got)
	}
}
