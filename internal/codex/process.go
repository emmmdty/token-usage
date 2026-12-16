package codex

// RunningProcess describes a detected Codex process.
type RunningProcess struct {
	PID     int    `json:"pid"`
	Command string `json:"command"`
}
