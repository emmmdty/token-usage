//go:build !windows

package codex

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/emmmdty/token-usage/internal/envutil"
)

func sanitizedCommand(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.Env = envutil.SanitizedEnv(nil)
	return cmd
}

func listRunningCodexProcesses() ([]RunningProcess, error) {
	if runtime.GOOS == "linux" {
		if procs, err := listProcCodexProcesses(); err == nil {
			return procs, nil
		}
	}
	return listPgrepCodexProcesses()
}

func listManagedDaemonProcesses() ([]RunningProcess, error) {
	if runtime.GOOS == "linux" {
		if procs, err := listProcManagedDaemonProcesses(); err == nil {
			return procs, nil
		}
	}
	return listPgrepManagedDaemons()
}

func listProcManagedDaemonProcesses() ([]RunningProcess, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	self := os.Getpid()
	var out []RunningProcess
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == self {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil || len(raw) == 0 {
			continue
		}
		parts := strings.Split(string(raw), "\x00")
		var args []string
		for _, p := range parts {
			if p != "" {
				args = append(args, p)
			}
		}
		if len(args) == 0 {
			continue
		}
		if !procOwnedByCurrentUser(filepath.Join("/proc", entry.Name())) {
			continue
		}
		exe := procExecutable(pid, args)
		if !isManagedDaemonProcess(exe, args) {
			continue
		}
		out = append(out, RunningProcess{PID: pid, Command: truncateCommand(strings.Join(args, " "))})
	}
	return out, nil
}

func listPgrepManagedDaemons() ([]RunningProcess, error) {
	cmd := sanitizedCommand("pgrep", "-f", "--", "--managed-daemon")
	data, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return nil, nil
		}
		return nil, err
	}
	var out []RunningProcess
	self := os.Getpid()
	for _, line := range strings.Fields(string(data)) {
		pid, err := strconv.Atoi(line)
		if err != nil || pid == self || !processOwnedByCurrentUser(pid) {
			continue
		}
		command := processArgs(pid)
		if command == "" {
			continue
		}
		args := strings.Fields(command)
		exe := processComm(pid)
		if exe == "" && len(args) > 0 {
			exe = args[0]
		}
		if !isManagedDaemonProcess(exe, args) {
			continue
		}
		out = append(out, RunningProcess{PID: pid, Command: truncateCommand(command)})
	}
	return out, nil
}

func listProcCodexProcesses() ([]RunningProcess, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	self := os.Getpid()
	var out []RunningProcess
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == self {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil || len(raw) == 0 {
			continue
		}
		parts := strings.Split(string(raw), "\x00")
		var args []string
		for _, p := range parts {
			if p != "" {
				args = append(args, p)
			}
		}
		if len(args) == 0 {
			continue
		}
		if !procOwnedByCurrentUser(filepath.Join("/proc", entry.Name())) {
			continue
		}
		exe := procExecutable(pid, args)
		if !isCodexProcess(exe, args) {
			continue
		}
		out = append(out, RunningProcess{PID: pid, Command: truncateCommand(strings.Join(args, " "))})
	}
	return out, nil
}

func listPgrepCodexProcesses() ([]RunningProcess, error) {
	seen := map[int]bool{}
	var out []RunningProcess
	patterns := [][]string{
		{"-x", "codex"},
		{"-f", "@openai/codex"},
		{"-f", "codex\\.js"},
	}
	for _, args := range patterns {
		cmd := sanitizedCommand("pgrep", args...)
		data, err := cmd.Output()
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
				continue
			}
			return nil, err
		}
		for _, line := range strings.Fields(string(data)) {
			pid, err := strconv.Atoi(line)
			if err != nil || pid == os.Getpid() || seen[pid] || !processOwnedByCurrentUser(pid) {
				continue
			}
			exe := processComm(pid)
			cmdline := processArgs(pid)
			if cmdline == "" {
				continue
			}
			parsedArgs := strings.Fields(cmdline)
			if exe == "" && len(parsedArgs) > 0 {
				exe = parsedArgs[0]
			}
			if !isCodexProcess(exe, parsedArgs) {
				continue
			}
			seen[pid] = true
			out = append(out, RunningProcess{PID: pid, Command: truncateCommand(cmdline)})
		}
	}
	return out, nil
}

// procOwnedByCurrentUser reports whether /proc/<pid> belongs to the current
// UID. Another user's Codex process cannot touch this user's auth files, so it
// must not block switching. Unreadable status (process exited) yields false.
func procOwnedByCurrentUser(procDir string) bool {
	status, err := os.ReadFile(filepath.Join(procDir, "status"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(status), "\n") {
		if !strings.HasPrefix(line, "Uid:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return false
		}
		uid, err := strconv.Atoi(fields[1])
		return err == nil && uid == os.Getuid()
	}
	return false
}

// processOwnedByCurrentUser is the portable fallback for macOS and systems
// without readable /proc. If ownership cannot be determined, keep the process
// (conservative, so a switch is never allowed by an unreadable ps output).
func processOwnedByCurrentUser(pid int) bool {
	out, err := sanitizedCommand("ps", "-p", strconv.Itoa(pid), "-o", "uid=").Output()
	if err != nil {
		return true
	}
	uid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return true
	}
	return uid == os.Getuid()
}

func processArgs(pid int) string {
	out, err := sanitizedCommand("ps", "-p", strconv.Itoa(pid), "-o", "args=").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func processComm(pid int) string {
	out, err := sanitizedCommand("ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// processOwnedByCurrentUserStrict fails closed when ownership cannot be
// verified, for use before signaling processes or validating daemon PIDs.
func processOwnedByCurrentUserStrict(pid int) bool {
	if runtime.GOOS == "linux" {
		return procOwnedByCurrentUser(filepath.Join("/proc", strconv.Itoa(pid)))
	}
	out, err := sanitizedCommand("ps", "-p", strconv.Itoa(pid), "-o", "uid=").Output()
	if err != nil {
		return false
	}
	uid, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return false
	}
	return uid == os.Getuid()
}

// processAliveAndCodex reports whether pid is a live process owned by the
// current user (not self) that matches Codex or its managed daemon.
func processAliveAndCodex(pid int) bool {
	if pid <= 0 || pid == os.Getpid() {
		return false
	}
	// Reject EPERM (another user's process) as well as ESRCH.
	if err := syscall.Kill(pid, 0); err != nil {
		return false
	}
	if !processOwnedByCurrentUserStrict(pid) {
		return false
	}
	if runtime.GOOS == "linux" {
		raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
		if err != nil || len(raw) == 0 {
			return false
		}
		var args []string
		for _, p := range strings.Split(string(raw), "\x00") {
			if p != "" {
				args = append(args, p)
			}
		}
		if len(args) == 0 {
			return false
		}
		exe := procExecutable(pid, args)
		return isCodexExecutable(exe, args)
	}
	cmdline := processArgs(pid)
	if cmdline == "" {
		return false
	}
	args := strings.Fields(cmdline)
	exe := processComm(pid)
	if exe == "" && len(args) > 0 {
		exe = args[0]
	}
	return isCodexExecutable(exe, args)
}

func isCodexProcess(exe string, args []string) bool {
	if hasManagedDaemonArg(args) {
		return false
	}
	return isCodexExecutable(exe, args)
}

func isManagedDaemonProcess(exe string, args []string) bool {
	return hasManagedDaemonArg(args) && isCodexExecutable(exe, args)
}

func procExecutable(pid int, args []string) string {
	exe, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "exe"))
	if err == nil && exe != "" {
		return exe
	}
	if len(args) > 0 {
		return args[0]
	}
	return ""
}

func isCodexExecutable(exe string, args []string) bool {
	if len(args) == 0 {
		return false
	}
	if strings.HasSuffix(strings.ToLower(exe), " (deleted)") {
		exe = exe[:len(exe)-len(" (deleted)")]
	}
	exeBase := strings.ToLower(filepath.Base(exe))
	if exeBase == "codex" || exeBase == "codex.exe" {
		return true
	}
	// Shell wrappers (e.g. bash /path/codex ...): only inspect the script
	// argument, never arbitrary later arguments so `vim /tmp/codex` is not
	// mistaken for Codex.
	if isUnixShell(exeBase) {
		for _, arg := range args[1:] {
			if strings.HasPrefix(arg, "-") {
				continue
			}
			base := strings.ToLower(filepath.Base(arg))
			if base == "codex" || base == "codex.exe" {
				return true
			}
			break
		}
		return false
	}
	// npm/Node entrypoint: node .../@openai/codex/bin/codex.js ...
	if exeBase == "node" || exeBase == "nodejs" || exeBase == "node.exe" {
		for _, arg := range args[1:] {
			lower := strings.ToLower(arg)
			if strings.HasSuffix(lower, "codex.js") || strings.Contains(lower, "@openai/codex") {
				return true
			}
		}
	}
	return false
}

func isUnixShell(base string) bool {
	switch base {
	case "sh", "bash", "zsh", "dash", "ksh", "fish":
		return true
	}
	return false
}

func truncateCommand(s string) string {
	const max = 160
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
