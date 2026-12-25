package agy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/emmmdty/token-usage/internal/envutil"
	"github.com/emmmdty/token-usage/internal/i18n"
)

const loginTimeout = 10 * time.Minute

func (m *Manager) defaultLoginRunner(ctx context.Context, home string) error {
	if m.AgyBin == "" {
		return errors.New(i18n.T("agy.error.cli_missing"))
	}
	ctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.AgyBin, "--no-server", "login")
	cmd.Env = envutil.SanitizedEnv(IsolatedEnv(home))
	if m.Stdin != nil {
		cmd.Stdin = m.Stdin
	} else {
		cmd.Stdin = os.Stdin
	}
	if m.Stdout != nil {
		cmd.Stdout = m.Stdout
	} else {
		cmd.Stdout = os.Stdout
	}
	if m.Stderr != nil {
		cmd.Stderr = m.Stderr
	} else {
		cmd.Stderr = os.Stderr
	}
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errors.New(i18n.T("agy.error.login_timeout"))
		}
		return fmt.Errorf("%s", i18n.T("agy.error.login_failed", err))
	}
	return nil
}

// cleanupIsolatedStaging removes the temporary login home, first unlinking
// any token files so a partially failed cleanup cannot leave credentials
// behind. Windows file-sharing scanners can briefly hold handles, so retry
// RemoveAll a few times.
func cleanupIsolatedStaging(staging string) {
	tokenDir := filepath.Join(staging, ".gemini", "antigravity-cli")
	for _, name := range []string{
		"antigravity-oauth-token-unified",
		"antigravity-oauth-token",
		"antigravity-oauth-token-unified-session",
	} {
		_ = os.Remove(filepath.Join(tokenDir, name))
	}
	for attempt := 0; attempt < 5; attempt++ {
		if err := os.RemoveAll(staging); err == nil {
			return
		}
		time.Sleep(time.Duration(attempt+1) * 50 * time.Millisecond)
	}
}

func readIsolatedToken(dir string) ([]byte, *AuthDoc, error) {
	for _, path := range []string{
		filepath.Join(dir, "antigravity-oauth-token-unified"),
		filepath.Join(dir, "antigravity-oauth-token"),
	} {
		raw, doc, err := ReadAuthFile(path)
		if err == nil {
			return raw, doc, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, nil, err
		}
	}
	return nil, nil, os.ErrNotExist
}

// Login runs the official agy login flow in an isolated HOME and stores the
// resulting token file as a TU-managed account. The active agy token files,
// the shared server, and Windows Credential Manager are never modified.
func (m *Manager) Login(ctx context.Context, name string) (StoredAccount, error) {
	m.ensureDefaults()
	if m.AgyBin == "" {
		return StoredAccount{}, errors.New(i18n.T("agy.error.cli_missing"))
	}
	if m.Store == nil {
		return StoredAccount{}, errors.New(i18n.T("agy.error.store_unavailable"))
	}
	if ctx == nil {
		ctx = context.Background()
	}
	staging, err := os.MkdirTemp("", "token-usage-agy-login-*")
	if err != nil {
		return StoredAccount{}, err
	}
	defer cleanupIsolatedStaging(staging)
	tokenDir := filepath.Join(staging, ".gemini", "antigravity-cli")
	for _, dir := range []string{
		tokenDir,
		filepath.Join(staging, ".config"),
		filepath.Join(staging, ".cache"),
		filepath.Join(staging, ".local", "share"),
		filepath.Join(staging, "AppData", "Roaming"),
		filepath.Join(staging, "AppData", "Local"),
	} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return StoredAccount{}, err
		}
	}
	runner := m.LoginRunner
	if runner == nil {
		runner = m.defaultLoginRunner
	}
	if err := runner(ctx, staging); err != nil {
		return StoredAccount{}, err
	}
	raw, doc, err := readIsolatedToken(tokenDir)
	if err != nil {
		return StoredAccount{}, fmt.Errorf("%s", i18n.T("agy.error.login_no_token", err))
	}
	if !doc.HasRefreshToken() {
		return StoredAccount{}, errors.New(i18n.T("agy.error.missing_refresh"))
	}
	return m.Store.SaveAccount(raw, name)
}
