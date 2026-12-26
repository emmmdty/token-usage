package auth

import (
	"errors"
	"sync"
	"testing"

	"github.com/emmmdty/token-usage/internal/i18n"
)

func forceEncryptedFileBackend(t *testing.T) {
	t.Helper()
	t.Setenv("TOKEN_USAGE_KEYRING_DISABLED", "1")
	origDisabled := keyringDisabled
	keyringDisabled = true
	keyringOnce = sync.Once{}
	ring = nil
	keyringAvailable = false
	t.Cleanup(func() {
		keyringOnce = sync.Once{}
		keyringDisabled = origDisabled
		ring = nil
		keyringAvailable = false
	})
}

func setupMasterPasswordTest(t *testing.T, mode *bool) {
	t.Helper()
	forceEncryptedFileBackend(t)
	setTestSecretsPath(t)
	t.Setenv("TOKEN_USAGE_MASTER_PASSWORD", "")
	resetMasterPasswordCache()
	SetUseMasterPassword(mode)
	t.Cleanup(func() {
		SetUseMasterPassword(nil)
		SetMasterPasswordPrompt(nil)
		resetMasterPasswordCache()
	})
}

func seedEncryptedSecret(t *testing.T, password, account, apiKey string) {
	t.Helper()
	t.Setenv("TOKEN_USAGE_MASTER_PASSWORD", password)
	resetMasterPasswordCache()
	if err := StoreAPIKey("token-usage", account, apiKey); err != nil {
		t.Fatalf("seed StoreAPIKey: %v", err)
	}
	t.Setenv("TOKEN_USAGE_MASTER_PASSWORD", "")
	resetMasterPasswordCache()
}

func TestSubmitMasterPasswordRejectsWrongAndUnlocksValid(t *testing.T) {
	enabled := true
	setupMasterPasswordTest(t, &enabled)

	const (
		goodPassword = "good-master-password"
		account      = "acct"
		apiKey       = "sk-good-secret-123456"
	)
	seedEncryptedSecret(t, goodPassword, account, apiKey)

	SetMasterPasswordPrompt(func() (string, error) {
		return "", ErrMasterPasswordLocked
	})

	if !IsMasterPasswordLocked() {
		t.Fatal("expected locked state with master-password mode on and empty cache")
	}
	if _, err := GetAPIKey("token-usage", account); !errors.Is(err, ErrMasterPasswordLocked) {
		t.Fatalf("GetAPIKey while locked = %v, want ErrMasterPasswordLocked", err)
	}

	if err := SubmitMasterPassword(""); err == nil {
		t.Fatal("SubmitMasterPassword(\"\") succeeded, want error")
	} else if want := i18n.T("error.auth.master_password_empty"); err.Error() != want {
		t.Errorf("empty password error = %q, want %q", err.Error(), want)
	}
	if !IsMasterPasswordLocked() {
		t.Fatal("empty password must not unlock the vault")
	}

	if err := SubmitMasterPassword("wrong-master-password"); err == nil {
		t.Fatal("SubmitMasterPassword(wrong) succeeded against existing secrets")
	}
	if !IsMasterPasswordLocked() {
		t.Fatal("failed unlock must leave the vault locked")
	}
	if _, err := GetAPIKey("token-usage", account); !errors.Is(err, ErrMasterPasswordLocked) {
		t.Fatalf("GetAPIKey after failed unlock = %v, want ErrMasterPasswordLocked", err)
	}

	if err := SubmitMasterPassword(goodPassword); err != nil {
		t.Fatalf("SubmitMasterPassword(valid) failed: %v", err)
	}
	if IsMasterPasswordLocked() {
		t.Fatal("valid password should unlock the vault")
	}
	got, err := GetAPIKey("token-usage", account)
	if err != nil {
		t.Fatalf("GetAPIKey after valid unlock: %v", err)
	}
	if got != apiKey {
		t.Errorf("GetAPIKey = %q, want %q", got, apiKey)
	}
}

func TestSubmitMasterPasswordWithoutSecretsFileUnlocks(t *testing.T) {
	enabled := true
	setupMasterPasswordTest(t, &enabled)

	if !IsMasterPasswordLocked() {
		t.Fatal("expected locked state before submit")
	}
	if err := SubmitMasterPassword("fresh-password"); err != nil {
		t.Fatalf("SubmitMasterPassword with no secrets file: %v", err)
	}
	if IsMasterPasswordLocked() {
		t.Fatal("expected unlocked after submit")
	}
}

func TestGetMasterPasswordUsesPromptSeam(t *testing.T) {
	enabled := true
	setupMasterPasswordTest(t, &enabled)

	calls := 0
	SetMasterPasswordPrompt(func() (string, error) {
		calls++
		return "prompted-password", nil
	})

	pwd, err := getMasterPassword()
	if err != nil {
		t.Fatalf("getMasterPassword: %v", err)
	}
	if pwd != "prompted-password" {
		t.Errorf("password = %q, want prompted-password", pwd)
	}
	if calls != 1 {
		t.Errorf("prompt calls = %d, want 1", calls)
	}
	if IsMasterPasswordLocked() {
		t.Fatal("cached prompted password should count as unlocked")
	}
	if pwd2, err := getMasterPassword(); err != nil || pwd2 != pwd || calls != 1 {
		t.Errorf("second getMasterPassword = (%q, %v), calls = %d; want cached (%q, nil), calls 1", pwd2, err, calls, pwd)
	}
}

func TestGetMasterPasswordPromptLockedError(t *testing.T) {
	enabled := true
	setupMasterPasswordTest(t, &enabled)

	SetMasterPasswordPrompt(func() (string, error) {
		return "", ErrMasterPasswordLocked
	})
	if _, err := getMasterPassword(); !errors.Is(err, ErrMasterPasswordLocked) {
		t.Fatalf("getMasterPassword = %v, want ErrMasterPasswordLocked", err)
	}
	if !IsMasterPasswordLocked() {
		t.Fatal("failed prompt must keep the vault locked")
	}
}

func TestIsMasterPasswordLockedConditions(t *testing.T) {
	setupMasterPasswordTest(t, nil)

	if IsMasterPasswordLocked() {
		t.Fatal("nil master-password mode must be unlocked")
	}
	enabled := true
	SetUseMasterPassword(&enabled)
	if !IsMasterPasswordLocked() {
		t.Fatal("enabled mode with no env/cache password must be locked")
	}

	t.Setenv("TOKEN_USAGE_MASTER_PASSWORD", "from-env")
	if IsMasterPasswordLocked() {
		t.Fatal("environment password must count as unlocked")
	}
	t.Setenv("TOKEN_USAGE_MASTER_PASSWORD", "")
	if !IsMasterPasswordLocked() {
		t.Fatal("clearing environment password must lock again")
	}

	disabled := false
	SetUseMasterPassword(&disabled)
	if IsMasterPasswordLocked() {
		t.Fatal("disabled master-password mode must be unlocked")
	}
}

func TestSubmitMasterPasswordDoesNotRelockUnlockedOrBypassViaEnv(t *testing.T) {
	enabled := true
	setupMasterPasswordTest(t, &enabled)

	const (
		goodPassword = "good-master-password"
		account      = "acct"
		apiKey       = "sk-good-secret-123456"
	)
	seedEncryptedSecret(t, goodPassword, account, apiKey)

	if err := SubmitMasterPassword(goodPassword); err != nil {
		t.Fatalf("initial unlock failed: %v", err)
	}
	// A wrong password submitted later must fail without locking or clearing
	// the already-unlocked session.
	if err := SubmitMasterPassword("wrong-password"); err == nil {
		t.Fatal("SubmitMasterPassword(wrong) succeeded while unlocked")
	}
	if IsMasterPasswordLocked() {
		t.Fatal("wrong SubmitMasterPassword must not re-lock an unlocked vault")
	}
	if got, err := GetAPIKey("token-usage", account); err != nil || got != apiKey {
		t.Fatalf("GetAPIKey after wrong submit = (%q, %v), want (%q, nil)", got, err, apiKey)
	}

	// Even when TOKEN_USAGE_MASTER_PASSWORD is set in the environment,
	// SubmitMasterPassword must verify the supplied password, not the env var.
	t.Setenv("TOKEN_USAGE_MASTER_PASSWORD", goodPassword)
	if err := SubmitMasterPassword("wrong-password"); err == nil {
		t.Fatal("SubmitMasterPassword(wrong) bypassed verification via env var")
	}
}

func TestSetUseMasterPasswordTrueClearsDefaultCache(t *testing.T) {
	disabled := false
	setupMasterPasswordTest(t, &disabled)

	if pwd, err := getMasterPassword(); err != nil || pwd != defaultPassword {
		t.Fatalf("getMasterPassword(disabled) = (%q, %v), want default", pwd, err)
	}
	enabled := true
	SetUseMasterPassword(&enabled)
	if !IsMasterPasswordLocked() {
		t.Fatal("enabling master-password mode should clear default password cache and lock")
	}
}

func TestGetMasterPasswordPromptDoesNotDeadlockAndRejectsWrongPassword(t *testing.T) {
	enabled := true
	setupMasterPasswordTest(t, &enabled)
	seedEncryptedSecret(t, "real-password", "acct", "sk-secret-123456")

	attempt := 0
	SetMasterPasswordPrompt(func() (string, error) {
		attempt++
		// Calling IsMasterPasswordLocked inside the prompt callback must not deadlock.
		if !IsMasterPasswordLocked() {
			t.Error("expected vault locked while prompting")
		}
		if attempt == 1 {
			return "wrong-password", nil
		}
		return "real-password", nil
	})

	if _, err := GetAPIKey("token-usage", "acct"); err == nil {
		t.Fatal("expected decrypt failure on wrong prompted password")
	}
	if !IsMasterPasswordLocked() {
		t.Fatal("wrong prompted password must not be cached")
	}
	got, err := GetAPIKey("token-usage", "acct")
	if err != nil || got != "sk-secret-123456" {
		t.Fatalf("second attempt = (%q, %v), want (sk-secret-123456, nil)", got, err)
	}
}

func TestSetUseMasterPasswordFalseClearsUserPasswordCache(t *testing.T) {
	enabled := true
	setupMasterPasswordTest(t, &enabled)

	if err := SubmitMasterPassword("custom-pass"); err != nil {
		t.Fatalf("SubmitMasterPassword: %v", err)
	}
	disabled := false
	SetUseMasterPassword(&disabled)
	pwd, err := getMasterPassword()
	if err != nil || pwd != defaultPassword {
		t.Fatalf("getMasterPassword after disabling = (%q, %v), want %q", pwd, err, defaultPassword)
	}
}
