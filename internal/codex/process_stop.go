package codex

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/emmmdty/token-usage/internal/i18n"
)

// ErrProcessesRunning marks a refusal caused by active Codex processes owned
// by the current user.
var ErrProcessesRunning = errors.New("codex processes running")

// ProcessesRunningError carries the exact running processes that blocked an
// auth switch so CLI and GUI callers can display them and ask for explicit
// confirmation before stopping them.
type ProcessesRunningError struct {
	Processes []RunningProcess
}

func (e *ProcessesRunningError) Error() string {
	return i18n.T("codex.error.processes_running", len(e.Processes))
}

func (e *ProcessesRunningError) Unwrap() error {
	return ErrProcessesRunning
}

// TerminateProcesses gracefully stops currently running Codex processes owned
// by the current user and waits briefly for them to exit. Callers MUST obtain
// explicit user confirmation before invoking this helper.
func (m *Manager) TerminateProcesses(ctx context.Context) (int, error) {
	m.ensureDefaults()
	if ctx == nil {
		ctx = context.Background()
	}
	procs, err := m.RunningProcesses()
	if err != nil {
		return 0, fmt.Errorf("%s", i18n.T("codex.error.process_check", err))
	}
	if len(procs) == 0 {
		return 0, nil
	}
	stopFn := m.StopProcess
	verifyLive := false
	if stopFn == nil {
		stopFn = stopProcessGraceful
		verifyLive = true
	}
	stopped := 0
	var firstErr error
	for _, p := range procs {
		if p.PID <= 0 {
			continue
		}
		// Re-verify ownership and executable identity right before signaling
		// to narrow PID-reuse windows and fail closed on unknown ownership.
		if verifyLive && !processAliveAndCodex(p.PID) {
			continue
		}
		if err := stopFn(p.PID); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		stopped++
	}
	if firstErr != nil && stopped == 0 {
		return 0, firstErr
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return stopped, ctx.Err()
		}
		remaining, err := m.RunningProcesses()
		if err != nil {
			return stopped, fmt.Errorf("%s", i18n.T("codex.error.process_check", err))
		}
		if len(remaining) == 0 {
			return stopped, nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	remaining, err := m.RunningProcesses()
	if err != nil {
		return stopped, fmt.Errorf("%s", i18n.T("codex.error.process_check", err))
	}
	if len(remaining) > 0 {
		return stopped, &ProcessesRunningError{Processes: remaining}
	}
	return stopped, nil
}
