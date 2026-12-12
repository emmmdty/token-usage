package cmd

import (
	"testing"

	"github.com/emmmdty/token-usage/internal/config"
)

func TestRenameAccountKeepsDefault(t *testing.T) {
	cfg := &config.Config{
		Providers: map[string]config.PresetProvider{
			"opencode": {Enabled: true, DefaultAccount: "local", Accounts: map[string]config.Account{"local": {Source: config.SourceLocal}}},
		},
		Custom: map[string]config.CustomProvider{},
	}
	if err := renameAccount(cfg, "opencode", "local", "OpenCode"); err != nil {
		t.Fatal(err)
	}
	p := cfg.Providers["opencode"]
	if _, ok := p.Accounts["local"]; ok {
		t.Fatal("old account still present")
	}
	if _, ok := p.Accounts["OpenCode"]; !ok {
		t.Fatal("new account missing")
	}
	if p.DefaultAccount != "OpenCode" {
		t.Fatalf("default = %q", p.DefaultAccount)
	}
}
