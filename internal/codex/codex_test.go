package codex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
)

func testJWT(claims map[string]any) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	payload, _ := json.Marshal(claims)
	return header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"
}

func testAuthRaw(t *testing.T, accessToken, refreshToken, email, accountID string, exp time.Time, lastRefresh string) []byte {
	t.Helper()
	idClaims := map[string]any{
		"email": email,
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": accountID,
			"chatgpt_plan_type":  "plus",
		},
	}
	accessClaims := map[string]any{}
	if !exp.IsZero() {
		accessClaims["exp"] = exp.Unix()
	}
	doc := map[string]any{
		"auth_mode":    "chatgpt",
		"last_refresh": lastRefresh,
		"tokens": map[string]any{
			"access_token":  testJWT(accessClaims),
			"refresh_token": refreshToken,
			"id_token":      testJWT(idClaims),
			"account_id":    accountID,
		},
		"unknown_future_field": map[string]any{"keep": "me"},
	}
	if accessToken != "" {
		doc["tokens"].(map[string]any)["access_token"] = accessToken
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestParseAuthIdentityExpiryAndRawPreserved(t *testing.T) {
	exp := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	raw := testAuthRaw(t, "", "refresh-1", "user@example.com", "acct-1", exp, "2026-12-15T10:50:14.0278403Z")
	doc, err := ParseAuth(raw)
	if err != nil {
		t.Fatal(err)
	}
	if doc.AccountID != "acct-1" || doc.Email != "user@example.com" || doc.Plan != "plus" {
		t.Fatalf("identity = %+v", doc)
	}
	if doc.IdentityKey() != "aid:acct-1" || doc.ID() == "" || len(doc.ID()) != 16 {
		t.Fatalf("identity key/id = %q/%q", doc.IdentityKey(), doc.ID())
	}
	if !doc.HasExpiry || !doc.ExpiresAt.Equal(exp) {
		t.Fatalf("expiry = %v %v", doc.ExpiresAt, doc.HasExpiry)
	}
	if doc.ExpiredAt(exp.Add(-time.Minute), 0) {
		t.Fatal("token should not be expired before exp")
	}
	if !doc.ExpiredAt(exp.Add(time.Second), 0) {
		t.Fatal("token should be expired after exp")
	}
	if string(doc.Raw) != string(raw) {
		t.Fatal("raw bytes changed")
	}
}

func TestParseAuthRejectsNonAuthJSON(t *testing.T) {
	for _, raw := range []string{`{"version":"1"}`, `{"tokens":{"refresh_token":"r"}}`, `[]`, `not json`} {
		if _, err := ParseAuth([]byte(raw)); err == nil {
			t.Errorf("expected error for %q", raw)
		}
	}
}

func TestStoreRenameAccount(t *testing.T) {
	store := NewStore(t.TempDir())
	exp := time.Now().Add(time.Hour)
	rawA := testAuthRaw(t, "", "refresh-a", "alice@example.com", "acct-a", exp, "")
	rawB := testAuthRaw(t, "", "refresh-b", "bob@example.com", "acct-b", exp, "")
	if _, err := store.SaveAccount(rawA, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveAccount(rawB, "bob"); err != nil {
		t.Fatal(err)
	}
	renamed, err := store.RenameAccount("alice", "alice-new")
	if err != nil {
		t.Fatalf("RenameAccount: %v", err)
	}
	if renamed.Name != "alice-new" || string(renamed.Raw) != string(rawA) {
		t.Fatalf("renamed = %+v", renamed)
	}
	if _, err := store.FindAccount("alice-new"); err != nil {
		t.Fatalf("new name not resolvable: %v", err)
	}
	if _, err := store.FindAccount("alice"); err == nil {
		t.Fatal("old name still resolves")
	}
	if _, err := store.RenameAccount("bob", "alice-new"); err == nil {
		t.Fatal("expected name conflict")
	}
}

func TestStoreSaveListRemoveAndPermissions(t *testing.T) {
	store := NewStore(t.TempDir())
	raw := testAuthRaw(t, "", "refresh-a", "alice@example.com", "acct-a", time.Now().Add(time.Hour), "")
	acct, err := store.SaveAccount(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	if acct.Name != "alice" {
		t.Errorf("default name = %q, want alice", acct.Name)
	}
	info, err := os.Stat(acct.Path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Errorf("auth file mode = %v, want 0600", info.Mode().Perm())
	}
	dirInfo, err := os.Stat(filepath.Join(store.Root, "accounts"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && dirInfo.Mode().Perm() != 0700 {
		t.Errorf("accounts dir mode = %v, want 0700", dirInfo.Mode().Perm())
	}
	// Raw bytes must round-trip exactly.
	got, err := os.ReadFile(acct.Path)
	if err != nil || string(got) != string(raw) {
		t.Fatalf("stored raw bytes differ (err=%v)", err)
	}
	listed, notes, err := store.ListAccounts()
	if err != nil || len(notes) != 0 || len(listed) != 1 || listed[0].Name != "alice" {
		t.Fatalf("list = %+v notes=%v err=%v", listed, notes, err)
	}
	if _, err := store.SaveAccount(raw, "bob"); err != nil {
		t.Fatalf("rename same identity failed: %v", err)
	}
	// Duplicate name for a different identity must fail.
	raw2 := testAuthRaw(t, "", "refresh-b", "bob@example.com", "acct-b", time.Now().Add(time.Hour), "")
	if _, err := store.SaveAccount(raw2, "bob"); err == nil {
		t.Fatal("expected name conflict")
	}
	removed, err := store.RemoveAccount("bob")
	if err != nil || removed.ID != acct.ID {
		t.Fatalf("remove = %+v, %v", removed, err)
	}
	if _, err := os.Stat(acct.Path); !os.IsNotExist(err) {
		t.Fatalf("stored file still exists: %v", err)
	}
}

func TestDiscoverFindsRenamedAndDedupes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	codexHome := filepath.Join(home, ".codex")
	accounts := filepath.Join(codexHome, "accounts")
	if err := os.MkdirAll(accounts, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(time.Hour)
	rawActive := testAuthRaw(t, "", "refresh-active", "icloud@example.com", "acct-active", now, "2026-12-15T10:50:14Z")
	rawOther := testAuthRaw(t, "", "refresh-163", "163@example.com", "acct-163", now, "2026-12-08T02:02:18Z")
	rawOldSame := testAuthRaw(t, "", "refresh-163", "163@example.com", "acct-163", now, "2026-12-08T02:02:18Z")
	files := map[string][]byte{
		filepath.Join(codexHome, "auth.json"):         rawActive,
		filepath.Join(accounts, "icloud.json"):        rawActive,
		filepath.Join(accounts, "163.json"):           rawOther,
		filepath.Join(codexHome, "auth-wsl.json.bak"): rawOldSame,
		filepath.Join(codexHome, "version.json"):      []byte(`{"latest_version":"0.177.4"}`),
		filepath.Join(accounts, "unscope-state.json"): []byte(`{"last_scan":123}`),
		filepath.Join(codexHome, "renamed-no-ext"):    rawOldSame,
	}
	for path, data := range files {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Symlink must be skipped (symlink creation may require privileges on
	// Windows; skip that portion when unavailable).
	if err := os.Symlink(filepath.Join(accounts, "163.json"), filepath.Join(codexHome, "linked")); err != nil && runtime.GOOS != "windows" {
		t.Fatal(err)
	}

	res := Discover(filepath.Join(codexHome, "auth.json"), nil)
	if len(res.Accounts) != 2 {
		t.Fatalf("discovered %d accounts, want 2: %+v notes=%v", len(res.Accounts), res.Accounts, res.Notes)
	}
	byID := map[string]DiscoveredAccount{}
	for _, a := range res.Accounts {
		byID[a.Doc.AccountID] = a
	}
	active, ok := byID["acct-active"]
	if !ok || !active.Active {
		t.Fatalf("active account missing/not marked active: %+v", byID)
	}
	other, ok := byID["acct-163"]
	if !ok || other.Conflict {
		t.Fatalf("163 account wrong: %+v", other)
	}
	// accounts/163.json should win over the backup (same mtime and sorted path)
	if filepath.Base(other.Path) != "163.json" {
		t.Errorf("primary path = %s, want accounts/163.json", other.Path)
	}
	if res.Scanned == 0 {
		t.Error("expected scanned count")
	}
}

func TestDiscoverConflictAndCustomDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	codexHome := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexHome, 0700); err != nil {
		t.Fatal(err)
	}
	exp := time.Now().Add(time.Hour)
	rawActive := testAuthRaw(t, "", "refresh-1", "same@example.com", "acct-same", exp, "2026-12-15T10:00:00Z")
	if err := os.WriteFile(filepath.Join(codexHome, "auth.json"), rawActive, 0600); err != nil {
		t.Fatal(err)
	}
	custom := filepath.Join(home, "my-codex")
	if err := os.MkdirAll(filepath.Join(custom, "deep", "dir"), 0700); err != nil {
		t.Fatal(err)
	}
	rawConflict := testAuthRaw(t, "", "refresh-2", "same@example.com", "acct-same", exp, "2026-12-15T09:00:00Z")
	if err := os.WriteFile(filepath.Join(custom, "deep", "dir", "same.bak"), rawConflict, 0600); err != nil {
		t.Fatal(err)
	}
	res := Discover(filepath.Join(codexHome, "auth.json"), []string{"~/my-codex"})
	if len(res.Accounts) != 1 {
		t.Fatalf("expected 1 merged identity, got %+v", res.Accounts)
	}
	if !res.Accounts[0].Conflict || len(res.Accounts[0].ConflictPaths) == 0 {
		t.Fatalf("expected conflict marker, got %+v", res.Accounts[0])
	}
	if !res.Accounts[0].Active {
		t.Fatal("active file should be primary")
	}
}

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	codexHome := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexHome, 0700); err != nil {
		t.Fatal(err)
	}
	store := NewStore(filepath.Join(home, ".config", "token-usage", "codex"))
	m := &Manager{
		Store:           store,
		ActivePath:      filepath.Join(codexHome, "auth.json"),
		CodexHome:       codexHome,
		CodexBin:        "codex",
		Processes:       func() ([]RunningProcess, error) { return nil, nil },
		DaemonProcesses: func() ([]RunningProcess, error) { return nil, nil },
		DaemonStatus: func(context.Context) (DaemonState, error) {
			return DaemonStopped, nil
		},
		DaemonStop:         func(context.Context) error { return nil },
		DaemonStart:        func(context.Context) error { return nil },
		WindowsAuthSources: func() []string { return nil },
		Now:                time.Now,
		Stdin:              strings.NewReader(""),
		Stdout:             &strings.Builder{},
		Stderr:             &strings.Builder{},
	}
	return m
}

func TestNewManagerUsesConfiguredPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("TOKEN_USAGE_CODEX_BIN", "/custom/codex")
	cfg := &config.Config{Providers: map[string]config.PresetProvider{
		"codex": {
			Enabled:  true,
			AuthPath: "~/custom/auth.json",
			AuthDirs: []string{"~/extra-auth"},
		},
	}}
	mgr, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "custom", "auth.json"); mgr.ActivePath != want {
		t.Errorf("ActivePath = %q, want %q", mgr.ActivePath, want)
	}
	if len(mgr.ExtraDirs) != 1 || mgr.ExtraDirs[0] != filepath.Join(home, "extra-auth") {
		t.Errorf("ExtraDirs = %v", mgr.ExtraDirs)
	}
	if mgr.CodexBin != "/custom/codex" {
		t.Errorf("CodexBin = %q", mgr.CodexBin)
	}
}

func TestManagerSwitchTransaction(t *testing.T) {
	m := newTestManager(t)
	exp := time.Now().Add(time.Hour)
	activeRaw := testAuthRaw(t, "", "refresh-active", "active@example.com", "acct-active", exp, "2026-12-15T10:00:00Z")
	if err := os.WriteFile(m.ActivePath, activeRaw, 0600); err != nil {
		t.Fatal(err)
	}
	targetRaw := testAuthRaw(t, "", "refresh-target", "target@example.com", "acct-target", exp, "2026-12-14T10:00:00Z")
	acct, err := m.Store.SaveAccount(targetRaw, "target")
	if err != nil {
		t.Fatal(err)
	}
	stop, start := 0, 0
	running := true
	m.DaemonStatus = func(context.Context) (DaemonState, error) {
		if running {
			return DaemonRunning, nil
		}
		return DaemonStopped, nil
	}
	m.DaemonStop = func(context.Context) error { stop++; running = false; return nil }
	m.DaemonStart = func(context.Context) error { start++; running = true; return nil }

	res, err := m.Switch(context.Background(), "target")
	if err != nil {
		t.Fatalf("switch failed: %v", err)
	}
	if !res.Switched || !res.SavedActive || stop != 1 || start != 1 {
		t.Fatalf("res=%+v stop=%d start=%d", res, stop, start)
	}
	_, doc, err := ReadAuthFile(m.ActivePath)
	if err != nil || doc.AccountID != "acct-target" {
		t.Fatalf("active after switch = %+v, err=%v", doc, err)
	}
	if got, _ := os.ReadFile(m.ActivePath); string(got) != string(targetRaw) {
		t.Fatal("active raw bytes were rewritten")
	}
	// Previous active was auto-saved into managed storage (name derived
	// from the email local part).
	if _, err := m.Store.FindAccount("active"); err != nil {
		t.Fatalf("previous active not saved: %v", err)
	}
	if acct.Name != "target" {
		t.Fatalf("target account name = %q", acct.Name)
	}

	// Switching to the already-active account is a no-op and does not stop daemon.
	res, err = m.Switch(context.Background(), "target")
	if err != nil || !res.AlreadyActive || stop != 1 || start != 1 {
		t.Fatalf("second switch res=%+v err=%v stop=%d start=%d", res, err, stop, start)
	}
}

func TestManagerSwitchRefusesRunningProcessesAndMissingRefresh(t *testing.T) {
	m := newTestManager(t)
	exp := time.Now().Add(time.Hour)
	rawTarget := testAuthRaw(t, "", "refresh-target", "target@example.com", "acct-target", exp, "")
	if _, err := m.Store.SaveAccount(rawTarget, "target"); err != nil {
		t.Fatal(err)
	}
	m.Processes = func() ([]RunningProcess, error) {
		return []RunningProcess{{PID: 42, Command: "codex"}}, nil
	}
	if _, err := m.Switch(context.Background(), "target"); err == nil || !strings.Contains(err.Error(), "Codex process") && !strings.Contains(err.Error(), "进程") {
		t.Fatalf("expected running-process refusal, got %v", err)
	}
	m.Processes = func() ([]RunningProcess, error) { return nil, nil }
	if err := os.WriteFile(m.ActivePath, testAuthRaw(t, "", "refresh-active", "active@example.com", "acct-active", exp, ""), 0600); err != nil {
		t.Fatal(err)
	}
	// A target without refresh token cannot be adopted/saved via Switch.
	noRefresh := []byte(`{"tokens":{"access_token":"access-only"}}`)
	if _, err := ParseAuth(noRefresh); err != nil {
		t.Fatal(err)
	}
}

func TestManagerLoginIsolatedAndAdopt(t *testing.T) {
	m := newTestManager(t)
	exp := time.Now().Add(time.Hour)
	var stagingSeen string
	m.LoginRunner = func(ctx context.Context, home string, device bool) error {
		stagingSeen = home
		if !device {
			t.Error("deviceAuth flag not passed")
		}
		cfg, err := os.ReadFile(filepath.Join(home, "config.toml"))
		if err != nil {
			t.Errorf("staging config missing: %v", err)
		} else if !strings.Contains(string(cfg), `cli_auth_credentials_store = "file"`) {
			t.Errorf("staging config did not force file store: %s", cfg)
		}
		raw := testAuthRaw(t, "", "refresh-login", "login@example.com", "acct-login", exp, "")
		return os.WriteFile(filepath.Join(home, "auth.json"), raw, 0600)
	}
	acct, err := m.Login(context.Background(), "work", true)
	if err != nil {
		t.Fatal(err)
	}
	if acct.Name != "work" || acct.Doc.AccountID != "acct-login" {
		t.Fatalf("login account = %+v", acct)
	}
	if stagingSeen == "" || stagingSeen == m.CodexHome {
		t.Fatalf("login did not use isolated staging home: %q", stagingSeen)
	}
	if _, err := os.Stat(stagingSeen); !os.IsNotExist(err) {
		t.Fatalf("staging home not cleaned: %v", err)
	}
	if _, err := os.Stat(m.ActivePath); !os.IsNotExist(err) {
		t.Fatalf("login must not create active auth: %v", err)
	}

	src := filepath.Join(t.TempDir(), "renamed.bak")
	rawAdopt := testAuthRaw(t, "", "refresh-adopt", "adopt@example.com", "acct-adopt", exp, "")
	if err := os.WriteFile(src, rawAdopt, 0600); err != nil {
		t.Fatal(err)
	}
	adopted, err := m.Adopt(src, "163")
	if err != nil {
		t.Fatal(err)
	}
	if adopted.Name != "163" || adopted.Doc.AccountID != "acct-adopt" {
		t.Fatalf("adopt = %+v", adopted)
	}
	if got, _ := os.ReadFile(src); string(got) != string(rawAdopt) {
		t.Fatal("adopt modified source file")
	}
}

func TestResolveCodexBinarySkipsShellWrapper(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix shell wrapper heuristic")
	}
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	t.Setenv("TOKEN_USAGE_CODEX_BIN", "")
	t.Setenv("PATH", dir1+string(os.PathListSeparator)+dir2)
	wrapper := filepath.Join(dir1, "codex")
	if err := os.WriteFile(wrapper, []byte("#!/usr/bin/env bash\necho wrapper\n"), 0755); err != nil {
		t.Fatal(err)
	}
	realBin := filepath.Join(dir2, "codex")
	if err := os.WriteFile(realBin, []byte("not-a-shell-script"), 0755); err != nil {
		t.Fatal(err)
	}
	if got := resolveCodexBinary(); got != realBin {
		t.Fatalf("resolveCodexBinary = %q, want %q", got, realBin)
	}
	t.Setenv("TOKEN_USAGE_CODEX_BIN", "/custom/codex")
	if got := resolveCodexBinary(); got != "/custom/codex" {
		t.Fatalf("env override = %q", got)
	}
}

func TestManagerListMergesSourcesAndMasksInCmd(t *testing.T) {
	m := newTestManager(t)
	exp := time.Now().Add(time.Hour)
	activeRaw := testAuthRaw(t, "", "refresh-active", "icloud@example.com", "acct-active", exp, "2026-12-15T10:00:00Z")
	if err := os.WriteFile(m.ActivePath, activeRaw, 0600); err != nil {
		t.Fatal(err)
	}
	acctDir := filepath.Join(m.CodexHome, "accounts")
	if err := os.MkdirAll(acctDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(acctDir, "icloud.json"), activeRaw, 0600); err != nil {
		t.Fatal(err)
	}
	raw163 := testAuthRaw(t, "", "refresh-163", "163@example.com", "acct-163", exp, "2026-12-08T10:00:00Z")
	if err := os.WriteFile(filepath.Join(acctDir, "163.json"), raw163, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(raw163, "163"); err != nil {
		t.Fatal(err)
	}
	rep, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Accounts) != 2 {
		t.Fatalf("expected 2 merged accounts, got %+v", rep.Accounts)
	}
	var active, managed int
	for _, e := range rep.Accounts {
		if e.Kind == "active" && e.Active {
			active++
		}
		if e.Kind == "managed" && e.Name == "163" {
			managed++
		}
	}
	if active != 1 || managed != 1 {
		t.Fatalf("entries = %+v", rep.Accounts)
	}
}

func TestDiscoverIncludesBackupsAndLogNamedAuth(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	codexHome := filepath.Join(home, ".codex")
	if err := os.MkdirAll(filepath.Join(codexHome, "backups"), 0700); err != nil {
		t.Fatal(err)
	}
	exp := time.Now().Add(time.Hour)
	rawBackup := testAuthRaw(t, "", "r1", "a@example.com", "acct-a", exp, "")
	rawLog := testAuthRaw(t, "", "r2", "b@example.com", "acct-b", exp, "")
	if err := os.WriteFile(filepath.Join(codexHome, "backups", "backup-auth.json"), rawBackup, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(codexHome, "carol.log"), rawLog, 0600); err != nil {
		t.Fatal(err)
	}
	res := Discover(filepath.Join(codexHome, "auth.json"), nil)
	if len(res.Accounts) != 2 {
		t.Fatalf("expected backups/.log auth files to be discovered, got %+v", res.Accounts)
	}
}

func TestAccountNameRejectsControlChars(t *testing.T) {
	for _, name := range []string{"bad\x1bname", "bad\tname", "bad\nname", "a/b", "a:b"} {
		if err := validAccountName(name); err == nil {
			t.Errorf("expected name %q to be rejected", name)
		}
	}
}

func TestManagerSwitchStopsDaemonBeforeProcessCheck(t *testing.T) {
	m := newTestManager(t)
	exp := time.Now().Add(time.Hour)
	if err := os.WriteFile(m.ActivePath, testAuthRaw(t, "", "r-active", "a@example.com", "acct-a", exp, ""), 0600); err != nil {
		t.Fatal(err)
	}
	target := testAuthRaw(t, "", "r-target", "t@example.com", "acct-t", exp, "")
	if _, err := m.Store.SaveAccount(target, "target"); err != nil {
		t.Fatal(err)
	}
	daemonRunning := true
	m.DaemonStatus = func(context.Context) (DaemonState, error) {
		if daemonRunning {
			return DaemonRunning, nil
		}
		return DaemonStopped, nil
	}
	m.DaemonStop = func(context.Context) error { daemonRunning = false; return nil }
	m.DaemonStart = func(context.Context) error { daemonRunning = true; return nil }
	m.Processes = func() ([]RunningProcess, error) {
		// Simulate the managed daemon being visible until it is stopped.
		if daemonRunning {
			return []RunningProcess{{PID: 99, Command: "codex app-server --managed-daemon"}}, nil
		}
		return nil, nil
	}
	res, err := m.Switch(context.Background(), "target")
	if err != nil || !res.Switched || !daemonRunning {
		t.Fatalf("switch with daemon failed: res=%+v err=%v running=%v", res, err, daemonRunning)
	}

	// If a real Codex process remains after stopping the daemon, refuse and
	// restore the daemon (switch to a second target since target is active).
	other := testAuthRaw(t, "", "r-other", "o@example.com", "acct-o", exp, "")
	if _, err := m.Store.SaveAccount(other, "other"); err != nil {
		t.Fatal(err)
	}
	daemonRunning2 := true
	m.DaemonStatus = func(context.Context) (DaemonState, error) {
		if daemonRunning2 {
			return DaemonRunning, nil
		}
		return DaemonStopped, nil
	}
	stopped, started := false, false
	m.DaemonStop = func(context.Context) error { stopped = true; daemonRunning2 = false; return nil }
	m.DaemonStart = func(context.Context) error { started = true; daemonRunning2 = true; return nil }
	m.Processes = func() ([]RunningProcess, error) {
		return []RunningProcess{{PID: 7, Command: "codex exec"}}, nil
	}
	if _, err := m.Switch(context.Background(), "other"); err == nil {
		t.Fatal("expected refusal while a foreground Codex process is running")
	}
	if !stopped || !started {
		t.Fatalf("daemon should be stopped then restarted: stopped=%v started=%v", stopped, started)
	}
}

func TestSwitchRefusesActiveWithoutRefreshAndPreservesSnapshot(t *testing.T) {
	m := newTestManager(t)
	exp := time.Now().Add(time.Hour)
	noRefresh := []byte(`{"tokens":{"access_token":"opaque-active"}}`)
	if err := os.WriteFile(m.ActivePath, noRefresh, 0600); err != nil {
		t.Fatal(err)
	}
	target := testAuthRaw(t, "", "r-target", "t@example.com", "acct-t", exp, "")
	if _, err := m.Store.SaveAccount(target, "target"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Switch(context.Background(), "target"); err == nil {
		t.Fatal("expected refusal when active auth has no refresh_token")
	}
	if got, _ := os.ReadFile(m.ActivePath); string(got) != string(noRefresh) {
		t.Fatal("active auth was modified despite refusal")
	}

	// Already-active with an access-token-only file must not overwrite a
	// usable snapshot carrying a refresh token.
	m2 := newTestManager(t)
	acctRaw := testAuthRaw(t, "", "r-snapshot", "same@example.com", "acct-same", exp, "")
	if _, err := m2.Store.SaveAccount(acctRaw, "same"); err != nil {
		t.Fatal(err)
	}
	activeNoRefresh := []byte(`{"tokens":{"access_token":"opaque-same","id_token":"` +
		testJWT(map[string]any{"email": "same@example.com", "https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "acct-same"}}) + `"}}`)
	if err := os.WriteFile(m2.ActivePath, activeNoRefresh, 0600); err != nil {
		t.Fatal(err)
	}
	res, err := m2.Switch(context.Background(), "same")
	if err != nil || !res.AlreadyActive {
		t.Fatalf("already-active switch: res=%+v err=%v", res, err)
	}
	saved, err := m2.Store.FindAccount("same")
	if err != nil {
		t.Fatal(err)
	}
	if !saved.Doc.HasRefreshToken() || string(saved.Raw) != string(acctRaw) {
		t.Fatal("usable snapshot was overwritten by a refresh-less active file")
	}
}

func TestListManagedDiscoveredConflictAndActiveMetadata(t *testing.T) {
	m := newTestManager(t)
	exp := time.Now().Add(time.Hour)
	rawManaged := testAuthRaw(t, "", "r1", "same@example.com", "acct-same", exp, "2026-12-15T10:00:00Z")
	if _, err := m.Store.SaveAccount(rawManaged, "same"); err != nil {
		t.Fatal(err)
	}
	// Single discovered file with a different refresh chain must be marked
	// as a conflict.
	otherPath := filepath.Join(m.CodexHome, "extra.auth")
	rawOther := testAuthRaw(t, "", "r2", "same@example.com", "acct-same", exp, "2026-12-15T09:00:00Z")
	if err := os.WriteFile(otherPath, rawOther, 0600); err != nil {
		t.Fatal(err)
	}
	rep, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, e := range rep.Accounts {
		if e.Name == "same" {
			found = true
			if !e.Conflict || len(e.ConflictPaths) != 1 || e.ConflictPaths[0] != otherPath {
				t.Fatalf("managed vs discovered conflict not reported: %+v", e)
			}
		}
	}
	if !found {
		t.Fatalf("managed account missing: %+v", rep.Accounts)
	}
	if st := m.Status(context.Background()); st.ConflictCount != 1 {
		t.Fatalf("status conflict count = %d, want 1", st.ConflictCount)
	}

	// Active metadata wins over stale managed snapshot metadata.
	m2 := newTestManager(t)
	rawStale := testAuthRaw(t, "", "r-active", "active@example.com", "acct-active", time.Now().Add(-time.Hour), "2026-12-01T00:00:00Z")
	if _, err := m2.Store.SaveAccount(rawStale, "active"); err != nil {
		t.Fatal(err)
	}
	rawFresh := testAuthRaw(t, "", "r-active", "active@example.com", "acct-active", exp, "2026-12-15T10:00:00Z")
	if err := os.WriteFile(m2.ActivePath, rawFresh, 0600); err != nil {
		t.Fatal(err)
	}
	rep2, err := m2.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(rep2.Accounts) != 1 {
		t.Fatalf("entries = %+v", rep2.Accounts)
	}
	if rep2.Accounts[0].Status != "ok" || !rep2.Accounts[0].Active {
		t.Fatalf("active metadata not used: %+v", rep2.Accounts[0])
	}
}

func TestDefaultDaemonStatusReadsControlFilesWithoutExecutingCLI(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	codexHome := filepath.Join(home, ".codex")
	if err := os.MkdirAll(filepath.Join(codexHome, "app-server-control"), 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(home, "cli-invoked")
	m := &Manager{CodexHome: codexHome, CodexBin: filepath.Join(home, "codex")}
	state, err := m.defaultDaemonStatus(context.Background())
	if err != nil || state != DaemonStopped {
		t.Fatalf("stopped state = %v err=%v", state, err)
	}
	sock := filepath.Join(codexHome, "app-server-control", "app-server-control.sock")
	// A stale regular file is not a live daemon socket.
	if err := os.WriteFile(sock, nil, 0600); err != nil {
		t.Fatal(err)
	}
	state, err = m.defaultDaemonStatus(context.Background())
	if err != nil || state != DaemonStopped {
		t.Fatalf("stale socket state = %v err=%v", state, err)
	}
	// A stale pid file (dead / non-Codex pid) is also stopped.
	pidPath := filepath.Join(codexHome, "app-server-daemon", "daemon.pid")
	if err := os.MkdirAll(filepath.Dir(pidPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pidPath, []byte(`{"pid":9999999}`), 0600); err != nil {
		t.Fatal(err)
	}
	state, err = m.defaultDaemonStatus(context.Background())
	if err != nil || state != DaemonStopped {
		t.Fatalf("stale pid state = %v err=%v", state, err)
	}
	if runtime.GOOS != "windows" {
		shortHome, err := os.MkdirTemp("/tmp", "tu-c-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(shortHome) })
		shortSockDir := filepath.Join(shortHome, "app-server-control")
		if err := os.MkdirAll(shortSockDir, 0700); err != nil {
			t.Fatal(err)
		}
		shortSock := filepath.Join(shortSockDir, "app-server-control.sock")
		ln, err := net.Listen("unix", shortSock)
		if err != nil {
			t.Fatal(err)
		}
		mShort := &Manager{CodexHome: shortHome, CodexBin: m.CodexBin}
		state, err = mShort.defaultDaemonStatus(context.Background())
		_ = ln.Close()
		if err != nil || state != DaemonRunning {
			t.Fatalf("live socket state = %v err=%v", state, err)
		}
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("daemon status unexpectedly executed the CLI")
	}
}

func TestSanitizedEnvFiltersSecrets(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-tu-sentinel-test")
	t.Setenv("openai_api_key", "tu-sentinel-lower")
	t.Setenv("TOKEN_USAGE_KEYRING_PASSWORD", "tu-sentinel-keyring-secret")
	t.Setenv("TOKEN_USAGE_MASTER_PASSWORD", "tu-sentinel-master-secret")
	t.Setenv("GITHUB_TOKEN", "tu-sentinel-gh")
	t.Setenv("CUSTOM_PASSWORD", "tu-sentinel-pw")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "tu-sentinel-aws-secret")
	t.Setenv("NPM_TOKEN", "tu-sentinel-npm-secret")
	t.Setenv("SSH_PRIVATE_KEY", "tu-sentinel-ssh-secret")
	t.Setenv("HTTPS_PROXY", "http://proxy.local")
	t.Setenv("CODEX_SQLITE_HOME", "/tmp/sqlite-home")
	env := sanitizedEnv(map[string]string{"CODEX_HOME": "/tmp/staging"})
	joined := strings.Join(env, "\n")
	for _, leaked := range []string{
		"sk-tu-sentinel-test", "tu-sentinel-lower", "tu-sentinel-keyring-secret",
		"tu-sentinel-master-secret", "GITHUB_TOKEN=tu-sentinel-gh", "CUSTOM_PASSWORD=tu-sentinel-pw",
		"tu-sentinel-aws-secret", "tu-sentinel-npm-secret", "tu-sentinel-ssh-secret",
	} {
		if strings.Contains(joined, leaked) {
			t.Errorf("sanitized env leaked %q:\n%s", leaked, joined)
		}
	}
	if !strings.Contains(joined, "HTTPS_PROXY=http://proxy.local") {
		t.Errorf("proxy env was stripped:\n%s", joined)
	}
	if !strings.Contains(joined, "CODEX_HOME=/tmp/staging") {
		t.Errorf("CODEX_HOME override missing:\n%s", joined)
	}
	if !strings.Contains(joined, "CODEX_SQLITE_HOME=/tmp/sqlite-home") {
		t.Errorf("CODEX_SQLITE_HOME path override was stripped:\n%s", joined)
	}
}

func TestIsShellScriptHandlesInterpreterOptions(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]bool{
		"#!/bin/bash -e\n":             true,
		"#!/usr/bin/env -S bash -eu\n": true,
		"#!/bin/sh\n":                  true,
		"#!/usr/bin/env node\n":        false,
		"not a script":                 false,
	}
	i := 0
	for content, want := range cases {
		i++
		p := filepath.Join(dir, fmt.Sprintf("script-%d", i))
		if err := os.WriteFile(p, []byte(content), 0700); err != nil {
			t.Fatal(err)
		}
		if got := isShellScript(p); got != want {
			t.Errorf("isShellScript(%q) = %v, want %v", content, got, want)
		}
	}
}

func TestDiscoveredNameMasksIdentityLikeFilenames(t *testing.T) {
	name := discoveredName("/tmp/alice@example.com.backup")
	if strings.Contains(name, "alice") || !strings.Contains(name, "***") {
		t.Fatalf("discovered name not masked: %q", name)
	}
	if got := discoveredName("/tmp/163.json"); got != "163" {
		t.Fatalf("short numeric name changed: %q", got)
	}
}

func TestListConflictBetweenActiveAndManagedSnapshotRefresh(t *testing.T) {
	m := newTestManager(t)
	exp := time.Now().Add(time.Hour)
	managed := testAuthRaw(t, "", "refresh-old", "same@example.com", "acct-same", exp, "2026-12-14T00:00:00Z")
	acct, err := m.Store.SaveAccount(managed, "same")
	if err != nil {
		t.Fatal(err)
	}
	active := testAuthRaw(t, "", "refresh-new", "same@example.com", "acct-same", exp, "2026-12-15T00:00:00Z")
	if err := os.WriteFile(m.ActivePath, active, 0600); err != nil {
		t.Fatal(err)
	}
	rep, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Accounts) != 1 {
		t.Fatalf("entries = %+v", rep.Accounts)
	}
	e := rep.Accounts[0]
	if !e.Conflict || len(e.ConflictPaths) != 1 || e.ConflictPaths[0] != acct.Path {
		t.Fatalf("active vs snapshot conflict missing: %+v", e)
	}
	if st := m.Status(context.Background()); st.ConflictCount != 1 {
		t.Fatalf("status conflict count = %d, want 1", st.ConflictCount)
	}
}

func TestSwitchReplacesStaleActiveWithFresherSameAccountSnapshot(t *testing.T) {
	m := newTestManager(t)
	expOld := time.Now().Add(24 * time.Hour)
	expNew := time.Now().Add(48 * time.Hour)
	// Same account_id after email update + re-login: active auth.json still
	// holds the older revoked token while managed storage holds the fresh one.
	rawOldActive := testAuthRaw(t, "", "rt-old-revoked", "old@example.com", "acct-same", expOld, "2026-12-24T01:51:17Z")
	rawNewManaged := testAuthRaw(t, "", "rt-new-valid", "new@example.com", "acct-same", expNew, "2026-12-26T13:07:55Z")
	if err := os.WriteFile(m.ActivePath, rawOldActive, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawNewManaged, "same"); err != nil {
		t.Fatal(err)
	}
	daemonRunning := true
	stops, starts := 0, 0
	m.DaemonStatus = func(context.Context) (DaemonState, error) {
		if daemonRunning {
			return DaemonRunning, nil
		}
		return DaemonStopped, nil
	}
	m.DaemonStop = func(context.Context) error { stops++; daemonRunning = false; return nil }
	m.DaemonStart = func(context.Context) error { starts++; daemonRunning = true; return nil }

	res, err := m.Switch(context.Background(), "same")
	if err != nil {
		t.Fatalf("Switch failed: %v", err)
	}
	if !res.Switched || res.AlreadyActive || stops != 1 || starts != 1 {
		t.Fatalf("expected full switch to fresher same-account snapshot: res=%+v stops=%d starts=%d", res, stops, starts)
	}
	gotActive, err := os.ReadFile(m.ActivePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(gotActive) != string(rawNewManaged) {
		t.Fatal("active auth.json was not updated to the fresher managed snapshot")
	}
	saved, err := m.Store.FindAccount("same")
	if err != nil {
		t.Fatal(err)
	}
	if string(saved.Raw) != string(rawNewManaged) {
		t.Fatal("fresher managed snapshot was overwritten by stale active auth.json")
	}

	// Conversely, when Codex rotates active auth.json forward past the
	// snapshot, Switch stays a fast-path AlreadyActive and syncs the snapshot.
	rawRotated := testAuthRaw(t, "", "rt-rotated-forward", "new@example.com", "acct-same", time.Now().Add(72*time.Hour), "2026-12-26T14:23:49Z")
	if err := os.WriteFile(m.ActivePath, rawRotated, 0600); err != nil {
		t.Fatal(err)
	}
	res2, err := m.Switch(context.Background(), "same")
	if err != nil {
		t.Fatalf("second Switch failed: %v", err)
	}
	if !res2.AlreadyActive || res2.Switched || stops != 1 || starts != 1 {
		t.Fatalf("expected fast-path AlreadyActive when active is fresher: res=%+v stops=%d starts=%d", res2, stops, starts)
	}
	saved2, err := m.Store.FindAccount("same")
	if err != nil {
		t.Fatal(err)
	}
	if string(saved2.Raw) != string(rawRotated) {
		t.Fatal("managed snapshot was not synced from fresher active auth.json")
	}
}

func TestSwitchAwayPreservesNewerManagedSnapshot(t *testing.T) {
	m := newTestManager(t)
	expOld := time.Now().Add(24 * time.Hour)
	expNew := time.Now().Add(48 * time.Hour)
	rawActiveOld := testAuthRaw(t, "", "rt-a-old", "a@example.com", "acct-a", expOld, "2026-12-24T00:00:00Z")
	rawManagedNew := testAuthRaw(t, "", "rt-a-new", "a@example.com", "acct-a", expNew, "2026-12-26T13:00:00Z")
	rawTargetB := testAuthRaw(t, "", "rt-b", "b@example.com", "acct-b", expNew, "2026-12-26T12:00:00Z")
	if err := os.WriteFile(m.ActivePath, rawActiveOld, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawManagedNew, "acctA"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawTargetB, "acctB"); err != nil {
		t.Fatal(err)
	}

	res, err := m.Switch(context.Background(), "acctB")
	if err != nil {
		t.Fatalf("Switch to acctB failed: %v", err)
	}
	if !res.Switched || res.SavedActive {
		t.Fatalf("expected Switched=true SavedActive=false, got %+v", res)
	}
	savedA, err := m.Store.FindAccount("acctA")
	if err != nil {
		t.Fatal(err)
	}
	if string(savedA.Raw) != string(rawManagedNew) {
		t.Fatal("newer managed snapshot for acctA was overwritten by older active auth.json")
	}
}

func TestSwitchRereadsActiveAfterDaemonStop(t *testing.T) {
	m := newTestManager(t)
	exp1 := time.Now().Add(24 * time.Hour)
	exp2 := time.Now().Add(48 * time.Hour)
	rawA1 := testAuthRaw(t, "", "rt-a-1", "a@example.com", "acct-a", exp1, "2026-12-25T10:00:00Z")
	rawA2 := testAuthRaw(t, "", "rt-a-2", "a@example.com", "acct-a", exp2, "2026-12-26T10:00:00Z")
	rawB := testAuthRaw(t, "", "rt-b", "b@example.com", "acct-b", exp2, "2026-12-26T09:00:00Z")
	if err := os.WriteFile(m.ActivePath, rawA1, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawA1, "acctA"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawB, "acctB"); err != nil {
		t.Fatal(err)
	}
	daemonRunning := true
	m.DaemonStatus = func(context.Context) (DaemonState, error) {
		if daemonRunning {
			return DaemonRunning, nil
		}
		return DaemonStopped, nil
	}
	// Simulate Codex rotating auth.json right before daemon shutdown completes.
	m.DaemonStop = func(context.Context) error {
		daemonRunning = false
		return os.WriteFile(m.ActivePath, rawA2, 0600)
	}
	m.DaemonStart = func(context.Context) error { daemonRunning = true; return nil }

	res, err := m.Switch(context.Background(), "acctB")
	if err != nil || !res.Switched || !res.SavedActive {
		t.Fatalf("Switch failed: res=%+v err=%v", res, err)
	}
	savedA, err := m.Store.FindAccount("acctA")
	if err != nil {
		t.Fatal(err)
	}
	if string(savedA.Raw) != string(rawA2) {
		t.Fatal("Switch saved pre-stop stale auth.json instead of post-stop rotated token")
	}

	// Same-account race: snapshot looked newer pre-stop, but daemon rotated
	// active auth.json to an even newer token before shutting down.
	m2 := newTestManager(t)
	rawOld := testAuthRaw(t, "", "rt-1", "s@example.com", "acct-s", exp1, "2026-12-24T00:00:00Z")
	rawSnap := testAuthRaw(t, "", "rt-2", "s@example.com", "acct-s", exp2, "2026-12-25T00:00:00Z")
	rawNewest := testAuthRaw(t, "", "rt-3", "s@example.com", "acct-s", time.Now().Add(72*time.Hour), "2026-12-26T00:00:00Z")
	if err := os.WriteFile(m2.ActivePath, rawOld, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m2.Store.SaveAccount(rawSnap, "same"); err != nil {
		t.Fatal(err)
	}
	running2 := true
	restarted2 := false
	m2.DaemonStatus = func(context.Context) (DaemonState, error) {
		if running2 {
			return DaemonRunning, nil
		}
		return DaemonStopped, nil
	}
	m2.DaemonStop = func(context.Context) error {
		running2 = false
		return os.WriteFile(m2.ActivePath, rawNewest, 0600)
	}
	m2.DaemonStart = func(context.Context) error {
		running2 = true
		restarted2 = true
		return nil
	}
	res2, err := m2.Switch(context.Background(), "same")
	if err != nil || !res2.AlreadyActive || res2.Switched || !restarted2 {
		t.Fatalf("same-account post-stop race res=%+v err=%v restarted=%v", res2, err, restarted2)
	}
	if got, _ := os.ReadFile(m2.ActivePath); string(got) != string(rawNewest) {
		t.Fatal("active auth.json was downgraded over post-stop rotated token")
	}
	if saved, _ := m2.Store.FindAccount("same"); string(saved.Raw) != string(rawNewest) {
		t.Fatal("managed snapshot was not synced to post-stop rotated token")
	}
}

func TestWSLSharedRefreshTokenWarning(t *testing.T) {
	m := newTestManager(t)
	exp := time.Now().Add(24 * time.Hour)
	rawShared := testAuthRaw(t, "", "rt-shared-collision", "alice@example.com", "acct-shared", exp, "2026-12-25T10:00:00Z")
	rawSeparate := testAuthRaw(t, "", "rt-independent-win", "bob@example.com", "acct-bob", exp, "2026-12-25T10:00:00Z")
	if _, err := m.Store.SaveAccount(rawShared, "alice@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawSeparate, "bob"); err != nil {
		t.Fatal(err)
	}

	winDir := t.TempDir()
	winShared := filepath.Join(winDir, "auth.json")
	winOther := filepath.Join(winDir, "other.json")
	if err := os.WriteFile(winShared, rawShared, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(winOther, testAuthRaw(t, "", "rt-different", "bob@example.com", "acct-bob", exp, "2026-12-25T10:00:00Z"), 0600); err != nil {
		t.Fatal(err)
	}
	sources := []string{winShared, winOther, m.ActivePath}
	if runtime.GOOS != "windows" {
		winLink := filepath.Join(winDir, "link.json")
		if err := os.Symlink(winShared, winLink); err == nil {
			sources = append(sources, winLink)
		}
	}
	m.WindowsAuthSources = func() []string { return sources }

	rep, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	var matchedNotes int
	for _, note := range rep.Notes {
		if strings.Contains(note, winShared) {
			matchedNotes++
			if strings.Contains(note, "alice@example.com") {
				t.Fatalf("WSL shared refresh warning leaked unmasked email: %s", note)
			}
			if strings.Contains(note, "rt-shared-collision") {
				t.Fatalf("WSL shared refresh warning leaked refresh_token: %s", note)
			}
		}
		if strings.Contains(note, "link.json") {
			t.Fatalf("WSL check followed symlink: %s", note)
		}
	}
	if matchedNotes != 1 {
		t.Fatalf("List notes = %v, want 1 warning for %s", rep.Notes, winShared)
	}

	st := m.Status(context.Background())
	var matchedStatus int
	for _, w := range st.Warnings {
		if strings.Contains(w, winShared) {
			matchedStatus++
		}
	}
	if matchedStatus != 1 {
		t.Fatalf("Status warnings = %v, want 1 warning for %s", st.Warnings, winShared)
	}
}

func TestAutoRenameOnEmailChangePreservesCustomAlias(t *testing.T) {
	store := NewStore(t.TempDir())
	exp1 := time.Now().Add(24 * time.Hour)
	exp2 := time.Now().Add(48 * time.Hour)

	// Default email-derived name should auto-update when the same account_id
	// is re-saved with a new email and no explicit --name.
	rawOld := testAuthRaw(t, "", "rt-1", "old.alias@example.com", "acct-rename", exp1, "2026-12-24T00:00:00Z")
	saved1, err := store.SaveAccount(rawOld, "")
	if err != nil {
		t.Fatal(err)
	}
	if saved1.Name != "old.alias" {
		t.Fatalf("initial default name = %q, want old.alias", saved1.Name)
	}
	rawNew := testAuthRaw(t, "", "rt-2", "fresh.user@example.com", "acct-rename", exp2, "2026-12-26T13:00:00Z")
	saved2, err := store.SaveAccount(rawNew, "")
	if err != nil {
		t.Fatal(err)
	}
	if saved2.Name != "fresh.user" {
		t.Fatalf("auto-renamed name = %q, want fresh.user", saved2.Name)
	}

	// Custom user-assigned name must be preserved even when the email changes.
	rawCustomOld := testAuthRaw(t, "", "rt-c1", "before@example.com", "acct-custom", exp1, "2026-12-24T00:00:00Z")
	if _, err := store.SaveAccount(rawCustomOld, "work"); err != nil {
		t.Fatal(err)
	}
	rawCustomNew := testAuthRaw(t, "", "rt-c2", "after@example.com", "acct-custom", exp2, "2026-12-26T13:00:00Z")
	savedCustom, err := store.SaveAccount(rawCustomNew, "")
	if err != nil {
		t.Fatal(err)
	}
	if savedCustom.Name != "work" {
		t.Fatalf("custom alias was overwritten: got %q, want work", savedCustom.Name)
	}

	// Collision avoidance when another account already owns the new email base.
	rawOther := testAuthRaw(t, "", "rt-o1", "someone@example.com", "acct-other", exp1, "2026-12-24T00:00:00Z")
	if _, err := store.SaveAccount(rawOther, "taken"); err != nil {
		t.Fatal(err)
	}
	rawCollide := testAuthRaw(t, "", "rt-3", "taken@example.com", "acct-rename", time.Now().Add(72*time.Hour), "2026-12-26T14:00:00Z")
	savedCollide, err := store.SaveAccount(rawCollide, "")
	if err != nil {
		t.Fatal(err)
	}
	if savedCollide.Name != "taken-2" {
		t.Fatalf("collision-safe auto-rename = %q, want taken-2", savedCollide.Name)
	}
}

func TestSwitchAutoRenamesSyncedActiveEmailChange(t *testing.T) {
	m := newTestManager(t)
	exp1 := time.Now().Add(24 * time.Hour)
	exp2 := time.Now().Add(48 * time.Hour)

	// AlreadyActive fast-path sync updates email-derived name when active
	// auth.json has a newer token with a new email.
	rawSnap := testAuthRaw(t, "", "rt-old", "old.mail@example.com", "acct-1", exp1, "2026-12-24T00:00:00Z")
	if _, err := m.Store.SaveAccount(rawSnap, ""); err != nil {
		t.Fatal(err)
	}
	rawActiveNew := testAuthRaw(t, "", "rt-new", "new.mail@example.com", "acct-1", exp2, "2026-12-26T14:00:00Z")
	if err := os.WriteFile(m.ActivePath, rawActiveNew, 0600); err != nil {
		t.Fatal(err)
	}
	res, err := m.Switch(context.Background(), "old.mail")
	if err != nil || !res.AlreadyActive {
		t.Fatalf("AlreadyActive switch res=%+v err=%v", res, err)
	}
	if res.AccountName != "new.mail" {
		t.Fatalf("res.AccountName = %q, want new.mail", res.AccountName)
	}
	if _, err := m.Store.FindAccount("new.mail"); err != nil {
		t.Fatalf("renamed account not found in store: %v", err)
	}

	// Switching away also auto-renames the displaced account when its active
	// auth.json carries a newer email.
	rawSnap2 := testAuthRaw(t, "", "rt-b1", "b.old@example.com", "acct-2", exp1, "2026-12-24T00:00:00Z")
	if _, err := m.Store.SaveAccount(rawSnap2, ""); err != nil {
		t.Fatal(err)
	}
	rawActiveNew2 := testAuthRaw(t, "", "rt-b2", "b.new@example.com", "acct-2", exp2, "2026-12-26T14:30:00Z")
	if err := os.WriteFile(m.ActivePath, rawActiveNew2, 0600); err != nil {
		t.Fatal(err)
	}
	if res2, err := m.Switch(context.Background(), "new.mail"); err != nil || !res2.Switched || !res2.SavedActive {
		t.Fatalf("switch away res=%+v err=%v", res2, err)
	}
	if _, err := m.Store.FindAccount("b.new"); err != nil {
		t.Fatalf("displaced account was not auto-renamed on switch away: %v", err)
	}
}
