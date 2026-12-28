package agy

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestProfileSyncBackRejectsSnapshotWithoutRefresh(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	raw := testToken(t, "a@example.com", "old-refresh", time.Now().Add(time.Hour), false)
	acct, err := m.Store.SaveAccount(raw, "work")
	if err != nil {
		t.Fatal(err)
	}
	prof, err := m.ProfileForAccount(acct)
	if err != nil {
		t.Fatal(err)
	}
	if err := prof.Prepare(); err != nil {
		t.Fatal(err)
	}
	unified, _, _ := tokenPaths(prof.Home)
	noRefresh := []byte(`{"id_token_email":"a@example.com","auth_method":"oauth","token":{"access_token":"new-a"}}`)
	if err := os.WriteFile(unified, noRefresh, 0600); err != nil {
		t.Fatal(err)
	}
	if err := prof.SyncBack(); err == nil || !strings.Contains(err.Error(), "refresh_token") {
		t.Fatalf("SyncBack err = %v, want missing refresh_token error", err)
	}
	stored, err := m.Store.LoadAccountByID(acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored.Raw) != string(raw) || !stored.Doc.HasRefreshToken() {
		t.Fatal("snapshot was overwritten by a refresh-less token")
	}
}

func TestRemoveAccountFailureKeepsStoreConsistent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod-based permission failure is Unix-only")
	}
	store := NewStore(filepath.Join(t.TempDir(), "store"))
	raw := testToken(t, "a@example.com", "refresh-a", time.Now().Add(time.Hour), true)
	acct, err := store.SaveAccount(raw, "work")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(store.Root, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(store.Root, 0700) })
	if _, err := store.RemoveAccount("work"); err == nil {
		t.Fatal("expected RemoveAccount to fail with read-only root")
	}
	if _, err := os.Stat(acct.Path); err != nil {
		t.Fatalf("account file was removed even though metadata save failed: %v", err)
	}
	if _, err := store.FindAccount("work"); err != nil {
		t.Fatalf("account missing after failed removal: %v", err)
	}
}

func TestParseAgyProcessList(t *testing.T) {
	out := " 1001 42 agy /usr/bin/agy --flag\n" +
		" 9999 43 agy /other/user/agy\n" +
		" 1001 44 node /usr/bin/node app.js\n"
	procs := parseAgyProcessList(out, 1001, 99)
	if len(procs) != 1 || procs[0].PID != 42 || procs[0].Command != "/usr/bin/agy --flag" {
		t.Fatalf("parseAgyProcessList = %+v", procs)
	}
}

func TestSwitchSavesUnifiedActiveTokenWithSessionMarker(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	now := time.Now()
	rawUnified := testToken(t, "alice@example.com", "ra", now.Add(2*time.Hour), true)
	rawLegacy := testToken(t, "alice@example.com", "ra", now.Add(-2*time.Hour), true)
	rawBob := testToken(t, "bob@example.com", "rb", now.Add(2*time.Hour), true)
	if err := os.MkdirAll(filepath.Dir(m.ActivePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ActivePath, rawUnified, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.LegacyPath, rawLegacy, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.SessionPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawLegacy, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawBob, "bob"); err != nil {
		t.Fatal(err)
	}
	raw, _, path, err := m.ReadActive()
	if err != nil {
		t.Fatalf("ReadActive: %v", err)
	}
	if path != m.ActivePath || !bytes.Equal(raw, rawUnified) {
		t.Fatalf("ReadActive path=%q raw=%s, want unified slot", path, raw)
	}
	res, err := m.Switch(context.Background(), "bob")
	if err != nil {
		t.Fatalf("Switch: %v", err)
	}
	if !res.Switched || !res.SavedActive || res.TokenExpired || res.Warning != "" {
		t.Fatalf("Switch result = %+v", res)
	}
	saved, err := m.Store.FindAccount("alice")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved.Raw, rawUnified) {
		t.Fatalf("saved snapshot expiry = %v, want unified token bytes", saved.Doc.Expiry)
	}
}

func TestReadActiveUnifiedModeDoesNotFallBackToLegacy(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	rawLegacy := testToken(t, "legacy@example.com", "rl", time.Now().Add(time.Hour), true)
	if err := os.MkdirAll(filepath.Dir(m.ActivePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.LegacyPath, rawLegacy, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.SessionPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, path, err := m.ReadActive(); err == nil {
		t.Fatalf("ReadActive returned %q with unified marker but no unified token", path)
	}
	if err := os.WriteFile(m.ActivePath, []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, path, err := m.ReadActive(); err == nil {
		t.Fatalf("ReadActive fell back to legacy slot %q for unreadable unified token", path)
	}

	legacy := newTestManager(t, t.TempDir())
	if err := os.MkdirAll(filepath.Dir(legacy.ActivePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy.LegacyPath, rawLegacy, 0600); err != nil {
		t.Fatal(err)
	}
	raw, _, path, err := legacy.ReadActive()
	if err != nil {
		t.Fatalf("legacy ReadActive: %v", err)
	}
	if path != legacy.LegacyPath || !bytes.Equal(raw, rawLegacy) {
		t.Fatalf("legacy ReadActive path=%q, want legacy slot", path)
	}
}

func TestSwitchWarnsWhenTargetSnapshotIsExpired(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	rawActive := testToken(t, "alice@example.com", "ra", time.Now().Add(time.Hour), true)
	rawExpired := testToken(t, "bob@example.com", "rb", time.Now().Add(-time.Hour), true)
	if err := os.MkdirAll(filepath.Dir(m.ActivePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ActivePath, rawActive, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawExpired, "bob"); err != nil {
		t.Fatal(err)
	}
	res, err := m.Switch(context.Background(), "bob")
	if err != nil {
		t.Fatalf("Switch: %v", err)
	}
	if !res.Switched || !res.TokenExpired || res.Warning == "" {
		t.Fatalf("Switch result = %+v, want token_expired warning", res)
	}
}
