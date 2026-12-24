//go:build windows

package agy

import (
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// listRunningAgyProcesses enumerates live processes owned by the current user
// whose executable name is agy.exe (or agy).
func listRunningAgyProcesses() ([]RunningProcess, error) {
	curUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(snap) }()

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return nil, err
	}

	self := os.Getpid()
	var out []RunningProcess
	for {
		pid := int(entry.ProcessID)
		if pid > 0 && pid != self {
			exe := windows.UTF16ToString(entry.ExeFile[:])
			if isAgyProcessName(exe) {
				if owned, imagePath := windowsProcessOwnedBy(entry.ProcessID, curUser.User.Sid); owned {
					cmdText := imagePath
					if cmdText == "" {
						cmdText = exe
					}
					if len(cmdText) > 200 {
						cmdText = cmdText[:200]
					}
					out = append(out, RunningProcess{PID: pid, Command: cmdText})
				}
			}
		}
		entry.Size = uint32(unsafe.Sizeof(entry))
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return out, nil
}

func windowsProcessOwnedBy(pid uint32, wantSID *windows.SID) (bool, string) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false, ""
	}
	defer func() { _ = windows.CloseHandle(h) }()

	var tok windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err != nil {
		return false, ""
	}
	defer func() { _ = tok.Close() }()

	tu, err := tok.GetTokenUser()
	if err != nil || tu == nil || tu.User.Sid == nil {
		return false, ""
	}
	if !windows.EqualSid(wantSID, tu.User.Sid) {
		return false, ""
	}

	buf := make([]uint16, windows.MAX_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err == nil && size > 0 {
		return true, strings.TrimSpace(windows.UTF16ToString(buf[:size]))
	}
	return true, ""
}
