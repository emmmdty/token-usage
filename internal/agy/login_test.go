package agy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestIsolatedEnv(t *testing.T) {
	home := filepath.Join(t.TempDir(), "agy-home")
	env := IsolatedEnv(home)
	for key, want := range map[string]string{
		"HOME":            home,
		"USERPROFILE":     home,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_CACHE_HOME":  filepath.Join(home, ".cache"),
		"XDG_DATA_HOME":   filepath.Join(home, ".local", "share"),
	} {
		if env[key] != want {
			t.Errorf("env[%s] = %q, want %q", key, env[key], want)
		}
	}
	if runtime.GOOS == "windows" {
		for _, key := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
			if strings.TrimSpace(env[key]) == "" {
				t.Errorf("windows isolated env missing %s", key)
			}
		}
		if !strings.HasPrefix(env["APPDATA"], home) || !strings.HasPrefix(env["LOCALAPPDATA"], home) {
			t.Errorf("windows AppData not isolated: %+v", env)
		}
	} else {
		for _, key := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
			if _, ok := env[key]; ok {
				t.Errorf("unix isolated env should not override %s", key)
			}
		}
	}
}

func TestManagerLoginIsolatedAndSavesToken(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	m.AgyBin = "agy"
	creds := newFakeCredStore()
	activeRaw := testToken(t, "owner@example.com", "owner-refresh", time.Now().Add(time.Hour), true)
	if err := os.MkdirAll(filepath.Dir(m.ActivePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ActivePath, activeRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := creds.Write(WinCredUnifiedTarget, WinCredUnifiedUser, activeRaw); err != nil {
		t.Fatal(err)
	}
	m.ActiveCreds = creds

	raw := testToken(t, "third@example.com", "refresh-third", time.Now().Add(time.Hour), true)
	var stagingSeen string
	m.LoginRunner = func(ctx context.Context, home string) error {
		stagingSeen = home
		dir := filepath.Join(home, ".gemini", "antigravity-cli")
		return os.WriteFile(filepath.Join(dir, "antigravity-oauth-token-unified"), raw, 0600)
	}
	acct, err := m.Login(context.Background(), "")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if acct.Name != "third" || acct.Doc.Email != "third@example.com" || string(acct.Raw) != string(raw) {
		t.Fatalf("Login account = %+v", acct)
	}
	if stagingSeen == "" || stagingSeen == filepath.Dir(m.ActivePath) {
		t.Fatalf("Login did not use isolated staging home: %q", stagingSeen)
	}
	if _, err := os.Stat(stagingSeen); !os.IsNotExist(err) {
		t.Fatalf("staging home not cleaned: %v", err)
	}
	if got, err := os.ReadFile(m.ActivePath); err != nil || string(got) != string(activeRaw) {
		t.Fatalf("active token changed by Login: err=%v", err)
	}
	if got, err := creds.Read(WinCredUnifiedTarget); err != nil || string(got) != string(activeRaw) {
		t.Fatalf("credential store changed by Login: err=%v", err)
	}
	stored, _, err := m.Store.ListAccounts()
	if err != nil || len(stored) != 1 || stored[0].Name != "third" {
		t.Fatalf("stored accounts = %+v err=%v", stored, err)
	}
}

func TestManagerLoginNameOverrideAndErrors(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	m.AgyBin = "agy"
	ctx := context.Background()

	m.LoginRunner = func(ctx context.Context, home string) error {
		raw := testToken(t, "fourth@example.com", "refresh-fourth", time.Now().Add(time.Hour), true)
		dir := filepath.Join(home, ".gemini", "antigravity-cli")
		return os.WriteFile(filepath.Join(dir, "antigravity-oauth-token"), raw, 0600)
	}
	acct, err := m.Login(ctx, "work")
	if err != nil || acct.Name != "work" {
		t.Fatalf("Login with name = %+v err=%v", acct, err)
	}

	var stagingSeen string
	m.LoginRunner = func(ctx context.Context, home string) error {
		stagingSeen = home
		return errors.New("sign-in cancelled")
	}
	if _, err := m.Login(ctx, "broken"); err == nil || !strings.Contains(err.Error(), "sign-in cancelled") {
		t.Fatalf("Login runner error = %v", err)
	}
	if stagingSeen == "" {
		t.Fatal("runner was not invoked")
	}
	if _, err := os.Stat(stagingSeen); !os.IsNotExist(err) {
		t.Fatalf("staging home not cleaned after failure: %v", err)
	}

	m.LoginRunner = func(ctx context.Context, home string) error { return nil }
	if _, err := m.Login(ctx, "missing"); err == nil {
		t.Fatal("expected error when login produced no token file")
	}

	m.LoginRunner = func(ctx context.Context, home string) error {
		raw := testToken(t, "norefresh@example.com", "", time.Now().Add(time.Hour), true)
		dir := filepath.Join(home, ".gemini", "antigravity-cli")
		return os.WriteFile(filepath.Join(dir, "antigravity-oauth-token-unified"), raw, 0600)
	}
	if _, err := m.Login(ctx, "norefresh"); err == nil {
		t.Fatal("expected error when login token has no refresh_token")
	}
	stored, _, err := m.Store.ListAccounts()
	if err != nil || len(stored) != 1 || stored[0].Name != "work" {
		t.Fatalf("failed logins added accounts: %+v err=%v", stored, err)
	}
}

func TestDefaultLoginRunnerUsesIsolatedHomeAndLoginArgs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix shell fixture")
	}
	root := t.TempDir()
	m := newTestManager(t, root)
	raw := testToken(t, "shell-login@example.com", "refresh-shell", time.Now().Add(time.Hour), true)
	script := filepath.Join(root, "agy")
	body := "#!/bin/sh\n" +
		"test \"$1\" = \"--no-server\" || exit 3\n" +
		"test \"$2\" = \"login\" || exit 4\n" +
		"mkdir -p \"$HOME/.gemini/antigravity-cli\" || exit 5\n" +
		"cat > \"$HOME/.gemini/antigravity-cli/antigravity-oauth-token-unified\" <<'EOF'\n" +
		string(raw) + "\nEOF\n"
	if err := os.WriteFile(script, []byte(body), 0755); err != nil {
		t.Fatal(err)
	}
	m.AgyBin = script
	var out strings.Builder
	m.Stdout = &out
	m.Stderr = &out
	acct, err := m.Login(context.Background(), "")
	if err != nil {
		t.Fatalf("Login with default runner: %v (output=%s)", err, out.String())
	}
	if acct.Name != "shell-login" || acct.Doc.Email != "shell-login@example.com" {
		t.Fatalf("Login account = %+v", acct)
	}
	if _, err := os.Stat(m.ActivePath); !os.IsNotExist(err) {
		t.Fatalf("login touched active path: %v", err)
	}
}
