package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/lockfile"
	"github.com/emmmdty/token-usage/internal/version"
)

// SessionOptions controls unscope, restore and legacy repair operations.
type SessionOptions struct {
	DryRun   bool
	Yes      bool
	All      bool
	Sessions []string
	BackupID string
}

// SessionFileOutcome is one per-session action result.
type SessionFileOutcome struct {
	ThreadID  string `json:"thread_id,omitempty"`
	RolloutID string `json:"rollout_id,omitempty"`
	Path      string `json:"path,omitempty"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
}

// SessionOperationResult is returned by unscope, restore and legacy repair.
type SessionOperationResult struct {
	Command         string               `json:"command"`
	DryRun          bool                 `json:"dry_run"`
	BackupID        string               `json:"backup_id,omitempty"`
	BackupIDs       []string             `json:"backup_ids,omitempty"`
	Changed         int                  `json:"changed"`
	WouldChange     int                  `json:"would_change"`
	Skipped         int                  `json:"skipped"`
	Failed          int                  `json:"failed"`
	Unsupported     int                  `json:"unsupported,omitempty"`
	SQLiteCleared   int                  `json:"sqlite_cleared,omitempty"`
	SQLiteRestored  int                  `json:"sqlite_restored,omitempty"`
	PendingRecovery int                  `json:"pending_recovery,omitempty"`
	LegacyBackup    bool                 `json:"legacy_backup_detected,omitempty"`
	Canceled        bool                 `json:"canceled,omitempty"`
	Blocked         bool                 `json:"blocked,omitempty"`
	BlockReason     string               `json:"block_reason,omitempty"`
	Notes           []string             `json:"notes,omitempty"`
	Warnings        []string             `json:"warnings,omitempty"`
	Files           []SessionFileOutcome `json:"files,omitempty"`
}

// SessionsStatus is the read-only status of local Codex rollout metadata.
type SessionsStatus struct {
	CodexHome            string               `json:"codex_home"`
	Total                int                  `json:"total_sessions"`
	Scoped               int                  `json:"scoped"`
	Unscoped             int                  `json:"unscoped"`
	CreatorFields        int                  `json:"creator_fields"`
	LegacyModified       int                  `json:"legacy_modified"`
	ProjectionRisk       int                  `json:"projection_risk"`
	Invalid              int                  `json:"invalid"`
	SkippedSymlinks      int                  `json:"skipped_symlinks"`
	UnsupportedZstd      int                  `json:"unsupported_zstd"`
	UnsupportedArchived  int                  `json:"unsupported_archived"`
	Daemon               DaemonState          `json:"daemon"`
	Processes            []RunningProcess     `json:"processes"`
	ResumeAccountCheck   bool                 `json:"cli_resume_account_check"`
	SQLiteAvailable      bool                 `json:"sqlite_available"`
	SQLiteCreatorRows    int                  `json:"sqlite_creator_rows"`
	ThreadHistoryPresent bool                 `json:"thread_history_present"`
	Backups              SessionBackupSummary `json:"backups"`
	LegacyBackupPresent  bool                 `json:"legacy_backup_present"`
	LegacyBackupEntries  int                  `json:"legacy_backup_entries"`
	PendingRecovery      int                  `json:"pending_recovery"`
	Warnings             []string             `json:"warnings,omitempty"`
}

type sessionPlanEntry struct {
	file         SessionFile
	originalLine []byte
	newLine      []byte
	originalHash string
	newHash      string
	fileChanged  bool
	legacy       bool
	sqliteOld    *CreatorRecord
}

type sessionPlan struct {
	entries     []*sessionPlanEntry
	result      SessionOperationResult
	blocker     string
	stateDBPath string
}

func (m *Manager) sqliteRunner() SQLiteRunner {
	m.ensureDefaults()
	if m.SQLite == nil {
		m.SQLite = NewSQLiteCLI()
	}
	return m.SQLite
}

func fileExistsRegular(path string) (os.FileInfo, bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, false, ErrSymlink
	}
	if !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("not a regular file: %s", path)
	}
	return info, true, nil
}

func inspectSessionFirstLine(path string) (os.FileInfo, []byte, string, error) {
	f, info, err := openVerifiedRegular(path)
	if err != nil {
		return nil, nil, "", err
	}
	line, readErr := readFirstLine(bufio.NewReaderSize(f, 64*1024), maxSessionFirstLine)
	closeErr := f.Close()
	if readErr != nil {
		return nil, nil, "", readErr
	}
	if closeErr != nil {
		return nil, nil, "", closeErr
	}
	return info, line, firstLineHash(line), nil
}

func verifyPlanFileUnchanged(e *sessionPlanEntry) error {
	info, line, hash, err := inspectSessionFirstLine(e.file.Path)
	if err != nil {
		return fmt.Errorf("%s", i18n.T("codex.error.session_file_changed", e.file.Path, err))
	}
	if info.Size() != e.file.Size || !info.ModTime().Equal(e.file.ModTime) || info.Mode().Perm() != e.file.Mode.Perm() {
		return fmt.Errorf("%s", i18n.T("codex.error.session_file_changed", e.file.Path, "file metadata changed"))
	}
	if e.file.Info != nil && !os.SameFile(e.file.Info, info) {
		return fmt.Errorf("%s", i18n.T("codex.error.session_file_changed", e.file.Path, "file identity changed"))
	}
	if len(line) != len(e.originalLine) || hash != e.originalHash {
		return fmt.Errorf("%s", i18n.T("codex.error.session_file_changed", e.file.Path, "first line changed"))
	}
	return nil
}

func resumeAccountCheckEnabled(codexHome string) (bool, error) {
	path := filepath.Join(codexHome, "config.toml")
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, ErrSymlink
	}
	if !info.Mode().IsRegular() || info.Size() > 4<<20 {
		return false, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	section := ""
	enabled := false
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := stripTOMLComment(rawLine)
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(strings.Trim(line, "[]"))
			section = strings.Trim(section, `"'`)
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq < 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.ToLower(strings.TrimSpace(stripTOMLComment(line[eq+1:])))
		val = strings.Trim(val, `"'`)
		isFeatureKey := false
		switch {
		case section == "features":
			isFeatureKey = key == "cli_resume_account_check"
		case strings.HasSuffix(section, ".features"):
			isFeatureKey = key == "cli_resume_account_check"
		case section == "":
			isFeatureKey = key == "cli_resume_account_check" || key == "features.cli_resume_account_check"
		}
		if section == "" && key == "features" && strings.Contains(val, "cli_resume_account_check") && strings.Contains(val, "true") {
			enabled = true
		}
		if isFeatureKey && (val == "true" || val == "1") {
			enabled = true
		}
	}
	return enabled, nil
}

func stripTOMLComment(line string) string {
	inQuote := byte(0)
	escaped := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		if inQuote != 0 {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' && inQuote == '"' {
				escaped = true
				continue
			}
			if c == inQuote {
				inQuote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			inQuote = c
		case '#':
			return line[:i]
		}
	}
	return line
}

func entryOutcome(e *sessionPlanEntry, status, reason string) SessionFileOutcome {
	return SessionFileOutcome{
		ThreadID:  e.file.Meta.ThreadID,
		RolloutID: e.file.Meta.RolloutID,
		Path:      e.file.Path,
		Status:    status,
		Reason:    reason,
	}
}

func addOutcome(result *SessionOperationResult, out SessionFileOutcome, skipped, failed int) {
	result.Files = append(result.Files, out)
	result.Skipped += skipped
	result.Failed += failed
}

func optionalStringEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func pathWithinDir(path, dir string) bool {
	cleanPath := filepath.Clean(path)
	cleanDir := filepath.Clean(dir)
	rel, err := filepath.Rel(cleanDir, cleanPath)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

func removeSkippedOutcome(result *SessionOperationResult, path, reason string) {
	for i, out := range result.Files {
		if out.Path == path && out.Status == "skipped" && out.Reason == reason {
			result.Files = append(result.Files[:i], result.Files[i+1:]...)
			if result.Skipped > 0 {
				result.Skipped--
			}
			return
		}
	}
}

func resolveRewriteSelection(scan SessionScan, selectors []string) (map[string]bool, map[string]bool, error) {
	selectedSessions := map[string]bool{}
	selectedUnsupported := map[string]bool{}
	for _, sel := range selectors {
		bestScore := 0
		var sessionMatches []SessionFile
		var unsupportedMatches []UnsupportedSession
		for _, sf := range scan.Sessions {
			score := MatchSessionScore(sf, sel)
			if score > bestScore {
				bestScore = score
				sessionMatches = []SessionFile{sf}
				unsupportedMatches = nil
			} else if score > 0 && score == bestScore {
				sessionMatches = append(sessionMatches, sf)
			}
		}
		for _, u := range scan.Unsupported {
			score := MatchUnsupportedScore(u, sel)
			if score > bestScore {
				bestScore = score
				unsupportedMatches = []UnsupportedSession{u}
				sessionMatches = nil
			} else if score > 0 && score == bestScore {
				unsupportedMatches = append(unsupportedMatches, u)
			}
		}
		if bestScore == 0 {
			return nil, nil, fmt.Errorf("%s", i18n.T("codex.error.session_not_found", sel))
		}
		distinct := map[string]bool{}
		for _, sf := range sessionMatches {
			id := sf.Meta.ThreadID
			if id == "" {
				id = "path:" + filepath.Base(sf.Path)
			}
			distinct[strings.ToLower(id)] = true
		}
		for _, u := range unsupportedMatches {
			id := u.ThreadID
			if id == "" {
				id = "path:" + filepath.Base(u.Path)
			}
			distinct[strings.ToLower(id)] = true
		}
		if len(distinct) > 1 {
			return nil, nil, fmt.Errorf("%s", i18n.T("codex.error.session_ambiguous", sel))
		}
		for _, sf := range sessionMatches {
			selectedSessions[sf.Path] = true
		}
		for _, u := range unsupportedMatches {
			selectedUnsupported[u.Path] = true
		}
	}
	return selectedSessions, selectedUnsupported, nil
}

func (m *Manager) planRewrite(mode string, opts SessionOptions) (*sessionPlan, error) {
	plan := &sessionPlan{result: SessionOperationResult{Command: mode}}
	result := &plan.result
	selectors := make([]string, 0, len(opts.Sessions))
	for _, s := range opts.Sessions {
		s = strings.TrimSpace(s)
		if s == "" {
			return plan, errors.New(i18n.T("codex.error.session_id_empty"))
		}
		selectors = append(selectors, s)
	}
	scan := ScanSessions(m.CodexHome)
	result.Warnings = append(result.Warnings, scan.Warnings...)
	all := opts.All || len(selectors) == 0
	selectedSessions := map[string]bool{}
	selectedUnsupported := map[string]bool{}
	if all {
		for _, sf := range scan.Sessions {
			selectedSessions[sf.Path] = true
		}
		for _, u := range scan.Unsupported {
			selectedUnsupported[u.Path] = true
		}
	} else {
		var err error
		selectedSessions, selectedUnsupported, err = resolveRewriteSelection(scan, selectors)
		if err != nil {
			return plan, err
		}
	}

	selectedIDs := map[string]SessionFile{}
	selectedEntries := map[string][]*sessionPlanEntry{}
	for _, sf := range scan.Sessions {
		if !selectedSessions[sf.Path] {
			continue
		}
		if sf.Err != "" {
			addOutcome(result, SessionFileOutcome{
				ThreadID: sf.Meta.ThreadID, RolloutID: sf.Meta.RolloutID, Path: sf.Path,
				Status: "skipped", Reason: sf.Err,
			}, 1, 0)
			continue
		}
		if !threadIDPattern.MatchString(sf.Meta.ThreadID) {
			addOutcome(result, SessionFileOutcome{
				ThreadID: sf.Meta.ThreadID, RolloutID: sf.Meta.RolloutID, Path: sf.Path,
				Status: "skipped", Reason: "invalid_thread_id",
			}, 1, 0)
			continue
		}
		if _, exists := selectedIDs[sf.Meta.ThreadID]; !exists {
			selectedIDs[sf.Meta.ThreadID] = sf
		}
		needs := false
		if mode == "repair" {
			// Repair is strictly limited to files carrying the old helper's
			// explicit account_scoped=false marker; normal Codex 0.177.4
			// scoped sessions must not be touched by repair.
			needs = sf.Legacy
		} else {
			needs = sf.Meta.NeedsUnscope()
		}
		if !needs {
			addOutcome(result, SessionFileOutcome{
				ThreadID: sf.Meta.ThreadID, RolloutID: sf.Meta.RolloutID, Path: sf.Path,
				Status: "skipped", Reason: "already_unscoped",
			}, 1, 0)
			continue
		}
		newLine, changed, err := buildCleanedFirstLine(sf.FirstLine, sf.Meta)
		if err != nil {
			addOutcome(result, SessionFileOutcome{
				ThreadID: sf.Meta.ThreadID, RolloutID: sf.Meta.RolloutID, Path: sf.Path,
				Status: "failed", Reason: "rewrite_failed",
			}, 0, 1)
			result.Warnings = append(result.Warnings, i18n.T("codex.warning.session_rewrite_failed", sf.Path, err))
			continue
		}
		if !changed {
			addOutcome(result, SessionFileOutcome{
				ThreadID: sf.Meta.ThreadID, RolloutID: sf.Meta.RolloutID, Path: sf.Path,
				Status: "skipped", Reason: "already_unscoped",
			}, 1, 0)
			continue
		}
		entry := &sessionPlanEntry{
			file:         sf,
			originalLine: append([]byte(nil), sf.FirstLine...),
			newLine:      newLine,
			originalHash: firstLineHash(sf.FirstLine),
			newHash:      firstLineHash(newLine),
			fileChanged:  true,
			legacy:       sf.Legacy,
		}
		plan.entries = append(plan.entries, entry)
		selectedEntries[sf.Meta.ThreadID] = append(selectedEntries[sf.Meta.ThreadID], entry)
	}

	for _, u := range scan.Unsupported {
		if !selectedUnsupported[u.Path] {
			continue
		}
		result.Unsupported++
		addOutcome(result, SessionFileOutcome{
			ThreadID: u.ThreadID, RolloutID: u.RolloutID, Path: u.Path,
			Status: "skipped", Reason: "unsupported_" + u.Kind,
		}, 1, 0)
	}
	if scan.SkippedSymlinks > 0 {
		result.Skipped += scan.SkippedSymlinks
		result.Notes = append(result.Notes, i18n.T("codex.note.symlinks_skipped", scan.SkippedSymlinks))
	}

	legacyPresent, legacyCount := legacyUnscopeBackupInfo(m.CodexHome)
	result.LegacyBackup = legacyPresent
	if legacyPresent {
		result.Notes = append(result.Notes, i18n.T("codex.note.legacy_backup_detected", legacyCount))
	}

	statePath := m.stateDBPath()
	plan.stateDBPath = statePath
	_, stateExists, stateErr := fileExistsRegular(statePath)
	if stateErr != nil {
		result.Warnings = append(result.Warnings, i18n.T("codex.warning.sqlite_unreadable", stateErr))
		plan.blocker = i18n.T("codex.error.sqlite_read_failed", stateErr)
	} else if stateExists {
		runner := m.sqliteRunner()
		if runner == nil || !runner.Available() {
			result.Warnings = append(result.Warnings, i18n.T("codex.warning.sqlite_unavailable"))
			if len(plan.entries) > 0 {
				plan.blocker = i18n.T("codex.error.sqlite_unavailable")
			}
		} else {
			schema, err := readThreadsSchema(runner, statePath)
			switch {
			case err != nil:
				result.Warnings = append(result.Warnings, i18n.T("codex.warning.sqlite_read_failed", err))
				plan.blocker = i18n.T("codex.error.sqlite_read_failed", err)
			case !schema.hasTable || !schema.hasID:
				result.Warnings = append(result.Warnings, i18n.T("codex.warning.sqlite_schema_unsupported"))
				if len(plan.entries) > 0 || len(selectedIDs) > 0 {
					plan.blocker = i18n.T("codex.error.sqlite_schema_unsupported")
				}
			case schema.hasPartialCreator:
				result.Warnings = append(result.Warnings, i18n.T("codex.warning.sqlite_schema_unsupported"))
				if len(plan.entries) > 0 || len(selectedIDs) > 0 {
					plan.blocker = i18n.T("codex.error.sqlite_schema_unsupported")
				}
			case !schema.hasCreatorCol:
				result.Warnings = append(result.Warnings, i18n.T("codex.warning.sqlite_legacy_schema"))
			default:
				ids := make([]string, 0, len(selectedIDs))
				for id := range selectedIDs {
					ids = append(ids, id)
				}
				sort.Strings(ids)
				records, err := readCreatorRecords(runner, statePath, ids)
				if err != nil {
					result.Warnings = append(result.Warnings, i18n.T("codex.warning.sqlite_read_failed", err))
					plan.blocker = i18n.T("codex.error.sqlite_read_failed", err)
				} else {
					for _, id := range ids {
						rec, ok := records[id]
						if !ok || !rec.hasValue() {
							continue
						}
						recCopy := rec
						if entries := selectedEntries[id]; len(entries) > 0 {
							for _, entry := range entries {
								entry.sqliteOld = &recCopy
							}
							continue
						}
						if mode == "repair" {
							// Repair must never touch normal scoped sessions via the
							// SQLite-only path.
							continue
						}
						sf := selectedIDs[id]
						removeSkippedOutcome(result, sf.Path, "already_unscoped")
						plan.entries = append(plan.entries, &sessionPlanEntry{
							file:         sf,
							originalLine: append([]byte(nil), sf.FirstLine...),
							newLine:      append([]byte(nil), sf.FirstLine...),
							originalHash: firstLineHash(sf.FirstLine),
							newHash:      firstLineHash(sf.FirstLine),
							fileChanged:  false,
							legacy:       sf.Legacy,
							sqliteOld:    &recCopy,
						})
					}
				}
			}
		}
	}

	sort.SliceStable(plan.entries, func(i, j int) bool {
		return plan.entries[i].file.Path < plan.entries[j].file.Path
	})
	return plan, nil
}

func (m *Manager) confirmSessionAction(action string, plan *sessionPlan, pending int) (bool, error) {
	m.ensureDefaults()
	if m.Stderr != nil {
		actionKey := action
		if action == "repair" {
			actionKey = "sessions.repair"
		}
		if len(plan.entries) > 0 {
			fmt.Fprintf(m.Stderr, "%s\n", i18n.T("codex.confirm.sessions.summary", i18n.T("cmd.codex."+actionKey+".short"), len(plan.entries)))
		} else if pending > 0 {
			fmt.Fprintf(m.Stderr, "%s\n", i18n.T("codex.confirm.sessions.recovery_summary", pending))
		}
		if action == "restore" {
			fmt.Fprintf(m.Stderr, "%s\n", i18n.T("codex.warning.restore_scope"))
		} else {
			fmt.Fprintf(m.Stderr, "%s\n", i18n.T("codex.warning.cross_account_api"))
		}
		fmt.Fprint(m.Stderr, i18n.T("codex.confirm.sessions.prompt"))
	}
	reader := bufio.NewReader(m.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return false, nil
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	return ans == "y" || ans == "yes" || ans == "是", nil
}

func (m *Manager) finalizeDryRunRewrite(plan *sessionPlan, result *SessionOperationResult) {
	result.DryRun = true
	result.WouldChange = len(plan.entries)
	result.Changed = 0
	for _, e := range plan.entries {
		reason := "unscoped"
		if !e.fileChanged {
			reason = "sqlite_creator_clear"
		} else if e.legacy {
			reason = "legacy_repair"
		} else if e.sqliteOld != nil {
			reason = "unscope_and_creator_clear"
		}
		result.Files = append(result.Files, entryOutcome(e, "would_change", reason))
	}
	if plan.blocker != "" {
		result.Blocked = true
		result.BlockReason = plan.blocker
		result.Warnings = append(result.Warnings, plan.blocker)
	}
	bs := newSessionBackupStore(m.Store)
	if bs != nil {
		sum, _ := bs.summary()
		result.PendingRecovery = sum.Pending
		if sum.Pending > 0 {
			result.Notes = append(result.Notes, i18n.T("codex.note.pending_recovery", sum.Pending))
		}
		if sum.Corrupt > 0 {
			reason := i18n.T("codex.error.backup_manifest_failed", sum.Corrupt)
			result.Blocked = true
			if result.BlockReason == "" {
				result.BlockReason = reason
			}
			result.Warnings = append(result.Warnings, reason)
		}
	}
}

// UnscopeSessions clears account scoping and creator fields from rollout
// metadata while preserving first-line byte length and state_5 creator rows
// in a transactional, backed-up operation.
func (m *Manager) UnscopeSessions(ctx context.Context, opts SessionOptions) (SessionOperationResult, error) {
	return m.runSessionRewrite(ctx, "unscope", opts)
}

// RepairLegacySessions audits and safely repairs files touched by the old
// codex-account helper without shortening their first lines.
func (m *Manager) RepairLegacySessions(ctx context.Context, opts SessionOptions) (SessionOperationResult, error) {
	return m.runSessionRewrite(ctx, "repair", opts)
}

func (m *Manager) runSessionRewrite(ctx context.Context, mode string, opts SessionOptions) (SessionOperationResult, error) {
	m.ensureDefaults()
	if ctx == nil {
		ctx = context.Background()
	}
	if m.Store == nil {
		return SessionOperationResult{Command: mode}, errors.New(i18n.T("codex.error.store_unavailable"))
	}
	for _, sel := range opts.Sessions {
		if strings.TrimSpace(sel) == "" {
			return SessionOperationResult{Command: mode}, errors.New(i18n.T("codex.error.session_id_empty"))
		}
	}
	if opts.All && len(opts.Sessions) > 0 {
		return SessionOperationResult{Command: mode}, errors.New(i18n.T("codex.error.session_selector_conflict"))
	}
	plan, err := m.planRewrite(mode, opts)
	result := plan.result
	if err != nil {
		return result, err
	}
	if opts.DryRun {
		m.finalizeDryRunRewrite(plan, &result)
		return result, nil
	}
	if plan.blocker != "" {
		return result, fmt.Errorf("%s", plan.blocker)
	}
	pendingCount := 0
	corruptCount := 0
	if bstore := newSessionBackupStore(m.Store); bstore != nil {
		sum, _ := bstore.summary()
		pendingCount = sum.Pending
		corruptCount = sum.Corrupt
	}
	if corruptCount > 0 {
		return result, fmt.Errorf("%s", i18n.T("codex.error.backup_manifest_failed", corruptCount))
	}
	if len(plan.entries) == 0 && pendingCount == 0 {
		return result, nil
	}
	if (len(plan.entries) > 0 || pendingCount > 0) && !opts.Yes {
		if m.IsTTY == nil || !m.IsTTY() {
			return result, errors.New(i18n.T("codex.error.session_yes_required"))
		}
		ok, err := m.confirmSessionAction(mode, plan, pendingCount)
		if err != nil {
			return result, err
		}
		if !ok {
			result.Canceled = true
			return result, nil
		}
	}
	err = m.executeRewriteLocked(ctx, mode, opts, &result)
	return result, err
}

func buildBackupEntries(entries []*sessionPlanEntry) []SessionBackupEntry {
	out := make([]SessionBackupEntry, 0, len(entries))
	for _, e := range entries {
		newLine := e.newLine
		if !e.fileChanged {
			newLine = e.originalLine
		}
		path := e.file.Path
		if abs, err := filepath.Abs(path); err == nil {
			path = filepath.Clean(abs)
		}
		entry := SessionBackupEntry{
			ThreadID:          e.file.Meta.ThreadID,
			RolloutID:         e.file.Meta.RolloutID,
			SessionID:         e.file.Meta.SessionID,
			Path:              path,
			OriginalFirstLine: base64.StdEncoding.EncodeToString(e.originalLine),
			OriginalLength:    len(e.originalLine),
			OriginalSHA256:    e.originalHash,
			ModifiedLength:    len(newLine),
			ModifiedSHA256:    firstLineHash(newLine),
			FileChanged:       e.fileChanged,
			Legacy:            e.legacy,
			OriginalMode:      uint32(e.file.Mode.Perm()),
			OriginalFileSize:  e.file.Size,
			OriginalModTimeNS: e.file.ModTime.UnixNano(),
		}
		if e.sqliteOld != nil {
			rec := *e.sqliteOld
			entry.SQLiteOld = &rec
		}
		out = append(out, entry)
	}
	return out
}

func journalEntriesForPhase(man *SessionBackupManifest, event, phase string, now time.Time) []SessionJournalEntry {
	events := make([]SessionJournalEntry, 0, len(man.Entries))
	for _, e := range man.Entries {
		events = append(events, SessionJournalEntry{
			Event:          event,
			BackupID:       man.BackupID,
			ThreadID:       e.ThreadID,
			RolloutID:      e.RolloutID,
			Path:           e.Path,
			Phase:          phase,
			Timestamp:      now.UTC(),
			ToolVersion:    man.ToolVersion,
			OriginalLength: e.OriginalLength,
			OriginalSHA256: e.OriginalSHA256,
			ModifiedLength: e.ModifiedLength,
			ModifiedSHA256: e.ModifiedSHA256,
		})
	}
	return events
}

func (s *sessionBackupStore) appendJournalBatch(events []SessionJournalEntry) error {
	if len(events) == 0 {
		return nil
	}
	if err := s.ensure(); err != nil {
		return err
	}
	var buf bytes.Buffer
	for _, ev := range events {
		ev.SchemaVersion = sessionBackupSchemaVersion
		data, err := ev.jsonLine()
		if err != nil {
			return err
		}
		buf.Write(data)
	}
	f, err := os.OpenFile(s.journalPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(buf.Bytes())
	if writeErr == nil {
		writeErr = f.Sync()
	}
	closeErr := f.Close()
	_ = os.Chmod(s.journalPath(), 0600)
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func (e SessionJournalEntry) jsonLine() ([]byte, error) {
	data, err := json.Marshal(e)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

type threadWriterLock struct {
	lock *lockfile.Lock
}

func acquireThreadWriterLock(codexHome, threadID string) (*threadWriterLock, error) {
	dir := filepath.Join(codexHome, "thread-writer-locks")
	path := filepath.Join(dir, threadID+".lock")
	lk, err := lockfile.TryAcquire(path)
	if err != nil {
		return nil, err
	}
	return &threadWriterLock{lock: lk}, nil
}

func (l *threadWriterLock) release() {
	if l == nil || l.lock == nil {
		return
	}
	// Intentionally leave the lock file behind: unlinking after unlock can
	// race with another process that already opened the same path.
	_ = l.lock.Release()
	l.lock = nil
}

type threadLockSet struct {
	byThread map[string]*threadWriterLock
	order    []*threadWriterLock
}

func newThreadLockSet() *threadLockSet {
	return &threadLockSet{byThread: map[string]*threadWriterLock{}}
}

func (s *threadLockSet) acquire(codexHome, threadID string) error {
	if _, ok := s.byThread[threadID]; ok {
		return nil
	}
	lk, err := acquireThreadWriterLock(codexHome, threadID)
	if err != nil {
		return err
	}
	s.byThread[threadID] = lk
	s.order = append(s.order, lk)
	return nil
}

func (s *threadLockSet) release() {
	for i := len(s.order) - 1; i >= 0; i-- {
		s.order[i].release()
	}
}

func (m *Manager) prepareExclusiveSessionAccess(ctx context.Context, result *SessionOperationResult, stopped *bool) error {
	state, err := m.DaemonState(ctx)
	if err != nil {
		return err
	}
	switch state {
	case DaemonRunning:
		if err := m.DaemonStop(ctx); err != nil {
			return err
		}
		*stopped = true
	case DaemonUnsupported:
		result.Warnings = append(result.Warnings, i18n.T("codex.warning.daemon_unsupported"))
	case DaemonStopped:
	default:
		return errors.New(i18n.T("codex.error.daemon_unknown"))
	}
	// Re-check after stopping: a broken stop command must not let rollout
	// edits proceed while the official daemon is still alive.
	if state, err := m.DaemonState(ctx); err != nil {
		return err
	} else if state == DaemonRunning {
		return errors.New(i18n.T("codex.error.daemon_still_running"))
	}
	procs, err := m.RunningProcesses()
	if err != nil {
		return fmt.Errorf("%s", i18n.T("codex.error.process_check", err))
	}
	if len(procs) > 0 {
		return fmt.Errorf("%s", i18n.T("codex.error.session_processes_running", len(procs)))
	}
	if daemonProcs, err := m.ManagedDaemonProcesses(); err != nil {
		return fmt.Errorf("%s", i18n.T("codex.error.process_check", err))
	} else if len(daemonProcs) > 0 {
		return fmt.Errorf("%s", i18n.T("codex.error.daemon_process_running", len(daemonProcs)))
	}
	return nil
}

func (m *Manager) executeRewriteLocked(ctx context.Context, mode string, opts SessionOptions, result *SessionOperationResult) error {
	bstore := newSessionBackupStore(m.Store)
	return m.Store.WithLock(func() error {
		restartDaemon := false
		defer func() {
			if restartDaemon {
				if err := m.DaemonStart(ctx); err != nil {
					result.Warnings = append(result.Warnings, i18n.T("output.codex.switch.daemon_restart_failed", err.Error()))
				}
			}
		}()
		if err := m.prepareExclusiveSessionAccess(ctx, result, &restartDaemon); err != nil {
			return err
		}
		if mlock, err := lockfile.TryAcquire(filepath.Join(m.CodexHome, ".tmp", "rollout-maintenance.lock")); err != nil {
			if errors.Is(err, lockfile.ErrLocked) {
				return errors.New(i18n.T("codex.error.maintenance_lock_busy"))
			}
			return err
		} else {
			defer func() { _ = mlock.Release() }()
		}
		pending, err := m.recoverPendingBackupsLocked(bstore, result)
		if err != nil {
			return err
		}
		result.PendingRecovery = pending

		fresh, err := m.planRewrite(mode, opts)
		if err != nil {
			return err
		}
		oldWarnings := append([]string(nil), result.Warnings...)
		oldNotes := append([]string(nil), result.Notes...)
		freshResult := fresh.result
		freshResult.DryRun = false
		freshResult.PendingRecovery = pending
		freshResult.Warnings = mergeStrings(freshResult.Warnings, oldWarnings)
		freshResult.Notes = mergeStrings(freshResult.Notes, oldNotes)
		*result = freshResult
		if fresh.blocker != "" {
			return fmt.Errorf("%s", fresh.blocker)
		}
		if len(fresh.entries) == 0 {
			return nil
		}

		locks := newThreadLockSet()
		defer locks.release()
		active := make([]*sessionPlanEntry, 0, len(fresh.entries))
		for _, e := range fresh.entries {
			if err := locks.acquire(m.CodexHome, e.file.Meta.ThreadID); err != nil {
				if errors.Is(err, lockfile.ErrLocked) {
					addOutcome(result, entryOutcome(e, "skipped", "writer_lock_busy"), 1, 0)
					continue
				}
				addOutcome(result, entryOutcome(e, "failed", "writer_lock_error"), 0, 1)
				result.Warnings = append(result.Warnings, i18n.T("codex.warning.writer_lock_failed", e.file.Meta.ThreadID, err))
				continue
			}
			active = append(active, e)
		}
		if len(active) == 0 {
			return nil
		}
		for _, e := range active {
			if e.fileChanged {
				if err := verifyPlanFileUnchanged(e); err != nil {
					return err
				}
			}
		}

		now := m.Now().UTC()
		backupID, err := newBackupID(now)
		if err != nil {
			return err
		}
		man := &SessionBackupManifest{
			SchemaVersion: sessionBackupSchemaVersion,
			BackupID:      backupID,
			CreatedAt:     now,
			UpdatedAt:     now,
			ToolVersion:   version.Version,
			Command:       mode,
			Phase:         phasePrepared,
			Entries:       buildBackupEntries(active),
		}
		if err := bstore.writeManifest(man); err != nil {
			return err
		}
		if err := bstore.appendJournalBatch(journalEntriesForPhase(man, "prepared", phasePrepared, now)); err != nil {
			return err
		}

		anyFiles := false
		for _, e := range active {
			if e.fileChanged {
				anyFiles = true
				break
			}
		}
		written := map[int]bool{}
		if anyFiles {
			man.Phase = phaseFilesWriting
			man.UpdatedAt = m.Now().UTC()
			if err := bstore.writeManifest(man); err != nil {
				return err
			}
			fileEvents := make([]SessionJournalEntry, 0, len(active))
			for eIdx, e := range active {
				if !e.fileChanged {
					continue
				}
				if m.beforeSessionReplace != nil {
					m.beforeSessionReplace(e.file.Path)
				}
				if err := verifyPlanFileUnchanged(e); err != nil {
					rbErr := m.rollbackRewriteLocked(bstore, man, written)
					if rbErr != nil {
						return fmt.Errorf("%s", i18n.T("codex.error.session_rewrite_rollback_failed", err, rbErr))
					}
					return err
				}
				if err := replaceFirstLineVerified(e.file.Path, e.newLine, e.originalHash, len(e.originalLine)); err != nil {
					rbErr := m.rollbackRewriteLocked(bstore, man, written)
					if rbErr != nil {
						return fmt.Errorf("%s", i18n.T("codex.error.session_rewrite_rollback_failed", err, rbErr))
					}
					return fmt.Errorf("%s", i18n.T("codex.error.session_rewrite_failed", e.file.Path, err))
				}
				written[eIdx] = true
				fileEvents = append(fileEvents, SessionJournalEntry{
					Event:          "file_written",
					BackupID:       man.BackupID,
					ThreadID:       e.file.Meta.ThreadID,
					RolloutID:      e.file.Meta.RolloutID,
					Path:           e.file.Path,
					Phase:          phaseFilesWriting,
					Timestamp:      m.Now().UTC(),
					ToolVersion:    man.ToolVersion,
					OriginalLength: len(e.originalLine),
					OriginalSHA256: e.originalHash,
					ModifiedLength: len(e.newLine),
					ModifiedSHA256: e.newHash,
				})
			}
			if err := bstore.appendJournalBatch(fileEvents); err != nil {
				rbErr := m.rollbackRewriteLocked(bstore, man, written)
				if rbErr != nil {
					return fmt.Errorf("%s", i18n.T("codex.error.session_rewrite_rollback_failed", err, rbErr))
				}
				return err
			}
		}

		clearIDs := make([]string, 0)
		seenClearIDs := map[string]bool{}
		for _, e := range active {
			if e.sqliteOld != nil && e.sqliteOld.hasValue() && !seenClearIDs[e.file.Meta.ThreadID] {
				seenClearIDs[e.file.Meta.ThreadID] = true
				clearIDs = append(clearIDs, e.file.Meta.ThreadID)
			}
		}
		if len(clearIDs) > 0 {
			man.Phase = phaseSQLitePending
			man.UpdatedAt = m.Now().UTC()
			if err := bstore.writeManifest(man); err != nil {
				rbErr := m.rollbackRewriteLocked(bstore, man, written)
				if rbErr != nil {
					return fmt.Errorf("%s", i18n.T("codex.error.session_rewrite_rollback_failed", err, rbErr))
				}
				return err
			}
			if err := bstore.appendJournalBatch(journalEntriesForPhase(man, "sqlite_pending", phaseSQLitePending, m.Now().UTC())); err != nil {
				rbErr := m.rollbackRewriteLocked(bstore, man, written)
				if rbErr != nil {
					return fmt.Errorf("%s", i18n.T("codex.error.session_rewrite_rollback_failed", err, rbErr))
				}
				return err
			}
			runner := m.sqliteRunner()
			if runner == nil || !runner.Available() {
				rbErr := m.rollbackRewriteLocked(bstore, man, written)
				err := errors.New(i18n.T("codex.error.sqlite_unavailable"))
				if rbErr != nil {
					return fmt.Errorf("%s", i18n.T("codex.error.session_rewrite_rollback_failed", err, rbErr))
				}
				return err
			}
			if err := clearCreatorRows(runner, m.stateDBPath(), clearIDs); err != nil {
				rbErr := m.rollbackRewriteLocked(bstore, man, written)
				if rbErr != nil {
					return fmt.Errorf("%s", i18n.T("codex.error.session_rewrite_rollback_failed", err, rbErr))
				}
				return err
			}
			for idx := range man.Entries {
				if man.Entries[idx].SQLiteOld != nil && man.Entries[idx].SQLiteOld.hasValue() {
					man.Entries[idx].SQLiteCleared = true
				}
			}
			result.SQLiteCleared = len(clearIDs)
		}

		man.Phase = phaseCommitted
		man.UpdatedAt = m.Now().UTC()
		if err := bstore.writeManifest(man); err != nil {
			rbErr := m.rollbackRewriteLocked(bstore, man, written)
			if rbErr != nil {
				return fmt.Errorf("%s", i18n.T("codex.error.session_rewrite_rollback_failed", err, rbErr))
			}
			return err
		}
		if err := bstore.appendJournalBatch(journalEntriesForPhase(man, "committed", phaseCommitted, m.Now().UTC())); err != nil {
			result.Warnings = append(result.Warnings, err.Error())
		}

		result.BackupID = backupID
		result.Changed = len(active)
		for _, e := range active {
			reason := "unscoped"
			if !e.fileChanged {
				reason = "sqlite_creator_clear"
			} else if e.legacy {
				reason = "legacy_repair"
			} else if e.sqliteOld != nil {
				reason = "unscope_and_creator_clear"
			}
			result.Files = append(result.Files, entryOutcome(e, "changed", reason))
		}
		return nil
	})
}

func (m *Manager) rollbackRewriteLocked(bstore *sessionBackupStore, man *SessionBackupManifest, written map[int]bool) error {
	wasSQLitePending := man.Phase == phaseSQLitePending
	if wasSQLitePending {
		// Mark entries that may have been cleared in SQLite before transitioning
		// to phaseRollingBack so even a crash mid-rollback restores SQLite.
		for idx := range man.Entries {
			if man.Entries[idx].SQLiteOld != nil && man.Entries[idx].SQLiteOld.hasValue() {
				man.Entries[idx].SQLiteCleared = true
			}
		}
	}
	man.Phase = phaseRollingBack
	man.UpdatedAt = m.Now().UTC()
	var firstErr error
	if err := bstore.writeManifest(man); err != nil {
		firstErr = err
	}
	for idx, e := range man.Entries {
		if !e.FileChanged {
			continue
		}
		orig, err := base64.StdEncoding.DecodeString(e.OriginalFirstLine)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		_, line, hash, err := inspectSessionFirstLine(e.Path)
		if err != nil {
			if written[idx] {
				if firstErr == nil {
					if errors.Is(err, os.ErrNotExist) {
						firstErr = fmt.Errorf("%s", i18n.T("codex.error.session_rollback_conflict", e.Path))
					} else {
						firstErr = err
					}
				}
			}
			continue
		}
		if hash == e.OriginalSHA256 && len(line) == e.OriginalLength {
			continue
		}
		if hash != e.ModifiedSHA256 || len(line) != e.ModifiedLength {
			if written[idx] && firstErr == nil {
				firstErr = fmt.Errorf("%s", i18n.T("codex.error.session_rollback_conflict", e.Path))
			}
			continue
		}
		if e.ModifiedSHA256 == e.OriginalSHA256 && e.ModifiedLength == e.OriginalLength {
			continue
		}
		if err := replaceFirstLineVerified(e.Path, orig, e.ModifiedSHA256, e.ModifiedLength); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	needSQLiteRollback := wasSQLitePending
	for _, e := range man.Entries {
		if e.SQLiteCleared {
			needSQLiteRollback = true
			break
		}
	}
	if needSQLiteRollback {
		restoreRecs := make([]CreatorRecord, 0)
		for _, e := range man.Entries {
			if e.SQLiteOld != nil && e.SQLiteOld.hasValue() {
				restoreRecs = append(restoreRecs, *e.SQLiteOld)
			}
		}
		if len(restoreRecs) > 0 {
			_, exists, err := fileExistsRegular(m.stateDBPath())
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("%s", i18n.T("codex.error.sqlite_read_failed", err))
				}
			} else if !exists {
				if firstErr == nil {
					firstErr = errors.New(i18n.T("codex.error.sqlite_state_missing"))
				}
			} else {
				runner := m.sqliteRunner()
				if runner == nil || !runner.Available() {
					if firstErr == nil {
						firstErr = errors.New(i18n.T("codex.error.sqlite_unavailable"))
					}
				} else {
					// Filter out rows whose current DB values already match SQLiteOld
					// (e.g. when a SQLite transaction aborted cleanly before committing).
					ids := make([]string, 0, len(restoreRecs))
					for _, rec := range restoreRecs {
						ids = append(ids, rec.ThreadID)
					}
					if curRows, rerr := readCreatorRecords(runner, m.stateDBPath(), ids); rerr == nil {
						filtered := make([]CreatorRecord, 0, len(restoreRecs))
						for _, rec := range restoreRecs {
							cur, ok := curRows[rec.ThreadID]
							if !ok || !optionalStringEqual(cur.CreatorUser, rec.CreatorUser) || !optionalStringEqual(cur.CreatorAcct, rec.CreatorAcct) {
								filtered = append(filtered, rec)
							}
						}
						restoreRecs = filtered
					}
					if len(restoreRecs) > 0 {
						if err := restoreCreatorRows(runner, m.stateDBPath(), restoreRecs); err != nil && firstErr == nil {
							firstErr = err
						}
					}
				}
			}
		}
	}
	if firstErr == nil {
		man.Phase = phaseRolledBack
	} else {
		man.Phase = phaseRecoveryError
	}
	man.UpdatedAt = m.Now().UTC()
	if err := bstore.writeManifest(man); err != nil && firstErr == nil {
		firstErr = err
	}
	if firstErr == nil {
		if err := bstore.appendJournalBatch(journalEntriesForPhase(man, "rolled_back", phaseRolledBack, m.Now().UTC())); err != nil {
			return err
		}
	} else {
		_ = bstore.appendJournalBatch(journalEntriesForPhase(man, "recovery_failed", phaseRecoveryError, m.Now().UTC()))
	}
	return firstErr
}

func (m *Manager) recoverPendingBackupsLocked(bstore *sessionBackupStore, result *SessionOperationResult) (int, error) {
	if bstore == nil {
		return 0, nil
	}
	mans, notes, corrupt, err := bstore.loadManifests()
	if err != nil {
		return 0, err
	}
	result.Warnings = append(result.Warnings, notes...)
	if corrupt > 0 {
		return 0, fmt.Errorf("%s", i18n.T("codex.error.backup_manifest_failed", corrupt))
	}
	handled := 0
	for idx := range mans {
		man := &mans[idx]
		if man.Phase == phaseRecoveryError {
			return handled, fmt.Errorf("%s", i18n.T("codex.error.backup_recovery_failed", man.BackupID))
		}
		if !pendingBackupPhases[man.Phase] {
			continue
		}
		if !m.manifestMatchesCodexHome(man) {
			continue
		}
		if err := m.recoverOneManifestLocked(man); err != nil {
			man.Phase = phaseRecoveryError
			man.UpdatedAt = m.Now().UTC()
			_ = bstore.writeManifest(man)
			return handled, err
		}
		man.Phase = phaseRolledBack
		man.UpdatedAt = m.Now().UTC()
		if err := bstore.writeManifest(man); err != nil {
			return handled, err
		}
		if jerr := bstore.appendJournalBatch(journalEntriesForPhase(man, "recovered", phaseRolledBack, m.Now().UTC())); jerr != nil {
			result.Warnings = append(result.Warnings, jerr.Error())
		}
		handled++
	}
	return handled, nil
}

func (m *Manager) manifestMatchesCodexHome(man *SessionBackupManifest) bool {
	sessionsRoot := filepath.Join(m.CodexHome, "sessions")
	if len(man.Entries) == 0 {
		return true
	}
	for _, e := range man.Entries {
		if e.Path != "" && !pathWithinDir(e.Path, sessionsRoot) {
			return false
		}
	}
	return true
}

func (m *Manager) recoverOneManifestLocked(man *SessionBackupManifest) error {
	needSQLite := man.Phase == phaseSQLitePending
	if man.Phase == phaseRollingBack {
		for _, e := range man.Entries {
			if e.SQLiteCleared {
				needSQLite = true
				break
			}
		}
	}
	recs := make([]CreatorRecord, 0)
	if needSQLite {
		for _, e := range man.Entries {
			if e.SQLiteOld != nil && e.SQLiteOld.hasValue() {
				recs = append(recs, *e.SQLiteOld)
			}
		}
	}
	var runner SQLiteRunner
	if len(recs) > 0 {
		_, exists, err := fileExistsRegular(m.stateDBPath())
		if err != nil {
			return fmt.Errorf("%s", i18n.T("codex.error.sqlite_read_failed", err))
		}
		if !exists {
			return errors.New(i18n.T("codex.error.sqlite_state_missing"))
		}
		runner = m.sqliteRunner()
		if runner == nil || !runner.Available() {
			return errors.New(i18n.T("codex.error.sqlite_unavailable"))
		}
	}
	for _, e := range man.Entries {
		if !e.FileChanged {
			continue
		}
		orig, err := base64.StdEncoding.DecodeString(e.OriginalFirstLine)
		if err != nil {
			return err
		}
		_, line, hash, err := inspectSessionFirstLine(e.Path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				if man.Phase == phasePrepared {
					continue
				}
				return fmt.Errorf("%s", i18n.T("codex.error.session_recovery_conflict", e.Path))
			}
			return err
		}
		if hash == e.OriginalSHA256 && len(line) == e.OriginalLength {
			continue
		}
		if hash != e.ModifiedSHA256 || len(line) != e.ModifiedLength {
			return fmt.Errorf("%s", i18n.T("codex.error.session_recovery_conflict", e.Path))
		}
		if e.ModifiedSHA256 == e.OriginalSHA256 && e.ModifiedLength == e.OriginalLength {
			continue
		}
		if err := replaceFirstLineVerified(e.Path, orig, e.ModifiedSHA256, e.ModifiedLength); err != nil {
			return err
		}
	}
	if len(recs) > 0 {
		if err := restoreCreatorRows(runner, m.stateDBPath(), recs); err != nil {
			return err
		}
	}
	return nil
}

// ---- restore ----

type restoreCandidate struct {
	manifest     *SessionBackupManifest
	entryIndex   int
	entry        *SessionBackupEntry
	originalLine []byte
	path         string
	curInfo      os.FileInfo
	curSize      int64
	curModTime   time.Time
	curMode      os.FileMode
	needsFile    bool
	needsDB      bool
	markOnly     bool
	written      bool
	dbRestored   bool
	dbOld        *CreatorRecord
	related      []restoreRef
}

type restorePlan struct {
	candidates []*restoreCandidate
	result     SessionOperationResult
	blocker    string
	manifests  []*SessionBackupManifest
}

type restoreRef struct {
	manifest   *SessionBackupManifest
	entryIndex int
}

func matchBackupEntryScore(e *SessionBackupEntry, selector string) int {
	q := strings.ToLower(strings.TrimSpace(selector))
	if q == "" {
		return 0
	}
	return matchIDScore(q, []string{e.ThreadID, e.RolloutID, e.SessionID}, e.Path)
}

func (m *Manager) planRestore(opts SessionOptions) (*restorePlan, error) {
	plan := &restorePlan{result: SessionOperationResult{Command: "restore"}}
	result := &plan.result
	bstore := newSessionBackupStore(m.Store)
	if bstore == nil {
		return plan, errors.New(i18n.T("codex.error.store_unavailable"))
	}
	selectors := make([]string, 0, len(opts.Sessions))
	for _, s := range opts.Sessions {
		s = strings.TrimSpace(s)
		if s == "" {
			return plan, errors.New(i18n.T("codex.error.session_id_empty"))
		}
		selectors = append(selectors, s)
	}
	if opts.All && len(selectors) > 0 {
		return plan, errors.New(i18n.T("codex.error.session_selector_conflict"))
	}
	backupID := strings.TrimSpace(opts.BackupID)
	if opts.BackupID != "" && backupID == "" {
		return plan, errors.New(i18n.T("codex.error.backup_id_empty"))
	}
	if legacyPresent, legacyCount := legacyUnscopeBackupInfo(m.CodexHome); legacyPresent {
		result.LegacyBackup = true
		result.Notes = append(result.Notes, i18n.T("codex.note.legacy_backup_detected", legacyCount))
	}
	var manifests []*SessionBackupManifest
	if backupID != "" {
		if opts.All || len(selectors) > 0 {
			return plan, errors.New(i18n.T("codex.error.session_selector_conflict"))
		}
		if !validBackupID(backupID) {
			return plan, errors.New(i18n.T("codex.error.backup_not_found", backupID))
		}
		man, err := bstore.readManifest(backupID)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return plan, fmt.Errorf("%s", i18n.T("codex.error.backup_not_found", backupID))
			}
			return plan, fmt.Errorf("%s", i18n.T("codex.error.backup_corrupt", backupID, err))
		}
		manifests = append(manifests, man)
	} else {
		loaded, notes, corrupt, err := bstore.loadManifests()
		if err != nil {
			return plan, err
		}
		result.Warnings = append(result.Warnings, notes...)
		if corrupt > 0 {
			result.Failed += corrupt
			plan.blocker = i18n.T("codex.error.backup_manifest_failed", corrupt)
			for idx := range loaded {
				plan.manifests = append(plan.manifests, &loaded[idx])
			}
			return plan, nil
		}
		for idx := range loaded {
			manifests = append(manifests, &loaded[idx])
		}
	}
	plan.manifests = manifests

	var refs []restoreRef
	for _, man := range manifests {
		if pendingBackupPhases[man.Phase] {
			result.PendingRecovery++
			result.Notes = append(result.Notes, i18n.T("codex.note.pending_recovery", 1))
			continue
		}
		if man.Phase == phaseRecoveryError {
			result.PendingRecovery++
			result.Warnings = append(result.Warnings, i18n.T("codex.error.backup_recovery_failed", man.BackupID))
			continue
		}
		if man.Phase != phaseCommitted {
			continue
		}
		for idx := range man.Entries {
			refs = append(refs, restoreRef{manifest: man, entryIndex: idx})
		}
	}
	all := opts.All || len(selectors) == 0 || backupID != ""
	selected := map[restoreRef]bool{}
	if all {
		for _, ref := range refs {
			selected[ref] = true
		}
	} else {
		for _, sel := range selectors {
			bestScore := 0
			var matches []restoreRef
			for _, ref := range refs {
				score := matchBackupEntryScore(&ref.manifest.Entries[ref.entryIndex], sel)
				if score > bestScore {
					bestScore = score
					matches = []restoreRef{ref}
				} else if score > 0 && score == bestScore {
					matches = append(matches, ref)
				}
			}
			if bestScore == 0 {
				return plan, fmt.Errorf("%s", i18n.T("codex.error.session_backup_not_found", sel))
			}
			distinct := map[string]bool{}
			for _, ref := range matches {
				distinct[strings.ToLower(ref.manifest.Entries[ref.entryIndex].ThreadID)] = true
			}
			if len(distinct) > 1 {
				return plan, fmt.Errorf("%s", i18n.T("codex.error.session_ambiguous", sel))
			}
			for _, ref := range matches {
				selected[ref] = true
			}
		}
	}

	groups := map[string][]restoreRef{}
	var groupKeys []string
	for _, ref := range refs {
		if !selected[ref] {
			continue
		}
		e := &ref.manifest.Entries[ref.entryIndex]
		key := e.ThreadID + "\x00" + e.Path
		if _, ok := groups[key]; !ok {
			groupKeys = append(groupKeys, key)
		}
		groups[key] = append(groups[key], ref)
	}
	needsAnyDB := false
	for _, key := range groupKeys {
		hasOld := false
		allRestored := true
		for _, ref := range groups[key] {
			e := &ref.manifest.Entries[ref.entryIndex]
			if e.SQLiteOld != nil && e.SQLiteOld.hasValue() {
				hasOld = true
			}
			if e.RestoredAt == nil {
				allRestored = false
			}
		}
		if hasOld && !allRestored {
			needsAnyDB = true
			break
		}
	}
	var currentCreators map[string]CreatorRecord
	if needsAnyDB {
		statePath := m.stateDBPath()
		_, exists, err := fileExistsRegular(statePath)
		switch {
		case err != nil:
			result.Warnings = append(result.Warnings, i18n.T("codex.warning.sqlite_unreadable", err))
			plan.blocker = i18n.T("codex.error.sqlite_read_failed", err)
		case !exists:
			result.Warnings = append(result.Warnings, i18n.T("codex.warning.sqlite_state_missing"))
			plan.blocker = i18n.T("codex.error.sqlite_state_missing")
		default:
			runner := m.sqliteRunner()
			if runner == nil || !runner.Available() {
				result.Warnings = append(result.Warnings, i18n.T("codex.warning.sqlite_unavailable"))
				plan.blocker = i18n.T("codex.error.sqlite_unavailable")
			} else if schema, err := readThreadsSchema(runner, statePath); err != nil {
				result.Warnings = append(result.Warnings, i18n.T("codex.warning.sqlite_read_failed", err))
				plan.blocker = i18n.T("codex.error.sqlite_read_failed", err)
			} else if !schema.hasStateCols {
				result.Warnings = append(result.Warnings, i18n.T("codex.warning.sqlite_schema_unsupported"))
				plan.blocker = i18n.T("codex.error.sqlite_schema_unsupported")
			} else {
				ids := make([]string, 0)
				seenIDs := map[string]bool{}
				for ref := range selected {
					e := &ref.manifest.Entries[ref.entryIndex]
					if e.SQLiteOld != nil && e.SQLiteOld.hasValue() && !seenIDs[e.ThreadID] {
						seenIDs[e.ThreadID] = true
						ids = append(ids, e.ThreadID)
					}
				}
				sort.Strings(ids)
				records, err := readCreatorRecords(runner, statePath, ids)
				if err != nil {
					result.Warnings = append(result.Warnings, i18n.T("codex.warning.sqlite_read_failed", err))
					plan.blocker = i18n.T("codex.error.sqlite_read_failed", err)
				} else {
					currentCreators = records
				}
			}
		}
	}
	if plan.blocker != "" {
		return plan, nil
	}

	var cachedScan *SessionScan
	getScan := func() *SessionScan {
		if cachedScan == nil {
			s := ScanSessions(m.CodexHome)
			cachedScan = &s
		}
		return cachedScan
	}
	sessionsRoot := filepath.Join(m.CodexHome, "sessions")
	for _, key := range groupKeys {
		group := groups[key]
		// Prefer unrestored entries (unless an explicit BackupID was requested),
		// and prefer the newest entry with FileChanged == true so a newer
		// SQLite-only manifest never masks an older unrestored file change.
		primaryRef := group[0]
		explicitBackup := strings.TrimSpace(opts.BackupID) != ""
		if !explicitBackup {
			foundPrimary := false
			for _, ref := range group {
				ce := &ref.manifest.Entries[ref.entryIndex]
				if ce.RestoredAt == nil && ce.FileChanged {
					primaryRef = ref
					foundPrimary = true
					break
				}
			}
			if !foundPrimary {
				for _, ref := range group {
					if ref.manifest.Entries[ref.entryIndex].RestoredAt == nil {
						primaryRef = ref
						foundPrimary = true
						break
					}
				}
			}
			if !foundPrimary {
				for _, ref := range group {
					if ref.manifest.Entries[ref.entryIndex].FileChanged {
						primaryRef = ref
						break
					}
				}
			}
		}
		man := primaryRef.manifest
		idx := primaryRef.entryIndex
		e := &man.Entries[idx]
		var dbOld *CreatorRecord
		for _, ref := range group {
			ce := &ref.manifest.Entries[ref.entryIndex]
			if !explicitBackup && ce.RestoredAt != nil {
				continue
			}
			if ce.SQLiteOld != nil && ce.SQLiteOld.hasValue() {
				rec := *ce.SQLiteOld
				dbOld = &rec
				break
			}
		}
		orig, err := base64.StdEncoding.DecodeString(e.OriginalFirstLine)
		if err != nil || len(orig) != e.OriginalLength || firstLineHash(orig) != e.OriginalSHA256 || e.OriginalLength != e.ModifiedLength {
			addOutcome(result, SessionFileOutcome{ThreadID: e.ThreadID, RolloutID: e.RolloutID, Path: e.Path, Status: "failed", Reason: "backup_corrupt"}, 0, 1)
			continue
		}
		path := e.Path
		var info os.FileInfo
		var line []byte
		var hash string
		directOK := false
		if pathWithinDir(path, sessionsRoot) {
			info, line, hash, err = inspectSessionFirstLine(path)
			if err == nil {
				directOK = true
			} else if !errors.Is(err, os.ErrNotExist) {
				addOutcome(result, SessionFileOutcome{ThreadID: e.ThreadID, RolloutID: e.RolloutID, Path: e.Path, Status: "skipped", Reason: "conflict_path"}, 1, 0)
				continue
			}
		}
		if !directOK {
			// Path disappeared, moved or was outside the managed sessions
			// directory; resolve the current rollout by thread ID.
			scan := getScan()
			var matches []SessionFile
			for _, sf := range scan.Sessions {
				if sf.Err == "" && sf.Meta.ThreadID == e.ThreadID {
					matches = append(matches, sf)
				}
			}
			if len(matches) != 1 {
				unsupported := false
				for _, u := range scan.Unsupported {
					if u.ThreadID == e.ThreadID {
						unsupported = true
						break
					}
				}
				if unsupported {
					result.Unsupported++
					addOutcome(result, SessionFileOutcome{ThreadID: e.ThreadID, RolloutID: e.RolloutID, Path: e.Path, Status: "skipped", Reason: "unsupported_session"}, 1, 0)
				} else {
					reason := "conflict_missing"
					if len(matches) > 1 {
						reason = "conflict_ambiguous"
					}
					addOutcome(result, SessionFileOutcome{ThreadID: e.ThreadID, RolloutID: e.RolloutID, Path: e.Path, Status: "skipped", Reason: reason}, 1, 0)
				}
				continue
			}
			path = matches[0].Path
			info, line, hash, err = inspectSessionFirstLine(path)
			if err != nil {
				addOutcome(result, SessionFileOutcome{ThreadID: e.ThreadID, RolloutID: e.RolloutID, Path: path, Status: "skipped", Reason: "conflict_path"}, 1, 0)
				continue
			}
		}
		needsFile := false
		if e.FileChanged {
			switch {
			case hash == e.ModifiedSHA256 && len(line) == e.ModifiedLength:
				needsFile = true
			case hash == e.OriginalSHA256 && len(line) == e.OriginalLength:
				// File already restored (for example after a crash before
				// SQLite was restored); still check DB work below.
			default:
				addOutcome(result, SessionFileOutcome{ThreadID: e.ThreadID, RolloutID: e.RolloutID, Path: path, Status: "skipped", Reason: "conflict_modified"}, 1, 0)
				continue
			}
		}
		needsDB := false
		if dbOld != nil {
			if cur, ok := currentCreators[e.ThreadID]; ok {
				if !optionalStringEqual(cur.CreatorUser, dbOld.CreatorUser) || !optionalStringEqual(cur.CreatorAcct, dbOld.CreatorAcct) {
					needsDB = true
				}
			}
		}
		if !needsFile && !needsDB {
			allRestored := true
			for _, ref := range group {
				if ref.manifest.Entries[ref.entryIndex].RestoredAt == nil {
					allRestored = false
					break
				}
			}
			if !allRestored {
				// Files and SQLite rows are already in the restored state but
				// the manifest update was lost (crash/disk error): reconcile the
				// backup metadata without touching session data again.
				plan.candidates = append(plan.candidates, &restoreCandidate{
					manifest:     man,
					entryIndex:   idx,
					entry:        e,
					originalLine: orig,
					path:         path,
					curInfo:      info,
					curSize:      info.Size(),
					curModTime:   info.ModTime(),
					curMode:      info.Mode(),
					markOnly:     true,
					related:      append([]restoreRef(nil), group...),
				})
				continue
			}
			addOutcome(result, SessionFileOutcome{ThreadID: e.ThreadID, RolloutID: e.RolloutID, Path: path, Status: "skipped", Reason: "already_restored"}, 1, 0)
			continue
		}
		plan.candidates = append(plan.candidates, &restoreCandidate{
			manifest:     man,
			entryIndex:   idx,
			entry:        e,
			originalLine: orig,
			path:         path,
			curInfo:      info,
			curSize:      info.Size(),
			curModTime:   info.ModTime(),
			curMode:      info.Mode(),
			needsFile:    needsFile,
			needsDB:      needsDB,
			dbOld:        dbOld,
			related:      append([]restoreRef(nil), group...),
		})
	}
	return plan, nil
}

// RestoreSessions writes original first lines and creator columns back from
// TU's versioned backup store, skipping files changed by other tools.
func (m *Manager) RestoreSessions(ctx context.Context, opts SessionOptions) (SessionOperationResult, error) {
	m.ensureDefaults()
	if ctx == nil {
		ctx = context.Background()
	}
	if m.Store == nil {
		return SessionOperationResult{Command: "restore"}, errors.New(i18n.T("codex.error.store_unavailable"))
	}
	plan, err := m.planRestore(opts)
	result := plan.result
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(opts.BackupID) != "" {
		if bs := newSessionBackupStore(m.Store); bs != nil {
			if sum, _ := bs.summary(); sum.Corrupt > 0 {
				reason := i18n.T("codex.error.backup_manifest_failed", sum.Corrupt)
				result.Failed += sum.Corrupt
				result.Blocked = true
				result.BlockReason = reason
				result.Warnings = append(result.Warnings, reason)
				if opts.DryRun {
					result.DryRun = true
					return result, nil
				}
				return result, fmt.Errorf("%s", reason)
			}
		}
	}
	if opts.DryRun {
		result.DryRun = true
		result.WouldChange = len(plan.candidates)
		for _, c := range plan.candidates {
			reason := "restored"
			if c.markOnly {
				reason = "manifest_reconcile"
			} else if !c.needsFile {
				reason = "sqlite_creator_restore"
			}
			result.Files = append(result.Files, SessionFileOutcome{ThreadID: c.entry.ThreadID, RolloutID: c.entry.RolloutID, Path: c.path, Status: "would_change", Reason: reason})
		}
		if opts.BackupID != "" {
			result.BackupID = strings.TrimSpace(opts.BackupID)
		} else if len(plan.candidates) > 0 {
			ids := map[string]bool{}
			for _, c := range plan.candidates {
				ids[c.manifest.BackupID] = true
			}
			for id := range ids {
				result.BackupIDs = append(result.BackupIDs, id)
			}
			sort.Strings(result.BackupIDs)
			if len(result.BackupIDs) == 1 {
				result.BackupID = result.BackupIDs[0]
			}
		}
		if plan.blocker != "" {
			result.Blocked = true
			result.BlockReason = plan.blocker
			result.Warnings = append(result.Warnings, plan.blocker)
		}
		return result, nil
	}
	if plan.blocker != "" {
		return result, fmt.Errorf("%s", plan.blocker)
	}
	if len(plan.candidates) == 0 && result.PendingRecovery == 0 {
		if result.Failed > 0 {
			return result, fmt.Errorf("%s", i18n.T("codex.error.backup_manifest_failed", result.Failed))
		}
		return result, nil
	}
	if (len(plan.candidates) > 0 || result.PendingRecovery > 0) && !opts.Yes {
		if m.IsTTY == nil || !m.IsTTY() {
			return result, errors.New(i18n.T("codex.error.session_yes_required"))
		}
		ok, err := m.confirmSessionAction("restore", &sessionPlan{entries: make([]*sessionPlanEntry, len(plan.candidates))}, result.PendingRecovery)
		if err != nil {
			return result, err
		}
		if !ok {
			result.Canceled = true
			return result, nil
		}
	}
	err = m.executeRestoreLocked(ctx, opts, &result)
	if err != nil {
		return result, err
	}
	if result.Failed > 0 {
		return result, fmt.Errorf("%s", i18n.T("codex.error.backup_manifest_failed", result.Failed))
	}
	return result, nil
}

func (m *Manager) executeRestoreLocked(ctx context.Context, opts SessionOptions, result *SessionOperationResult) error {
	bstore := newSessionBackupStore(m.Store)
	return m.Store.WithLock(func() error {
		restartDaemon := false
		defer func() {
			if restartDaemon {
				if err := m.DaemonStart(ctx); err != nil {
					result.Warnings = append(result.Warnings, i18n.T("output.codex.switch.daemon_restart_failed", err.Error()))
				}
			}
		}()
		if err := m.prepareExclusiveSessionAccess(ctx, result, &restartDaemon); err != nil {
			return err
		}
		if mlock, err := lockfile.TryAcquire(filepath.Join(m.CodexHome, ".tmp", "rollout-maintenance.lock")); err != nil {
			if errors.Is(err, lockfile.ErrLocked) {
				return errors.New(i18n.T("codex.error.maintenance_lock_busy"))
			}
			return err
		} else {
			defer func() { _ = mlock.Release() }()
		}
		pending, err := m.recoverPendingBackupsLocked(bstore, result)
		if err != nil {
			return err
		}
		result.PendingRecovery = pending
		fresh, err := m.planRestore(opts)
		if err != nil {
			return err
		}
		oldWarnings := append([]string(nil), result.Warnings...)
		oldNotes := append([]string(nil), result.Notes...)
		freshResult := fresh.result
		freshResult.DryRun = false
		freshResult.PendingRecovery = pending
		freshResult.Warnings = mergeStrings(freshResult.Warnings, oldWarnings)
		freshResult.Notes = mergeStrings(freshResult.Notes, oldNotes)
		if opts.BackupID != "" {
			freshResult.BackupID = strings.TrimSpace(opts.BackupID)
		}
		*result = freshResult
		if fresh.blocker != "" {
			return fmt.Errorf("%s", fresh.blocker)
		}
		if len(fresh.candidates) == 0 {
			return nil
		}

		locks := newThreadLockSet()
		defer locks.release()
		active := make([]*restoreCandidate, 0, len(fresh.candidates))
		for _, c := range fresh.candidates {
			if err := locks.acquire(m.CodexHome, c.entry.ThreadID); err != nil {
				if errors.Is(err, lockfile.ErrLocked) {
					addOutcome(result, SessionFileOutcome{ThreadID: c.entry.ThreadID, RolloutID: c.entry.RolloutID, Path: c.path, Status: "skipped", Reason: "writer_lock_busy"}, 1, 0)
					continue
				}
				addOutcome(result, SessionFileOutcome{ThreadID: c.entry.ThreadID, RolloutID: c.entry.RolloutID, Path: c.path, Status: "failed", Reason: "writer_lock_error"}, 0, 1)
				result.Warnings = append(result.Warnings, i18n.T("codex.warning.writer_lock_failed", c.entry.ThreadID, err))
				continue
			}
			active = append(active, c)
		}
		if len(active) == 0 {
			return nil
		}

		restored := make([]*restoreCandidate, 0, len(active))
		for _, c := range active {
			info, line, hash, err := inspectSessionFirstLine(c.path)
			if err != nil {
				addOutcome(result, SessionFileOutcome{ThreadID: c.entry.ThreadID, RolloutID: c.entry.RolloutID, Path: c.path, Status: "skipped", Reason: "conflict_path"}, 1, 0)
				continue
			}
			if c.curInfo != nil && (!info.ModTime().Equal(c.curModTime) || info.Size() != c.curSize || info.Mode().Perm() != c.curMode.Perm() || !os.SameFile(c.curInfo, info)) {
				addOutcome(result, SessionFileOutcome{ThreadID: c.entry.ThreadID, RolloutID: c.entry.RolloutID, Path: c.path, Status: "skipped", Reason: "conflict_modified"}, 1, 0)
				continue
			}
			if c.needsFile {
				if hash != c.entry.ModifiedSHA256 || len(line) != c.entry.ModifiedLength || len(line) != len(c.originalLine) {
					addOutcome(result, SessionFileOutcome{ThreadID: c.entry.ThreadID, RolloutID: c.entry.RolloutID, Path: c.path, Status: "skipped", Reason: "conflict_modified"}, 1, 0)
					continue
				}
				if err := replaceFirstLineVerified(c.path, c.originalLine, c.entry.ModifiedSHA256, c.entry.ModifiedLength); err != nil {
					addOutcome(result, SessionFileOutcome{ThreadID: c.entry.ThreadID, RolloutID: c.entry.RolloutID, Path: c.path, Status: "skipped", Reason: "conflict_modified"}, 1, 0)
					result.Warnings = append(result.Warnings, err.Error())
					continue
				}
				c.written = true
			}
			restored = append(restored, c)
		}
		if len(restored) == 0 {
			return nil
		}

		recs := make([]CreatorRecord, 0)
		seenRecs := map[string]bool{}
		for _, c := range restored {
			if c.needsDB && c.dbOld != nil && c.dbOld.hasValue() && !seenRecs[c.entry.ThreadID] {
				seenRecs[c.entry.ThreadID] = true
				recs = append(recs, *c.dbOld)
			}
		}
		if len(recs) > 0 {
			if _, exists, err := fileExistsRegular(m.stateDBPath()); err == nil && exists {
				runner := m.sqliteRunner()
				if runner == nil || !runner.Available() {
					m.rollbackRestoredFiles(restored)
					return errors.New(i18n.T("codex.error.sqlite_unavailable"))
				}
				if err := restoreCreatorRows(runner, m.stateDBPath(), recs); err != nil {
					m.rollbackRestoredFiles(restored)
					return err
				}
				for _, c := range restored {
					if c.needsDB {
						c.dbRestored = true
					}
				}
				result.SQLiteRestored = len(recs)
			} else if err != nil {
				m.rollbackRestoredFiles(restored)
				return err
			} else {
				m.rollbackRestoredFiles(restored)
				return errors.New(i18n.T("codex.error.sqlite_state_missing"))
			}
		}

		now := m.Now().UTC()
		marksByManifest := map[string]map[int]bool{}
		markEntry := func(ref restoreRef) {
			if ref.manifest == nil || ref.entryIndex < 0 || ref.entryIndex >= len(ref.manifest.Entries) {
				return
			}
			if marksByManifest[ref.manifest.BackupID] == nil {
				marksByManifest[ref.manifest.BackupID] = map[int]bool{}
			}
			marksByManifest[ref.manifest.BackupID][ref.entryIndex] = true
		}
		for _, c := range restored {
			if !c.written && !c.dbRestored && !c.markOnly {
				continue
			}
			if c.written || c.dbRestored {
				result.Changed++
				reason := "restored"
				if !c.written && c.dbRestored {
					reason = "sqlite_creator_restore"
				}
				result.Files = append(result.Files, SessionFileOutcome{ThreadID: c.entry.ThreadID, RolloutID: c.entry.RolloutID, Path: c.path, Status: "changed", Reason: reason})
			}
			markEntry(restoreRef{manifest: c.manifest, entryIndex: c.entryIndex})
			for _, rel := range c.related {
				markEntry(rel)
			}
		}
		backupIDs := make([]string, 0, len(marksByManifest))
		for _, man := range fresh.manifests {
			marks := marksByManifest[man.BackupID]
			if len(marks) == 0 {
				continue
			}
			backupIDs = append(backupIDs, man.BackupID)
			idxs := make([]int, 0, len(marks))
			for idx := range marks {
				idxs = append(idxs, idx)
			}
			sort.Ints(idxs)
			events := make([]SessionJournalEntry, 0, len(idxs))
			for _, idx := range idxs {
				restoredAt := now
				man.Entries[idx].RestoredAt = &restoredAt
				entry := man.Entries[idx]
				events = append(events, SessionJournalEntry{
					Event:          "restored",
					BackupID:       man.BackupID,
					ThreadID:       entry.ThreadID,
					RolloutID:      entry.RolloutID,
					Path:           entry.Path,
					Phase:          man.Phase,
					Timestamp:      now,
					ToolVersion:    man.ToolVersion,
					OriginalLength: entry.OriginalLength,
					OriginalSHA256: entry.OriginalSHA256,
					ModifiedLength: entry.ModifiedLength,
					ModifiedSHA256: entry.ModifiedSHA256,
				})
			}
			man.UpdatedAt = now
			if err := bstore.writeManifest(man); err != nil {
				return err
			}
			if err := bstore.appendJournalBatch(events); err != nil {
				return err
			}
		}
		sort.Strings(backupIDs)
		result.BackupIDs = backupIDs
		if len(backupIDs) == 1 {
			result.BackupID = backupIDs[0]
		} else if opts.BackupID != "" {
			result.BackupID = strings.TrimSpace(opts.BackupID)
		}
		return nil
	})
}

func (m *Manager) rollbackRestoredFiles(cands []*restoreCandidate) {
	for _, c := range cands {
		if !c.written {
			continue
		}
		orig := c.originalLine
		meta, err := parseSessionMetaRaw(orig)
		if err != nil {
			continue
		}
		modified, changed, err := buildCleanedFirstLine(orig, meta)
		if err != nil || !changed || firstLineHash(modified) != c.entry.ModifiedSHA256 || len(modified) != c.entry.ModifiedLength {
			continue
		}
		_ = replaceFirstLineVerified(c.path, modified, c.entry.OriginalSHA256, c.entry.OriginalLength)
	}
}

// ---- status ----

// SessionsStatus collects read-only rollout/session maintenance state.
func (m *Manager) SessionsStatus(ctx context.Context) SessionsStatus {
	m.ensureDefaults()
	if ctx == nil {
		ctx = context.Background()
	}
	rep := SessionsStatus{CodexHome: m.CodexHome, SQLiteCreatorRows: 0}
	scan := ScanSessions(m.CodexHome)
	rep.Total = len(scan.Sessions)
	rep.SkippedSymlinks = scan.SkippedSymlinks
	rep.Warnings = append(rep.Warnings, scan.Warnings...)
	for _, sf := range scan.Sessions {
		if sf.Err != "" {
			rep.Invalid++
			continue
		}
		if sf.Meta.AccountScoped {
			rep.Scoped++
		} else {
			rep.Unscoped++
		}
		if sf.Meta.HasCreator() {
			rep.CreatorFields++
		}
		if sf.Legacy {
			rep.LegacyModified++
		}
	}
	for _, u := range scan.Unsupported {
		switch {
		case strings.HasPrefix(u.Kind, "archived"):
			rep.UnsupportedArchived++
		case u.Kind == "zstd":
			rep.UnsupportedZstd++
		}
	}
	if enabled, err := resumeAccountCheckEnabled(m.CodexHome); err != nil {
		rep.Warnings = append(rep.Warnings, i18n.T("codex.warning.resume_check_unreadable", err))
	} else {
		rep.ResumeAccountCheck = enabled
	}
	runner := m.sqliteRunner()
	rep.SQLiteAvailable = runner != nil && runner.Available()
	var historyOffsets map[string]int64
	statePath := m.stateDBPath()
	if _, exists, err := fileExistsRegular(statePath); err != nil {
		rep.Warnings = append(rep.Warnings, i18n.T("codex.warning.sqlite_unreadable", err))
	} else if exists {
		if !rep.SQLiteAvailable {
			rep.SQLiteCreatorRows = -1
			rep.Warnings = append(rep.Warnings, i18n.T("codex.warning.sqlite_unavailable"))
		} else if schema, err := readThreadsSchema(runner, statePath); err != nil {
			rep.SQLiteCreatorRows = -1
			rep.Warnings = append(rep.Warnings, i18n.T("codex.warning.sqlite_read_failed", err))
		} else if !schema.hasTable || !schema.hasID || schema.hasPartialCreator {
			rep.SQLiteCreatorRows = -1
			rep.Warnings = append(rep.Warnings, i18n.T("codex.warning.sqlite_schema_unsupported"))
		} else if !schema.hasCreatorCol {
			rep.Warnings = append(rep.Warnings, i18n.T("codex.warning.sqlite_legacy_schema"))
		} else if schema.hasStateCols {
			if n, err := countCreatorRows(runner, statePath); err != nil {
				rep.SQLiteCreatorRows = -1
				rep.Warnings = append(rep.Warnings, i18n.T("codex.warning.sqlite_read_failed", err))
			} else {
				rep.SQLiteCreatorRows = n
			}
		}
	}
	historyPath := m.threadHistoryDBPath()
	if _, exists, err := fileExistsRegular(historyPath); err == nil && exists {
		rep.ThreadHistoryPresent = true
		if rep.SQLiteAvailable {
			offsets, err := readThreadHistoryOffsets(runner, historyPath)
			if err != nil {
				rep.Warnings = append(rep.Warnings, i18n.T("codex.warning.thread_history_unreadable", err))
			} else {
				historyOffsets = offsets
			}
		} else {
			rep.Warnings = append(rep.Warnings, i18n.T("codex.warning.sqlite_unavailable"))
		}
	}
	for _, sf := range scan.Sessions {
		if sf.Err != "" || !sf.Legacy {
			continue
		}
		if sf.Meta.HistoryMode == "paginated" || historyOffsets[sf.Meta.ThreadID] > 0 {
			rep.ProjectionRisk++
		}
	}
	rep.Daemon = DaemonUnknown
	if state, err := m.DaemonState(ctx); err == nil {
		rep.Daemon = state
	} else {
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
	if rep.Processes == nil {
		rep.Processes = []RunningProcess{}
	}
	bs := newSessionBackupStore(m.Store)
	if bs != nil {
		sum, notes := bs.summary()
		rep.Backups = sum
		rep.PendingRecovery = sum.Pending
		rep.Warnings = append(rep.Warnings, notes...)
	}
	rep.LegacyBackupPresent, rep.LegacyBackupEntries = legacyUnscopeBackupInfo(m.CodexHome)
	if rep.Warnings == nil {
		rep.Warnings = []string{}
	}
	return rep
}
