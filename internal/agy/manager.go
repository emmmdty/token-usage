package agy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/envutil"
	"github.com/emmmdty/token-usage/internal/fsutil"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/lockfile"
)

const (
	serverTimeout = 15 * time.Second
	expirySkew    = 60 * time.Second

	// WinCredUnifiedTarget and WinCredLegacyTarget are the Windows Credential
	// Manager target names used by the official Antigravity CLI.
	WinCredUnifiedTarget = "gemini:antigravity-unified"
	WinCredUnifiedUser   = "antigravity-unified"
	WinCredLegacyTarget  = "gemini:antigravity"
	WinCredLegacyUser    = "antigravity"
	winCredPathPrefix    = "wincred:"
)

// CredentialStore reads, writes, and deletes raw OAuth token blobs in a
// platform credential vault (Windows Credential Manager on native Windows).
type CredentialStore interface {
	Read(target string) ([]byte, error)
	Write(target, username string, raw []byte) error
	Delete(target string) error
}

// ServerState describes the optional shared agy local CLI server.
type ServerState string

const (
	ServerRunning     ServerState = "running"
	ServerStopped     ServerState = "stopped"
	ServerUnsupported ServerState = "unsupported"
	ServerUnknown     ServerState = "unknown"
)

// DiscoveredAccount is a token file found in agy's own accounts directory.
type DiscoveredAccount struct {
	Path          string
	Doc           *AuthDoc
	Conflict      bool
	ConflictPaths []string
	ConflictDocs  []*AuthDoc
}

// Manager coordinates agy auth discovery, storage, isolated query profiles
// and active-login switching.
type Manager struct {
	Store       *Store
	AgyHome     string
	ActivePath  string // antigravity-oauth-token-unified
	LegacyPath  string // antigravity-oauth-token
	SessionPath string // antigravity-oauth-token-unified-session
	AgyBin      string
	ExtraDirs   []string

	// Injectable hooks for tests.
	ActiveCreds  CredentialStore
	MirrorCreds  CredentialStore
	LoginRunner  func(context.Context, string) error
	ServerStatus func(context.Context) (ServerState, int, error)
	ServerStop   func(context.Context) error
	ServerStart  func(context.Context) error
	Processes    func() ([]RunningProcess, error)
	Now          func() time.Time

	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
}

// RunningProcess describes one running agy process found during a switch
// safety check.
type RunningProcess struct {
	PID     int    `json:"pid"`
	Command string `json:"command,omitempty"`
}

// ResolveBinary finds the official agy CLI, honoring TOKEN_USAGE_AGY_BIN.
func ResolveBinary() string {
	if env := strings.TrimSpace(os.Getenv("TOKEN_USAGE_AGY_BIN")); env != "" {
		return env
	}
	path, _ := exec.LookPath("agy")
	return path
}

// DefaultHome returns ~/.gemini/antigravity-cli.
func DefaultHome() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".gemini", "antigravity-cli"), nil
}

// ExpandPath expands a leading ~/ to the user's home directory.
func ExpandPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return path
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

func tokenPaths(home string) (unified, legacy, session string) {
	return tokenPathsInDir(filepath.Join(home, ".gemini", "antigravity-cli"))
}

func tokenPathsInDir(dir string) (unified, legacy, session string) {
	return filepath.Join(dir, "antigravity-oauth-token-unified"),
		filepath.Join(dir, "antigravity-oauth-token"),
		filepath.Join(dir, "antigravity-oauth-token-unified-session")
}

func pathEntryExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Lstat(path)
	return err == nil
}

// resolveActiveTokenPath picks the single on-disk slot used by agy 1.6+.
// The unified slot is active when the unified-session marker or the unified
// token file exists; otherwise the legacy token file is active.
func resolveActiveTokenPath(unified, legacy, session string) string {
	if unified != "" && (pathEntryExists(session) || pathEntryExists(unified)) {
		return unified
	}
	if legacy != "" {
		return legacy
	}
	return unified
}

// ActiveTokenPathInDir returns the resolved active token file path inside an
// agy token directory (the directory containing the token files).
func ActiveTokenPathInDir(dir string) string {
	unified, legacy, session := tokenPathsInDir(dir)
	return resolveActiveTokenPath(unified, legacy, session)
}

// DefaultActiveTokenPath returns the resolved active on-disk token file path
// under the current user's ~/.gemini/antigravity-cli directory.
func DefaultActiveTokenPath() string {
	home, err := DefaultHome()
	if err != nil {
		return ""
	}
	return ActiveTokenPathInDir(home)
}

// ActiveTokenPath returns the resolved on-disk active token path for this
// Manager.
func (m *Manager) ActiveTokenPath() string {
	m.ensureDefaults()
	return resolveActiveTokenPath(m.ActivePath, m.LegacyPath, m.SessionPath)
}

// NewManager builds a Manager for the current user's agy installation.
func NewManager(_ *config.Config) (*Manager, error) {
	home, err := DefaultHome()
	if err != nil {
		return nil, err
	}
	store, err := DefaultStore()
	if err != nil {
		return nil, err
	}
	unified, legacy, session := tokenPathsInDir(home)
	activeCreds, mirrorCreds := defaultActiveCredStores()
	return &Manager{
		Store:       store,
		AgyHome:     home,
		ActivePath:  unified,
		LegacyPath:  legacy,
		SessionPath: session,
		AgyBin:      ResolveBinary(),
		ActiveCreds: activeCreds,
		MirrorCreds: mirrorCreds,
	}, nil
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
	if m.AgyHome == "" {
		if h, err := DefaultHome(); err == nil {
			m.AgyHome = h
		}
	}
	if m.AgyHome != "" {
		u, l, s := tokenPathsInDir(m.AgyHome)
		if m.ActivePath == "" {
			m.ActivePath = u
		}
		if m.LegacyPath == "" {
			m.LegacyPath = l
		}
		if m.SessionPath == "" {
			m.SessionPath = s
		}
	}
	if m.AgyBin == "" {
		m.AgyBin = ResolveBinary()
	}
	if m.ServerStatus == nil {
		m.ServerStatus = m.defaultServerStatus
	}
	if m.ServerStop == nil {
		m.ServerStop = m.defaultServerStop
	}
	if m.ServerStart == nil {
		m.ServerStart = m.defaultServerStart
	}
	if m.Processes == nil {
		m.Processes = listRunningAgyProcesses
	}
}

func readCredDoc(creds CredentialStore, target string) ([]byte, *AuthDoc, error) {
	raw, err := creds.Read(target)
	if err != nil {
		return nil, nil, err
	}
	if len(raw) > maxAuthFileSize {
		return nil, nil, fmt.Errorf("%s", i18n.T("agy.error.file_too_large", winCredPathPrefix+target))
	}
	doc, err := ParseAuth(raw)
	if err != nil {
		return nil, nil, err
	}
	return raw, doc, nil
}

func readActiveFromCreds(creds CredentialStore) ([]byte, *AuthDoc, string, error) {
	if creds == nil {
		return nil, nil, "", os.ErrNotExist
	}
	var firstErr error
	for _, target := range []string{WinCredUnifiedTarget, WinCredLegacyTarget} {
		raw, doc, err := readCredDoc(creds, target)
		if err == nil {
			return raw, doc, winCredPathPrefix + target, nil
		}
		if !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return nil, nil, "", firstErr
	}
	return nil, nil, "", os.ErrNotExist
}

func readDefaultActiveDoc() *AuthDoc {
	if _, doc, _, err := readActiveFromCreds(defaultActiveCredStore()); err == nil {
		return doc
	}
	home, err := DefaultHome()
	if err != nil {
		return nil
	}
	if _, doc, err := ReadAuthFile(ActiveTokenPathInDir(home)); err == nil {
		return doc
	}
	return nil
}

// CurrentActiveIdentity returns an opaque fingerprint of the active agy
// login for cache separation, or "" when no readable token exists.
func CurrentActiveIdentity() string {
	if doc := readDefaultActiveDoc(); doc != nil {
		return doc.ID()
	}
	return ""
}

// CurrentActiveEmail returns the signed-in account email for display only,
// reading the platform credential store first on Windows and falling back to
// the on-disk token files.
func CurrentActiveEmail() string {
	if doc := readDefaultActiveDoc(); doc != nil {
		return doc.Email
	}
	return ""
}

// ReadActive reads the current active token, preferring the platform
// credential store (Windows Credential Manager) when configured, then the
// single resolved on-disk slot (see ActiveTokenPath). In unified mode it does
// not fall back to the legacy mirror, so a stale legacy file can never be
// saved as the active snapshot.
func (m *Manager) ReadActive() ([]byte, *AuthDoc, string, error) {
	m.ensureDefaults()
	var firstErr error
	if m.ActiveCreds != nil {
		raw, doc, path, err := readActiveFromCreds(m.ActiveCreds)
		if err == nil {
			return raw, doc, path, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			firstErr = err
		}
	}
	if path := m.ActiveTokenPath(); path != "" {
		raw, doc, err := ReadAuthFile(path)
		if err == nil {
			return raw, doc, path, nil
		}
		if !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return nil, nil, "", firstErr
	}
	return nil, nil, "", os.ErrNotExist
}

func writeFileIfChanged(path string, data []byte, mode os.FileMode) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		if info, err := os.Stat(path); err == nil && info.Mode().Perm() == mode {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, data, mode)
}

func validateRegularOrMissing(path string) (exists bool, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return true, ErrSymlink
	}
	if !info.Mode().IsRegular() {
		return true, fmt.Errorf("%s", i18n.T("agy.error.not_regular_file", path))
	}
	return true, nil
}

func writeMarker(path string) error {
	exists, err := validateRegularOrMissing(path)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, []byte{}, 0600)
}

// Profile is a persistent isolated HOME used to query one managed account
// without touching the active agy login.
type Profile struct {
	Home      string
	Store     *Store
	AccountID string
	Email     string
	// SeedRaw optionally overrides the managed snapshot for this query (for
	// example the current active token bytes for the active identity).
	SeedRaw []byte
}

func (m *Manager) ProfileForAccount(acct StoredAccount) (*Profile, error) {
	m.ensureDefaults()
	if m.Store == nil {
		return nil, errors.New(i18n.T("agy.error.store_unavailable"))
	}
	return &Profile{
		Home:      m.Store.ProfileHome(acct.ID),
		Store:     m.Store,
		AccountID: acct.ID,
		Email:     acct.Doc.Email,
	}, nil
}

// LockQuery serializes persistent-profile queries across processes so two
// concurrent token-usage runs cannot refresh or rewrite the same isolated
// HOME at the same time.
func (p *Profile) LockQuery() (*lockfile.Lock, error) {
	if p == nil || p.Store == nil || p.AccountID == "" {
		return nil, nil
	}
	lockPath := filepath.Join(p.Store.ProfileRoot(), "."+p.AccountID+".query.lock")
	if err := os.MkdirAll(filepath.Dir(lockPath), 0700); err != nil {
		return nil, err
	}
	lock, err := lockfile.Acquire(lockPath, 30*time.Second)
	if err != nil {
		return nil, fmt.Errorf("%s", i18n.T("agy.error.query_lock", err))
	}
	return lock, nil
}

func (p *Profile) tokenPaths() (unified, legacy, session string) {
	return tokenPaths(p.Home)
}

func (p *Profile) activeTokenPath() string {
	unified, legacy, session := p.tokenPaths()
	return resolveActiveTokenPath(unified, legacy, session)
}

// Prepare seeds the isolated HOME with the current snapshot bytes.
func (p *Profile) Prepare() error {
	if p == nil || p.Home == "" {
		return errors.New(i18n.T("agy.error.profile_prepare", "empty profile"))
	}
	var (
		doc *AuthDoc
		err error
	)
	if len(p.SeedRaw) > 0 {
		doc, err = ParseAuth(append([]byte(nil), p.SeedRaw...))
	} else if p.Store != nil && p.AccountID != "" {
		acct, loadErr := p.Store.LoadAccountByID(p.AccountID)
		if loadErr != nil {
			return loadErr
		}
		doc = acct.Doc
	} else {
		err = errors.New(i18n.T("agy.error.account_not_found", p.AccountID))
	}
	if err != nil {
		return err
	}
	unifiedBytes, err := doc.UnifiedBytes()
	if err != nil {
		return err
	}
	unified, legacy, session := p.tokenPaths()
	if err := writeFileIfChanged(unified, unifiedBytes, 0600); err != nil {
		return fmt.Errorf("%s", i18n.T("agy.error.profile_prepare", err))
	}
	if err := writeFileIfChanged(legacy, unifiedBytes, 0600); err != nil {
		return fmt.Errorf("%s", i18n.T("agy.error.profile_prepare", err))
	}
	if err := writeMarker(session); err != nil {
		return fmt.Errorf("%s", i18n.T("agy.error.profile_prepare", err))
	}
	if doc.Email != "" {
		p.Email = doc.Email
	}
	return nil
}

// SyncBack persists a token refreshed by the official CLI inside the
// isolated HOME back into the managed snapshot.
func (p *Profile) SyncBack() error {
	if p == nil || p.Store == nil || p.AccountID == "" {
		return nil
	}
	raw, doc, err := ReadAuthFile(p.activeTokenPath())
	if err != nil {
		return fmt.Errorf("%s", i18n.T("agy.error.profile_sync", err))
	}
	if doc.ID() != p.AccountID {
		return errors.New(i18n.T("agy.error.profile_identity_changed"))
	}
	if !doc.HasRefreshToken() {
		return errors.New(i18n.T("agy.error.missing_refresh"))
	}
	return p.Store.WithLock(func() error {
		acct, err := p.Store.LoadAccountByID(p.AccountID)
		if err != nil {
			return err
		}
		if bytes.Equal(acct.Raw, raw) {
			return nil
		}
		meta, err := p.Store.loadMeta()
		if err != nil {
			return err
		}
		if err := p.Store.updateAccountRawLocked(p.AccountID, raw, doc); err != nil {
			return fmt.Errorf("%s", i18n.T("agy.error.profile_sync", err))
		}
		if am, ok := meta.Accounts[p.AccountID]; ok {
			am.Name = p.Store.updatedAccountNameLocked(meta, p.AccountID, am, acct.Doc, doc)
			am.UpdatedAt = time.Now().UTC()
			meta.Accounts[p.AccountID] = am
			if err := p.Store.saveMeta(meta); err != nil {
				return fmt.Errorf("%s", i18n.T("agy.error.profile_sync", err))
			}
		}
		return nil
	})
}

// Adopt copies an existing token file (or a known Windows Credential Manager
// agy entry) into the managed store without modifying the source.
func (m *Manager) Adopt(path, name string) (StoredAccount, error) {
	m.ensureDefaults()
	if m.Store == nil {
		return StoredAccount{}, errors.New(i18n.T("agy.error.store_unavailable"))
	}
	trimmed := strings.TrimSpace(path)
	if strings.HasPrefix(trimmed, winCredPathPrefix) {
		target := strings.TrimPrefix(trimmed, winCredPathPrefix)
		if m.ActiveCreds == nil || (target != WinCredUnifiedTarget && target != WinCredLegacyTarget) {
			return StoredAccount{}, fmt.Errorf("%s", i18n.T("agy.error.invalid_cred_target", trimmed))
		}
		raw, doc, err := readCredDoc(m.ActiveCreds, target)
		if err != nil {
			return StoredAccount{}, err
		}
		if !doc.HasRefreshToken() {
			return StoredAccount{}, errors.New(i18n.T("agy.error.missing_refresh"))
		}
		return m.Store.SaveAccount(raw, name)
	}
	path = ExpandPath(path)
	info, err := os.Lstat(path)
	if err != nil {
		return StoredAccount{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return StoredAccount{}, ErrSymlink
	}
	if !info.Mode().IsRegular() {
		return StoredAccount{}, fmt.Errorf("%s", i18n.T("agy.error.not_regular_file", path))
	}
	raw, doc, err := ReadAuthFile(path)
	if err != nil {
		return StoredAccount{}, err
	}
	if !doc.HasRefreshToken() {
		return StoredAccount{}, errors.New(i18n.T("agy.error.missing_refresh"))
	}
	return m.Store.SaveAccount(raw, name)
}

// Remove deletes a managed snapshot and its isolated profile.
func (m *Manager) Remove(query string) (StoredAccount, error) {
	m.ensureDefaults()
	if m.Store == nil {
		return StoredAccount{}, errors.New(i18n.T("agy.error.store_unavailable"))
	}
	return m.Store.RemoveAccount(query)
}

// DiscoverAccounts scans agy's own accounts directory read-only.
func (m *Manager) DiscoverAccounts() ([]DiscoveredAccount, []string) {
	m.ensureDefaults()
	var list []*DiscoveredAccount
	var notes []string
	roots := []string{filepath.Join(m.AgyHome, "accounts")}
	roots = append(roots, m.ExtraDirs...)
	seenPaths := map[string]bool{}
	for _, root := range roots {
		root = filepath.Clean(ExpandPath(root))
		if root == "" || seenPaths[root] {
			continue
		}
		seenPaths[root] = true
		info, err := os.Lstat(root)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				notes = append(notes, err.Error())
			}
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			continue
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			notes = append(notes, err.Error())
			continue
		}
		byIdentity := map[string]*DiscoveredAccount{}
		for _, e := range entries {
			if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
				continue
			}
			path := filepath.Join(root, e.Name())
			st, err := e.Info()
			if err != nil || !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxAuthFileSize {
				continue
			}
			_, doc, err := ReadAuthFile(path)
			if err != nil {
				continue
			}
			key := doc.IdentityKey()
			if existing, ok := byIdentity[key]; ok {
				if existing.Doc.RefreshToken != doc.RefreshToken {
					existing.Conflict = true
					existing.ConflictPaths = append(existing.ConflictPaths, path)
					existing.ConflictDocs = append(existing.ConflictDocs, doc)
				}
				continue
			}
			da := &DiscoveredAccount{Path: path, Doc: doc}
			byIdentity[key] = da
			list = append(list, da)
		}
	}
	out := make([]DiscoveredAccount, 0, len(list))
	for _, da := range list {
		out = append(out, *da)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ai := strings.ToLower(out[i].Doc.DisplayIdentity() + out[i].Path)
		aj := strings.ToLower(out[j].Doc.DisplayIdentity() + out[j].Path)
		return ai < aj
	})
	return out, notes
}

// AccountEntry is one row shown by `tu agy list`.
type AccountEntry struct {
	Name          string   `json:"name"`
	Kind          string   `json:"kind"` // active | managed | discovered
	Active        bool     `json:"active"`
	DisplayID     string   `json:"display,omitempty"`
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

func discoveredName(path string) string {
	base := filepath.Base(path)
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	base = strings.TrimSpace(base)
	if base == "" {
		return "discovered"
	}
	return display.MaskAccount(base)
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

// List merges managed snapshots, the active login and discovered agy account
// backups into one read-only view. It never accesses the network.
func (m *Manager) List() (ListReport, error) {
	m.ensureDefaults()
	report := ListReport{ActivePath: m.ActiveTokenPath()}
	now := m.Now()
	if m.Store == nil {
		return report, errors.New(i18n.T("agy.error.store_unavailable"))
	}
	stored, storeNotes, err := m.Store.ListAccounts()
	if err != nil {
		return report, err
	}
	report.Notes = append(report.Notes, storeNotes...)

	activeRaw, activeDoc, activePath, activeErr := m.ReadActive()
	_ = activeRaw
	if activeErr != nil && !errors.Is(activeErr, os.ErrNotExist) {
		report.Notes = append(report.Notes, i18n.T("agy.note.active_unreadable", m.ActiveTokenPath(), activeErr))
	}
	activeIdentity := ""
	if activeDoc != nil {
		activeIdentity = activeDoc.IdentityKey()
		if activePath != "" {
			report.ActivePath = activePath
		}
	}

	byIdentity := map[string]*AccountEntry{}
	refreshByKey := map[string]string{}
	taken := map[string]bool{}
	for _, sa := range stored {
		if sa.Name != "" {
			taken[strings.ToLower(sa.Name)] = true
		}
	}
	var entries []*AccountEntry
	for _, sa := range stored {
		key := sa.Doc.IdentityKey()
		entry := &AccountEntry{
			Name:       sa.Name,
			Kind:       "managed",
			DisplayID:  sa.Doc.DisplayIdentity(),
			Status:     entryStatus(sa.Doc, now),
			Path:       sa.Path,
			ManagedID:  sa.ID,
			HasRefresh: sa.Doc.HasRefreshToken(),
		}
		refreshByKey[key] = sa.Doc.RefreshToken
		if activeDoc != nil && key == activeIdentity {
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
			if activePath != "" {
				entry.Path = activePath
			}
			entry.DisplayID = activeDoc.DisplayIdentity()
			entry.Status = entryStatus(activeDoc, now)
			entry.HasRefresh = activeDoc.HasRefreshToken()
			if activeDoc.HasRefreshToken() && sa.Doc.HasRefreshToken() && activeDoc.RefreshToken != sa.Doc.RefreshToken {
				entry.Conflict = true
				entry.ConflictPaths = append(entry.ConflictPaths, sa.Path)
			}
			refreshByKey[key] = activeDoc.RefreshToken
		}
		byIdentity[key] = entry
		entries = append(entries, entry)
	}
	if activeDoc != nil {
		if _, exists := byIdentity[activeIdentity]; !exists {
			activeEntryPath := activePath
			if activeEntryPath == "" {
				activeEntryPath = m.ActiveTokenPath()
			}
			name := uniqueDerivedName(activeDoc.DefaultAccountName(), taken)
			taken[strings.ToLower(name)] = true
			entry := &AccountEntry{
				Name:       name,
				Kind:       "active",
				Active:     true,
				DisplayID:  activeDoc.DisplayIdentity(),
				Status:     entryStatus(activeDoc, now),
				Path:       activeEntryPath,
				HasRefresh: activeDoc.HasRefreshToken(),
			}
			byIdentity[activeIdentity] = entry
			refreshByKey[activeIdentity] = activeDoc.RefreshToken
			entries = append(entries, entry)
		}
	}

	discovered, discNotes := m.DiscoverAccounts()
	report.Notes = append(report.Notes, discNotes...)
	for _, da := range discovered {
		key := da.Doc.IdentityKey()
		if existing, ok := byIdentity[key]; ok {
			if da.Doc.RefreshToken != refreshByKey[key] && da.Doc.HasRefreshToken() {
				existing.Conflict = true
				existing.ConflictPaths = append(existing.ConflictPaths, da.Path)
			}
			if da.Conflict {
				existing.Conflict = true
				existing.ConflictPaths = append(existing.ConflictPaths, da.ConflictPaths...)
			}
			continue
		}
		entry := &AccountEntry{
			Name:          discoveredName(da.Path),
			Kind:          "discovered",
			DisplayID:     da.Doc.DisplayIdentity(),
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
		sort.Strings(e.ConflictPaths)
		report.Accounts[i] = *e
	}
	if report.Notes == nil {
		report.Notes = []string{}
	}
	return report, nil
}

// StatusReport is the read-only output of `tu agy status`.
type StatusReport struct {
	ActivePath     string      `json:"active_path"`
	ActiveExists   bool        `json:"active_exists"`
	ActiveAccount  string      `json:"active_account,omitempty"`
	ActiveStatus   string      `json:"active_status"`
	ActiveError    string      `json:"active_error,omitempty"`
	StoreRoot      string      `json:"store_root,omitempty"`
	ManagedCount   int         `json:"managed_count"`
	Server         ServerState `json:"server"`
	DiscoveryCount int         `json:"discovered_count"`
	ConflictCount  int         `json:"conflict_count"`
	Warnings       []string    `json:"warnings,omitempty"`
}

// Status collects local state without network calls or writes.
func (m *Manager) Status(ctx context.Context) StatusReport {
	m.ensureDefaults()
	now := m.Now()
	rep := StatusReport{ActivePath: m.ActiveTokenPath()}
	if m.Store != nil {
		rep.StoreRoot = m.Store.Root
		if stored, notes, err := m.Store.ListAccounts(); err == nil {
			rep.ManagedCount = len(stored)
			rep.Warnings = append(rep.Warnings, notes...)
		} else {
			rep.Warnings = append(rep.Warnings, err.Error())
		}
	}
	if _, doc, activePath, err := m.ReadActive(); err == nil {
		rep.ActiveExists = true
		if activePath != "" {
			rep.ActivePath = activePath
		}
		rep.ActiveAccount = display.MaskAccount(doc.DisplayIdentity())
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
	if state, _, err := m.ServerStatus(ctx); err == nil {
		rep.Server = state
	} else {
		rep.Server = ServerUnknown
		rep.Warnings = append(rep.Warnings, err.Error())
	}
	discovered, notes := m.DiscoverAccounts()
	rep.DiscoveryCount = len(discovered)
	rep.Warnings = append(rep.Warnings, notes...)
	if listed, err := m.List(); err == nil {
		for _, e := range listed.Accounts {
			if e.Conflict {
				rep.ConflictCount++
			}
		}
	} else {
		for _, da := range discovered {
			if da.Conflict {
				rep.ConflictCount++
			}
		}
	}
	if rep.Warnings == nil {
		rep.Warnings = []string{}
	}
	return rep
}

func (m *Manager) runServerCommand(ctx context.Context, args ...string) ([]byte, error) {
	if m.AgyBin == "" {
		return nil, errors.New(i18n.T("agy.error.cli_missing"))
	}
	ctx, cancel := context.WithTimeout(ctx, serverTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.AgyBin, args...)
	cmd.Env = envutil.SanitizedEnv(nil)
	out, err := cmd.CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(out))
		if text == "" {
			text = err.Error()
		}
		return out, fmt.Errorf("%s", i18n.T("agy.error.server_action", strings.Join(args, " "), text))
	}
	return out, nil
}

var activeTurnsRe = regexp.MustCompile(`(?i)Active turns:\s*(\d+)`)

func parseServerStatus(out []byte) (ServerState, int) {
	text := string(out)
	lower := strings.ToLower(text)
	turns := 0
	if m := activeTurnsRe.FindStringSubmatch(text); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil {
			turns = n
		}
	}
	switch {
	case strings.Contains(lower, "status: running"):
		return ServerRunning, turns
	case strings.Contains(lower, "status: inactive"), strings.Contains(lower, "status: stopped"),
		strings.Contains(lower, "not running"):
		return ServerStopped, 0
	default:
		return ServerUnknown, turns
	}
}

func isUnsupportedServerOutput(text string) bool {
	lower := strings.ToLower(text)
	return strings.Contains(lower, "unknown command") ||
		strings.Contains(lower, "unknown subcommand") ||
		strings.Contains(lower, "unrecognized") ||
		strings.Contains(lower, "not supported")
}

func (m *Manager) defaultServerStatus(ctx context.Context) (ServerState, int, error) {
	if m.AgyBin == "" {
		return ServerUnsupported, 0, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.AgyBin, "server", "status")
	cmd.Env = envutil.SanitizedEnv(nil)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if state, turns := parseServerStatus(out); state == ServerStopped || state == ServerRunning {
			return state, turns, nil
		}
		text := string(out) + " " + err.Error()
		if isUnsupportedServerOutput(text) {
			return ServerUnsupported, 0, nil
		}
		text = strings.TrimSpace(string(out))
		if text == "" {
			text = err.Error()
		}
		return ServerUnknown, 0, fmt.Errorf("%s", i18n.T("agy.error.server_status", text))
	}
	state, turns := parseServerStatus(out)
	return state, turns, nil
}

func (m *Manager) defaultServerStop(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	_, err := m.runServerCommand(ctx, "server", "stop")
	return err
}

func (m *Manager) defaultServerStart(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	_, err := m.runServerCommand(ctx, "server", "start")
	return err
}

// SwitchResult describes the outcome of Switch.
type SwitchResult struct {
	AccountName        string `json:"account_name,omitempty"`
	Identity           string `json:"identity,omitempty"`
	Switched           bool   `json:"switched"`
	AlreadyActive      bool   `json:"already_active,omitempty"`
	SavedActive        bool   `json:"saved_active,omitempty"`
	ServerWasRunning   bool   `json:"server_was_running,omitempty"`
	ServerRestartError string `json:"server_restart_error,omitempty"`
	Warning            string `json:"warning,omitempty"`
	TokenExpired       bool   `json:"token_expired,omitempty"`
}

type activeFileSnapshot struct {
	path    string
	existed bool
	raw     []byte
}

func snapshotActiveFiles(paths ...string) ([]activeFileSnapshot, error) {
	out := make([]activeFileSnapshot, 0, len(paths))
	for _, p := range paths {
		if p == "" {
			continue
		}
		raw, err := os.ReadFile(p)
		if err == nil {
			out = append(out, activeFileSnapshot{path: p, existed: true, raw: raw})
		} else if errors.Is(err, os.ErrNotExist) {
			out = append(out, activeFileSnapshot{path: p, existed: false})
		} else {
			return nil, err
		}
	}
	return out, nil
}

func restoreActiveFiles(snaps []activeFileSnapshot) error {
	var firstErr error
	for _, s := range snaps {
		if !s.existed {
			if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := fsutil.WriteFileAtomic(s.path, s.raw, 0600); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func validateActiveTokenPaths(paths []string) error {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, err := validateRegularOrMissing(p); err != nil {
			return err
		}
	}
	return nil
}

func writeActiveToken(paths []string, unified []byte) error {
	if err := validateActiveTokenPaths(paths); err != nil {
		return err
	}
	for _, p := range paths {
		if p == "" {
			continue
		}
		if err := fsutil.WriteFileAtomic(p, unified, 0600); err != nil {
			return err
		}
	}
	return nil
}

func writeActiveTokenIfChanged(paths []string, unified []byte) error {
	if err := validateActiveTokenPaths(paths); err != nil {
		return err
	}
	for _, p := range paths {
		if p == "" {
			continue
		}
		if err := writeFileIfChanged(p, unified, 0600); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) saveActiveSnapshotLocked(meta *storeMeta, raw []byte, doc *AuthDoc) error {
	if !doc.HasRefreshToken() {
		return errors.New(i18n.T("agy.error.active_missing_refresh"))
	}
	id := doc.ID()
	if am, ok := meta.Accounts[id]; ok {
		var existingDoc *AuthDoc
		if _, docOnDisk, err := ReadAuthFile(m.Store.AccountPath(id)); err == nil {
			existingDoc = docOnDisk
		}
		if err := m.Store.updateAccountRawLocked(id, raw, doc); err != nil {
			return err
		}
		am.Name = m.Store.updatedAccountNameLocked(meta, id, am, existingDoc, doc)
		am.UpdatedAt = m.Now().UTC()
		meta.Accounts[id] = am
		return m.Store.saveMeta(meta)
	}
	_, err := m.Store.saveAccountLocked(raw, "")
	return err
}

type activeCredTarget struct {
	target   string
	username string
}

var winCredTargets = []activeCredTarget{
	{target: WinCredUnifiedTarget, username: WinCredUnifiedUser},
	{target: WinCredLegacyTarget, username: WinCredLegacyUser},
}

type activeCredSnapshot struct {
	target   string
	username string
	existed  bool
	raw      []byte
}

func snapshotActiveCreds(creds CredentialStore) ([]activeCredSnapshot, error) {
	if creds == nil {
		return nil, nil
	}
	snaps := make([]activeCredSnapshot, 0, len(winCredTargets))
	for _, ct := range winCredTargets {
		raw, err := creds.Read(ct.target)
		if err == nil {
			snaps = append(snaps, activeCredSnapshot{
				target:   ct.target,
				username: ct.username,
				existed:  true,
				raw:      append([]byte(nil), raw...),
			})
			continue
		}
		if errors.Is(err, os.ErrNotExist) {
			snaps = append(snaps, activeCredSnapshot{
				target:   ct.target,
				username: ct.username,
				existed:  false,
			})
			continue
		}
		return nil, err
	}
	return snaps, nil
}

func restoreActiveCreds(creds CredentialStore, snaps []activeCredSnapshot) error {
	if creds == nil {
		return nil
	}
	var firstErr error
	for _, s := range snaps {
		if !s.existed {
			if err := creds.Delete(s.target); err != nil && firstErr == nil {
				firstErr = err
			}
			continue
		}
		if err := creds.Write(s.target, s.username, s.raw); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func writeActiveCreds(creds CredentialStore, unified []byte) error {
	for _, ct := range winCredTargets {
		if err := creds.Write(ct.target, ct.username, unified); err != nil {
			return err
		}
	}
	return nil
}

// writeCredStore returns the credential store that receives active writes.
// In a Windows SSH session reads stay file-backed (ActiveCreds is nil), but
// switches still update Credential Manager through MirrorCreds so desktop
// and SSH sessions see the same active login.
func (m *Manager) writeCredStore() CredentialStore {
	if m.ActiveCreds != nil {
		return m.ActiveCreds
	}
	return m.MirrorCreds
}

func credsMatch(creds CredentialStore, unified []byte) bool {
	if creds == nil {
		return true
	}
	for _, ct := range winCredTargets {
		raw, err := creds.Read(ct.target)
		if err != nil || !bytes.Equal(raw, unified) {
			return false
		}
	}
	return true
}

func syncActiveCreds(creds CredentialStore, unified []byte, wantID string) error {
	if creds == nil || credsMatch(creds, unified) {
		return nil
	}
	if err := writeActiveCreds(creds, unified); err != nil {
		return err
	}
	for _, ct := range winCredTargets {
		_, doc, err := readCredDoc(creds, ct.target)
		if err != nil {
			return fmt.Errorf("%s", i18n.T("agy.error.switch_verify", err))
		}
		if doc.ID() != wantID {
			return errors.New(i18n.T("agy.error.switch_verify", "identity mismatch"))
		}
	}
	return nil
}

// syncAlreadyActive copies the current active login to the other Windows
// token store and disk mirror when it is already the requested account. It
// keeps desktop (Credential Manager) and SSH (file-backed) sessions aligned
// without stopping the shared server or changing the active identity.
func (m *Manager) syncAlreadyActive(activeDoc *AuthDoc) error {
	if m.ActiveCreds == nil && m.MirrorCreds == nil {
		return nil
	}
	if activeDoc == nil || !activeDoc.HasRefreshToken() {
		return nil
	}
	unifiedBytes, err := activeDoc.UnifiedBytes()
	if err != nil {
		return err
	}
	activePaths, err := m.switchDiskPaths()
	if err != nil {
		return err
	}
	if err := validateActiveTokenPaths(activePaths); err != nil {
		return err
	}
	backupPaths := append([]string(nil), activePaths...)
	writeSession := m.ActiveCreds == nil && m.SessionPath != ""
	if writeSession {
		if _, err := validateRegularOrMissing(m.SessionPath); err != nil {
			return err
		}
		backupPaths = append(backupPaths, m.SessionPath)
	}
	fileBackup, err := snapshotActiveFiles(backupPaths...)
	if err != nil {
		return err
	}
	creds := m.writeCredStore()
	var credBackup []activeCredSnapshot
	if creds != nil {
		if credBackup, err = snapshotActiveCreds(creds); err != nil {
			return err
		}
	}
	rollback := func() error {
		fileErr := restoreActiveFiles(fileBackup)
		credErr := restoreActiveCreds(creds, credBackup)
		if credErr != nil {
			return credErr
		}
		return fileErr
	}
	if creds != nil {
		if err := syncActiveCreds(creds, unifiedBytes, activeDoc.ID()); err != nil {
			if rollbackErr := rollback(); rollbackErr != nil {
				return fmt.Errorf("%s", i18n.T("agy.error.switch_rollback_failed", err.Error(), rollbackErr.Error()))
			}
			return err
		}
	}
	if err := writeActiveTokenIfChanged(activePaths, unifiedBytes); err != nil {
		if rollbackErr := rollback(); rollbackErr != nil {
			return fmt.Errorf("%s", i18n.T("agy.error.switch_rollback_failed", err.Error(), rollbackErr.Error()))
		}
		return err
	}
	if writeSession {
		if err := writeMarker(m.SessionPath); err != nil {
			if rollbackErr := rollback(); rollbackErr != nil {
				return fmt.Errorf("%s", i18n.T("agy.error.switch_rollback_failed", err.Error(), rollbackErr.Error()))
			}
			return err
		}
	}
	return nil
}

func (m *Manager) switchDiskPaths() ([]string, error) {
	if m.ActiveCreds == nil {
		return []string{m.ActivePath, m.LegacyPath}, nil
	}
	var paths []string
	if m.ActivePath != "" {
		exists, err := validateRegularOrMissing(m.ActivePath)
		if err != nil {
			return nil, err
		}
		if exists {
			paths = append(paths, m.ActivePath)
		}
	}
	if m.LegacyPath != "" {
		paths = append(paths, m.LegacyPath)
	}
	return paths, nil
}

// mirrorOtherAccount inspects the alternate Windows credential store (disk
// mirror in desktop mode, Credential Manager in SSH mode) and returns any
// valid AuthDoc whose identity differs from wantID. That prevents
// AlreadyActive sync from silently overwriting a different account without
// backing it up or running server/process safety checks.
func (m *Manager) mirrorOtherAccount(wantID string) ([]byte, *AuthDoc, bool) {
	if m.ActiveCreds == nil && m.MirrorCreds == nil {
		return nil, nil, false
	}
	if m.ActiveCreds != nil {
		for _, p := range []string{m.ActivePath, m.LegacyPath} {
			if p == "" {
				continue
			}
			raw, doc, err := ReadAuthFile(p)
			if err == nil && doc != nil && doc.ID() != "" && doc.ID() != wantID {
				return raw, doc, true
			}
		}
		return nil, nil, false
	}
	if m.MirrorCreds != nil {
		for _, ct := range winCredTargets {
			raw, doc, err := readCredDoc(m.MirrorCreds, ct.target)
			if err == nil && doc != nil && doc.ID() != "" && doc.ID() != wantID {
				return raw, doc, true
			}
		}
	}
	return nil, nil, false
}

// Switch atomically replaces the active agy login with a managed snapshot.
// It saves the current active login first and stops/restarts the official
// shared server when it is running.
func (m *Manager) Switch(ctx context.Context, query string) (SwitchResult, error) {
	m.ensureDefaults()
	if ctx == nil {
		ctx = context.Background()
	}
	if m.Store == nil {
		return SwitchResult{}, errors.New(i18n.T("agy.error.store_unavailable"))
	}
	var res SwitchResult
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
			return fmt.Errorf("%s", i18n.T("agy.error.account_not_found", query))
		}
		if !validStoreID(am.ID) {
			return fmt.Errorf("%s", i18n.T("agy.error.store_corrupt", am.ID))
		}
		targetRaw, targetDoc, err := ReadAuthFile(m.Store.AccountPath(am.ID))
		if err != nil {
			return err
		}
		if targetDoc.ID() != am.ID {
			return fmt.Errorf("%s", i18n.T("agy.error.store_corrupt", am.ID))
		}
		if !targetDoc.HasRefreshToken() {
			return errors.New(i18n.T("agy.error.missing_refresh"))
		}
		res.AccountName = am.Name
		res.Identity = targetDoc.DisplayIdentity()

		activeRaw, activeDoc, activePath, activeErr := m.ReadActive()
		activeExists := activeErr == nil
		targetExpired := targetDoc.ExpiredAt(m.Now(), expirySkew)
		mirrorConflictRaw, mirrorConflictDoc, hasMirrorConflict := m.mirrorOtherAccount(targetDoc.ID())
		if activeExists && activeDoc.ID() == targetDoc.ID() && !hasMirrorConflict {
			if err := m.syncAlreadyActive(activeDoc); err != nil {
				return err
			}
			if activeDoc.HasRefreshToken() && !bytes.Equal(activeRaw, targetRaw) {
				if err := m.Store.updateAccountRawLocked(am.ID, activeRaw, activeDoc); err != nil {
					return err
				}
				am.Name = m.Store.updatedAccountNameLocked(meta, am.ID, am, targetDoc, activeDoc)
				am.UpdatedAt = m.Now().UTC()
				meta.Accounts[am.ID] = am
				if err := m.Store.saveMeta(meta); err != nil {
					return err
				}
				res.AccountName = am.Name
				res.Identity = activeDoc.DisplayIdentity()
			}
			if activeDoc.ExpiredAt(m.Now(), expirySkew) {
				res.TokenExpired = true
				res.Warning = i18n.T("agy.warning.token_expired", activeDoc.Expiry.UTC().Format(time.RFC3339))
			}
			res.AlreadyActive = true
			return nil
		}
		if hasMirrorConflict {
			// Alternate Windows store holds a different account; preserve it as
			// the displaced account so the full safety path (server stop,
			// process check, snapshot save) protects it before overwriting.
			activeRaw = mirrorConflictRaw
			activeDoc = mirrorConflictDoc
			activeExists = true
		}
		if activeErr != nil && !errors.Is(activeErr, os.ErrNotExist) {
			activeErrPath := activePath
			if activeErrPath == "" {
				activeErrPath = m.ActiveTokenPath()
			}
			return fmt.Errorf("%s", i18n.T("agy.error.active_unreadable", activeErrPath, activeErr))
		}
		if activeExists && !activeDoc.HasRefreshToken() {
			return errors.New(i18n.T("agy.error.active_missing_refresh"))
		}
		if targetExpired {
			res.TokenExpired = true
			res.Warning = i18n.T("agy.warning.token_expired", targetDoc.Expiry.UTC().Format(time.RFC3339))
		}
		// Validate write targets before stopping the shared server or saving
		// snapshots; writeActiveToken validates again right before writing.
		if err := validateActiveTokenPaths([]string{m.ActivePath, m.LegacyPath}); err != nil {
			return err
		}
		if m.ActiveCreds == nil && m.SessionPath != "" {
			if _, err := validateRegularOrMissing(m.SessionPath); err != nil {
				return err
			}
		}

		state, turns, statusErr := m.ServerStatus(ctx)
		if statusErr != nil {
			return statusErr
		}
		wasRunning := false
		switch state {
		case ServerRunning:
			if turns > 0 {
				return fmt.Errorf("%s", i18n.T("agy.error.server_active_turns", turns))
			}
			if err := m.ServerStop(ctx); err != nil {
				return err
			}
			wasRunning = true
		case ServerStopped, ServerUnsupported:
		default:
			return errors.New(i18n.T("agy.error.server_unknown"))
		}
		res.ServerWasRunning = wasRunning
		restartServer := func() {
			if !wasRunning {
				return
			}
			if err := m.ServerStart(ctx); err != nil {
				res.ServerRestartError = err.Error()
			}
		}

		// Re-read the active login after stopping the optional shared server
		// so a token refreshed just before shutdown is not lost.
		if wasRunning {
			if raw, doc, _, err := m.ReadActive(); err == nil {
				activeRaw, activeDoc, activeExists = raw, doc, true
			} else if errors.Is(err, os.ErrNotExist) {
				activeExists = false
			} else {
				restartServer()
				return fmt.Errorf("%s", i18n.T("agy.error.active_unreadable", m.ActiveTokenPath(), err))
			}
		}

		procs, err := m.Processes()
		if err != nil {
			restartServer()
			return fmt.Errorf("%s", i18n.T("agy.error.process_check", err))
		}
		if len(procs) > 0 {
			restartServer()
			return fmt.Errorf("%s", i18n.T("agy.error.processes_running", len(procs)))
		}

		if activeExists {
			if err := m.saveActiveSnapshotLocked(meta, activeRaw, activeDoc); err != nil {
				restartServer()
				return err
			}
			res.SavedActive = true
		}
		unifiedBytes, err := targetDoc.UnifiedBytes()
		if err != nil {
			restartServer()
			return err
		}
		activePaths, err := m.switchDiskPaths()
		if err != nil {
			restartServer()
			return err
		}
		if err := validateActiveTokenPaths(activePaths); err != nil {
			restartServer()
			return err
		}
		if m.ActiveCreds == nil && m.SessionPath != "" {
			if _, err := validateRegularOrMissing(m.SessionPath); err != nil {
				restartServer()
				return err
			}
		}
		creds := m.writeCredStore()
		credBackup, err := snapshotActiveCreds(creds)
		if err != nil {
			restartServer()
			return err
		}
		backupPaths := append([]string(nil), activePaths...)
		if m.ActiveCreds == nil && m.SessionPath != "" {
			backupPaths = append(backupPaths, m.SessionPath)
		}
		backup, err := snapshotActiveFiles(backupPaths...)
		if err != nil {
			restartServer()
			return err
		}

		rollback := func() error {
			fileErr := restoreActiveFiles(backup)
			credErr := restoreActiveCreds(creds, credBackup)
			if credErr != nil {
				return credErr
			}
			return fileErr
		}

		if creds != nil {
			if err := writeActiveCreds(creds, unifiedBytes); err != nil {
				rollbackErr := rollback()
				restartServer()
				if rollbackErr != nil {
					return fmt.Errorf("%s", i18n.T("agy.error.switch_rollback_failed", err.Error(), rollbackErr.Error()))
				}
				return err
			}
		}
		if err := writeActiveToken(activePaths, unifiedBytes); err != nil {
			rollbackErr := rollback()
			restartServer()
			if rollbackErr != nil {
				return fmt.Errorf("%s", i18n.T("agy.error.switch_rollback_failed", err.Error(), rollbackErr.Error()))
			}
			return err
		}
		if m.ActiveCreds == nil && m.SessionPath != "" {
			if err := writeMarker(m.SessionPath); err != nil {
				rollbackErr := rollback()
				restartServer()
				if rollbackErr != nil {
					return fmt.Errorf("%s", i18n.T("agy.error.switch_rollback_failed", err.Error(), rollbackErr.Error()))
				}
				return err
			}
		}

		var (
			checkDoc *AuthDoc
			checkErr error
		)
		if m.ActiveCreds != nil {
			var checkPath string
			_, checkDoc, checkPath, checkErr = m.ReadActive()
			if checkErr == nil && checkPath != winCredPathPrefix+WinCredUnifiedTarget {
				checkErr = errors.New("credential store did not return unified target")
			}
		} else {
			_, checkDoc, checkErr = ReadAuthFile(m.ActiveTokenPath())
			if checkErr == nil && m.MirrorCreds != nil {
				_, credDoc, credErr := readCredDoc(m.MirrorCreds, WinCredUnifiedTarget)
				if credErr != nil {
					checkErr = credErr
				} else if credDoc.ID() != targetDoc.ID() {
					checkErr = errors.New("credential store identity mismatch")
				}
			}
		}
		if checkErr != nil || checkDoc.ID() != targetDoc.ID() {
			rollbackErr := rollback()
			restartServer()
			if checkErr != nil {
				if rollbackErr != nil {
					return fmt.Errorf("%s", i18n.T("agy.error.switch_rollback_failed", checkErr.Error(), rollbackErr.Error()))
				}
				return fmt.Errorf("%s", i18n.T("agy.error.switch_verify", checkErr))
			}
			if rollbackErr != nil {
				return fmt.Errorf("%s", i18n.T("agy.error.switch_rollback_failed", "identity mismatch", rollbackErr.Error()))
			}
			return errors.New(i18n.T("agy.error.switch_verify", "identity mismatch"))
		}
		res.Switched = true
		restartServer()
		return nil
	})
	return res, err
}
