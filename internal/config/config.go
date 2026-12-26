// Package config loads and persists the token-usage YAML configuration,
// including per-provider accounts and credential sources.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/fsutil"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/lockfile"
	"go.yaml.in/yaml/v3"
)

const CurrentVersion = "3"

// Source describes how an account's credentials are resolved.
//   - "manual": the key lives in the credential store (keyring/encrypted file)
//   - "local":  the key is read from the tool's own local config at query time
//     (Claude credentials.json, Codex auth.json, opencode.json, ...)
//   - "arkcli": the credential is the official ark CLI's own login state,
//     selected by Account.Profile (volcengine multi-account)
const (
	SourceManual = "manual"
	SourceLocal  = "local"
	SourceArkcli = "arkcli"
	// SourceCLI marks an account whose credential is the login state of an
	// official CLI (e.g. Bailian's `bl` console login). No key is stored.
	SourceCLI = "cli"
)

type Config struct {
	Version         string                    `yaml:"version"`
	Language        string                    `yaml:"language,omitempty"`
	Providers       map[string]PresetProvider `yaml:"providers"`
	Custom          map[string]CustomProvider `yaml:"custom,omitempty"`
	ColorThresholds struct {
		Warning int `yaml:"warning"`
		Danger  int `yaml:"danger"`
	} `yaml:"color_thresholds"`
	MaxConcurrentRequests int   `yaml:"max_concurrent_requests"`
	UseMasterPassword     *bool `yaml:"use_master_password,omitempty"`
	// FirstScanDone records that the first-run Coding Agent scan has run,
	// whether the user imported anything or skipped it.
	FirstScanDone bool `yaml:"first_scan_done,omitempty"`
	// FirstScanPending is true only in a freshly created config. It lets a
	// later interactive run pick up the first-run scan even if an earlier
	// --json command created the file. Old configs omit it (false).
	FirstScanPending bool `yaml:"first_scan_pending,omitempty"`
	// ScanWindows optionally includes Windows-side configs when running
	// inside WSL. Nil means the user has not been asked yet.
	ScanWindows *bool `yaml:"scan_windows,omitempty"`
	// PinnedAccounts holds "provider/account" keys surfaced at the top of
	// overview and statusline views.
	PinnedAccounts []string `yaml:"pinned_accounts,omitempty"`
	// HiddenAccounts holds "provider/account" keys collapsed/hidden from the
	// default overview view.
	HiddenAccounts []string `yaml:"hidden_accounts,omitempty"`
	// WorkspaceBindings maps project directory prefixes to preferred managed
	// Codex / Antigravity account names.
	WorkspaceBindings []WorkspaceBinding `yaml:"workspace_bindings,omitempty"`
}

// WorkspaceBinding pins preferred managed accounts (e.g. codex -> work,
// antigravity -> studio) to a project directory prefix.
type WorkspaceBinding struct {
	Path     string            `yaml:"path"`
	Accounts map[string]string `yaml:"accounts"`
}

// NormalizeWorkspacePath returns a cleaned path representation suitable for
// prefix matching on the current platform.
func NormalizeWorkspacePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = expandUserPath(p)
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return filepath.Clean(p)
}

func workspacePathMatches(dir, prefix string) bool {
	d := NormalizeWorkspacePath(dir)
	p := NormalizeWorkspacePath(prefix)
	if d == "" || p == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		d = strings.ToLower(d)
		p = strings.ToLower(p)
	}
	if d == p {
		return true
	}
	sep := string(filepath.Separator)
	if !strings.HasSuffix(p, sep) {
		p += sep
	}
	return strings.HasPrefix(d, p)
}

// MatchWorkspaceBinding returns the deepest (longest-path) workspace binding
// covering dir, or (nil, false) when none matches.
func (c *Config) MatchWorkspaceBinding(dir string) (*WorkspaceBinding, bool) {
	if c == nil || len(c.WorkspaceBindings) == 0 || strings.TrimSpace(dir) == "" {
		return nil, false
	}
	var best *WorkspaceBinding
	bestLen := -1
	for i := range c.WorkspaceBindings {
		wb := &c.WorkspaceBindings[i]
		if len(wb.Accounts) == 0 {
			continue
		}
		if workspacePathMatches(dir, wb.Path) {
			normLen := len(NormalizeWorkspacePath(wb.Path))
			if normLen > bestLen {
				bestLen = normLen
				best = wb
			}
		}
	}
	if best == nil {
		return nil, false
	}
	return best, true
}

// PresetProvider is a built-in provider (opencode, claude, codex,
// antigravity, volcengine). Optional path fields default to well-known
// locations when empty.
type PresetProvider struct {
	Enabled        bool               `yaml:"enabled"`
	Endpoint       string             `yaml:"endpoint,omitempty"`        // API endpoint override
	CredsPath      string             `yaml:"creds_path,omitempty"`      // claude
	AuthPath       string             `yaml:"auth_path,omitempty"`       // codex active auth file
	AuthDirs       []string           `yaml:"auth_dirs,omitempty"`       // codex extra discovery directories
	DefaultAccount string             `yaml:"default_account,omitempty"` // "current" marker
	Accounts       map[string]Account `yaml:"accounts"`
}

// CustomProvider is a user-defined provider backed by the query registry.
type CustomProvider struct {
	QueryType      string             `yaml:"query_type"` // registry key, e.g. zai-glm
	BaseURL        string             `yaml:"base_url"`
	DisplayName    string             `yaml:"display_name,omitempty"`
	Enabled        bool               `yaml:"enabled"`
	DefaultAccount string             `yaml:"default_account,omitempty"`
	Accounts       map[string]Account `yaml:"accounts"`
}

type Account struct {
	Source  string `yaml:"source"`
	KeyID   string `yaml:"key_id,omitempty"`
	Plan    string `yaml:"plan,omitempty"`    // volcengine: coding | agent
	Profile string `yaml:"profile,omitempty"` // volcengine: arkcli profile
	// OpencodeAuth pins which entry of opencode's auth.json a "local"
	// account reads its key from (e.g. "opencode-go", "minimax-cn").
	// This keeps subscription keys in one place instead of copying them.
	OpencodeAuth string `yaml:"opencode_auth,omitempty"`
	// ArkcliHome points at an alternate arkcli HOME directory holding a
	// separate login (volcengine multi-account: arkcli keeps a single
	// identity per HOME).
	ArkcliHome string `yaml:"arkcli_home,omitempty"`
	// LocalTool identifies the local Coding Agent a source=local account
	// reads its credential from (opencode, dsh, mcode, zcode, kimi-code).
	// Empty keeps the legacy provider-specific behaviour.
	LocalTool string `yaml:"local_tool,omitempty"`
	// LocalRef is the tool-specific pointer inside LocalTool: an auth.json
	// entry, an OpenCode credential id, a DSH ref/record, a profile, etc.
	LocalRef string `yaml:"local_ref,omitempty"`
	// LocalHome is the HOME used to resolve a local source found on another
	// platform (e.g. a Windows profile scanned from WSL). Empty = current.
	LocalHome    string    `yaml:"local_home,omitempty"`
	CreatedAt    time.Time `yaml:"created_at"`
	LastVerified time.Time `yaml:"last_verified,omitempty"`
}

// CredentialPath returns the local credential file for "local" source
// accounts of the given preset provider.
func (p *PresetProvider) CredentialPath(providerID, home string) string {
	switch providerID {
	case "claude":
		if p.CredsPath != "" {
			return expandUserPath(p.CredsPath)
		}
		return ClaudeCredentialPath(home)
	case "codex":
		if p.AuthPath != "" {
			return expandUserPath(p.AuthPath)
		}
		return CodexAuthPath(home)
	case "opencode":
		return OpenCodeAuthPath(home)
	}
	return ""
}

// ProviderAccount is a flattened (providerID, accountName, account) triple
// used when iterating accounts across all providers.
type ProviderAccount struct {
	ProviderID string
	Account    string
	Data       Account
}

// AllAccounts iterates preset and custom providers' accounts in a stable
// order (provider name, then account name).
func (c *Config) AllAccounts() []ProviderAccount {
	var out []ProviderAccount

	presetIDs := make([]string, 0, len(c.Providers))
	for id := range c.Providers {
		presetIDs = append(presetIDs, id)
	}
	sortStrings(presetIDs)
	for _, id := range presetIDs {
		p := c.Providers[id]
		names := make([]string, 0, len(p.Accounts))
		for name := range p.Accounts {
			names = append(names, name)
		}
		sortStrings(names)
		for _, name := range names {
			out = append(out, ProviderAccount{ProviderID: id, Account: name, Data: p.Accounts[name]})
		}
	}

	customIDs := make([]string, 0, len(c.Custom))
	for id := range c.Custom {
		customIDs = append(customIDs, id)
	}
	sortStrings(customIDs)
	for _, id := range customIDs {
		p := c.Custom[id]
		names := make([]string, 0, len(p.Accounts))
		for name := range p.Accounts {
			names = append(names, name)
		}
		sortStrings(names)
		for _, name := range names {
			out = append(out, ProviderAccount{ProviderID: id, Account: name, Data: p.Accounts[name]})
		}
	}
	return out
}

// FindProvider locates a provider (preset first, then custom) and reports
// whether it is enabled.
func (c *Config) FindProvider(id string) (accounts map[string]Account, enabled bool, err error) {
	if p, ok := c.Providers[id]; ok {
		return p.Accounts, p.Enabled, nil
	}
	if p, ok := c.Custom[id]; ok {
		return p.Accounts, p.Enabled, nil
	}
	return nil, false, fmt.Errorf("%s", i18n.T("error.config.not_found", id))
}

func getDefaultConfig() *Config {
	cfg := &Config{
		Version:               CurrentVersion,
		Providers:             make(map[string]PresetProvider),
		Custom:                make(map[string]CustomProvider),
		MaxConcurrentRequests: 5,
		FirstScanPending:      true,
	}
	cfg.ColorThresholds.Warning = 50
	cfg.ColorThresholds.Danger = 80

	// Presets ship enabled with one implicit "local" account each; the local
	// account is inert when its credential file does not exist.
	cfg.Providers["opencode"] = PresetProvider{
		Enabled:  true,
		Accounts: map[string]Account{"local": {Source: SourceLocal}},
	}
	cfg.Providers["claude"] = PresetProvider{
		Enabled:  true,
		Accounts: map[string]Account{"local": {Source: SourceLocal}},
	}
	cfg.Providers["codex"] = PresetProvider{
		Enabled:  true,
		Accounts: map[string]Account{"local": {Source: SourceLocal}},
	}
	// Antigravity quota comes from the official `agy` CLI, so the provider
	// ships without an implicit account: users add the local CLI login with
	// `provider add antigravity --use-local`.
	cfg.Providers["antigravity"] = PresetProvider{
		Enabled:  true,
		Accounts: map[string]Account{},
	}
	// Cloud coding plans are opt-in: they are not coding agents, are never
	// auto-detected, and only appear when the user enables them from the
	// provider catalog. Volcano Engine keeps no local account by default.
	cfg.Providers["volcengine"] = PresetProvider{
		Enabled:  false,
		Accounts: map[string]Account{},
	}
	// Bailian's Coding Plan quota comes from the official `bl` CLI login,
	// so it also ships disabled and account-less.
	cfg.Providers["bailian"] = PresetProvider{
		Enabled:  false,
		Accounts: map[string]Account{},
	}
	return cfg
}

// LoadConfig reads an existing config file. If the file does not exist it
// returns the in-memory default config without writing anything (so read-only
// commands and dry-runs stay side-effect free). Use LoadOrCreateConfig when
// the file should be persisted on first run.
func LoadConfig(path string) (*Config, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return getDefaultConfig(), nil
		}
		return nil, err
	}

	const maxConfigBytes = 4 << 20
	data, err := fsutil.ReadRegularFile(path, maxConfigBytes)
	if err != nil {
		return nil, err
	}

	probe := struct {
		Version string `yaml:"version"`
	}{}
	if err := yaml.Unmarshal(data, &probe); err != nil {
		return nil, err
	}

	var cfg *Config
	switch probe.Version {
	case CurrentVersion:
		cfg = &Config{}
		if err := yaml.Unmarshal(data, cfg); err != nil {
			return nil, err
		}
	case "":
		// A missing version means the file's format cannot be identified.
		// Guessing would silently reinterpret (and then overwrite) valid
		// data — for example a hand-edited v3 config that lost its version
		// line — so fail instead of risking data loss.
		return nil, fmt.Errorf("%s", i18n.T("error.config.missing_version"))
	default:
		// Older formats are intentionally not migrated: there are no
		// installations to preserve, and a silent rewrite risks losing data.
		return nil, fmt.Errorf("%s", i18n.T("error.config.unsupported_version", probe.Version, CurrentVersion))
	}

	// Empty maps are omitted from YAML (omitempty); make them writable
	// again so commands like 'provider add custom' can insert the first
	// entry without a nil-map panic. The same applies to each provider's
	// account map, which can be missing in hand-edited configs.
	if cfg.Providers == nil {
		cfg.Providers = map[string]PresetProvider{}
	}
	if cfg.Custom == nil {
		cfg.Custom = map[string]CustomProvider{}
	}
	ensureAccountMaps(cfg)

	return cfg, nil
}

func ensureAccountMaps(cfg *Config) {
	for id, p := range cfg.Providers {
		if p.Accounts == nil {
			p.Accounts = map[string]Account{}
			cfg.Providers[id] = p
		}
	}
	for id, c := range cfg.Custom {
		if c.Accounts == nil {
			c.Accounts = map[string]Account{}
			cfg.Custom[id] = c
		}
	}
}

func LoadOrCreateConfig(path string) (*Config, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		lock, lockErr := lockfile.Acquire(path+".lock", 10*time.Second)
		if lockErr != nil {
			return nil, fmt.Errorf("acquire config lock: %w", lockErr)
		}
		defer func() { _ = lock.Release() }()
		// Re-check under the lock so concurrent creators never clobber a
		// config file created by another process.
		if _, err2 := os.Stat(path); err2 == nil {
			return LoadConfig(path)
		} else if !os.IsNotExist(err2) {
			return nil, err2
		}
		cfg := getDefaultConfig()
		if err := saveConfigLocked(cfg, path); err != nil {
			return nil, err
		}
		return cfg, nil
	}
	return LoadConfig(path)
}

func saveConfigLocked(cfg *Config, path string) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}

	return fsutil.WriteFileAtomic(path, data, 0600)
}

func saveConfig(cfg *Config, path string) error {
	lock, err := lockfile.Acquire(path+".lock", 10*time.Second)
	if err != nil {
		return fmt.Errorf("acquire config lock: %w", err)
	}
	defer func() { _ = lock.Release() }()
	return saveConfigLocked(cfg, path)
}

func SaveConfig(cfg *Config, path string) error {
	return saveConfig(cfg, path)
}

func sortStrings(s []string) { sort.Strings(s) }

// DefaultTestConfig exposes the default config for cmd-layer tests.
func DefaultTestConfig() *Config { return getDefaultConfig() }
