package codex

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/fsutil"
	"github.com/emmmdty/token-usage/internal/i18n"
)

const (
	sessionBackupSchemaVersion = 2

	phasePrepared      = "prepared"
	phaseFilesWriting  = "files_writing"
	phaseSQLitePending = "sqlite_pending"
	phaseCommitted     = "committed"
	phaseRollingBack   = "rolling_back"
	phaseRolledBack    = "rolled_back"
	phaseRecoveryError = "recovery_failed"
)

var pendingBackupPhases = map[string]bool{
	phasePrepared:      true,
	phaseFilesWriting:  true,
	phaseSQLitePending: true,
	phaseRollingBack:   true,
}

// SessionBackupEntry captures everything needed to restore one thread's
// first line and (optionally) its state_5.sqlite creator columns.
type SessionBackupEntry struct {
	ThreadID          string         `json:"thread_id"`
	RolloutID         string         `json:"rollout_id,omitempty"`
	SessionID         string         `json:"session_id,omitempty"`
	Path              string         `json:"path"`
	OriginalFirstLine string         `json:"original_first_line_base64"`
	OriginalLength    int            `json:"original_length"`
	OriginalSHA256    string         `json:"original_sha256"`
	ModifiedLength    int            `json:"modified_length"`
	ModifiedSHA256    string         `json:"modified_sha256"`
	FileChanged       bool           `json:"file_changed"`
	Legacy            bool           `json:"legacy,omitempty"`
	OriginalMode      uint32         `json:"original_mode,omitempty"`
	OriginalFileSize  int64          `json:"original_file_size"`
	OriginalModTimeNS int64          `json:"original_mod_time_ns"`
	SQLiteOld         *CreatorRecord `json:"sqlite_old,omitempty"`
	SQLiteCleared     bool           `json:"sqlite_cleared,omitempty"`
	RestoredAt        *time.Time     `json:"restored_at,omitempty"`
}

// SessionBackupManifest is a versioned, integrity-checked backup transaction.
type SessionBackupManifest struct {
	SchemaVersion int                  `json:"schema_version"`
	BackupID      string               `json:"backup_id"`
	CreatedAt     time.Time            `json:"created_at"`
	UpdatedAt     time.Time            `json:"updated_at"`
	ToolVersion   string               `json:"tool_version"`
	Command       string               `json:"command"`
	Phase         string               `json:"phase"`
	Entries       []SessionBackupEntry `json:"entries"`
	Integrity     string               `json:"integrity_sha256"`
}

// SessionJournalEntry is an append-only JSONL transaction journal record.
type SessionJournalEntry struct {
	SchemaVersion  int       `json:"schema_version"`
	Event          string    `json:"event"`
	BackupID       string    `json:"backup_id"`
	ThreadID       string    `json:"thread_id,omitempty"`
	RolloutID      string    `json:"rollout_id,omitempty"`
	Path           string    `json:"path,omitempty"`
	Phase          string    `json:"phase"`
	Timestamp      time.Time `json:"timestamp"`
	ToolVersion    string    `json:"tool_version,omitempty"`
	OriginalLength int       `json:"original_length,omitempty"`
	OriginalSHA256 string    `json:"original_sha256,omitempty"`
	ModifiedLength int       `json:"modified_length,omitempty"`
	ModifiedSHA256 string    `json:"modified_sha256,omitempty"`
}

// SessionBackupSummary is a read-only backup overview for status output.
type SessionBackupSummary struct {
	Root           string     `json:"root"`
	Total          int        `json:"total"`
	Committed      int        `json:"committed"`
	Pending        int        `json:"pending"`
	Corrupt        int        `json:"corrupt"`
	LatestBackupID string     `json:"latest_backup_id,omitempty"`
	LatestCreated  *time.Time `json:"latest_created_at,omitempty"`
	ModifiedFiles  int        `json:"modified_files"`
}

type sessionBackupStore struct {
	root string
}

func newSessionBackupStore(s *Store) *sessionBackupStore {
	if s == nil {
		return nil
	}
	return &sessionBackupStore{root: filepath.Join(s.Root, "session-backups")}
}

func (s *sessionBackupStore) manifestsDir() string {
	return filepath.Join(s.root, "manifests")
}

func (s *sessionBackupStore) journalPath() string {
	return filepath.Join(s.root, "journal.jsonl")
}

func (s *sessionBackupStore) ensure() error {
	if s == nil {
		return errors.New(i18n.T("codex.error.store_unavailable"))
	}
	if err := os.MkdirAll(s.manifestsDir(), 0700); err != nil {
		return err
	}
	_ = os.Chmod(s.root, 0700)
	_ = os.Chmod(s.manifestsDir(), 0700)
	return nil
}

func validBackupID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return !strings.Contains(id, "..")
}

func newBackupID(now time.Time) (string, error) {
	var rnd [4]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return "", err
	}
	return now.UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(rnd[:]), nil
}

func (m *SessionBackupManifest) computeIntegrity() (string, error) {
	cp := *m
	cp.Integrity = ""
	data, err := json.Marshal(cp)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func validateBackupManifest(man *SessionBackupManifest) error {
	if man.SchemaVersion != sessionBackupSchemaVersion {
		return fmt.Errorf("unsupported backup schema version %d", man.SchemaVersion)
	}
	if !validBackupID(man.BackupID) {
		return errors.New("invalid backup id")
	}
	want, err := man.computeIntegrity()
	if err != nil {
		return err
	}
	if man.Integrity == "" || man.Integrity != want {
		return errors.New("backup integrity checksum mismatch")
	}
	return validateBackupEntries(man.Entries)
}

func validateBackupEntries(entries []SessionBackupEntry) error {
	if len(entries) == 0 {
		return errors.New("backup has no entries")
	}
	for idx := range entries {
		e := &entries[idx]
		if e.ThreadID == "" || e.Path == "" {
			return errors.New("backup entry missing thread or path")
		}
		if !threadIDPattern.MatchString(e.ThreadID) {
			return errors.New("backup entry has an invalid thread id")
		}
		if e.RolloutID != "" && !threadIDPattern.MatchString(e.RolloutID) {
			return errors.New("backup entry has an invalid rollout id")
		}
		if !filepath.IsAbs(e.Path) || strings.ContainsRune(e.Path, 0) {
			return errors.New("backup entry has an invalid path")
		}
		orig, err := base64.StdEncoding.DecodeString(e.OriginalFirstLine)
		if err != nil {
			return errors.New("backup original first line is not valid base64")
		}
		if len(orig) != e.OriginalLength || firstLineHash(orig) != e.OriginalSHA256 {
			return errors.New("backup original first line checksum mismatch")
		}
		if e.OriginalLength <= 0 || e.OriginalLength != e.ModifiedLength {
			return errors.New("backup first line length invariant violated")
		}
		if e.FileChanged {
			if e.ModifiedSHA256 == "" || len(e.ModifiedSHA256) != 64 {
				return errors.New("backup modified checksum missing")
			}
		} else if e.ModifiedSHA256 != e.OriginalSHA256 {
			return errors.New("unchanged backup entry has different modified checksum")
		}
		if e.SQLiteOld != nil {
			if e.SQLiteOld.ThreadID != e.ThreadID || !threadIDPattern.MatchString(e.SQLiteOld.ThreadID) {
				return errors.New("backup sqlite creator record does not match thread id")
			}
			if !e.SQLiteOld.hasValue() {
				return errors.New("backup sqlite creator record has no values")
			}
		}
	}
	return nil
}

func (s *sessionBackupStore) writeManifest(man *SessionBackupManifest) error {
	if err := s.ensure(); err != nil {
		return err
	}
	man.SchemaVersion = sessionBackupSchemaVersion
	integrity, err := man.computeIntegrity()
	if err != nil {
		return err
	}
	man.Integrity = integrity
	if err := validateBackupManifest(man); err != nil {
		return fmt.Errorf("invalid backup manifest: %w", err)
	}
	data, err := json.MarshalIndent(man, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	path := filepath.Join(s.manifestsDir(), man.BackupID+".json")
	if err := fsutil.WriteFileAtomic(path, data, 0600); err != nil {
		return err
	}
	_ = os.Chmod(path, 0600)
	return nil
}

// legacy* structs mirror schema version 1 manifests, whose sqlite_old
// creator values were stored as plaintext before migration to base64 encoding.
type legacyCreatorRecord struct {
	ThreadID    string  `json:"thread_id"`
	CreatorUser *string `json:"creator_user_id"`
	CreatorAcct *string `json:"creator_account_id"`
}

type legacySessionBackupEntry struct {
	ThreadID          string               `json:"thread_id"`
	RolloutID         string               `json:"rollout_id,omitempty"`
	SessionID         string               `json:"session_id,omitempty"`
	Path              string               `json:"path"`
	OriginalFirstLine string               `json:"original_first_line_base64"`
	OriginalLength    int                  `json:"original_length"`
	OriginalSHA256    string               `json:"original_sha256"`
	ModifiedLength    int                  `json:"modified_length"`
	ModifiedSHA256    string               `json:"modified_sha256"`
	FileChanged       bool                 `json:"file_changed"`
	Legacy            bool                 `json:"legacy,omitempty"`
	OriginalMode      uint32               `json:"original_mode,omitempty"`
	OriginalFileSize  int64                `json:"original_file_size"`
	OriginalModTimeNS int64                `json:"original_mod_time_ns"`
	SQLiteOld         *legacyCreatorRecord `json:"sqlite_old,omitempty"`
	SQLiteCleared     bool                 `json:"sqlite_cleared,omitempty"`
	RestoredAt        *time.Time           `json:"restored_at,omitempty"`
}

type legacySessionBackupManifest struct {
	SchemaVersion int                        `json:"schema_version"`
	BackupID      string                     `json:"backup_id"`
	CreatedAt     time.Time                  `json:"created_at"`
	UpdatedAt     time.Time                  `json:"updated_at"`
	ToolVersion   string                     `json:"tool_version"`
	Command       string                     `json:"command"`
	Phase         string                     `json:"phase"`
	Entries       []legacySessionBackupEntry `json:"entries"`
	Integrity     string                     `json:"integrity_sha256"`
}

func (m *legacySessionBackupManifest) computeLegacyIntegrity() (string, error) {
	cp := *m
	cp.Integrity = ""
	data, err := json.Marshal(cp)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func (m *legacySessionBackupManifest) toCurrent() SessionBackupManifest {
	out := SessionBackupManifest{
		SchemaVersion: sessionBackupSchemaVersion,
		BackupID:      m.BackupID,
		CreatedAt:     m.CreatedAt,
		UpdatedAt:     m.UpdatedAt,
		ToolVersion:   m.ToolVersion,
		Command:       m.Command,
		Phase:         m.Phase,
	}
	for _, e := range m.Entries {
		rolloutID := e.RolloutID
		if rolloutID != "" && !threadIDPattern.MatchString(rolloutID) {
			rolloutID = e.ThreadID
		}
		path := e.Path
		if !filepath.IsAbs(path) {
			if abs, err := filepath.Abs(path); err == nil {
				path = filepath.Clean(abs)
			}
		}
		entry := SessionBackupEntry{
			ThreadID:          e.ThreadID,
			RolloutID:         rolloutID,
			SessionID:         e.SessionID,
			Path:              path,
			OriginalFirstLine: e.OriginalFirstLine,
			OriginalLength:    e.OriginalLength,
			OriginalSHA256:    e.OriginalSHA256,
			ModifiedLength:    e.ModifiedLength,
			ModifiedSHA256:    e.ModifiedSHA256,
			FileChanged:       e.FileChanged,
			Legacy:            e.Legacy,
			OriginalMode:      e.OriginalMode,
			OriginalFileSize:  e.OriginalFileSize,
			OriginalModTimeNS: e.OriginalModTimeNS,
			SQLiteCleared:     e.SQLiteCleared,
			RestoredAt:        e.RestoredAt,
		}
		if e.SQLiteOld != nil {
			rec := CreatorRecord{ThreadID: e.SQLiteOld.ThreadID}
			if e.SQLiteOld.CreatorUser != nil {
				v := *e.SQLiteOld.CreatorUser
				rec.CreatorUser = &v
			}
			if e.SQLiteOld.CreatorAcct != nil {
				v := *e.SQLiteOld.CreatorAcct
				rec.CreatorAcct = &v
			}
			entry.SQLiteOld = &rec
		}
		out.Entries = append(out.Entries, entry)
	}
	return out
}

func (s *sessionBackupStore) readManifest(id string) (*SessionBackupManifest, error) {
	if !validBackupID(id) {
		return nil, errors.New("invalid backup id")
	}
	path := filepath.Join(s.manifestsDir(), id+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var probe struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("backup manifest corrupt: %w", err)
	}
	switch probe.SchemaVersion {
	case 1:
		var legacy legacySessionBackupManifest
		if err := json.Unmarshal(data, &legacy); err != nil {
			return nil, fmt.Errorf("backup manifest corrupt: %w", err)
		}
		if legacy.BackupID != id {
			return nil, errors.New("backup id does not match manifest filename")
		}
		want, err := legacy.computeLegacyIntegrity()
		if err != nil {
			return nil, err
		}
		if legacy.Integrity == "" || legacy.Integrity != want {
			return nil, errors.New("backup integrity checksum mismatch")
		}
		man := legacy.toCurrent()
		if err := validateBackupEntries(man.Entries); err != nil {
			return nil, err
		}
		return &man, nil
	case sessionBackupSchemaVersion:
		var man SessionBackupManifest
		if err := json.Unmarshal(data, &man); err != nil {
			return nil, fmt.Errorf("backup manifest corrupt: %w", err)
		}
		if man.BackupID != id {
			return nil, errors.New("backup id does not match manifest filename")
		}
		if err := validateBackupManifest(&man); err != nil {
			return nil, err
		}
		return &man, nil
	default:
		return nil, fmt.Errorf("unsupported backup schema version %d", probe.SchemaVersion)
	}
}

func (s *sessionBackupStore) loadManifests() ([]SessionBackupManifest, []string, int, error) {
	if s == nil {
		return nil, nil, 0, nil
	}
	entries, err := os.ReadDir(s.manifestsDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, 0, nil
		}
		return nil, nil, 0, err
	}
	var out []SessionBackupManifest
	var notes []string
	corrupt := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		man, err := s.readManifest(id)
		if err != nil {
			corrupt++
			notes = append(notes, fmt.Sprintf("session backup %s: %v", id, err))
			continue
		}
		out = append(out, *man)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].BackupID > out[j].BackupID
	})
	return out, notes, corrupt, nil
}

func (s *sessionBackupStore) summary() (SessionBackupSummary, []string) {
	sum := SessionBackupSummary{Root: ""}
	if s == nil {
		return sum, nil
	}
	sum.Root = s.root
	mans, notes, corrupt, err := s.loadManifests()
	if err != nil {
		notes = append(notes, err.Error())
	}
	sum.Corrupt = corrupt
	for idx := range mans {
		m := &mans[idx]
		sum.Total++
		if m.Phase == phaseCommitted {
			sum.Committed++
			for _, e := range m.Entries {
				if e.FileChanged && e.RestoredAt == nil {
					sum.ModifiedFiles++
				}
			}
		} else if pendingBackupPhases[m.Phase] || m.Phase == phaseRecoveryError {
			sum.Pending++
		}
	}
	if len(mans) > 0 {
		sum.LatestBackupID = mans[0].BackupID
		t := mans[0].CreatedAt
		sum.LatestCreated = &t
	}
	return sum, notes
}

func legacyUnscopeBackupInfo(codexHome string) (bool, int) {
	path := filepath.Join(codexHome, "accounts", "unscope-backup.jsonl")
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return false, 0
	}
	f, err := os.Open(path)
	if err != nil {
		return true, 0
	}
	defer func() { _ = f.Close() }()
	count := 0
	buf := make([]byte, 32*1024)
	var line []byte
	for {
		n, rerr := f.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			for len(chunk) > 0 {
				idx := bytes.IndexByte(chunk, '\n')
				if idx < 0 {
					line = append(line, chunk...)
					if len(line) > 1<<20 {
						line = line[:0]
					}
					break
				}
				line = append(line, chunk[:idx]...)
				if json.Valid(line) {
					count++
				}
				line = line[:0]
				chunk = chunk[idx+1:]
			}
		}
		if rerr != nil {
			if len(line) > 0 && json.Valid(line) {
				count++
			}
			break
		}
	}
	return true, count
}
