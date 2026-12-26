// Package fsutil holds small filesystem helpers shared across packages.
package fsutil

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/emmmdty/token-usage/internal/i18n"
)

// ReadRegularFile reads path after verifying the resolved target is a regular
// file (symlinks to regular files are allowed per the read-path policy, while
// FIFOs, devices, and directories are rejected). When maxBytes > 0, files
// larger than maxBytes fail instead of allocating unbounded memory.
func ReadRegularFile(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s", i18n.T("error.fs.not_regular", path))
	}
	return readOpenedRegular(path, info, maxBytes)
}

// ReadRegularNoFollow reads path while refusing symlinks and non-regular
// files, verifying via os.SameFile that the opened file matches the lstat'd
// path. When maxBytes > 0, files larger than maxBytes return an error.
func ReadRegularNoFollow(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s", i18n.T("error.fs.symlink", path))
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s", i18n.T("error.fs.not_regular", path))
	}
	return readOpenedRegular(path, info, maxBytes)
}

func readOpenedRegular(path string, expected os.FileInfo, maxBytes int64) ([]byte, error) {
	if maxBytes > 0 && expected.Size() > maxBytes {
		return nil, fmt.Errorf("file %s exceeds maximum size (%d bytes)", path, maxBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	fInfo, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fInfo.Mode().IsRegular() {
		return nil, fmt.Errorf("%s", i18n.T("error.fs.not_regular", path))
	}
	if !os.SameFile(expected, fInfo) {
		return nil, fmt.Errorf("%s", i18n.T("error.fs.symlink", path))
	}
	if maxBytes <= 0 {
		return io.ReadAll(f)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("file %s exceeds maximum size (%d bytes)", path, maxBytes)
	}
	return data, nil
}

// WriteFileAtomic writes data to path via a temp file in the same directory
// followed by rename, so a crash mid-write never truncates the target.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s", i18n.T("error.fs.symlink", path))
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s", i18n.T("error.fs.not_regular", path))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, ".tmp-"+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()

	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}

	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	SyncDir(dir)
	return nil
}

// SyncDir fsyncs a directory after an atomic rename. Some platforms do not
// support fsync on directories, so errors are intentionally best-effort.
func SyncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}
