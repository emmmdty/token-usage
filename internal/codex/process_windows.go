//go:build windows

package codex

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/emmmdty/token-usage/internal/envutil"
)

type winProcess struct {
	ProcessID   int    `json:"ProcessId"`
	Name        string `json:"Name"`
	CommandLine string `json:"CommandLine"`
}

func sanitizedCommand(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.Env = envutil.SanitizedEnv(nil)
	return cmd
}

func listRunningCodexProcesses() ([]RunningProcess, error) {
	procs, err := listWindowsCIMProcesses()
	if err == nil {
		return procs, nil
	}
	// tasklist cannot see Node-hosted `node.exe codex.js` processes, so a
	// successful tasklist check is not sufficient to declare the system
	// safe. Return an error and let switch refuse conservatively.
	if _, taskErr := listWindowsTasklistProcesses(); taskErr == nil {
		return nil, fmt.Errorf("cannot fully enumerate Windows processes: %w", err)
	}
	return nil, err
}

func listManagedDaemonProcesses() ([]RunningProcess, error) {
	procs, err := listWindowsCIMProcessesFiltered(true)
	if err != nil {
		return nil, err
	}
	return procs, nil
}

func listWindowsCIMProcesses() ([]RunningProcess, error) {
	return listWindowsCIMProcessesFiltered(false)
}

func listWindowsCIMProcessesFiltered(managedOnly bool) ([]RunningProcess, error) {
	script := `Get-CimInstance Win32_Process | Select-Object ProcessId,Name,CommandLine | ConvertTo-Json -Compress`
	cmd := sanitizedCommand("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	data, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return nil, nil
	}
	var procs []winProcess
	if strings.HasPrefix(text, "[") {
		if err := json.Unmarshal([]byte(text), &procs); err != nil {
			return nil, err
		}
	} else {
		var one winProcess
		if err := json.Unmarshal([]byte(text), &one); err != nil {
			return nil, err
		}
		if one.ProcessID != 0 {
			procs = append(procs, one)
		}
	}
	self := os.Getpid()
	var out []RunningProcess
	for _, p := range procs {
		if p.ProcessID <= 0 || p.ProcessID == self {
			continue
		}
		cmdline := p.CommandLine
		lowerCmd := strings.ReplaceAll(strings.ToLower(cmdline), `\`, `/`)
		args := strings.Fields(strings.ToLower(cmdline))
		isManaged := hasManagedDaemonArg(args)
		if managedOnly != isManaged {
			continue
		}
		name := strings.ToLower(p.Name)
		isCodex := name == "codex.exe" || name == "codex"
		if !isCodex {
			if strings.Contains(lowerCmd, "codex.js") ||
				strings.Contains(lowerCmd, "@openai/codex") ||
				strings.Contains(lowerCmd, "/codex.cmd") ||
				strings.Contains(lowerCmd, "/codex.bat") ||
				strings.Contains(lowerCmd, "/codex.exe") {
				isCodex = true
			}
		}
		if !isCodex {
			continue
		}
		command := cmdline
		if command == "" {
			command = p.Name
		}
		if len(command) > 160 {
			command = command[:160] + "..."
		}
		out = append(out, RunningProcess{PID: p.ProcessID, Command: command})
	}
	return out, nil
}

func listWindowsTasklistProcesses() ([]RunningProcess, error) {
	cmd := sanitizedCommand("tasklist", "/FI", "IMAGENAME eq codex.exe", "/NH", "/FO", "CSV")
	data, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var out []RunningProcess
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.HasPrefix(line, `"`) {
			continue
		}
		fields := strings.Split(line, `","`)
		if len(fields) < 2 {
			continue
		}
		name := strings.Trim(fields[0], `"`)
		if !strings.EqualFold(name, "codex.exe") {
			continue
		}
		pid, _ := strconv.Atoi(strings.Trim(fields[1], `"`))
		if pid > 0 {
			out = append(out, RunningProcess{PID: pid, Command: name})
		}
	}
	return out, nil
}

// processAliveAndCodex reports whether pid is alive and belongs to Codex or
// its managed daemon.
func processAliveAndCodex(pid int) bool {
	if pid <= 0 {
		return false
	}
	cmd := sanitizedCommand("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH", "/FO", "CSV")
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	lower := strings.ToLower(string(out))
	return strings.Contains(lower, `"codex.exe"`) || strings.Contains(lower, `"codex"`)
}
