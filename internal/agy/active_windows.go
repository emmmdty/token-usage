//go:build windows

package agy

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
)

var (
	advapi32        = windows.NewLazySystemDLL("advapi32.dll")
	procCredReadW   = advapi32.NewProc("CredReadW")
	procCredWriteW  = advapi32.NewProc("CredWriteW")
	procCredDeleteW = advapi32.NewProc("CredDeleteW")
	procCredFree    = advapi32.NewProc("CredFree")
)

type winCredential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

type winCredStore struct{}

// isSSHSession reports whether the process is running inside an SSH session.
// Over SSH on Windows, the official agy CLI switches from Windows Credential
// Manager to file-backed token storage (~/.gemini/antigravity-cli/).
func isSSHSession() bool {
	for _, key := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			return true
		}
	}
	return false
}

func defaultActiveCredStores() (CredentialStore, CredentialStore) {
	if os.Getenv("TOKEN_USAGE_KEYRING_DISABLED") != "" {
		return nil, nil
	}
	if isSSHSession() {
		return nil, winCredStore{}
	}
	return winCredStore{}, nil
}

func defaultActiveCredStore() CredentialStore {
	active, _ := defaultActiveCredStores()
	return active
}

func (winCredStore) Read(target string) ([]byte, error) {
	if target == "" {
		return nil, errors.New("empty credential target")
	}
	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return nil, err
	}
	var cred *winCredential
	r1, _, callErr := procCredReadW.Call(
		uintptr(unsafe.Pointer(targetPtr)),
		uintptr(credTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&cred)),
	)
	runtime.KeepAlive(targetPtr)
	if r1 == 0 {
		if errors.Is(callErr, windows.ERROR_NOT_FOUND) {
			return nil, os.ErrNotExist
		}
		return nil, fmt.Errorf("CredReadW(%s): %w", target, callErr)
	}
	defer func() {
		_, _, _ = procCredFree.Call(uintptr(unsafe.Pointer(cred)))
	}()
	if cred == nil || cred.CredentialBlobSize == 0 || cred.CredentialBlob == nil {
		return []byte{}, nil
	}
	if cred.CredentialBlobSize > maxAuthFileSize {
		return nil, fmt.Errorf("credential blob too large: %d", cred.CredentialBlobSize)
	}
	src := unsafe.Slice(cred.CredentialBlob, cred.CredentialBlobSize)
	out := make([]byte, len(src))
	copy(out, src)
	return out, nil
}

func (winCredStore) Write(target, username string, raw []byte) error {
	if target == "" {
		return errors.New("empty credential target")
	}
	if len(raw) > maxAuthFileSize {
		return fmt.Errorf("credential blob too large: %d", len(raw))
	}
	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	var userPtr *uint16
	if username != "" {
		userPtr, err = windows.UTF16PtrFromString(username)
		if err != nil {
			return err
		}
	}
	var blobCopy []byte
	var blobPtr *byte
	if len(raw) > 0 {
		blobCopy = append([]byte(nil), raw...)
		blobPtr = &blobCopy[0]
	}
	cred := winCredential{
		Type:               credTypeGeneric,
		TargetName:         targetPtr,
		CredentialBlobSize: uint32(len(blobCopy)),
		CredentialBlob:     blobPtr,
		Persist:            credPersistLocalMachine,
		UserName:           userPtr,
	}
	r1, _, callErr := procCredWriteW.Call(
		uintptr(unsafe.Pointer(&cred)),
		0,
	)
	runtime.KeepAlive(targetPtr)
	runtime.KeepAlive(userPtr)
	runtime.KeepAlive(blobCopy)
	if r1 == 0 {
		return fmt.Errorf("CredWriteW(%s): %w", target, callErr)
	}
	return nil
}

func (winCredStore) Delete(target string) error {
	if target == "" {
		return errors.New("empty credential target")
	}
	targetPtr, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	r1, _, callErr := procCredDeleteW.Call(
		uintptr(unsafe.Pointer(targetPtr)),
		uintptr(credTypeGeneric),
		0,
	)
	runtime.KeepAlive(targetPtr)
	if r1 == 0 {
		if errors.Is(callErr, windows.ERROR_NOT_FOUND) {
			return nil
		}
		return fmt.Errorf("CredDeleteW(%s): %w", target, callErr)
	}
	return nil
}
