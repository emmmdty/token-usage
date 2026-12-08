package cmd

import (
	"testing"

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
}
