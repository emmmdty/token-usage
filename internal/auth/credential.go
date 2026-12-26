// Package auth stores and validates provider credentials: system keyring
// with an encrypted-file fallback, plus local login reuse for the Claude,
// Codex and OpenCode CLI accounts.
package auth

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/99designs/keyring"
	"github.com/emmmdty/token-usage/internal/i18n"
)

var (
	keyringOnce      sync.Once
	ring             keyring.Keyring
	keyringAvailable bool
	// keyringDisabled lets tests force the encrypted-file backend without
	// touching a real system keyring.
	keyringDisabled bool
	// keyringProbeTimeout bounds the initial system-keyring probe so a
	// sluggish or unresponsive D-Bus / keychain daemon cannot stall startup.
	keyringProbeTimeout = 1500 * time.Millisecond
)

// keyringDisabledByEnv reports whether the system keyring probe should be
// skipped entirely (headless/CI environments where a real keychain is
// unavailable or can block on a security prompt).
func keyringDisabledByEnv() bool {
	return os.Getenv("TOKEN_USAGE_KEYRING_DISABLED") != ""
}

// linuxHeadlessNoKeyring returns true on Linux when neither a D-Bus session
// nor a keyring file password is configured. In that environment (typical
// WSL / SSH / container shells), probing 99designs/keyring cannot succeed and
// can stall waiting on D-Bus timeouts before falling back anyway.
func linuxHeadlessNoKeyring() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	return strings.TrimSpace(os.Getenv("DBUS_SESSION_BUS_ADDRESS")) == "" &&
		strings.TrimSpace(os.Getenv("TOKEN_USAGE_KEYRING_PASSWORD")) == ""
}

// ensureKeyring lazily opens the system keyring and probes it with a
// write/read cycle. Keeping this out of init() makes importing the package
// side-effect free (important for tests and headless environments).
func ensureKeyring() {
	keyringOnce.Do(func() {
		if keyringDisabled || keyringDisabledByEnv() || linuxHeadlessNoKeyring() {
			return
		}

		homeDir, err := os.UserHomeDir()
		if err != nil {
			return
		}

		type probeResult struct {
			r keyring.Keyring
		}
		done := make(chan probeResult, 1)
		go func() {
			cfg := keyring.Config{
				ServiceName: "token-usage",
				FilePasswordFunc: func(prompt string) (string, error) {
					if pwd := os.Getenv("TOKEN_USAGE_KEYRING_PASSWORD"); pwd != "" {
						return pwd, nil
					}
					return "", errors.New(i18n.T("error.auth.keyring_password"))
				},
			}
			cfg.FileDir = filepath.Join(homeDir, ".config", "token-usage", "keyring")
			if runtime.GOOS == "linux" && strings.TrimSpace(os.Getenv("TOKEN_USAGE_KEYRING_PASSWORD")) == "" {
				// Avoid falling back to 99designs/keyring's file backend when no
				// file keyring password is configured; TU uses its own encrypted
				// fallback instead.
				cfg.AllowedBackends = []keyring.BackendType{
					keyring.SecretServiceBackend,
					keyring.KWalletBackend,
					keyring.KeyCtlBackend,
				}
			}

			r, err := keyring.Open(cfg)
			if err != nil {
				done <- probeResult{}
				return
			}

			// Probe read-only so read paths never mutate the keyring or create
			// ~/.config/token-usage/keyring on disk.
			if _, err := r.Keys(); err != nil {
				done <- probeResult{}
				return
			}
			done <- probeResult{r: r}
		}()

		select {
		case res := <-done:
			if res.r != nil {
				ring = res.r
				keyringAvailable = true
			}
		case <-time.After(keyringProbeTimeout):
		}
	})
}

func IsKeyringAvailable() bool {
	ensureKeyring()
	return keyringAvailable
}

// ErrKeyNotFound reports that no key is stored for the account. It is
// returned by GetAPIKey regardless of the backing store so callers can
// distinguish "missing" from a genuine store failure.
var ErrKeyNotFound = errors.New("API key not found")

func StoreAPIKey(service, account, apiKey string) error {
	if err := validateAPIKey(apiKey); err != nil {
		return err
	}
	ensureKeyring()
	if ring != nil {
		return ring.Set(keyring.Item{
			Key:  account,
			Data: []byte(apiKey),
		})
	}
	return storeEncrypted(account, apiKey)
}

func GetAPIKey(service, account string) (string, error) {
	ensureKeyring()
	if ring != nil {
		item, err := ring.Get(account)
		if err != nil {
			if errors.Is(err, keyring.ErrKeyNotFound) {
				return "", fmt.Errorf("%w for account: %s", ErrKeyNotFound, account)
			}
			return "", fmt.Errorf("%s", i18n.T("error.auth.keyring_error", err))
		}
		return string(item.Data), nil
	}
	return getEncrypted(account)
}

func DeleteAPIKey(service, account string) error {
	ensureKeyring()
	if ring != nil {
		err := ring.Remove(account)
		if err != nil && errors.Is(err, keyring.ErrKeyNotFound) {
			return nil
		}
		return err
	}
	return deleteEncrypted(account)
}

// ListAccountKeys returns all stored account key names. Best-effort: on
// failure it returns whatever is available (possibly nothing) instead of an
// error, since callers use it for reconciliation/display only.
func ListAccountKeys() []string {
	ensureKeyring()
	if ring != nil {
		keys, err := ring.Keys()
		if err != nil {
			return nil
		}
		out := make([]string, 0, len(keys))
		for _, k := range keys {
			if strings.HasPrefix(k, "__") {
				continue // internal probe keys
			}
			out = append(out, k)
		}
		return out
	}
	secrets, err := loadEncrypted()
	if err != nil || secrets == nil {
		return nil
	}
	out := make([]string, 0, len(secrets))
	for k := range secrets {
		out = append(out, k)
	}
	return out
}

// ExtractKeyID returns the last 6 characters (rune-safe) of the key for
// display and matching. Keys of 6 or fewer characters return "" so a short
// key can never be persisted in full in config.yaml.
func ExtractKeyID(apiKey string) string {
	runes := []rune(apiKey)
	if len(runes) <= 6 {
		return ""
	}
	return string(runes[len(runes)-6:])
}
