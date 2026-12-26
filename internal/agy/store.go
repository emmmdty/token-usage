package agy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/emmmdty/token-usage/internal/fsutil"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/lockfile"
)

const (
	storeVersion   = 1
	storeLockWait  = 5 * time.Second
	maxAccountName = 128
)

// Store persists TU-managed agy authorization snapshots as raw bytes.
// Paths use opaque hashes, never account names or emails.
type Store struct {
	Root string
}

// AccountMeta is the non-secret metadata stored for a managed account.
type AccountMeta struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	AccountID string    `json:"account_id,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

type storeMeta struct {
	Version  int                    `json:"version"`
	Accounts map[string]AccountMeta `json:"accounts"`
}

// StoredAccount is a managed account loaded from disk.
type StoredAccount struct {
	ID        string
	Name      string
	Path      string
	Raw       []byte
	Doc       *AuthDoc
	UpdatedAt time.Time
}

// DefaultStore resolves the per-user store directory.
func DefaultStore() (*Store, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return &Store{Root: filepath.Join(home, ".config", "token-usage", "agy")}, nil
}

// NewStore creates a store rooted at an explicit directory.
func NewStore(root string) *Store { return &Store{Root: root} }

func (s *Store) accountsDir() string { return filepath.Join(s.Root, "accounts") }
func (s *Store) metaPath() string    { return filepath.Join(s.Root, "accounts.json") }
func (s *Store) lockPath() string    { return filepath.Join(s.Root, "state.lock") }

// ProfileRoot is the parent directory for persistent per-account isolated
// HOME directories used by quota queries.
func (s *Store) ProfileRoot() string { return filepath.Join(s.Root, "homes") }

// ProfileHome returns the persistent isolated HOME for an account ID.
func (s *Store) ProfileHome(id string) string {
	return filepath.Join(s.ProfileRoot(), id)
}

// AccountPath returns the raw auth file path for an opaque account ID.
func (s *Store) AccountPath(id string) string {
	return filepath.Join(s.accountsDir(), id+".json")
}

func validStoreID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for _, r := range id {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// WithLock runs fn while holding the store's cross-process lock.
func (s *Store) WithLock(fn func() error) error {
	if err := os.MkdirAll(s.Root, 0700); err != nil {
		return err
	}
	lock, err := lockfile.Acquire(s.lockPath(), storeLockWait)
	if err != nil {
		return fmt.Errorf("%s", i18n.T("agy.error.lock_failed", err))
	}
	defer func() { _ = lock.Release() }()
	return fn()
}

func (s *Store) loadMeta() (*storeMeta, error) {
	data, err := os.ReadFile(s.metaPath())
	if errors.Is(err, os.ErrNotExist) {
		return &storeMeta{Version: storeVersion, Accounts: map[string]AccountMeta{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var meta storeMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil, fmt.Errorf("%s", i18n.T("agy.error.store_corrupt", err))
	}
	if meta.Accounts == nil {
		meta.Accounts = map[string]AccountMeta{}
	}
	if meta.Version == 0 {
		meta.Version = storeVersion
	}
	return &meta, nil
}

func (s *Store) saveMeta(meta *storeMeta) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return fsutil.WriteFileAtomic(s.metaPath(), data, 0600)
}

// ListAccounts loads every managed account, skipping invalid files with a
// note. The result is sorted by name.
func (s *Store) ListAccounts() ([]StoredAccount, []string, error) {
	meta, err := s.loadMeta()
	if err != nil {
		return nil, nil, err
	}
	var out []StoredAccount
	var notes []string
	for id, am := range meta.Accounts {
		if !validStoreID(id) {
			notes = append(notes, i18n.T("agy.note.invalid_store_id", id))
			continue
		}
		path := s.AccountPath(id)
		raw, doc, err := ReadAuthFile(path)
		if err != nil {
			notes = append(notes, i18n.T("agy.note.invalid_account_file", path, err))
			continue
		}
		if doc.ID() != id {
			notes = append(notes, i18n.T("agy.note.account_id_mismatch", path))
			continue
		}
		out = append(out, StoredAccount{
			ID:        id,
			Name:      am.Name,
			Path:      path,
			Raw:       raw,
			Doc:       doc,
			UpdatedAt: am.UpdatedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		ni, nj := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if ni != nj {
			return ni < nj
		}
		return out[i].ID < out[j].ID
	})
	return out, notes, nil
}

func (s *Store) findByNameLocked(meta *storeMeta, query string) (AccountMeta, bool, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return AccountMeta{}, false, errors.New("empty account name")
	}
	var nameMatches []AccountMeta
	for id, am := range meta.Accounts {
		if !validStoreID(id) {
			continue
		}
		if strings.EqualFold(am.Name, q) {
			am.ID = id
			nameMatches = append(nameMatches, am)
		}
	}
	if len(nameMatches) == 1 {
		return nameMatches[0], true, nil
	}
	if len(nameMatches) > 1 {
		return AccountMeta{}, false, fmt.Errorf("%s", i18n.T("agy.error.name_ambiguous", q))
	}
	var idMatches []AccountMeta
	for id, am := range meta.Accounts {
		if !validStoreID(id) {
			continue
		}
		if id == strings.ToLower(q) || (len(q) >= 4 && strings.HasPrefix(id, strings.ToLower(q))) {
			am.ID = id
			idMatches = append(idMatches, am)
		}
	}
	if len(idMatches) == 1 {
		return idMatches[0], true, nil
	}
	if len(idMatches) > 1 {
		return AccountMeta{}, false, fmt.Errorf("%s", i18n.T("agy.error.name_ambiguous", q))
	}
	return AccountMeta{}, false, nil
}

// FindAccount resolves a managed account by name or ID prefix.
func (s *Store) FindAccount(query string) (StoredAccount, error) {
	meta, err := s.loadMeta()
	if err != nil {
		return StoredAccount{}, err
	}
	am, ok, err := s.findByNameLocked(meta, query)
	if err != nil {
		return StoredAccount{}, err
	}
	if !ok {
		return StoredAccount{}, fmt.Errorf("%s", i18n.T("agy.error.account_not_found", query))
	}
	raw, doc, err := ReadAuthFile(s.AccountPath(am.ID))
	if err != nil {
		return StoredAccount{}, err
	}
	return StoredAccount{ID: am.ID, Name: am.Name, Path: s.AccountPath(am.ID), Raw: raw, Doc: doc, UpdatedAt: am.UpdatedAt}, nil
}

// LoadAccountByID loads a managed snapshot by opaque ID.
func (s *Store) LoadAccountByID(id string) (StoredAccount, error) {
	if !validStoreID(id) {
		return StoredAccount{}, fmt.Errorf("%s", i18n.T("agy.error.account_not_found", id))
	}
	meta, err := s.loadMeta()
	if err != nil {
		return StoredAccount{}, err
	}
	am, ok := meta.Accounts[id]
	if !ok {
		return StoredAccount{}, fmt.Errorf("%s", i18n.T("agy.error.account_not_found", id))
	}
	raw, doc, err := ReadAuthFile(s.AccountPath(id))
	if err != nil {
		return StoredAccount{}, err
	}
	if doc.ID() != id {
		return StoredAccount{}, fmt.Errorf("%s", i18n.T("agy.note.account_id_mismatch", s.AccountPath(id)))
	}
	return StoredAccount{ID: id, Name: am.Name, Path: s.AccountPath(id), Raw: raw, Doc: doc, UpdatedAt: am.UpdatedAt}, nil
}

func validAccountName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New(i18n.T("agy.error.name_empty"))
	}
	if len([]rune(name)) > maxAccountName {
		return fmt.Errorf("%s", i18n.T("agy.error.name_too_long"))
	}
	if strings.ContainsAny(name, "/\\:") {
		return fmt.Errorf("%s", i18n.T("agy.error.name_invalid"))
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return fmt.Errorf("%s", i18n.T("agy.error.name_invalid"))
		}
	}
	return nil
}

func sanitizeAccountName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) {
			continue
		}
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		case r > 127:
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-._")
}

func emailAccountNameBase(doc *AuthDoc) string {
	if doc == nil || doc.Email == "" {
		return ""
	}
	at := strings.IndexByte(doc.Email, '@')
	if at <= 0 {
		return ""
	}
	return sanitizeAccountName(doc.Email[:at])
}

// DefaultAccountName derives a readable non-empty account name from the token
// document (email local-part when available, else a short opaque prefix).
func (d *AuthDoc) DefaultAccountName() string {
	if d == nil {
		return ""
	}
	if base := emailAccountNameBase(d); base != "" {
		return base
	}
	return "agy-" + d.ID()[:8]
}

func uniqueDerivedName(base string, taken map[string]bool) string {
	if base == "" {
		return ""
	}
	if !taken[strings.ToLower(base)] {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if !taken[strings.ToLower(candidate)] {
			return candidate
		}
	}
}

func isDerivedDefaultName(name string, doc *AuthDoc) bool {
	if name == "" || doc == nil {
		return false
	}
	base := doc.DefaultAccountName()
	if strings.EqualFold(name, base) {
		return true
	}
	prefix := strings.ToLower(base) + "-"
	lower := strings.ToLower(name)
	if !strings.HasPrefix(lower, prefix) {
		return false
	}
	suffix := lower[len(prefix):]
	if suffix == "" {
		return false
	}
	for _, r := range suffix {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// LiveAccountName returns the up-to-date display name for a managed account
// when an active token carries an updated email while the stored name was
// auto-derived (preserving user-chosen aliases).
func LiveAccountName(existingName string, oldDoc, newDoc *AuthDoc, taken map[string]bool) string {
	if existingName == "" {
		return uniqueDerivedName(newDoc.DefaultAccountName(), taken)
	}
	if oldDoc == nil || newDoc == nil {
		return existingName
	}
	newBase := emailAccountNameBase(newDoc)
	if newBase == "" {
		return existingName
	}
	if strings.EqualFold(oldDoc.Email, newDoc.Email) {
		return existingName
	}
	if !isDerivedDefaultName(existingName, oldDoc) {
		return existingName
	}
	if strings.EqualFold(emailAccountNameBase(oldDoc), newBase) {
		return existingName
	}
	return uniqueDerivedName(newBase, taken)
}

func defaultAccountName(doc *AuthDoc, existing map[string]AccountMeta) string {
	return defaultAccountNameExcluding(doc, existing, "")
}

func defaultAccountNameExcluding(doc *AuthDoc, existing map[string]AccountMeta, excludeID string) string {
	base := doc.DefaultAccountName()
	taken := map[string]bool{}
	for id, am := range existing {
		if excludeID != "" && id == excludeID {
			continue
		}
		taken[strings.ToLower(am.Name)] = true
	}
	return uniqueDerivedName(base, taken)
}

func (s *Store) updatedAccountNameLocked(meta *storeMeta, id string, existing AccountMeta, oldDoc, newDoc *AuthDoc) string {
	if existing.Name == "" {
		return defaultAccountNameExcluding(newDoc, meta.Accounts, id)
	}
	taken := map[string]bool{}
	for k, am := range meta.Accounts {
		if k == id {
			continue
		}
		taken[strings.ToLower(am.Name)] = true
	}
	return LiveAccountName(existing.Name, oldDoc, newDoc, taken)
}

// SaveAccount validates raw auth bytes and stores an exact copy.
func (s *Store) SaveAccount(raw []byte, name string) (StoredAccount, error) {
	var saved StoredAccount
	err := s.WithLock(func() error {
		var err error
		saved, err = s.saveAccountLocked(raw, name)
		return err
	})
	return saved, err
}

func (s *Store) saveAccountLocked(raw []byte, name string) (StoredAccount, error) {
	doc, err := ParseAuth(raw)
	if err != nil {
		return StoredAccount{}, err
	}
	if err := os.MkdirAll(s.accountsDir(), 0700); err != nil {
		return StoredAccount{}, err
	}
	_ = os.Chmod(s.Root, 0700)
	_ = os.Chmod(s.accountsDir(), 0700)

	meta, err := s.loadMeta()
	if err != nil {
		return StoredAccount{}, err
	}
	id := doc.ID()
	existing, exists := meta.Accounts[id]

	path := s.AccountPath(id)
	oldRaw, hadOld := []byte(nil), false
	var oldDoc *AuthDoc
	if exists {
		if data, readErr := os.ReadFile(path); readErr == nil {
			oldRaw, hadOld = data, true
			if parsed, parseErr := ParseAuth(data); parseErr == nil {
				oldDoc = parsed
			}
		}
	}

	name = strings.TrimSpace(name)
	if name != "" {
		if err := validAccountName(name); err != nil {
			return StoredAccount{}, err
		}
		if exists && !strings.EqualFold(name, existing.Name) {
			if _, ok, _ := s.findByNameLocked(meta, name); ok {
				return StoredAccount{}, fmt.Errorf("%s", i18n.T("agy.error.name_conflict", name))
			}
		}
		if !exists {
			if _, ok, _ := s.findByNameLocked(meta, name); ok {
				return StoredAccount{}, fmt.Errorf("%s", i18n.T("agy.error.name_conflict", name))
			}
		}
	} else if exists && existing.Name != "" {
		name = s.updatedAccountNameLocked(meta, id, existing, oldDoc, doc)
	} else {
		name = defaultAccountName(doc, meta.Accounts)
	}

	if err := fsutil.WriteFileAtomic(path, raw, 0600); err != nil {
		return StoredAccount{}, err
	}
	updated := time.Now().UTC()
	meta.Version = storeVersion
	meta.Accounts[id] = AccountMeta{
		ID:        id,
		Name:      name,
		AccountID: doc.ID(),
		UpdatedAt: updated,
	}
	if err := s.saveMeta(meta); err != nil {
		if hadOld {
			_ = fsutil.WriteFileAtomic(path, oldRaw, 0600)
		} else {
			_ = os.Remove(path)
		}
		return StoredAccount{}, err
	}
	return StoredAccount{ID: id, Name: name, Path: path, Raw: append([]byte(nil), raw...), Doc: doc, UpdatedAt: updated}, nil
}

func (s *Store) updateAccountRawLocked(id string, raw []byte, doc *AuthDoc) error {
	_ = doc
	return fsutil.WriteFileAtomic(s.AccountPath(id), raw, 0600)
}

// RenameAccount changes a managed snapshot's display name without touching
// its raw token bytes or any active login.
func (s *Store) RenameAccount(query, newName string) (StoredAccount, error) {
	var renamed StoredAccount
	err := s.WithLock(func() error {
		meta, err := s.loadMeta()
		if err != nil {
			return err
		}
		am, ok, err := s.findByNameLocked(meta, query)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%s", i18n.T("agy.error.account_not_found", query))
		}
		newName = strings.TrimSpace(newName)
		if err := validAccountName(newName); err != nil {
			return err
		}
		if !strings.EqualFold(newName, am.Name) {
			if _, exists, _ := s.findByNameLocked(meta, newName); exists {
				return fmt.Errorf("%s", i18n.T("agy.error.name_conflict", newName))
			}
		}
		raw, doc, err := ReadAuthFile(s.AccountPath(am.ID))
		if err != nil {
			return err
		}
		am.Name = newName
		am.UpdatedAt = time.Now().UTC()
		meta.Accounts[am.ID] = am
		if err := s.saveMeta(meta); err != nil {
			return err
		}
		renamed = StoredAccount{ID: am.ID, Name: newName, Path: s.AccountPath(am.ID), Raw: raw, Doc: doc, UpdatedAt: am.UpdatedAt}
		return nil
	})
	return renamed, err
}

// RemoveAccount deletes a managed snapshot and its isolated query profile.
// The active agy token files are never touched.
func (s *Store) RemoveAccount(query string) (StoredAccount, error) {
	var removed StoredAccount
	err := s.WithLock(func() error {
		meta, err := s.loadMeta()
		if err != nil {
			return err
		}
		am, ok, err := s.findByNameLocked(meta, query)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("%s", i18n.T("agy.error.account_not_found", query))
		}
		raw, doc, _ := ReadAuthFile(s.AccountPath(am.ID))
		if doc == nil {
			doc = &AuthDoc{}
		}
		if raw == nil {
			raw = []byte{}
		}
		removed = StoredAccount{ID: am.ID, Name: am.Name, Path: s.AccountPath(am.ID), Raw: raw, Doc: doc, UpdatedAt: am.UpdatedAt}
		delete(meta.Accounts, am.ID)
		if err := s.saveMeta(meta); err != nil {
			return err
		}
		if err := os.Remove(s.AccountPath(am.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
			meta.Accounts[am.ID] = am
			if rollbackErr := s.saveMeta(meta); rollbackErr != nil {
				return fmt.Errorf("%s", i18n.T("error.rollback_failed", err, rollbackErr))
			}
			return err
		}
		if err := os.RemoveAll(s.ProfileHome(am.ID)); err != nil {
			return err
		}
		return nil
	})
	return removed, err
}
