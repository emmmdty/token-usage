package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/envutil"
	"github.com/emmmdty/token-usage/internal/i18n"
	"golang.org/x/term"
)

// DaemonState describes the Codex app-server daemon.
type DaemonState string

const (
	DaemonRunning     DaemonState = "running"
	DaemonStopped     DaemonState = "stopped"
	DaemonUnsupported DaemonState = "unsupported"
	DaemonUnknown     DaemonState = "unknown"
)

const (
	loginTimeout    = 10 * time.Minute
	daemonTimeout   = 30 * time.Second
	daemonProbeTime = 5 * time.Second
	expirySkew      = 60 * time.Second
)

// Manager coordinates Codex auth discovery, storage, login and switching.
type Manager struct {
	Store      *Store
	ActivePath string
	CodexHome  string
	CodexBin   string
	ExtraDirs  []string

	// Injectable hooks (defaults are wired by NewManager).
	Processes          func() ([]RunningProcess, error)
	DaemonProcesses    func() ([]RunningProcess, error)
	DaemonStatus       func(context.Context) (DaemonState, error)
	DaemonStop         func(context.Context) error
	DaemonStart        func(context.Context) error
	LoginRunner        func(context.Context, string, bool) error
	Now                func() time.Time
	IsTTY              func() bool
	SQLite             SQLiteRunner
	StopProcess        func(pid int) error
	WindowsAuthSources func() []string

	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer

	beforeSessionReplace func(string)
}

// NewManager builds a Manager from the current config and environment.
func NewManager(cfg *config.Config) (*Manager, error) {
	home, err := DefaultCodexHome()
	if err != nil {
		return nil, err
	}
	activePath := filepath.Join(home, "auth.json")
	var dirs []string
	if cfg != nil {
		if p, ok := cfg.Providers["codex"]; ok {
			if strings.TrimSpace(p.AuthPath) != "" {
				activePath = ExpandPath(p.AuthPath)
			}
			for _, d := range p.AuthDirs {
				if d = strings.TrimSpace(d); d != "" {
					dirs = append(dirs, ExpandPath(d))
				}
			}
		}
	}
	store, err := DefaultStore()
	if err != nil {
		return nil, err
	}
	bin := resolveCodexBinary()
	// Keep the official CLI's CODEX_HOME aligned with a custom auth_path
	// when that path is a standard <CODEX_HOME>/auth.json layout.
	cliHome := home
	activePath = cleanAbs(activePath)
	if filepath.Base(activePath) == "auth.json" {
		cliHome = filepath.Dir(activePath)
	}
	cliHome = cleanAbs(cliHome)
	m := &Manager{
		Store:      store,
		ActivePath: activePath,
		CodexHome:  cliHome,
		CodexBin:   bin,
		ExtraDirs:  dirs,
		Processes:  listRunningCodexProcesses,
		Now:        time.Now,
		Stdin:      os.Stdin,
		Stdout:     os.Stdout,
		Stderr:     os.Stderr,
	}
	m.DaemonStatus = m.defaultDaemonStatus
	m.DaemonStop = m.defaultDaemonStop
	m.DaemonStart = m.defaultDaemonStart
	m.LoginRunner = m.defaultLoginRunner
	return m, nil
}

func (m *Manager) ensureDefaults() {
	if m == nil {
		return
	}
	if m.Store == nil {
		if s, err := DefaultStore(); err == nil {
			m.Store = s
		}
	}
	if m.Now == nil {
		m.Now = time.Now
	}
	if m.Stdin == nil {
		m.Stdin = os.Stdin
	}
	if m.Stdout == nil {
		m.Stdout = os.Stdout
	}
	if m.Stderr == nil {
		m.Stderr = os.Stderr
	}
	if m.Processes == nil {
		m.Processes = listRunningCodexProcesses
	}
	if m.DaemonProcesses == nil {
		m.DaemonProcesses = listManagedDaemonProcesses
	}
	if m.CodexHome == "" {
		if h, err := DefaultCodexHome(); err == nil {
			m.CodexHome = h
		}
	}
	if m.CodexHome != "" {
		m.CodexHome = cleanAbs(m.CodexHome)
	}
	if m.ActivePath == "" {
		if p, err := DefaultActiveAuthPath(); err == nil {
			m.ActivePath = p
		}
	}
	if m.ActivePath != "" {
		m.ActivePath = cleanAbs(m.ActivePath)
	}
	if m.DaemonStatus == nil {
		m.DaemonStatus = m.defaultDaemonStatus
	}
	if m.DaemonStop == nil {
		m.DaemonStop = m.defaultDaemonStop
	}
	if m.DaemonStart == nil {
		m.DaemonStart = m.defaultDaemonStart
	}
	if m.LoginRunner == nil {
		m.LoginRunner = m.defaultLoginRunner
	}
	if m.IsTTY == nil {
		m.IsTTY = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }
	}
	if m.SQLite == nil {
		m.SQLite = NewSQLiteCLI()
	}
	if m.WindowsAuthSources == nil {
		m.WindowsAuthSources = defaultWindowsAuthSources
	}
}

// resolveCodexBinary finds the official codex CLI. On Unix it skips shell
// script wrappers (for example a user's local `codex` wrapper that runs
// helper commands before launching Codex) when another executable exists
// later in PATH, so read-only TU commands do not trigger wrapper side
// effects. TOKEN_USAGE_CODEX_BIN overrides the lookup.
func resolveCodexBinary() string {
	if env := strings.TrimSpace(os.Getenv("TOKEN_USAGE_CODEX_BIN")); env != "" {
		return env
	}
	first, _ := exec.LookPath("codex")
	if runtime.GOOS == "windows" {
		// Prefer a later native codex.exe over a wrapper .cmd/.bat when both
		// exist in PATH; otherwise keep the npm shim and run it via cmd.exe.
		if first == "" || !isWindowsBatch(first) {
			return first
		}
		var fallback string
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			if dir == "" {
				continue
			}
			for _, name := range []string{"codex.exe", "codex.cmd", "codex.bat"} {
				candidate := filepath.Join(dir, name)
				info, err := os.Stat(candidate)
				if err != nil || info.IsDir() {
					continue
				}
				if isWindowsBatch(candidate) {
					if fallback == "" {
						fallback = candidate
					}
					continue
				}
				return candidate
			}
		}
		if fallback != "" {
			return fallback
		}
		return first
	}
	if first == "" || !isShellScript(first) {
		return first
	}
	var fallback string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, "codex")
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() || info.Mode()&0111 == 0 {
			continue
		}
		if isShellScript(candidate) {
			if fallback == "" {
				fallback = candidate
			}
			continue
		}
		return candidate
	}
	if fallback != "" {
		return fallback
	}
	return first
}

func isWindowsBatch(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat")
}

func isShellScript(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, 128)
	n, _ := f.Read(buf)
	if n < 2 || buf[0] != '#' || buf[1] != '!' {
		return false
	}
	line := string(buf[2:n])
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = line[:idx]
	}
	fields := strings.Fields(strings.ToLower(line))
	if len(fields) == 0 {
		return false
	}
	// Skip optional env options such as `env -S bash -eu` and command
	// flags such as `/bin/bash -e` to find the interpreter name.
	for i, f := range fields {
		base := filepath.Base(f)
		if base == "env" {
			continue
		}
		if strings.HasPrefix(f, "-") {
			continue
		}
		if i == 0 && (base == "sh" || base == "bash" || base == "zsh" || base == "dash" || base == "ksh" || base == "fish") {
			return true
		}
		switch base {
		case "sh", "bash", "zsh", "dash", "ksh", "fish":
			return true
		}
	}
	return false
}

func sanitizedEnv(overrides map[string]string) []string {
	return envutil.SanitizedEnv(overrides)
}

func (m *Manager) cliEnv() []string {
	overrides := map[string]string{}
	if m.CodexHome != "" {
		overrides["CODEX_HOME"] = m.CodexHome
	}
	return sanitizedEnv(overrides)
}

func loginEnv(home string) []string {
	return sanitizedEnv(map[string]string{"CODEX_HOME": home})
}

// RunningProcesses returns currently running Codex processes.
func (m *Manager) RunningProcesses() ([]RunningProcess, error) {
	m.ensureDefaults()
	if m.Processes == nil {
		return nil, nil
	}
	return m.Processes()
}

// ManagedDaemonProcesses returns live official app-server daemon processes,
// including daemon processes whose pid/socket control files are missing.
func (m *Manager) ManagedDaemonProcesses() ([]RunningProcess, error) {
	m.ensureDefaults()
	if m.DaemonProcesses == nil {
		return nil, nil
	}
	return m.DaemonProcesses()
}

// defaultDaemonStatus inspects the daemon's local pid/socket files without
// spawning the official CLI, so `tu codex status` stays strictly read-only.
// Stale pid/socket files left by a crashed daemon are treated as stopped.
func (m *Manager) defaultDaemonStatus(ctx context.Context) (DaemonState, error) {
	if m.CodexHome == "" {
		return DaemonUnsupported, nil
	}
	pidPath := filepath.Join(m.CodexHome, "app-server-daemon", "daemon.pid")
	if pid, ok := readDaemonPID(pidPath); ok && processAliveAndCodex(pid) {
		return DaemonRunning, nil
	}
	sockPath := filepath.Join(m.CodexHome, "app-server-control", "app-server-control.sock")
	if _, err := os.Lstat(sockPath); err == nil {
		conn, dialErr := net.DialTimeout("unix", sockPath, 200*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			return DaemonRunning, nil
		}
		if errors.Is(dialErr, os.ErrPermission) {
			return DaemonUnknown, fmt.Errorf("%s", i18n.T("codex.error.daemon_status", dialErr.Error()))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return DaemonUnknown, fmt.Errorf("%s", i18n.T("codex.error.daemon_status", err.Error()))
	}
	return DaemonStopped, nil
}

func readDaemonPID(path string) (int, bool) {
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 4096 {
		return 0, false
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return 0, false
	}
	if strings.HasPrefix(text, "{") {
		var obj struct {
			PID int `json:"pid"`
		}
		if json.Unmarshal([]byte(text), &obj) == nil && obj.PID > 0 {
			return obj.PID, true
		}
		return 0, false
	}
	if pid, err := strconv.Atoi(text); err == nil && pid > 0 {
		return pid, true
	}
	fields := strings.Fields(text)
	if len(fields) > 0 {
		if pid, err := strconv.Atoi(fields[0]); err == nil && pid > 0 {
			return pid, true
		}
	}
	return 0, false
}

func (m *Manager) newCodexCommand(ctx context.Context, args ...string) *exec.Cmd {
	return newPlatformCodexCommand(ctx, m.CodexBin, args...)
}

func (m *Manager) runDaemonCommand(ctx context.Context, action string) error {
	if m.CodexBin == "" {
		return errors.New(i18n.T("codex.error.cli_missing"))
	}
	ctx, cancel := context.WithTimeout(ctx, daemonTimeout)
	defer cancel()
	cmd := m.newCodexCommand(ctx, "app-server", "daemon", action)
	cmd.Env = m.cliEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(out))
		if text == "" {
			text = err.Error()
		}
		return fmt.Errorf("%s", i18n.T("codex.error.daemon_action", action, text))
	}
	return nil
}

func (m *Manager) defaultDaemonStop(ctx context.Context) error {
	return m.runDaemonCommand(ctx, "stop")
}

func (m *Manager) defaultDaemonStart(ctx context.Context) error {
	return m.runDaemonCommand(ctx, "start")
}

// DaemonState probes the daemon without starting or stopping it.
func (m *Manager) DaemonState(ctx context.Context) (DaemonState, error) {
	m.ensureDefaults()
	if m.DaemonStatus == nil {
		return DaemonUnsupported, nil
	}
	return m.DaemonStatus(ctx)
}

func (m *Manager) defaultLoginRunner(ctx context.Context, home string, deviceAuth bool) error {
	if m.CodexBin == "" {
		return errors.New(i18n.T("codex.error.cli_missing"))
	}
	ctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	args := []string{"login"}
	if deviceAuth {
		args = append(args, "--device-auth")
	}
	cmd := m.newCodexCommand(ctx, args...)
	cmd.Env = loginEnv(home)
	cmd.Stdin = m.Stdin
	cmd.Stdout = m.Stdout
	cmd.Stderr = m.Stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return errors.New(i18n.T("codex.error.login_timeout"))
		}
		return fmt.Errorf("%s", i18n.T("codex.error.login_failed", err))
	}
	return nil
}

// Login runs the official Codex login flow in an isolated CODEX_HOME and
// stores the resulting auth document. It never touches the active auth file.
func (m *Manager) Login(ctx context.Context, name string, deviceAuth bool) (StoredAccount, error) {
	m.ensureDefaults()
	if m.CodexBin == "" {
		return StoredAccount{}, errors.New(i18n.T("codex.error.cli_missing"))
	}
	if ctx == nil {
		ctx = context.Background()
	}
	staging, err := os.MkdirTemp("", "token-usage-codex-login-*")
	if err != nil {
		return StoredAccount{}, err
	}
	defer func() { _ = os.RemoveAll(staging) }()

	// Force file credential storage and disable the daemon in the staging
	// home so the user's active CODEX_HOME and keyring are untouched.
	cfg := "cli_auth_credentials_store = \"file\"\n\n[features]\ndaemon_auto_start = false\n"
	if err := os.WriteFile(filepath.Join(staging, "config.toml"), []byte(cfg), 0600); err != nil {
		return StoredAccount{}, err
	}
	if err := m.LoginRunner(ctx, staging, deviceAuth); err != nil {
		return StoredAccount{}, err
	}
	raw, doc, err := ReadAuthFile(filepath.Join(staging, "auth.json"))
	if err != nil {
		return StoredAccount{}, fmt.Errorf("%s", i18n.T("codex.error.login_no_auth", err))
	}
	if !doc.HasRefreshToken() {
		return StoredAccount{}, errors.New(i18n.T("codex.error.missing_refresh"))
	}
	return m.Store.SaveAccount(raw, name)
}

// Adopt copies an existing auth file into the managed store without
// modifying the source. The snapshot remains switchable.
func (m *Manager) Adopt(path, name string) (StoredAccount, error) {
	m.ensureDefaults()
	path = ExpandPath(path)
	info, err := os.Lstat(path)
	if err != nil {
		return StoredAccount{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return StoredAccount{}, ErrSymlink
	}
	if !info.Mode().IsRegular() {
		return StoredAccount{}, fmt.Errorf("%s", i18n.T("codex.error.not_regular_file", path))
	}
	raw, doc, err := ReadAuthFile(path)
	if err != nil {
		return StoredAccount{}, err
	}
	if !doc.HasRefreshToken() {
		return StoredAccount{}, errors.New(i18n.T("codex.error.missing_refresh"))
	}
	return m.Store.SaveAccount(raw, name)
}

// Remove deletes a managed snapshot; active auth files are never touched.
func (m *Manager) Remove(query string) (StoredAccount, error) {
	m.ensureDefaults()
	return m.Store.RemoveAccount(query)
}

// SwitchResult describes the outcome of Switch.
type SwitchResult struct {
	AccountName        string `json:"account_name,omitempty"`
	Identity           string `json:"identity,omitempty"`
	Switched           bool   `json:"switched"`
	AlreadyActive      bool   `json:"already_active,omitempty"`
	SavedActive        bool   `json:"saved_active,omitempty"`
	DaemonWasRunning   bool   `json:"daemon_was_running,omitempty"`
	DaemonRestartError string `json:"daemon_restart_error,omitempty"`
	Warning            string `json:"warning,omitempty"`
}

// Switch atomically replaces the active auth.json with a managed snapshot
// after stopping the app-server daemon and verifying no Codex process is
// running. It saves the current active auth bytes into the managed store
// before overwriting.
func (m *Manager) Switch(ctx context.Context, query string) (SwitchResult, error) {
	m.ensureDefaults()
	if ctx == nil {
		ctx = context.Background()
	}
	if m.Store == nil {
		return SwitchResult{}, errors.New(i18n.T("codex.error.store_unavailable"))
	}
	var res SwitchResult
	// Precheck active identity so switching to the already-active account
	// does not stop a running daemon unnecessarily.
	err := m.Store.WithLock(func() error {
		meta, err := m.Store.loadMeta()
		if err != nil {
			return err
		}
		am, ok, err := m.Store.findByNameLocked(meta, query)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%s", i18n.T("codex.error.account_not_found", query))
		}
		if !validStoreID(am.ID) {
			return fmt.Errorf("%s", i18n.T("codex.error.store_corrupt", am.ID))
		}
		targetRaw, targetDoc, err := ReadAuthFile(m.Store.AccountPath(am.ID))
		if err != nil {
			return err
		}
		if targetDoc.ID() != am.ID {
			return fmt.Errorf("%s", i18n.T("codex.error.store_corrupt", am.ID))
		}
		if !targetDoc.HasRefreshToken() {
			return errors.New(i18n.T("codex.error.missing_refresh"))
		}
		res.AccountName = am.Name
		res.Identity = targetDoc.DisplayIdentity()

		now := m.Now()
		var oldRaw []byte
		var activeDoc *AuthDoc
		activeExists := false
		oldRaw, activeDoc, err = ReadAuthFile(m.ActivePath)
		if err == nil {
			activeExists = true
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s", i18n.T("codex.error.active_unreadable", m.ActivePath, err))
		}
		if activeExists && activeDoc.IdentityKey() == targetDoc.IdentityKey() && !isAuthDocFresher(targetDoc, activeDoc, now) {
			// Only refresh the snapshot from an active file that still has a
			// refresh token; never overwrite a usable snapshot with an
			// access-token-only file or clobber a fresher re-logged-in snapshot.
			if activeDoc.HasRefreshToken() && !bytes.Equal(oldRaw, targetRaw) {
				if err := m.Store.updateAccountRawLocked(am.ID, oldRaw, activeDoc); err != nil {
					return err
				}
				am.Name = m.Store.updatedAccountNameLocked(meta, am.ID, am, targetDoc, activeDoc)
				if activeDoc.AccountID != "" {
					am.AccountID = activeDoc.AccountID
				}
				am.UpdatedAt = now.UTC()
				meta.Accounts[am.ID] = am
				if err := m.Store.saveMeta(meta); err != nil {
					return err
				}
				res.AccountName = am.Name
				res.Identity = activeDoc.DisplayIdentity()
			}
			res.AlreadyActive = true
			return nil
		}
		if activeExists && activeDoc.IdentityKey() != targetDoc.IdentityKey() && !activeDoc.HasRefreshToken() {
			// Switching away would leave the previous active login
			// unrecoverable; require a refreshable login first.
			return errors.New(i18n.T("codex.error.active_missing_refresh"))
		}
		if filepath.Base(m.ActivePath) != "auth.json" {
			res.Warning = i18n.T("codex.warning.auth_path_not_official")
		}

		state, err := m.DaemonState(ctx)
		if err != nil {
			return err
		}
		wasRunning := false
		switch state {
		case DaemonRunning:
			if err := m.DaemonStop(ctx); err != nil {
				return err
			}
			wasRunning = true
		case DaemonUnsupported:
			if res.Warning == "" {
				res.Warning = i18n.T("codex.warning.daemon_unsupported")
			}
		case DaemonStopped:
		default:
			return errors.New(i18n.T("codex.error.daemon_unknown"))
		}
		res.DaemonWasRunning = wasRunning
		restartDaemon := func() {
			if !wasRunning {
				return
			}
			if err := m.DaemonStart(ctx); err != nil {
				res.DaemonRestartError = err.Error()
			}
		}
		// Re-check daemon state after stopping so a broken or slow stop
		// never lets auth.json be overwritten under a live daemon.
		if wasRunning {
			if postState, err := m.DaemonState(ctx); err != nil {
				restartDaemon()
				return err
			} else if postState == DaemonRunning {
				return errors.New(i18n.T("codex.error.daemon_still_running"))
			}
		}
		// Check user processes after stopping the managed daemon so the
		// daemon itself is not mistaken for a foreground Codex session.
		procs, err := m.RunningProcesses()
		if err != nil {
			restartDaemon()
			return fmt.Errorf("%s", i18n.T("codex.error.process_check", err))
		}
		if len(procs) > 0 {
			restartDaemon()
			return &ProcessesRunningError{Processes: procs}
		}
		// Also refuse if an orphan managed daemon is still alive without
		// pid/socket files.
		if daemonProcs, err := m.ManagedDaemonProcesses(); err != nil {
			restartDaemon()
			return fmt.Errorf("%s", i18n.T("codex.error.process_check", err))
		} else if len(daemonProcs) > 0 {
			restartDaemon()
			return fmt.Errorf("%s", i18n.T("codex.error.daemon_process_running", len(daemonProcs)))
		}

		// Re-read the active auth file after stopping the daemon and confirming
		// no Codex process is running so any last-second token rotation is
		// preserved instead of saving a stale refresh_token.
		freshRaw, freshDoc, rereadErr := ReadAuthFile(m.ActivePath)
		if rereadErr == nil {
			oldRaw, activeDoc, activeExists = freshRaw, freshDoc, true
		} else if errors.Is(rereadErr, os.ErrNotExist) {
			oldRaw, activeDoc, activeExists = nil, nil, false
		} else {
			restartDaemon()
			return fmt.Errorf("%s", i18n.T("codex.error.active_unreadable", m.ActivePath, rereadErr))
		}
		now = m.Now()
		if activeExists && activeDoc.IdentityKey() != targetDoc.IdentityKey() && !activeDoc.HasRefreshToken() {
			restartDaemon()
			return errors.New(i18n.T("codex.error.active_missing_refresh"))
		}
		if activeExists && activeDoc.IdentityKey() == targetDoc.IdentityKey() && !isAuthDocFresher(targetDoc, activeDoc, now) {
			if activeDoc.HasRefreshToken() && !bytes.Equal(oldRaw, targetRaw) {
				if err := m.Store.updateAccountRawLocked(am.ID, oldRaw, activeDoc); err != nil {
					restartDaemon()
					return err
				}
				am.Name = m.Store.updatedAccountNameLocked(meta, am.ID, am, targetDoc, activeDoc)
				if activeDoc.AccountID != "" {
					am.AccountID = activeDoc.AccountID
				}
				am.UpdatedAt = now.UTC()
				meta.Accounts[am.ID] = am
				if err := m.Store.saveMeta(meta); err != nil {
					restartDaemon()
					return err
				}
				res.AccountName = am.Name
				res.Identity = activeDoc.DisplayIdentity()
			}
			res.AlreadyActive = true
			restartDaemon()
			return nil
		}

		if activeExists && activeDoc.IdentityKey() != targetDoc.IdentityKey() {
			saved, err := m.saveActiveSnapshotLocked(meta, oldRaw, activeDoc, now)
			if err != nil {
				restartDaemon()
				return err
			}
			res.SavedActive = saved
		}
		if err := writeActiveAuthFile(m.ActivePath, targetRaw); err != nil {
			restartDaemon()
			return err
		}
		checkRaw, checkDoc, err := ReadAuthFile(m.ActivePath)
		if err != nil || checkDoc.IdentityKey() != targetDoc.IdentityKey() || !bytes.Equal(checkRaw, targetRaw) {
			// Roll back to the previous active auth bytes if possible.
			var rollbackErr error
			if activeExists {
				rollbackErr = writeActiveAuthFile(m.ActivePath, oldRaw)
			} else {
				if rerr := os.Remove(m.ActivePath); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
					rollbackErr = rerr
				}
			}
			restartDaemon()
			if rollbackErr != nil {
				if err != nil {
					return fmt.Errorf("%s", i18n.T("codex.error.switch_rollback_failed", err.Error(), rollbackErr.Error()))
				}
				return fmt.Errorf("%s", i18n.T("codex.error.switch_rollback_failed", "identity mismatch", rollbackErr.Error()))
			}
			if err != nil {
				return fmt.Errorf("%s", i18n.T("codex.error.switch_verify", err))
			}
			return errors.New(i18n.T("codex.error.switch_verify", "identity mismatch"))
		}
		res.Switched = true
		restartDaemon()
		return nil
	})
	return res, err
}

func (m *Manager) saveActiveSnapshotLocked(meta *storeMeta, raw []byte, doc *AuthDoc, now time.Time) (bool, error) {
	if !doc.HasRefreshToken() {
		return false, errors.New(i18n.T("codex.error.active_missing_refresh"))
	}
	id := doc.ID()
	if am, ok := meta.Accounts[id]; ok {
		// Never overwrite a newer managed snapshot (for example one just
		// refreshed via `codex login` or `codex adopt`) with an older active file.
		var existingDoc *AuthDoc
		if _, docOnDisk, err := ReadAuthFile(m.Store.AccountPath(id)); err == nil {
			existingDoc = docOnDisk
			if existingDoc.HasRefreshToken() &&
				isAuthDocFresher(existingDoc, doc, now) {
				return false, nil
			}
		}
		if err := m.Store.updateAccountRawLocked(id, raw, doc); err != nil {
			return false, err
		}
		am.Name = m.Store.updatedAccountNameLocked(meta, id, am, existingDoc, doc)
		if doc.AccountID != "" {
			am.AccountID = doc.AccountID
		}
		am.UpdatedAt = now.UTC()
		meta.Accounts[id] = am
		if err := m.Store.saveMeta(meta); err != nil {
			return false, err
		}
		return true, nil
	}
	_, err := m.Store.saveAccountLocked(raw, "")
	if err != nil {
		return false, err
	}
	return true, nil
}

func writeActiveAuthFile(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return ErrSymlink
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s", i18n.T("codex.error.not_regular_file", path))
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".auth.json.tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(raw); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Chmod(tmpName, 0600); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// AccountEntry is one row shown by `tu codex list`.
type AccountEntry struct {
	Name          string   `json:"name"`
	Kind          string   `json:"kind"` // active | managed | discovered
	Active        bool     `json:"active"`
	AccountID     string   `json:"account_id,omitempty"`
	DisplayID     string   `json:"display,omitempty"`
	Plan          string   `json:"plan,omitempty"`
	Status        string   `json:"status"`
	Path          string   `json:"path,omitempty"`
	ManagedID     string   `json:"managed_id,omitempty"`
	HasRefresh    bool     `json:"has_refresh"`
	Conflict      bool     `json:"conflict,omitempty"`
	ConflictPaths []string `json:"conflict_paths,omitempty"`
}

// ListReport is the read-only overview returned by List.
type ListReport struct {
	ActivePath string         `json:"active_path"`
	Accounts   []AccountEntry `json:"accounts"`
	Notes      []string       `json:"notes,omitempty"`
}

// List merges managed snapshots, the active auth file and discovered extra
// auth files into one deduplicated view. It never sends network requests.
func (m *Manager) List() (ListReport, error) {
	report, wslWarnings, err := m.listWithWarnings()
	if err != nil {
		return report, err
	}
	report.Notes = append(report.Notes, wslWarnings...)
	return report, nil
}

func (m *Manager) listWithWarnings() (ListReport, []string, error) {
	m.ensureDefaults()
	report := ListReport{ActivePath: m.ActivePath}
	now := m.Now()
	if m.Store == nil {
		return report, nil, errors.New(i18n.T("codex.error.store_unavailable"))
	}
	stored, storeNotes, err := m.Store.ListAccounts()
	if err != nil {
		return report, nil, err
	}
	report.Notes = append(report.Notes, storeNotes...)

	var activeDoc *AuthDoc
	if _, doc, err := ReadAuthFile(m.ActivePath); err == nil {
		activeDoc = doc
	} else if !errors.Is(err, os.ErrNotExist) {
		report.Notes = append(report.Notes, i18n.T("codex.note.active_unreadable", m.ActivePath, err))
	}

	byIdentity := map[string]*AccountEntry{}
	refreshByKey := map[string]string{}
	var localRefs []localAuthRef
	entries := make([]*AccountEntry, 0)
	activeIdentity := ""
	if activeDoc != nil {
		activeIdentity = activeDoc.IdentityKey()
	}
	taken := map[string]bool{}
	for _, sa := range stored {
		if sa.Name != "" {
			taken[strings.ToLower(sa.Name)] = true
		}
	}
	for _, sa := range stored {
		key := sa.Doc.IdentityKey()
		entry := &AccountEntry{
			Name:       sa.Name,
			Kind:       "managed",
			AccountID:  sa.Doc.AccountID,
			DisplayID:  sa.Doc.DisplayIdentity(),
			Plan:       sa.Doc.Plan,
			Status:     entryStatus(sa.Doc, now),
			Path:       sa.Path,
			ManagedID:  sa.ID,
			HasRefresh: sa.Doc.HasRefreshToken(),
		}
		refreshByKey[key] = sa.Doc.RefreshToken
		if sa.Doc.HasRefreshToken() {
			localRefs = append(localRefs, localAuthRef{
				Name:         sa.Name,
				RefreshToken: sa.Doc.RefreshToken,
				Paths:        []string{sa.Path},
			})
		}
		if activeDoc != nil && key == activeIdentity {
			// Show the active file's current identity/plan/status instead of
			// stale snapshot metadata.
			otherTaken := make(map[string]bool, len(taken))
			for k := range taken {
				if k != strings.ToLower(sa.Name) {
					otherTaken[k] = true
				}
			}
			liveName := LiveAccountName(sa.Name, sa.Doc, activeDoc, otherTaken)
			if liveName != "" && !strings.EqualFold(liveName, sa.Name) {
				delete(taken, strings.ToLower(sa.Name))
				taken[strings.ToLower(liveName)] = true
				entry.Name = liveName
			}
			entry.Active = true
			entry.Path = m.ActivePath
			entry.AccountID = activeDoc.AccountID
			entry.DisplayID = activeDoc.DisplayIdentity()
			entry.Plan = activeDoc.Plan
			entry.Status = entryStatus(activeDoc, now)
			entry.HasRefresh = activeDoc.HasRefreshToken()
			if activeDoc.HasRefreshToken() && sa.Doc.HasRefreshToken() && activeDoc.RefreshToken != sa.Doc.RefreshToken {
				entry.Conflict = true
				entry.ConflictPaths = mergeStrings(entry.ConflictPaths, []string{sa.Path})
			}
			if activeDoc.HasRefreshToken() {
				localRefs = append(localRefs, localAuthRef{
					Name:         entry.Name,
					RefreshToken: activeDoc.RefreshToken,
					Paths:        []string{m.ActivePath, sa.Path},
				})
			}
			refreshByKey[key] = activeDoc.RefreshToken
		}
		byIdentity[key] = entry
		entries = append(entries, entry)
	}
	if activeDoc != nil {
		if _, exists := byIdentity[activeIdentity]; !exists {
			name := uniqueDerivedName(activeDoc.DefaultAccountName(), taken)
			taken[strings.ToLower(name)] = true
			entry := &AccountEntry{
				Name:       name,
				Kind:       "active",
				Active:     true,
				AccountID:  activeDoc.AccountID,
				DisplayID:  activeDoc.DisplayIdentity(),
				Plan:       activeDoc.Plan,
				Status:     entryStatus(activeDoc, now),
				Path:       m.ActivePath,
				HasRefresh: activeDoc.HasRefreshToken(),
			}
			if activeDoc.HasRefreshToken() {
				localRefs = append(localRefs, localAuthRef{
					Name:         name,
					RefreshToken: activeDoc.RefreshToken,
					Paths:        []string{m.ActivePath},
				})
			}
			byIdentity[activeIdentity] = entry
			refreshByKey[activeIdentity] = activeDoc.RefreshToken
			entries = append(entries, entry)
		}
	}

	discovery := Discover(m.ActivePath, m.ExtraDirs)
	report.Notes = append(report.Notes, discovery.Notes...)
	for _, da := range discovery.Accounts {
		key := da.Doc.IdentityKey()
		if existing, ok := byIdentity[key]; ok {
			existingRefresh := refreshByKey[key]
			type candidate struct {
				path string
				doc  *AuthDoc
			}
			candidates := []candidate{{path: da.Path, doc: da.Doc}}
			for i, p := range da.ConflictPaths {
				var d *AuthDoc
				if i < len(da.ConflictDocs) {
					d = da.ConflictDocs[i]
				}
				candidates = append(candidates, candidate{path: p, doc: d})
			}
			for _, c := range candidates {
				if c.path == "" {
					continue
				}
				if c.doc != nil {
					if c.doc.RefreshToken == existingRefresh {
						continue
					}
				} else if !da.Conflict {
					continue
				}
				existing.Conflict = true
				existing.ConflictPaths = mergeStrings(existing.ConflictPaths, []string{c.path})
			}
			continue
		}
		entry := &AccountEntry{
			Name:          discoveredName(da.Path),
			Kind:          "discovered",
			AccountID:     da.Doc.AccountID,
			DisplayID:     da.Doc.DisplayIdentity(),
			Plan:          da.Doc.Plan,
			Status:        entryStatus(da.Doc, now),
			Path:          da.Path,
			HasRefresh:    da.Doc.HasRefreshToken(),
			Conflict:      da.Conflict,
			ConflictPaths: append([]string(nil), da.ConflictPaths...),
		}
		if entry.Conflict {
			entry.Status = "conflict"
		}
		byIdentity[key] = entry
		refreshByKey[key] = da.Doc.RefreshToken
		entries = append(entries, entry)
	}
	if report.Notes == nil {
		report.Notes = []string{}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.Active != b.Active {
			return a.Active
		}
		if a.Kind != b.Kind {
			return kindRank(a.Kind) < kindRank(b.Kind)
		}
		an, bn := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if an != bn {
			return an < bn
		}
		return a.Path < b.Path
	})
	report.Accounts = make([]AccountEntry, len(entries))
	for i, e := range entries {
		if e.Conflict {
			e.Status = "conflict"
		}
		report.Accounts[i] = *e
	}
	wslWarnings := m.wslSharedRefreshWarnings(localRefs)
	return report, wslWarnings, nil
}

func mergeStrings(a, b []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range append(append([]string{}, a...), b...) {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func discoveredName(path string) string {
	base := filepath.Base(path)
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	base = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.TrimSpace(base))
	if base == "" {
		return "discovered"
	}
	return display.MaskAccount(base)
}

func entryStatus(doc *AuthDoc, now time.Time) string {
	if doc == nil {
		return "invalid"
	}
	if doc.ExpiredAt(now, expirySkew) {
		return "expired"
	}
	if !doc.HasRefreshToken() {
		return "no-refresh"
	}
	return "ok"
}

func kindRank(kind string) int {
	switch kind {
	case "managed":
		return 0
	case "discovered":
		return 1
	default:
		return 2
	}
}

// StatusReport is the read-only status output of `tu codex status`.
type StatusReport struct {
	ActivePath     string           `json:"active_path"`
	ActiveExists   bool             `json:"active_exists"`
	ActiveAccount  string           `json:"active_account,omitempty"`
	ActivePlan     string           `json:"active_plan,omitempty"`
	ActiveStatus   string           `json:"active_status"`
	ActiveError    string           `json:"active_error,omitempty"`
	StoreRoot      string           `json:"store_root,omitempty"`
	ManagedCount   int              `json:"managed_count"`
	Daemon         DaemonState      `json:"daemon"`
	Processes      []RunningProcess `json:"processes"`
	DiscoveryCount int              `json:"discovered_count"`
	ConflictCount  int              `json:"conflict_count"`
	Warnings       []string         `json:"warnings,omitempty"`
}

// Status collects local state without network calls or writes.
func (m *Manager) Status(ctx context.Context) StatusReport {
	m.ensureDefaults()
	now := m.Now()
	rep := StatusReport{ActivePath: m.ActivePath}
	if m.Store != nil {
		rep.StoreRoot = m.Store.Root
		if stored, notes, err := m.Store.ListAccounts(); err == nil {
			rep.ManagedCount = len(stored)
			rep.Warnings = append(rep.Warnings, notes...)
		} else {
			rep.Warnings = append(rep.Warnings, err.Error())
		}
	}
	if _, doc, err := ReadAuthFile(m.ActivePath); err == nil {
		rep.ActiveExists = true
		rep.ActiveAccount = display.MaskAccount(doc.DisplayIdentity())
		rep.ActivePlan = doc.Plan
		rep.ActiveStatus = entryStatus(doc, now)
	} else if errors.Is(err, os.ErrNotExist) {
		rep.ActiveStatus = "missing"
	} else {
		rep.ActiveStatus = "error"
		rep.ActiveError = err.Error()
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if state, err := m.DaemonState(ctx); err == nil {
		rep.Daemon = state
	} else {
		rep.Daemon = DaemonUnknown
		rep.Warnings = append(rep.Warnings, err.Error())
	}
	if daemonProcs, err := m.ManagedDaemonProcesses(); err == nil {
		if len(daemonProcs) > 0 {
			rep.Daemon = DaemonRunning
		}
	} else {
		rep.Warnings = append(rep.Warnings, err.Error())
	}
	if procs, err := m.RunningProcesses(); err == nil {
		rep.Processes = procs
	} else {
		rep.Warnings = append(rep.Warnings, err.Error())
	}
	disc := Discover(m.ActivePath, m.ExtraDirs)
	rep.DiscoveryCount = len(disc.Accounts)
	// Reuse List's merged conflict logic so status and list agree on
	// managed-vs-discovered refresh-chain conflicts, and surface any
	// WSL-to-Windows shared refresh_token warnings once.
	if listed, wslWarnings, err := m.listWithWarnings(); err == nil {
		for _, e := range listed.Accounts {
			if e.Conflict {
				rep.ConflictCount++
			}
		}
		rep.Warnings = append(rep.Warnings, wslWarnings...)
	} else {
		for _, da := range disc.Accounts {
			if da.Conflict {
				rep.ConflictCount++
			}
		}
	}
	if rep.Processes == nil {
		rep.Processes = []RunningProcess{}
	}
	if rep.Warnings == nil {
		rep.Warnings = []string{}
	}
	return rep
}

// MaskedIdentity exposes a display-safe identity for cmd rendering.
func MaskedIdentity(doc *AuthDoc) string {
	if doc == nil {
		return ""
	}
	return display.MaskAccount(doc.DisplayIdentity())
}

// StatusLabel renders a stable status code for cmd output.
func StatusLabel(status string) string {
	if status == "" {
		return "unknown"
	}
	return status
}
