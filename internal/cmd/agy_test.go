package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/agy"
	"github.com/emmmdty/token-usage/internal/config"
)

func cmdTestAgyToken(t *testing.T, email, refresh string) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"auth_method":    "consumer",
		"unified":        true,
		"id_token_email": email,
		"token": map[string]any{
			"access_token":  "access-" + email,
			"refresh_token": refresh,
			"token_type":    "Bearer",
			"expiry":        time.Now().Add(time.Hour).Format(time.RFC3339Nano),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestBuildTargetsIncludesManagedAgyAndDedupesActive(t *testing.T) {
	isolateHome(t)
	origAgyAvailable := antigravityAvailable
	antigravityAvailable = func() bool { return true }
	t.Cleanup(func() { antigravityAvailable = origAgyAvailable })
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	rawA := cmdTestAgyToken(t, "alice@example.com", "ra")
	rawB := cmdTestAgyToken(t, "bob@example.com", "rb")
	if err := os.WriteFile(filepath.Join(dir, "antigravity-oauth-token-unified"), rawA, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := agy.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveAccount(rawA, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveAccount(rawB, "bob"); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultTestConfig()
	targets, _, err := buildTargets(cfg, "antigravity", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 {
		t.Fatalf("targets = %+v", targets)
	}
	accounts := map[string]string{}
	for _, tg := range targets {
		accounts[tg.Account] = tg.Name
		if tg.ProviderID != "antigravity" || !strings.Contains(tg.Name, "Gemini · ") {
			t.Errorf("unexpected target %+v", tg)
		}
	}
	if _, ok := accounts["alice"]; !ok {
		t.Errorf("managed active account missing: %+v", accounts)
	}
	if _, ok := accounts["bob"]; !ok {
		t.Errorf("managed second account missing: %+v", accounts)
	}

	filtered, _, err := buildTargets(cfg, "antigravity", "bob")
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].Account != "bob" {
		t.Fatalf("filtered targets = %+v", filtered)
	}

	ant := cfg.Providers["antigravity"]
	ant.Accounts = map[string]config.Account{"local": {Source: config.SourceLocal}}
	cfg.Providers["antigravity"] = ant
	targets, _, err = buildTargets(cfg, "antigravity", "")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tg := range targets {
		names[tg.Account] = true
	}
	if len(targets) != 2 || !names["local"] || !names["bob"] || names["alice"] {
		t.Fatalf("dedupe targets = %+v", targets)
	}

	// Filtering directly by the active managed name keeps it visible even
	// when a config local account also reads the active login.
	activeFiltered, _, err := buildTargets(cfg, "antigravity", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if len(activeFiltered) != 1 || activeFiltered[0].Account != "alice" {
		t.Fatalf("active managed filter = %+v", activeFiltered)
	}
}
