package fsutil

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "out.bin")

	if err := WriteFileAtomic(path, []byte("hello"), 0600); err != nil {
		t.Fatalf("write failed: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil || string(data) != "hello" {
		t.Fatalf("content mismatch: %q err=%v", data, err)
	}

	// Permission bits are a POSIX concept; Windows only maps the
	// read-only flag, so the 0600 assertion is not applicable there.
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat failed: %v", err)
		}
		if got := info.Mode().Perm(); got != 0600 {
			t.Errorf("perm = %v, want 0600", got)
		}
	}

	// No temp leftovers in the target directory.
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("expected only the target file, got %d entries", len(entries))
	}

	// Overwrite keeps content fresh.
	if err := WriteFileAtomic(path, []byte("second"), 0600); err != nil {
		t.Fatalf("overwrite failed: %v", err)
	}
	data, _ = os.ReadFile(path)
	if string(data) != "second" {
		t.Errorf("overwrite content = %q", data)
	}
}

// Unwritable target directory must return an error, not create anything.
func TestWriteFileAtomicUnwritableDir(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "file-not-dir") // exists as a file → mkdir fails
	if err := os.WriteFile(blocked, []byte("x"), 0600); err != nil {
		t.Fatalf("setup failed: %v", err)
	}

	if err := WriteFileAtomic(filepath.Join(blocked, "inner", "out.bin"), []byte("y"), 0600); err == nil {
		t.Error("expected an error when the target directory cannot be created")
	}
}

func TestWriteFileAtomicRejectsSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if err := WriteFileAtomic(link, []byte("new"), 0600); err == nil {
		t.Fatal("expected symlink write to be refused")
	}
	if got, _ := os.ReadFile(target); string(got) != "keep" {
		t.Fatalf("symlink target changed: %q", got)
	}
}

func TestReadRegularNoFollowAndSizeCap(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "small.txt")
	if err := os.WriteFile(path, []byte("abcdef"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadRegularNoFollow(path, 10)
	if err != nil || string(got) != "abcdef" {
		t.Fatalf("ReadRegularNoFollow = (%q, %v)", got, err)
	}
	if _, err := ReadRegularNoFollow(path, 3); err == nil {
		t.Fatal("expected size cap error")
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "link.txt")
		if err := os.Symlink(path, link); err == nil {
			if _, err := ReadRegularNoFollow(link, 10); err == nil {
				t.Fatal("ReadRegularNoFollow must refuse symlink")
			}
			// ReadRegularFile follows symlinks to regular files.
			if got, err := ReadRegularFile(link, 10); err != nil || string(got) != "abcdef" {
				t.Fatalf("ReadRegularFile(symlink) = (%q, %v)", got, err)
			}
		}
	}
}
