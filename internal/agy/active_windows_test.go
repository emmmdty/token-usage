//go:build windows

package agy

import (
	"bytes"
	"errors"
	"fmt"
	"os"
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
