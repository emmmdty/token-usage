package cmd

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
)

func cmdTestAuth(t *testing.T, email, accountID, refresh string) []byte {
	t.Helper()
	return cmdTestAuthAt(t, email, accountID, refresh, time.Now().Add(time.Hour))
}

func cmdTestAuthAt(t *testing.T, email, accountID, refresh string, exp time.Time) []byte {
	t.Helper()
	jwt := func(claims map[string]any) string {
		header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
		payload, _ := json.Marshal(claims)
		return header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"
	}
	raw, err := json.Marshal(map[string]any{
		"tokens": map[string]any{
			"access_token":  jwt(map[string]any{"exp": exp.Unix()}),
			"refresh_token": refresh,
			"id_token": jwt(map[string]any{
				"email": email,
				"https://api.openai.com/auth": map[string]any{
					"chatgpt_account_id": accountID,
					"chatgpt_plan_type":  "plus",
				},
			}),
			"account_id": accountID,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestBuildTargetsIncludesManagedCodexAndDedupesActive(t *testing.T) {
	isolateHome(t)
	cfg := config.DefaultTestConfig()
	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0700); err != nil {
		t.Fatal(err)
	}
	activeRaw := cmdTestAuth(t, "active@example.com", "acct-active", "refresh-active")
	if err := os.WriteFile(authPath, activeRaw, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := codex.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveAccount(activeRaw, "active-copy"); err != nil {
		t.Fatal(err)
	}
	otherRaw := cmdTestAuth(t, "163@example.com", "acct-163", "refresh-163")
	if _, err := store.SaveAccount(otherRaw, "163"); err != nil {
		t.Fatal(err)
	}

	targets, _, err := buildTargets(cfg, "codex", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 2 {
		t.Fatalf("expected active + one managed target, got %d: %+v", len(targets), targets)
	}
	accounts := map[string]bool{}
	for _, tg := range targets {
		accounts[tg.Account] = true
		if tg.ProviderID != "codex" || !strings.Contains(tg.Name, "Codex · ") {
			t.Errorf("unexpected target %+v", tg)
		}
	}
	if !accounts["active-copy"] || !accounts["163"] || accounts["local"] {
		t.Fatalf("targets = %+v", accounts)
	}

	filtered, _, err := buildTargets(cfg, "codex", "163")
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].Account != "163" {
		t.Fatalf("filtered targets = %+v", filtered)
	}
}

func TestBuildTargetsManagedActiveFilterUsesActiveFile(t *testing.T) {
	isolateHome(t)
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", t.TempDir())
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		fmt.Fprint(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":5},"secondary_window":{"used_percent":6}}}`)
	}))
	defer server.Close()
	cfg := config.DefaultTestConfig()
	cx := cfg.Providers["codex"]
	cx.Endpoint = server.URL
	cfg.Providers["codex"] = cx
	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0700); err != nil {
		t.Fatal(err)
	}
	// Active auth is fresh; managed snapshot is expired.
	if err := os.WriteFile(authPath, cmdTestAuth(t, "alice@example.com", "acct-alice", "refresh-alice"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := codex.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	stale := cmdTestAuthAt(t, "alice@example.com", "acct-alice", "refresh-alice", time.Now().Add(-time.Hour))
	if _, err := store.SaveAccount(stale, "alice"); err != nil {
		t.Fatal(err)
	}
	targets, _, err := buildTargets(cfg, "codex", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].Account != "alice" {
		t.Fatalf("targets = %+v", targets)
	}
	usage, err := targets[0].query()
	if err != nil || usage == nil || requests != 1 {
		t.Fatalf("filtered active target queried stale snapshot: usage=%v err=%v requests=%d", usage, err, requests)
	}
}

func TestBuildTargetsManagedActiveWithoutConfigAccount(t *testing.T) {
	isolateHome(t)
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", t.TempDir())
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		fmt.Fprint(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":7},"secondary_window":{"used_percent":8}}}`)
	}))
	defer server.Close()
	cfg := config.DefaultTestConfig()
	cx := cfg.Providers["codex"]
	cx.Endpoint = server.URL
	cx.Accounts = map[string]config.Account{}
	cfg.Providers["codex"] = cx
	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0700); err != nil {
		t.Fatal(err)
	}
	active := cmdTestAuth(t, "alice@example.com", "acct-alice", "refresh-alice")
	if err := os.WriteFile(authPath, active, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := codex.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveAccount(active, "alice"); err != nil {
		t.Fatal(err)
	}
	targets, _, err := buildTargets(cfg, "codex", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 {
		t.Fatalf("expected active managed target, got %+v", targets)
	}
	if _, err := targets[0].query(); err != nil || requests != 1 {
		t.Fatalf("attributes target query failed: err=%v requests=%d", err, requests)
	}
}

func TestBuildTargetsCodexAuthPathTildeExpanded(t *testing.T) {
	isolateHome(t)
	cfg := config.DefaultTestConfig()
	cx := cfg.Providers["codex"]
	cx.AuthPath = "~/.codex/auth.json"
	cfg.Providers["codex"] = cx
	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, cmdTestAuth(t, "a@example.com", "acct-a", "r-a"), 0600); err != nil {
		t.Fatal(err)
	}
	targets, notes, err := buildTargets(cfg, "codex", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 {
		t.Fatalf("tilde auth_path target missing: %+v notes=%v", targets, notes)
	}
}

func TestCheckCodexStatusReportsStoreErrorAndChecksActiveWithoutAccounts(t *testing.T) {
	isolateHome(t)
	cfg := config.DefaultTestConfig()
	cx := cfg.Providers["codex"]
	cx.Accounts = map[string]config.Account{}
	cfg.Providers["codex"] = cx
	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, cmdTestAuth(t, "a@example.com", "acct-a", "r-a"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := codex.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(store.Root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.Root, "accounts.json"), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	checks := checkCodexStatus(cfg, nil)
	var authOK, storeWarn bool
	for _, c := range checks {
		if c.name == "Codex auth" && c.status == "OK" {
			authOK = true
		}
		if c.name == "Codex store" && c.status == "WARN" {
			storeWarn = true
		}
	}
	if !authOK || !storeWarn {
		t.Fatalf("expected auth OK and store WARN, got %+v", checks)
	}
}

func TestCodexCommandTreePreservesBareQuotaSemantics(t *testing.T) {
	c, _, err := rootCmd.Find([]string{"codex"})
	if err != nil || c != codexCmd {
		t.Fatalf("bare codex should resolve to codexCmd, got %v err=%v", c, err)
	}
	for _, name := range []string{"login", "list", "status", "adopt", "switch", "remove"} {
		sub, _, err := rootCmd.Find([]string{"codex", name})
		if err != nil || sub == nil || sub.Name() != name {
			t.Errorf("codex %s not registered (cmd=%v err=%v)", name, sub, err)
		}
	}
	// Top-level switch must stay absent.
	if c, _, err := rootCmd.Find([]string{"switch"}); err == nil && c.Name() == "switch" {
		t.Error("top-level switch command must not be restored")
	}
}

func TestRenderCodexListAndStatus(t *testing.T) {
	out := renderCodexList(codex.ListReport{
		ActivePath: "/home/u/.codex/auth.json",
		Accounts: []codex.AccountEntry{{
			Name: "163", Kind: "managed", DisplayID: "1***3@example.com",
			Plan: "plus", Status: "ok", Path: "/cfg/codex/accounts/abc.json",
		}},
	})
	for _, want := range []string{"163", "managed", "plus", "ok"} {
		if !strings.Contains(out, want) {
			t.Errorf("list output missing %q:\n%s", want, out)
		}
	}
	statusOut := renderCodexStatus(codex.StatusReport{
		ActivePath: "/home/u/.codex/auth.json", ActiveExists: true,
		ActiveAccount: "u***@example.com", ActiveStatus: "ok",
		ManagedCount: 2, Daemon: codex.DaemonStopped,
		Processes: []codex.RunningProcess{}, DiscoveryCount: 3,
	})
	for _, want := range []string{"Active auth file", "Managed accounts", "stopped"} {
		if !strings.Contains(statusOut, want) {
			t.Errorf("status output missing %q:\n%s", want, statusOut)
		}
	}
}

func TestBuildTargetsLocalToolCodexDedupesManagedSnapshot(t *testing.T) {
	isolateHome(t)
	cfg := config.DefaultTestConfig()
	cx := cfg.Providers["codex"]
	home, _ := os.UserHomeDir()
	cx.Accounts = map[string]config.Account{
		"local": {Source: config.SourceLocal, LocalTool: "codex", LocalRef: "file", LocalHome: home},
	}
	cfg.Providers["codex"] = cx
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0700); err != nil {
		t.Fatal(err)
	}
	raw := cmdTestAuth(t, "a@example.com", "acct-a", "r-a")
	if err := os.WriteFile(authPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := codex.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveAccount(raw, "a"); err != nil {
		t.Fatal(err)
	}
	targets, _, err := buildTargets(cfg, "codex", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 {
		t.Fatalf("expected one deduped target, got %+v", targets)
	}
}

func TestBuildTargetsPrefixedStoreNotes(t *testing.T) {
	isolateHome(t)
	cfg := config.DefaultTestConfig()
	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, cmdTestAuth(t, "a@example.com", "acct-a", "r-a"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := codex.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(store.Root, 0700); err != nil {
		t.Fatal(err)
	}
	// Meta references an account file that does not exist.
	meta := `{"version":1,"accounts":{"0123456789abcdef":{"id":"0123456789abcdef","name":"missing","updated_at":"2026-12-16T00:00:00Z"}}}`
	if err := os.WriteFile(filepath.Join(store.Root, "accounts.json"), []byte(meta), 0600); err != nil {
		t.Fatal(err)
	}
	_, notes, err := buildTargets(cfg, "codex", "")
	if err != nil {
		t.Fatal(err)
	}
	prefixed := false
	for _, n := range notes {
		if strings.HasPrefix(n, "codex/store: ") {
			prefixed = true
		}
	}
	if !prefixed {
		t.Fatalf("store notes not prefixed: %v", notes)
	}
}

func TestCodexSessionCommandsTreeAndRender(t *testing.T) {
	for _, path := range [][]string{
		{"codex", "sessions"},
		{"codex", "sessions", "status"},
		{"codex", "sessions", "repair"},
		{"codex", "unscope"},
		{"codex", "restore"},
	} {
		c, _, err := rootCmd.Find(path)
		if err != nil || c == nil || c.Name() != path[len(path)-1] {
			t.Errorf("command %v not registered (cmd=%v err=%v)", path, c, err)
		}
	}
	statusOut := renderCodexSessionsStatus(codex.SessionsStatus{
		CodexHome: "/tmp/.codex", Total: 3, Scoped: 1, Unscoped: 1, Invalid: 1,
		CreatorFields: 1, LegacyModified: 1, ProjectionRisk: 1,
		Daemon: codex.DaemonStopped, Processes: []codex.RunningProcess{},
		SQLiteCreatorRows: 2, SQLiteAvailable: true, ThreadHistoryPresent: true,
		Backups:             codex.SessionBackupSummary{Root: "/tmp/backups", Total: 1, Committed: 1, ModifiedFiles: 1},
		LegacyBackupPresent: true, LegacyBackupEntries: 2,
	})
	for _, want := range []string{"Session files", "Paginated projection risks", "TU session backups", "Legacy unscope backup"} {
		if !strings.Contains(statusOut, want) {
			t.Errorf("sessions status output missing %q:\n%s", want, statusOut)
		}
	}
	dryOut := renderCodexSessionResult(codex.SessionOperationResult{
		Command: "unscope", DryRun: true, WouldChange: 2, Skipped: 1,
		Notes: []string{"note"}, Warnings: []string{"warn"},
	})
	for _, want := range []string{"Preview", "Would change: 2", "Skipped: 1", "Note:", "Warning:"} {
		if !strings.Contains(dryOut, want) {
			t.Errorf("dry-run output missing %q:\n%s", want, dryOut)
		}
	}
	doneOut := renderCodexSessionResult(codex.SessionOperationResult{
		Command: "unscope", Changed: 1, BackupID: "b1", SQLiteCleared: 1,
	})
	for _, want := range []string{"Changed: 1", "Backup ID: b1", "SQLite creator rows cleared: 1"} {
		if !strings.Contains(doneOut, want) {
			t.Errorf("operation output missing %q:\n%s", want, doneOut)
		}
	}
	canceled := renderCodexSessionResult(codex.SessionOperationResult{Canceled: true})
	if !strings.Contains(canceled, "Canceled") {
		t.Errorf("canceled output missing message: %s", canceled)
	}
}

func TestCodexLiveAccountNameReplacesLocalAndUpdatesPromptly(t *testing.T) {
	isolateHome(t)
	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, cmdTestAuth(t, "first@example.com", "acct-1", "rt-1"), 0600); err != nil {
		t.Fatal(err)
	}

	cfg := config.DefaultTestConfig()
	targets, _, err := buildTargets(cfg, "codex", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].Account != "first" {
		t.Fatalf("unmanaged codex targets = %+v, want first", targets)
	}
	refs := unifiedAccountRefs(cfg, "codex")
	if len(refs) != 1 || refs[0].displayAccount() != "first" {
		t.Fatalf("unmanaged codex refs = %+v, want displayAccount first", refs)
	}

	// Changing the active login file updates the live name immediately.
	if err := os.WriteFile(authPath, cmdTestAuth(t, "second@example.com", "acct-2", "rt-2"), 0600); err != nil {
		t.Fatal(err)
	}
	targets, _, err = buildTargets(cfg, "codex", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].Account != "second" {
		t.Fatalf("updated codex targets = %+v, want second", targets)
	}

	// Managed account with an auto-derived name reflects an updated email on read
	// and hides the redundant config local placeholder.
	store, err := codex.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveAccount(cmdTestAuth(t, "oldmail@example.com", "acct-2", "rt-old"), ""); err != nil {
		t.Fatal(err)
	}
	targets, _, err = buildTargets(cfg, "codex", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(targets) != 1 || targets[0].Account != "second" {
		t.Fatalf("managed live-renamed targets = %+v, want second", targets)
	}
	refs = unifiedAccountRefs(cfg, "codex")
	if len(refs) != 1 || !refs[0].Managed || refs[0].Account != "second" {
		t.Fatalf("managed deduped codex refs = %+v, want only managed second", refs)
	}
}
