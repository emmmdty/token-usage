//go:build windows

package codex

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/emmmdty/token-usage/internal/envutil"
	"golang.org/x/sys/windows"
)

type winProcess struct {
	ProcessID       int    `json:"ProcessId"`
	ParentProcessID int    `json:"ParentProcessId"`
	Name            string `json:"Name"`
	CommandLine     string `json:"CommandLine"`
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

func queryWindowsCIMProcesses() ([]winProcess, error) {
	script := `Get-CimInstance Win32_Process | Select-Object ProcessId,ParentProcessId,Name,CommandLine | ConvertTo-Json -Compress`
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
	return procs, nil
}

func windowsProcessOwnedByCurrentUser(pid uint32, wantSID *windows.SID) bool {
	if wantSID == nil {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()

	var tok windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err != nil {
		return false
	}
	defer func() { _ = tok.Close() }()

	tu, err := tok.GetTokenUser()
	if err != nil || tu == nil || tu.User.Sid == nil {
		return false
	}
	return windows.EqualSid(wantSID, tu.User.Sid)
}

func ancestorPIDSet(procs []winProcess, self int) map[int]bool {
	parentOf := make(map[int]int, len(procs))
	for _, p := range procs {
		if p.ProcessID > 0 {
			parentOf[p.ProcessID] = p.ParentProcessID
		}
	}
	anc := map[int]bool{self: true}
	cur := self
	for i := 0; i < 64; i++ {
		ppid, ok := parentOf[cur]
		if !ok || ppid <= 0 || anc[ppid] {
			break
		}
		anc[ppid] = true
		cur = ppid
	}
	return anc
}

func splitWindowsArgsLower(cmdline string) []string {
	raw := strings.Fields(strings.ToLower(cmdline))
	out := make([]string, 0, len(raw))
	for _, tok := range raw {
		tok = strings.Trim(tok, `"'`)
		if tok != "" {
			out = append(out, tok)
		}
	}
	return out
}

func isWindowsCodexProcess(name, cmdline string, args []string) bool {
	lowerName := strings.ToLower(strings.TrimSpace(name))
	if lowerName == "codex.exe" || lowerName == "codex" {
		return true
	}
	if lowerName == "node.exe" || lowerName == "node" {
		for _, arg := range args[min(1, len(args)):] {
			norm := strings.ReplaceAll(arg, `\`, `/`)
			if strings.HasSuffix(norm, "/codex.js") || norm == "codex.js" || strings.Contains(norm, "@openai/codex") {
				return true
			}
		}
		return false
	}
	// Only match Windows command shells when they directly execute a codex shim
	// as their target command, not arbitrary shells running grep/editors.
	if lowerName == "cmd.exe" || lowerName == "cmd" {
		for i := 1; i < len(args); i++ {
			a := args[i]
			if a == "/c" || a == "/k" || a == "/d" || a == "/q" || a == "/s" {
				continue
			}
			norm := strings.ReplaceAll(a, `\`, `/`)
			base := filepath.Base(norm)
			return base == "codex.cmd" || base == "codex.bat" || base == "codex.exe" || base == "codex"
		}
	}
	return false
}

func listWindowsCIMProcessesFiltered(managedOnly bool) ([]RunningProcess, error) {
	curUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || curUser == nil || curUser.User.Sid == nil {
		return nil, fmt.Errorf("resolve current Windows user SID: %w", err)
	}
	procs, err := queryWindowsCIMProcesses()
	if err != nil {
		return nil, err
	}
	skipPIDs := ancestorPIDSet(procs, os.Getpid())
	var out []RunningProcess
	for _, p := range procs {
		if p.ProcessID <= 0 || skipPIDs[p.ProcessID] {
			continue
		}
		args := splitWindowsArgsLower(p.CommandLine)
		isManaged := hasManagedDaemonArg(args)
		if managedOnly != isManaged {
			continue
		}
		if !isWindowsCodexProcess(p.Name, p.CommandLine, args) {
			continue
		}
		if !windowsProcessOwnedByCurrentUser(uint32(p.ProcessID), curUser.User.Sid) {
			continue
		}
		command := p.CommandLine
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

// processAliveAndCodex reports whether pid is alive, owned by the current
// user, not the current process, and belongs to Codex or its managed daemon.
func processAliveAndCodex(pid int) bool {
	if pid <= 0 || pid == os.Getpid() {
		return false
	}
	curUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || curUser == nil || curUser.User.Sid == nil {
		return false
	}
	if !windowsProcessOwnedByCurrentUser(uint32(pid), curUser.User.Sid) {
		return false
	}
	procs, err := queryWindowsCIMProcesses()
	if err != nil {
		return false
	}
	skipPIDs := ancestorPIDSet(procs, os.Getpid())
	if skipPIDs[pid] {
		return false
	}
	for _, p := range procs {
		if p.ProcessID != pid {
			continue
		}
		args := splitWindowsArgsLower(p.CommandLine)
		return isWindowsCodexProcess(p.Name, p.CommandLine, args)
	}
	return false
}
