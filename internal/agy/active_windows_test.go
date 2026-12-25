//go:build windows

package agy

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWinCredStoreRoundTrip(t *testing.T) {
	store := winCredStore{}
	target := fmt.Sprintf("token-usage-test:agy-%d-%d", os.Getpid(), time.Now().UnixNano())
	t.Cleanup(func() { _ = store.Delete(target) })

	if _, err := store.Read(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Read missing target err = %v, want os.ErrNotExist", err)
	}

	payload := testToken(t, "wincred-test@example.com", "refresh-win", time.Now().Add(time.Hour), true)
	if err := store.Write(target, "antigravity-test", payload); err != nil {
		t.Fatalf("Write: %v", err)
	}

	got, err := store.Read(target)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("Read mismatch: got %d bytes, want %d bytes", len(got), len(payload))
	}

	updated := testToken(t, "wincred-test-2@example.com", "refresh-win-2", time.Now().Add(2*time.Hour), true)
	if err := store.Write(target, "antigravity-test", updated); err != nil {
		t.Fatalf("Write update: %v", err)
	}
	got, err = store.Read(target)
	if err != nil || !bytes.Equal(got, updated) {
		t.Fatalf("Read after update err=%v match=%v", err, bytes.Equal(got, updated))
	}

	if err := store.Delete(target); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := store.Read(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Read after delete err = %v, want os.ErrNotExist", err)
	}
	if err := store.Delete(target); err != nil {
		t.Fatalf("second Delete should be idempotent, got %v", err)
	}
}

func TestListRunningAgyProcessesWindows(t *testing.T) {
	procs, err := listRunningAgyProcesses()
	if err != nil {
		t.Fatalf("listRunningAgyProcesses: %v", err)
	}
	self := os.Getpid()
	for _, p := range procs {
		if p.PID == self {
			t.Fatalf("listRunningAgyProcesses returned current test PID %d", self)
		}
	}
}

func TestDefaultActiveCredStoreSSHFallback(t *testing.T) {
	clearEnv := func(t *testing.T) {
		t.Helper()
		t.Setenv("TOKEN_USAGE_KEYRING_DISABLED", "")
		t.Setenv("SSH_CONNECTION", "")
		t.Setenv("SSH_CLIENT", "")
		t.Setenv("SSH_TTY", "")
		t.Setenv("SSH_AUTH_SOCK", "")
	}

	t.Run("local desktop uses wincred", func(t *testing.T) {
		clearEnv(t)
		if got := defaultActiveCredStore(); got == nil {
			t.Fatal("defaultActiveCredStore() = nil, want winCredStore")
		}
	})

	t.Run("ssh-agent alone does not disable wincred", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("SSH_AUTH_SOCK", `\\.\pipe\openssh-ssh-agent`)
		if got := defaultActiveCredStore(); got == nil {
			t.Fatal("defaultActiveCredStore() = nil with SSH_AUTH_SOCK only, want winCredStore")
		}
	})

	t.Run("whitespace ssh env does not disable wincred", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("SSH_CONNECTION", "   ")
		if got := defaultActiveCredStore(); got == nil {
			t.Fatal("defaultActiveCredStore() = nil with blank SSH_CONNECTION, want winCredStore")
		}
	})

	for _, key := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
		t.Run("ssh env disables wincred: "+key, func(t *testing.T) {
			clearEnv(t)
			t.Setenv(key, "10.0.0.1 51234 10.0.0.2 22")
			if got := defaultActiveCredStore(); got != nil {
				t.Fatalf("defaultActiveCredStore() = %T with %s set, want nil", got, key)
			}
		})
	}

	t.Run("keyring disabled flag disables wincred", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("TOKEN_USAGE_KEYRING_DISABLED", "1")
		if got := defaultActiveCredStore(); got != nil {
			t.Fatalf("defaultActiveCredStore() = %T with TOKEN_USAGE_KEYRING_DISABLED=1, want nil", got)
		}
		if _, mirror := defaultActiveCredStores(); mirror != nil {
			t.Fatalf("defaultActiveCredStores() mirror = %T with TOKEN_USAGE_KEYRING_DISABLED=1, want nil", mirror)
		}
	})

	t.Run("ssh session writes through wincred mirror", func(t *testing.T) {
		clearEnv(t)
		t.Setenv("SSH_CONNECTION", "10.0.0.1 51234 10.0.0.2 22")
		active, mirror := defaultActiveCredStores()
		if active != nil {
			t.Fatalf("defaultActiveCredStores() active = %T in SSH session, want nil", active)
		}
		if mirror == nil {
			t.Fatal("defaultActiveCredStores() mirror = nil in SSH session, want winCredStore")
		}
	})
}

func TestCurrentActiveReadsDiskFileOverSSH(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKEN_USAGE_KEYRING_DISABLED", "")
	t.Setenv("SSH_CONNECTION", "10.0.0.1 51234 10.0.0.2 22")
	t.Setenv("SSH_CLIENT", "")
	t.Setenv("SSH_TTY", "")

	tokenDir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(tokenDir, 0700); err != nil {
		t.Fatal(err)
	}
	raw := testToken(t, "ssh-user@example.com", "refresh-ssh", time.Now().Add(time.Hour), true)
	unifiedPath := filepath.Join(tokenDir, "antigravity-oauth-token-unified")
	if err := os.WriteFile(unifiedPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	wantDoc, err := ParseAuth(raw)
	if err != nil {
		t.Fatal(err)
	}

	if got := CurrentActiveEmail(); got != "ssh-user@example.com" {
		t.Fatalf("CurrentActiveEmail() = %q, want ssh-user@example.com", got)
	}
	if got := CurrentActiveIdentity(); got != wantDoc.ID() {
		t.Fatalf("CurrentActiveIdentity() = %q, want %q", got, wantDoc.ID())
	}

	mgr, err := NewManager(nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if mgr.ActiveCreds != nil {
		t.Fatalf("mgr.ActiveCreds = %T in SSH session, want nil", mgr.ActiveCreds)
	}
	if mgr.MirrorCreds == nil {
		t.Fatal("mgr.MirrorCreds = nil in SSH session, want winCredStore mirror")
	}
	_, doc, activePath, err := mgr.ReadActive()
	if err != nil {
		t.Fatalf("ReadActive: %v", err)
	}
	if activePath != unifiedPath {
		t.Fatalf("ReadActive path = %q, want %q", activePath, unifiedPath)
	}
	if doc.Email != "ssh-user@example.com" {
		t.Fatalf("ReadActive email = %q, want ssh-user@example.com", doc.Email)
	}
}
