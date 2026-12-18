package codex

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestRemoveAccountFailureKeepsStoreConsistent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("chmod-based permission failure is Unix-only")
	}
	store := NewStore(filepath.Join(t.TempDir(), "store"))
	raw := testAuthRaw(t, "", "refresh-a", "alice@example.com", "acct-a", time.Now().Add(time.Hour), "")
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
