package codex

import (
	"context"
	"errors"
	"testing"
)

func TestTerminateProcessesStopsVerifiedProcesses(t *testing.T) {
	running := []RunningProcess{
		{PID: 4242, Command: "codex --session abc"},
		{PID: 4243, Command: "codex app"},
	}
	stopped := map[int]bool{}

	m := &Manager{
		Processes: func() ([]RunningProcess, error) {
			var rem []RunningProcess
			for _, p := range running {
				if !stopped[p.PID] {
					rem = append(rem, p)
				}
			}
			return rem, nil
		},
		StopProcess: func(pid int) error {
			stopped[pid] = true
			return nil
		},
	}

	n, err := m.TerminateProcesses(context.Background())
	if err != nil {
		t.Fatalf("TerminateProcesses failed: %v", err)
	}
	if n != 2 {
		t.Errorf("stopped = %d, want 2", n)
	}
	if !stopped[4242] || !stopped[4243] {
		t.Errorf("expected both PIDs stopped, got %+v", stopped)
	}
}

func TestProcessesRunningErrorUnwrap(t *testing.T) {
	err := &ProcessesRunningError{Processes: []RunningProcess{{PID: 100, Command: "codex"}}}
	if !errors.Is(err, ErrProcessesRunning) {
		t.Error("ProcessesRunningError must unwrap to ErrProcessesRunning")
	}
	if err.Error() == "" {
		t.Error("expected non-empty localized error text")
	}
}
