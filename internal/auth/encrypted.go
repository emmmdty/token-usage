package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/emmmdty/token-usage/internal/fsutil"
	"github.com/emmmdty/token-usage/internal/i18n"

	"errors"
	"golang.org/x/crypto/pbkdf2"
	"golang.org/x/term"
)

var (
	cachedMasterPassword string
	useMasterPassword    *bool
	passwordMu           sync.RWMutex

	masterPasswordPromptMu sync.RWMutex
	masterPasswordPrompt   = doPromptMasterPassword

	// promptSerializeMu serializes interactive password prompts without
	// holding passwordMu across blocking I/O.
	promptSerializeMu      sync.Mutex
	submitMasterPasswordMu sync.Mutex
)

// ErrMasterPasswordLocked reports that master-password mode requires an unlock
// but no password is available from the environment or cache. GUI servers
// return it from their prompt seam so prompting never reads the process stdin.
var ErrMasterPasswordLocked = errors.New("master password locked")

const defaultPassword = "token-usage-default"

func SetUseMasterPassword(enabled *bool) {
	passwordMu.Lock()
	defer passwordMu.Unlock()
	if enabled == nil {
		useMasterPassword = nil
		if cachedMasterPassword != "" && cachedMasterPassword != defaultPassword {
			cachedMasterPassword = ""
		}
		return
	}
	v := *enabled
	useMasterPassword = &v
	// Clear incompatible cached passwords when toggling master-password mode.
	if v && cachedMasterPassword == defaultPassword {
		cachedMasterPassword = ""
	} else if !v && cachedMasterPassword != "" && cachedMasterPassword != defaultPassword {
		cachedMasterPassword = ""
	}
}

// SetMasterPasswordPrompt overrides the interactive master-password prompt.
// Passing nil restores the default terminal prompt.
func SetMasterPasswordPrompt(fn func() (string, error)) {
	masterPasswordPromptMu.Lock()
	defer masterPasswordPromptMu.Unlock()
	if fn == nil {
		masterPasswordPrompt = doPromptMasterPassword
		return
	}
	masterPasswordPrompt = fn
}

func promptMasterPassword() (string, error) {
	masterPasswordPromptMu.RLock()
	fn := masterPasswordPrompt
	masterPasswordPromptMu.RUnlock()
	return fn()
}

const (
	encryptedDir  = ".config/token-usage"
	encryptedFile = "secrets.enc"
	saltSize      = 16
	keySize       = 32
	iterations    = 100000
)

// testOverridePath, when non-empty, redirects the secrets file location so
// tests never touch a real user config.
var testOverridePath string

func getEncryptedPath() (string, error) {
	if testOverridePath != "" {
		return testOverridePath, nil
	}
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(homeDir, encryptedDir, encryptedFile), nil
}

// doPromptMasterPassword reads the master password interactively. It must
// be called without passwordMu held.
func doPromptMasterPassword() (string, error) {
	fmt.Print(i18n.T("prompt.master_password"))
	pwd, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println() // newline after hidden input
	if err != nil {
		return "", fmt.Errorf("%s", i18n.T("error.auth.master_password_read", err))
	}
	if len(pwd) == 0 {
		return "", errors.New(i18n.T("error.auth.master_password_empty"))
	}
	return string(pwd), nil
}

func getMasterPassword() (string, error) {
	// The environment variable always wins and is re-checked on every call,
	// so a password supplied after an earlier interactive failure recovers
	// instead of being locked out by a cached error.
	if pwd := os.Getenv("TOKEN_USAGE_MASTER_PASSWORD"); pwd != "" {
		passwordMu.Lock()
		cachedMasterPassword = pwd
		passwordMu.Unlock()
		return pwd, nil
	}

	passwordMu.RLock()
	cached := cachedMasterPassword
	disabled := useMasterPassword == nil || !*useMasterPassword
	passwordMu.RUnlock()
	if cached != "" {
		return cached, nil
	}
	if disabled {
		passwordMu.Lock()
		if cachedMasterPassword != "" {
			cached = cachedMasterPassword
			passwordMu.Unlock()
			return cached, nil
		}
		if useMasterPassword == nil || !*useMasterPassword {
			cachedMasterPassword = defaultPassword
			passwordMu.Unlock()
			return defaultPassword, nil
		}
		passwordMu.Unlock()
	}

	// Serialize interactive prompts without holding passwordMu so concurrent
	// status checks and callbacks cannot deadlock during terminal I/O.
	promptSerializeMu.Lock()
	defer promptSerializeMu.Unlock()

	if pwd := os.Getenv("TOKEN_USAGE_MASTER_PASSWORD"); pwd != "" {
		passwordMu.Lock()
		cachedMasterPassword = pwd
		passwordMu.Unlock()
		return pwd, nil
	}
	passwordMu.RLock()
	cached = cachedMasterPassword
	disabled = useMasterPassword == nil || !*useMasterPassword
	passwordMu.RUnlock()
	if cached != "" {
		return cached, nil
	}
	if disabled {
		passwordMu.Lock()
		if cachedMasterPassword == "" && (useMasterPassword == nil || !*useMasterPassword) {
			cachedMasterPassword = defaultPassword
		}
		cached = cachedMasterPassword
		passwordMu.Unlock()
		if cached != "" {
			return cached, nil
		}
	}

	// Interactive prompt. Failures and unverified passwords are never cached.
	pwd, err := promptMasterPassword()
	if err != nil {
		return "", err
	}
	if pwd == "" {
		return "", errors.New(i18n.T("error.auth.master_password_empty"))
	}
	// Verify against existing secrets.enc before caching so a mistyped
	// password never locks out subsequent retries in the same process.
	if _, err := loadEncryptedWithPassword(pwd); err != nil {
		return "", err
	}

	passwordMu.Lock()
	cachedMasterPassword = pwd
	passwordMu.Unlock()
	return pwd, nil
}

// IsMasterPasswordLocked reports whether an operation that needs the master
// password would have to prompt the user. An environment password, disabled
// master-password mode, or a cached password all count as unlocked.
func IsMasterPasswordLocked() bool {
	if os.Getenv("TOKEN_USAGE_MASTER_PASSWORD") != "" {
		return false
	}
	passwordMu.RLock()
	defer passwordMu.RUnlock()
	if useMasterPassword == nil || !*useMasterPassword {
		return false
	}
	return cachedMasterPassword == ""
}

// SubmitMasterPassword verifies a password supplied by a GUI unlock form
// against the existing encrypted secrets file (if any) before caching it in
// process memory. A failed attempt never exposes the unverified password to
// concurrent callers and never clears an already-unlocked vault.
func SubmitMasterPassword(password string) error {
	if password == "" {
		return errors.New(i18n.T("error.auth.master_password_empty"))
	}

	submitMasterPasswordMu.Lock()
	defer submitMasterPasswordMu.Unlock()

	if _, err := loadEncryptedWithPassword(password); err != nil {
		return err
	}

	passwordMu.Lock()
	cachedMasterPassword = password
	passwordMu.Unlock()
	return nil
}

func deriveKey(password string, salt []byte) []byte {
	return pbkdf2.Key([]byte(password), salt, iterations, keySize, sha256.New)
}

func encrypt(data []byte, password string) ([]byte, error) {
	salt := make([]byte, saltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}

	key := deriveKey(password, salt)
	defer clear(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, aesGCM.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}

	ciphertext := aesGCM.Seal(nil, nonce, data, nil)

	// 格式: salt + nonce + ciphertext
	result := make([]byte, 0, saltSize+aesGCM.NonceSize()+len(ciphertext))
	result = append(result, salt...)
	result = append(result, nonce...)
	result = append(result, ciphertext...)

	return result, nil
}

func decrypt(data []byte, password string) ([]byte, error) {
	// GCM overhead is 16 bytes (tag size)
	const gcmOverhead = 16
	if len(data) < saltSize+gcmOverhead {
		return nil, fmt.Errorf("invalid data format")
	}

	salt := data[:saltSize]
	data = data[saltSize:]

	key := deriveKey(password, salt)
	defer clear(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	aesGCM, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonceSize := aesGCM.NonceSize()
	if len(data) < nonceSize {
		return nil, fmt.Errorf("invalid data format")
	}

	nonce := data[:nonceSize]
	ciphertext := data[nonceSize:]

	return aesGCM.Open(nil, nonce, ciphertext, nil)
}

// parseSecrets parses the secrets blob. Two formats exist:
//   - legacy: "account:key\n" per line
//   - current: "account\x00key\n" per line
//
// Keys cannot contain '\n', so line-based parsing is safe in both formats.
func parseSecrets(decrypted string) map[string]string {
	existing := make(map[string]string)
	for _, line := range strings.Split(decrypted, "\n") {
		if line == "" {
			continue
		}
		var account, key string
		if idx := strings.IndexByte(line, '\x00'); idx >= 0 {
			account, key = line[:idx], line[idx+1:]
		} else if idx := strings.IndexByte(line, ':'); idx >= 0 {
			account, key = line[:idx], line[idx+1:]
		} else {
			continue
		}
		if account == "" || key == "" {
			continue
		}
		existing[account] = key
	}
	return existing
}

// validateAccountName rejects names that would corrupt the secrets file
// format (newline in either format, NUL in the current format, colon in the
// legacy format).
func validateAccountName(account string) error {
	if account == "" {
		return errors.New(i18n.T("error.auth.account_empty"))
	}
	if strings.ContainsAny(account, "\n\x00:") {
		return errors.New(i18n.T("error.auth.account_invalid_chars"))
	}
	return nil
}

func readEncryptedPayload() ([]byte, bool, error) {
	path, err := getEncryptedPath()
	if err != nil {
		return nil, false, err
	}

	const maxSecretsBytes = 16 << 20
	data, err := fsutil.ReadRegularFile(path, maxSecretsBytes)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}

	decoded, err := base64.StdEncoding.DecodeString(string(data))
	if err != nil {
		return nil, false, fmt.Errorf("%s", i18n.T("error.auth.secrets_corrupted", err))
	}
	return decoded, true, nil
}

// loadEncryptedWithPassword decrypts the existing secrets file directly with
// password without consulting or mutating cachedMasterPassword or
// TOKEN_USAGE_MASTER_PASSWORD.
func loadEncryptedWithPassword(password string) (map[string]string, error) {
	decoded, exists, err := readEncryptedPayload()
	if err != nil || !exists {
		return nil, err
	}

	decrypted, err := decrypt(decoded, password)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("error.auth.decrypt_failed", err))
	}

	return parseSecrets(string(decrypted)), nil
}

// loadEncrypted reads and decrypts the secrets file. Returns (nil, nil) when
// the file does not exist. Any other read/parse/decrypt error is returned:
// callers must NOT silently overwrite the file in that case.
func loadEncrypted() (map[string]string, error) {
	decoded, exists, err := readEncryptedPayload()
	if err != nil || !exists {
		return nil, err
	}

	pwd, err := getMasterPassword()
	if err != nil {
		return nil, err
	}

	decrypted, err := decrypt(decoded, pwd)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("error.auth.decrypt_failed", err))
	}

	return parseSecrets(string(decrypted)), nil
}

// saveEncrypted encrypts and atomically writes the given accounts.
func saveEncrypted(secrets map[string]string) error {
	path, err := getEncryptedPath()
	if err != nil {
		return err
	}

	pwd, err := getMasterPassword()
	if err != nil {
		return err
	}

	var data strings.Builder
	for k, v := range secrets {
		data.WriteString(k + "\x00" + v + "\n")
	}

	encrypted, err := encrypt([]byte(data.String()), pwd)
	if err != nil {
		return err
	}

	return fsutil.WriteFileAtomic(path, []byte(base64.StdEncoding.EncodeToString(encrypted)), 0600)
}

func validateAPIKey(apiKey string) error {
	if strings.ContainsAny(apiKey, "\n\r\x00") {
		return errors.New(i18n.T("error.auth.api_key_invalid_chars"))
	}
	return nil
}

func storeEncrypted(account, apiKey string) error {
	if err := validateAccountName(account); err != nil {
		return err
	}
	if err := validateAPIKey(apiKey); err != nil {
		return err
	}

	return withSecretsLock(func() error {
		existing, err := loadEncrypted()
		if err != nil {
			return err
		}
		if existing == nil {
			existing = make(map[string]string)
		}

		existing[account] = apiKey
		return saveEncrypted(existing)
	})
}

func getEncrypted(account string) (string, error) {
	secrets, err := loadEncrypted()
	if err != nil {
		return "", err
	}
	if secrets == nil {
		return "", fmt.Errorf("%w for account: %s", ErrKeyNotFound, account)
	}

	if key, ok := secrets[account]; ok {
		return key, nil
	}
	return "", fmt.Errorf("%w for account: %s", ErrKeyNotFound, account)
}

func deleteEncrypted(account string) error {
	if err := validateAccountName(account); err != nil {
		return err
	}

	return withSecretsLock(func() error {
		secrets, err := loadEncrypted()
		if err != nil {
			return err
		}
		if secrets == nil {
			return nil
		}

		delete(secrets, account)
		return saveEncrypted(secrets)
	})
}
