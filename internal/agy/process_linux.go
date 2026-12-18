//go:build linux

package agy

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// listRunningAgyProcesses scans /proc for live processes owned by the
// current user whose executable name is agy. It is used only by switch to
// avoid replacing the active token under a running interactive session.
func listRunningAgyProcesses() ([]RunningProcess, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	uid := os.Getuid()
	var out []RunningProcess
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 || pid == os.Getpid() {
			continue
		}
		base := filepath.Join("/proc", entry.Name())
		comm, err := os.ReadFile(filepath.Join(base, "comm"))
		if err != nil {
			continue
		}
		matched := strings.TrimSpace(string(comm)) == "agy"
		if !matched {
			if exe, err := os.Readlink(filepath.Join(base, "exe")); err == nil {
				if strings.HasSuffix(strings.ToLower(exe), " (deleted)") {
					exe = exe[:len(exe)-len(" (deleted)")]
				}
				matched = strings.ToLower(filepath.Base(exe)) == "agy"
			}
		}
		if !matched {
			continue
		}
		status, err := os.ReadFile(filepath.Join(base, "status"))
		if err != nil {
			continue
		}
		if !procOwnedByUID(string(status), uid) {
			continue
		}
		cmdline, _ := os.ReadFile(filepath.Join(base, "cmdline"))
		cmdText := strings.TrimSpace(strings.ReplaceAll(string(cmdline), "\x00", " "))
		if len(cmdText) > 200 {
			cmdText = cmdText[:200]
		}
		out = append(out, RunningProcess{PID: pid, Command: cmdText})
	}
	return out, nil
}

func procOwnedByUID(status string, uid int) bool {
	for _, line := range strings.Split(status, "\n") {
		if !strings.HasPrefix(line, "Uid:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return false
		}
		v, err := strconv.Atoi(fields[1])
		return err == nil && v == uid
	}
	return false
}
