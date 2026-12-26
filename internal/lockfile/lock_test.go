package lockfile

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestAcquireAndTryAcquireRefuseSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "target.txt")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "test.lock")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	if lock, err := Acquire(link, 200*time.Millisecond); err == nil {
		_ = lock.Release()
		t.Fatal("Acquire should refuse symlink lock path")
	}
	if lock, err := TryAcquire(link); err == nil {
		_ = lock.Release()
		t.Fatal("TryAcquire should refuse symlink lock path")
	}
}

func TestAcquireAndTryAcquireBasic(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "basic.lock")
	l1, err := Acquire(lockPath, time.Second)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer func() { _ = l1.Release() }()

	if l2, err := TryAcquire(lockPath); err != ErrLocked {
		if l2 != nil {
			_ = l2.Release()
		}
		t.Fatalf("TryAcquire while held = %v, want ErrLocked", err)
	}
}
