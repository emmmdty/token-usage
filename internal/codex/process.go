package codex

import "strings"

// RunningProcess describes a detected Codex process.
type RunningProcess struct {
	PID     int    `json:"pid"`
	Command string `json:"command"`
}

func hasManagedDaemonArg(args []string) bool {
	for _, a := range args {
		if a == "--managed-daemon" || strings.HasPrefix(a, "--managed-daemon=") {
			return true
		}
	}
	return false
}
