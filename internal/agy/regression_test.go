package agy

import (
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
