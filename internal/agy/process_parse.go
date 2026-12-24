package agy

import (
	"path/filepath"
	"strconv"
	"strings"
)

// isAgyProcessName reports whether an executable base name belongs to the agy
// CLI (Unix "agy" or Windows "agy.exe").
func isAgyProcessName(name string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(name)))
	return base == "agy" || base == "agy.exe"
}

// parseAgyProcessList parses the output of
// `ps -axo uid=,pid=,comm=,args=` and keeps current-user agy processes.
func parseAgyProcessList(out string, uid, self int) []RunningProcess {
	var procs []RunningProcess
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		u, err := strconv.Atoi(fields[0])
		if err != nil || u != uid {
			continue
		}
		pid, err := strconv.Atoi(fields[1])
		if err != nil || pid <= 0 || pid == self {
			continue
		}
		if !isAgyProcessName(fields[2]) {
			continue
		}
		command := ""
		if len(fields) > 3 {
			command = strings.Join(fields[3:], " ")
			if len(command) > 200 {
				command = command[:200]
			}
		}
		procs = append(procs, RunningProcess{PID: pid, Command: command})
	}
	return procs
}
