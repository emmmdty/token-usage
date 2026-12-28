package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/agy"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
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
	if len(targets) != 2 || !names["alice"] || !names["bob"] || names["local"] {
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

func TestAgyLoginCLISavesIsolatedAccount(t *testing.T) {
	isolateHome(t)
	oldLang := i18n.GetLanguage()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(oldLang)
	origOutput, origJSON, origName := outputFile, jsonOutput, agyLoginName
	origNew := newAgyManager
	defer func() {
		outputFile, jsonOutput, agyLoginName = origOutput, origJSON, origName
		newAgyManager = origNew
	}()
	outputFile = filepath.Join(t.TempDir(), "out.txt")
	jsonOutput = false
	agyLoginName = ""

	raw := cmdTestAgyToken(t, "third@example.com", "refresh-third")
	mgr := &agy.Manager{
		Store:  agy.NewStore(filepath.Join(t.TempDir(), "store")),
		AgyBin: "agy",
		LoginRunner: func(_ context.Context, home string) error {
			dir := filepath.Join(home, ".gemini", "antigravity-cli")
			return os.WriteFile(filepath.Join(dir, "antigravity-oauth-token-unified"), raw, 0600)
		},
	}
	newAgyManager = func(*config.Config) (*agy.Manager, error) { return mgr, nil }

	cmd := agyLoginCmd
	cmd.SetIn(strings.NewReader(""))
	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("agy login: %v", err)
	}
	out, err := os.ReadFile(outputFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "third") || !strings.Contains(string(out), "agy switch") {
		t.Fatalf("login output = %q", out)
	}
	stored, _, err := mgr.Store.ListAccounts()
	if err != nil || len(stored) != 1 || stored[0].Name != "third" || stored[0].Doc.Email != "third@example.com" {
		t.Fatalf("stored accounts = %+v err=%v", stored, err)
	}

	agyLoginName = "bad/name"
	called := false
	mgr.LoginRunner = func(context.Context, string) error { called = true; return nil }
	if err := cmd.RunE(cmd, nil); err == nil || called {
		t.Fatalf("invalid name err=%v runnerCalled=%v", err, called)
	}

	agyLoginName = "work"
	jsonOutput = true
	mgr.LoginRunner = func(_ context.Context, home string) error {
		dir := filepath.Join(home, ".gemini", "antigravity-cli")
		raw := cmdTestAgyToken(t, "fourth@example.com", "refresh-fourth")
		return os.WriteFile(filepath.Join(dir, "antigravity-oauth-token-unified"), raw, 0600)
	}
	if err := cmd.RunE(cmd, nil); err != nil {
		t.Fatalf("agy login json: %v", err)
	}
	out, err = os.ReadFile(outputFile)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]string
	if err := json.Unmarshal(out, &payload); err != nil {
		t.Fatalf("json output: %v (%s)", err, out)
	}
	if payload["name"] != "work" || payload["status"] != "saved" || strings.Contains(string(out), "fourth@example.com") {
		t.Fatalf("json output = %s", out)
	}
}

func TestAgyLiveAccountNameReplacesLocalAndUpdatesOnLoginChange(t *testing.T) {
	isolateHome(t)
	origAgyAvailable := antigravityAvailable
	antigravityAvailable = func() bool { return true }
	t.Cleanup(func() { antigravityAvailable = origAgyAvailable })

	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	tokenPath := filepath.Join(dir, "antigravity-oauth-token-unified")
	if err := os.WriteFile(tokenPath, cmdTestAgyToken(t, "alpha@example.com", "r-alpha"), 0600); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultTestConfig()
	ant := cfg.Providers["antigravity"]
	ant.Enabled = true
	ant.Accounts = map[string]config.Account{"local": {Source: config.SourceLocal}}
	cfg.Providers["antigravity"] = ant

	targets, _, err := buildTargets(cfg, "antigravity", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].Account != "alpha" {
		t.Fatalf("unmanaged active targets = %+v, want account alpha", targets)
	}
	refs := unifiedAccountRefs(cfg, "antigravity")
	if len(refs) != 1 || refs[0].displayAccount() != "alpha" {
		t.Fatalf("unmanaged refs = %+v, want displayAccount alpha", refs)
	}
	if listOut := renderAccountList(cfg, "antigravity"); strings.Contains(listOut, "antigravity/local") || !strings.Contains(listOut, "antigravity/al*ha") {
		t.Fatalf("list output = %s", listOut)
	}

	// Switching the active token to a different account updates the live name immediately.
	if err := os.WriteFile(tokenPath, cmdTestAgyToken(t, "beta@example.com", "r-beta"), 0600); err != nil {
		t.Fatal(err)
	}
	targets, _, err = buildTargets(cfg, "antigravity", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].Account != "beta" {
		t.Fatalf("updated active targets = %+v, want account beta", targets)
	}

	// Once managed, the config local placeholder is hidden completely from refs and list.
	store, err := agy.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	rawBeta := cmdTestAgyToken(t, "beta@example.com", "r-beta")
	if _, err := store.SaveAccount(rawBeta, "beta-managed"); err != nil {
		t.Fatal(err)
	}
	refs = unifiedAccountRefs(cfg, "antigravity")
	if len(refs) != 1 || !refs[0].Managed || refs[0].Account != "beta-managed" {
		t.Fatalf("managed deduped refs = %+v, want only beta-managed", refs)
	}
}

func TestAgySwitchWarnsAndSkipsQuotaForExpiredSnapshot(t *testing.T) {
	isolateHome(t)
	t.Setenv("TOKEN_USAGE_AGY_BIN", "/nonexistent/agy")
	oldLang := i18n.GetLanguage()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(oldLang)
	origOutput, origJSON, origNew := outputFile, jsonOutput, newAgyManager
	defer func() {
		outputFile, jsonOutput, newAgyManager = origOutput, origJSON, origNew
	}()
	outputFile = filepath.Join(t.TempDir(), "out.txt")
	jsonOutput = false

	mgr, err := agy.NewManager(nil)
	if err != nil {
		t.Fatal(err)
	}
	mgr.ServerStatus = func(context.Context) (agy.ServerState, int, error) {
		return agy.ServerStopped, 0, nil
	}
	mgr.ServerStop = func(context.Context) error { return nil }
	mgr.ServerStart = func(context.Context) error { return nil }
	mgr.Processes = func() ([]agy.RunningProcess, error) { return nil, nil }
	if err := os.MkdirAll(filepath.Dir(mgr.ActivePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mgr.ActivePath, cmdTestAgyToken(t, "alice@example.com", "ra"), 0600); err != nil {
		t.Fatal(err)
	}
	expired, err := json.Marshal(map[string]any{
		"auth_method":    "consumer",
		"unified":        true,
		"id_token_email": "bob@example.com",
		"token": map[string]any{
			"access_token":  "access-bob",
			"refresh_token": "rb",
			"token_type":    "Bearer",
			"expiry":        time.Now().Add(-time.Hour).Format(time.RFC3339Nano),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Store.SaveAccount(expired, "bob"); err != nil {
		t.Fatal(err)
	}
	newAgyManager = func(*config.Config) (*agy.Manager, error) { return mgr, nil }

	if err := agySwitchCmd.RunE(agySwitchCmd, []string{"bob"}); err != nil {
		t.Fatalf("agy switch: %v", err)
	}
	out, err := os.ReadFile(outputFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if !strings.Contains(text, "Switched active agy login to 'bob'") {
		t.Fatalf("switch output = %q", text)
	}
	if !strings.Contains(text, "Warning:") || !strings.Contains(text, "expired") {
		t.Fatalf("expired warning missing from output: %q", text)
	}
	if strings.Contains(text, "Quota:") {
		t.Fatalf("cached quota masked expired token in output: %q", text)
	}
}
