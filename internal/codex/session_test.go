package codex

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/lockfile"
)

func boolPtr(v bool) *bool { return &v }

func sessionLine(threadID string, scoped *bool, creator bool, historyMode, baseInstructions, ending string) []byte {
	var b strings.Builder
	b.WriteString(`{"timestamp":"2026-12-16T10:00:00Z","type":"session_meta","payload":{"id":"` + threadID +
		`","session_id":"` + threadID + `","cwd":"/tmp","originator":"cli","cli_version":"0.177.4","source":"cli","model_provider":"openai","base_instructions":"` + baseInstructions + `"`)
	if scoped != nil {
		if *scoped {
			b.WriteString(`,"account_scoped":true`)
		} else {
			b.WriteString(`,"account_scoped":false`)
		}
	}
	if creator {
		b.WriteString(`,"creator_user_id":"user-` + threadID + `","creator_account_id":"acct-` + threadID + `"`)
	}
	if historyMode != "" {
		b.WriteString(`,"history_mode":"` + historyMode + `"`)
	}
	b.WriteString("}}" + ending)
	return []byte(b.String())
}

func writeRollout(t *testing.T, m *Manager, threadID string, firstLine []byte, rest string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(m.CodexHome, "sessions", "2026", "12", "16",
		"rollout-2026-12-16T10-00-00-"+threadID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	data := append(append([]byte(nil), firstLine...), []byte(rest)...)
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func readThreadHistoryHash(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func requireSQLite(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("sqlite3")
	if err != nil {
		t.Skip("sqlite3 CLI not installed")
	}
	return bin
}

func runSQLite(t *testing.T, dbPath, sql string) string {
	t.Helper()
	bin := requireSQLite(t)
	cmd := exec.Command(bin, "-batch", "-bail", dbPath)
	cmd.Stdin = strings.NewReader(sql)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sqlite3 failed: %v\n%s\nSQL:\n%s", err, out, sql)
	}
	return strings.TrimSpace(string(out))
}

func sqliteJSON(t *testing.T, dbPath, sql string) string {
	t.Helper()
	bin := requireSQLite(t)
	out, err := exec.Command(bin, "-batch", "-readonly", "-json", dbPath, sql).Output()
	if err != nil {
		t.Fatalf("sqlite3 query failed: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func createCreatorStateDB(t *testing.T, path string, rows map[string][2]string) {
	t.Helper()
	runSQLite(t, path, "CREATE TABLE threads(id TEXT PRIMARY KEY, rollout_path TEXT NOT NULL, creator_user_id TEXT, creator_account_id TEXT);\n")
	for id, vals := range rows {
		sql := fmt.Sprintf("INSERT INTO threads VALUES('%s','rollout-%s.jsonl','%s','%s');\n", id, id, vals[0], vals[1])
		runSQLite(t, path, sql)
	}
}

func TestBuildCleanedFirstLinePreservesBytesAndLength(t *testing.T) {
	cases := []struct {
		name    string
		base    string
		ending  string
		scoped  *bool
		creator bool
	}{
		{"unicode-escape", `h\u00e9llo \"quote\" \\slash`, "\n", boolPtr(true), true},
		{"crlf", `line`, "\r\n", boolPtr(true), true},
		{"no-newline", `line`, "", boolPtr(true), true},
		{"legacy-false", `legacy`, "\n", boolPtr(false), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			line := sessionLine("thread-1", tc.scoped, tc.creator, "paginated", tc.base, tc.ending)
			meta, err := parseSessionMetaRaw(line)
			if err != nil {
				t.Fatalf("parse meta: %v", err)
			}
			cleaned, changed, err := buildCleanedFirstLine(line, meta)
			if err != nil || !changed {
				t.Fatalf("build cleaned: changed=%v err=%v", changed, err)
			}
			if len(cleaned) != len(line) {
				t.Fatalf("length changed: got %d want %d", len(cleaned), len(line))
			}
			if !strings.HasSuffix(string(cleaned), tc.ending) {
				t.Fatalf("line ending changed: %q", cleaned[len(cleaned)-4:])
			}
			if tc.ending == "" && strings.HasSuffix(string(cleaned), "\n") {
				t.Fatal("added newline to no-newline line")
			}
			if !strings.Contains(string(cleaned), tc.base) {
				t.Fatalf("untouched base_instructions bytes changed: %q", cleaned)
			}
			parsed, err := parseSessionMetaRaw(cleaned)
			if err != nil {
				t.Fatalf("cleaned line not parseable: %v", err)
			}
			if parsed.ThreadID != "thread-1" || parsed.ScopedPresent || parsed.HasCreator() {
				t.Fatalf("unexpected cleaned metadata: %+v", parsed)
			}
			if !json.Valid(cleaned) && tc.ending == "" {
				t.Fatalf("cleaned line is not valid JSON with trailing spaces: %q", cleaned)
			}
			// Already clean line must be skipped (no change).
			again, changedAgain, err := buildCleanedFirstLine(cleaned, parsed)
			if err != nil || changedAgain || string(again) != string(cleaned) {
				t.Fatalf("cleaned line is not idempotent: changed=%v err=%v", changedAgain, err)
			}
		})
	}
}

func TestBuildCleanedFirstLineLargeInstructions(t *testing.T) {
	base := strings.Repeat(`a\u0041b`, 40000)
	line := sessionLine("thread-large", boolPtr(true), true, "", base, "\n")
	if len(line) < 128*1024 {
		t.Fatalf("test line unexpectedly short: %d", len(line))
	}
	meta, err := parseSessionMetaRaw(line)
	if err != nil {
		t.Fatal(err)
	}
	cleaned, changed, err := buildCleanedFirstLine(line, meta)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if len(cleaned) != len(line) {
		t.Fatalf("large line length changed: %d != %d", len(cleaned), len(line))
	}
	if !strings.Contains(string(cleaned), `a\u0041b`) {
		t.Fatal("escaped unicode sequence was reserialized")
	}
}

func TestUnscopeDryRunAndApplyIdempotentWithSQLite(t *testing.T) {
	requireSQLite(t)
	m := newTestManager(t)
	origA := sessionLine("tid-a", boolPtr(true), true, "paginated", `h\u00e9llo`, "\n")
	restA := "{\"type\":\"response_item\",\"payload\":{\"text\":\"second line\"}}\n"
	pathA := writeRollout(t, m, "tid-a", origA, restA, 0640)
	origB := sessionLine("tid-b", nil, false, "", "clean", "\n")
	pathB := writeRollout(t, m, "tid-b", origB, "rest-b\n", 0600)
	emptyPath := writeRollout(t, m, "tid-empty", nil, "", 0600)
	badPath := writeRollout(t, m, "tid-bad", []byte("{not json\n"), "", 0600)
	nonMeta := writeRollout(t, m, "tid-nonmeta", []byte("{\"type\":\"other\"}\n"), "", 0600)

	statePath := m.stateDBPath()
	createCreatorStateDB(t, statePath, map[string][2]string{
		"tid-a":     {"user-a", "acct-a"},
		"tid-other": {"user-o", "acct-o"},
	})
	historyPath := m.threadHistoryDBPath()
	runSQLite(t, historyPath, "CREATE TABLE thread_history_projection_state(thread_id TEXT PRIMARY KEY, next_rollout_byte_offset INTEGER NOT NULL, next_rollout_ordinal INTEGER NOT NULL); INSERT INTO thread_history_projection_state VALUES('tid-a',123,1);")
	historyHash := readThreadHistoryHash(t, historyPath)
	stateBefore, _ := os.ReadFile(statePath)
	origAllA, _ := os.ReadFile(pathA)
	origAllB, _ := os.ReadFile(pathB)

	// Status is read-only and reports counts.
	st := m.SessionsStatus(context.Background())
	if st.Total != 5 || st.Scoped != 1 || st.Unscoped != 1 || st.Invalid != 3 {
		t.Fatalf("status counts = %+v", st)
	}
	if st.CreatorFields != 1 || st.SQLiteCreatorRows != 2 || !st.ThreadHistoryPresent || st.ProjectionRisk != 0 {
		t.Fatalf("status details = %+v", st)
	}
	if st.Backups.Total != 0 || st.LegacyModified != 0 || st.ResumeAccountCheck {
		t.Fatalf("status unexpected = %+v", st)
	}
	if _, err := os.Stat(filepath.Join(m.Store.Root, "session-backups")); !os.IsNotExist(err) {
		t.Fatalf("status created backup directory: %v", err)
	}

	// Dry-run must not write anything.
	dry, err := m.UnscopeSessions(context.Background(), SessionOptions{DryRun: true, All: true})
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if !dry.DryRun || dry.WouldChange != 1 || dry.Changed != 0 || dry.Failed != 0 || dry.Skipped < 3 {
		t.Fatalf("dry result = %+v", dry)
	}
	if _, err := os.Stat(filepath.Join(m.Store.Root, "session-backups")); !os.IsNotExist(err) {
		t.Fatalf("dry-run created backup directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(m.CodexHome, ".tmp")); !os.IsNotExist(err) {
		t.Fatalf("dry-run created .tmp: %v", err)
	}
	if got, _ := os.ReadFile(pathA); string(got) != string(origAllA) {
		t.Fatal("dry-run modified session A")
	}
	if got, _ := os.ReadFile(statePath); string(got) != string(stateBefore) {
		t.Fatal("dry-run modified state DB")
	}

	// Non-TTY without --yes must fail without writing.
	if _, err := m.UnscopeSessions(context.Background(), SessionOptions{All: true}); err == nil {
		t.Fatal("expected non-interactive --yes error")
	}
	if got, _ := os.ReadFile(pathA); string(got) != string(origAllA) {
		t.Fatal("non-interactive refusal modified session A")
	}

	res, err := m.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil {
		t.Fatalf("unscope: %v", err)
	}
	if res.Changed != 1 || res.Failed != 0 || res.BackupID == "" || res.SQLiteCleared != 1 {
		t.Fatalf("unscope result = %+v", res)
	}
	if res.Skipped < 4 { // already unscoped + empty + bad + nonmeta
		t.Fatalf("expected skipped invalid/clean files, got %+v", res)
	}
	gotA, err := os.ReadFile(pathA)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotA) != len(origAllA) {
		t.Fatalf("file size changed: %d != %d", len(gotA), len(origAllA))
	}
	firstLineLen := len(origA)
	if string(gotA[firstLineLen:]) != restA {
		t.Fatal("rest of file A changed")
	}
	if strings.Contains(string(gotA[:firstLineLen]), "account_scoped") ||
		strings.Contains(string(gotA[:firstLineLen]), "creator_user_id") ||
		strings.Contains(string(gotA[:firstLineLen]), "creator_account_id") {
		t.Fatalf("first line still has scoping fields: %q", gotA[:firstLineLen])
	}
	if !strings.HasSuffix(string(gotA[:firstLineLen]), "\n") {
		t.Fatal("newline ending lost")
	}
	if runtime.GOOS != "windows" {
		info, _ := os.Stat(pathA)
		if info.Mode().Perm() != 0640 {
			t.Fatalf("mode not preserved: %v", info.Mode().Perm())
		}
	}
	if gotB, _ := os.ReadFile(pathB); string(gotB) != string(origAllB) {
		t.Fatal("already clean session B changed")
	}
	if _, _ = os.ReadFile(emptyPath); false {
		t.Fatal("unreachable")
	}
	if got, _ := os.ReadFile(badPath); string(got) != "{not json\n" {
		t.Fatal("invalid session file changed")
	}
	if got, _ := os.ReadFile(nonMeta); string(got) != "{\"type\":\"other\"}\n" {
		t.Fatal("non-session_meta file changed")
	}
	// SQLite: only tid-a cleared, other row preserved.
	rowsJSON := sqliteJSON(t, statePath, "SELECT id, creator_user_id, creator_account_id FROM threads ORDER BY id;")
	if !strings.Contains(rowsJSON, `"creator_user_id":null`) || !strings.Contains(rowsJSON, `"creator_account_id":null`) {
		t.Fatalf("tid-a creators not cleared: %s", rowsJSON)
	}
	if !strings.Contains(rowsJSON, `"user-o"`) || !strings.Contains(rowsJSON, `"acct-o"`) {
		t.Fatalf("unrelated creator row changed: %s", rowsJSON)
	}
	if readThreadHistoryHash(t, historyPath) != historyHash {
		t.Fatal("thread_history_1.sqlite was modified")
	}

	// Backup store has one valid manifest with 0600 permissions and journal entries.
	bstore := newSessionBackupStore(m.Store)
	man, err := bstore.readManifest(res.BackupID)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if man.Phase != phaseCommitted || len(man.Entries) != 1 || man.SchemaVersion != sessionBackupSchemaVersion {
		t.Fatalf("manifest = %+v", man)
	}
	if man.Entries[0].OriginalLength != man.Entries[0].ModifiedLength || len(man.Entries[0].OriginalFirstLine) == 0 {
		t.Fatalf("manifest entry length fields = %+v", man.Entries[0])
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(bstore.root); info.Mode().Perm() != 0700 {
			t.Fatalf("backup root mode = %v", info.Mode().Perm())
		}
		if info, _ := os.Stat(filepath.Join(bstore.manifestsDir(), res.BackupID+".json")); info.Mode().Perm() != 0600 {
			t.Fatalf("manifest mode = %v", info.Mode().Perm())
		}
	}
	journal, err := os.ReadFile(bstore.journalPath())
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(journal)), "\n") {
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("journal line invalid: %v\n%s", err, line)
		}
		if ev["schema_version"] == nil || ev["backup_id"] == nil {
			t.Fatalf("journal missing fields: %s", line)
		}
	}

	// Second run is idempotent: no changes, no new backup.
	res2, err := m.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil {
		t.Fatalf("second unscope: %v", err)
	}
	if res2.Changed != 0 || res2.BackupID != "" {
		t.Fatalf("second unscope was not idempotent: %+v", res2)
	}
	sum, _ := bstore.summary()
	if sum.Total != 1 {
		t.Fatalf("second run created another backup: %+v", sum)
	}

	// Restore returns exact original bytes and SQLite creators.
	rest, err := m.RestoreSessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if rest.Changed != 1 || rest.SQLiteRestored != 1 || rest.BackupID != res.BackupID {
		t.Fatalf("restore result = %+v", rest)
	}
	if got, _ := os.ReadFile(pathA); string(got) != string(origAllA) {
		t.Fatal("restored file A differs from original")
	}
	rowsAfter := sqliteJSON(t, statePath, "SELECT id, creator_user_id, creator_account_id FROM threads WHERE id='tid-a';")
	if !strings.Contains(rowsAfter, `"user-a"`) || !strings.Contains(rowsAfter, `"acct-a"`) {
		t.Fatalf("SQLite creators not restored: %s", rowsAfter)
	}
	if readThreadHistoryHash(t, historyPath) != historyHash {
		t.Fatal("thread_history_1.sqlite was modified by restore")
	}
	rest2, err := m.RestoreSessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil {
		t.Fatalf("second restore: %v", err)
	}
	if rest2.Changed != 0 {
		t.Fatalf("second restore changed files: %+v", rest2)
	}
}

func TestRestoreConflictsMovedPathAndUnmodified(t *testing.T) {
	m := newTestManager(t)
	orig := sessionLine("tid-r", boolPtr(true), true, "", "base", "\n")
	path := writeRollout(t, m, "tid-r", orig, "rest\n", 0600)
	res, err := m.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil || res.Changed != 1 {
		t.Fatalf("unscope: res=%+v err=%v", res, err)
	}
	modified, _ := os.ReadFile(path)

	// Official tool changed first line -> restore must skip and not overwrite.
	official := []byte(`{"timestamp":"x","type":"session_meta","payload":{"id":"tid-r","session_id":"tid-r","cwd":"/tmp","originator":"cli","cli_version":"0.178.0","source":"cli","model_provider":"openai","account_scoped":false,"forked":true}}` + "\n")
	if err := os.WriteFile(path, append(official, []byte("rest\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	conflict, err := m.RestoreSessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil {
		t.Fatalf("restore conflict returned error: %v", err)
	}
	if conflict.Changed != 0 || conflict.Skipped != 1 {
		t.Fatalf("conflict result = %+v", conflict)
	}
	if got, _ := os.ReadFile(path); string(got) != string(official)+"rest\n" {
		t.Fatal("conflicting file was overwritten")
	}
	// Put original bytes back and test TU-unmodified file is not overwritten.
	if err := os.WriteFile(path, orig, 0600); err != nil {
		t.Fatal(err)
	}
	_ = modified
	unchanged, err := m.RestoreSessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil {
		t.Fatalf("restore unchanged: %v", err)
	}
	if unchanged.Changed != 0 || unchanged.Skipped != 1 {
		t.Fatalf("unchanged result = %+v", unchanged)
	}
	if got, _ := os.ReadFile(path); string(got) != string(orig) {
		t.Fatal("TU-unmodified file was overwritten")
	}

	// Path moved: restore locates the rollout by thread ID.
	orig2 := sessionLine("tid-move", boolPtr(true), true, "", "move", "\n")
	oldPath := writeRollout(t, m, "tid-move", orig2, "tail\n", 0600)
	if _, err := m.UnscopeSessions(context.Background(), SessionOptions{Sessions: []string{"tid-move"}, Yes: true}); err != nil {
		t.Fatal(err)
	}
	newPath := filepath.Join(m.CodexHome, "sessions", "moved", "rollout-2026-12-16T11-00-00-tid-move.jsonl")
	if err := os.MkdirAll(filepath.Dir(newPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		t.Fatal(err)
	}
	moved, err := m.RestoreSessions(context.Background(), SessionOptions{Sessions: []string{"tid-move"}, Yes: true})
	if err != nil {
		t.Fatalf("restore moved: %v", err)
	}
	if moved.Changed != 1 {
		t.Fatalf("moved restore result = %+v", moved)
	}
	if got, _ := os.ReadFile(newPath); string(got) != string(orig2)+"tail\n" {
		t.Fatal("moved file not restored")
	}
	// Duplicate/missing path conflict when old path is gone and no active rollout matches.
	goneID := "22222222-2222-2222-2222-222222222222"
	orig3 := sessionLine(goneID, boolPtr(true), true, "", "gone", "\n")
	gonePath := writeRollout(t, m, goneID, orig3, "x\n", 0600)
	if _, err := m.UnscopeSessions(context.Background(), SessionOptions{Sessions: []string{goneID}, Yes: true}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gonePath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.CodexHome, "sessions", "rollout-2026-12-16T12-00-00-"+goneID+".jsonl.zst"), []byte("compressed"), 0600); err != nil {
		t.Fatal(err)
	}
	gone, err := m.RestoreSessions(context.Background(), SessionOptions{Sessions: []string{goneID}, Yes: true})
	if err != nil {
		t.Fatalf("restore gone: %v", err)
	}
	if gone.Changed != 0 || gone.Skipped != 1 || gone.Unsupported != 1 {
		t.Fatalf("gone result = %+v", gone)
	}
}

func TestSessionLockingProcessesAndChangedFile(t *testing.T) {
	m := newTestManager(t)
	orig := sessionLine("tid-lock", boolPtr(true), true, "", "lock", "\n")
	path := writeRollout(t, m, "tid-lock", orig, "", 0600)
	origBytes, _ := os.ReadFile(path)

	// Running foreground process refuses.
	m.Processes = func() ([]RunningProcess, error) {
		return []RunningProcess{{PID: 42, Command: "codex"}}, nil
	}
	if _, err := m.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true}); err == nil {
		t.Fatal("expected refusal with running Codex process")
	}
	if got, _ := os.ReadFile(path); string(got) != string(origBytes) {
		t.Fatal("process refusal modified file")
	}
	m.Processes = func() ([]RunningProcess, error) { return nil, nil }

	// Daemon is stopped before writing and restarted afterwards.
	daemonRunning := true
	stopped, started := 0, 0
	m.DaemonStatus = func(context.Context) (DaemonState, error) {
		if daemonRunning {
			return DaemonRunning, nil
		}
		return DaemonStopped, nil
	}
	m.DaemonStop = func(context.Context) error { daemonRunning = false; stopped++; return nil }
	m.DaemonStart = func(context.Context) error { daemonRunning = true; started++; return nil }
	res, err := m.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil || res.Changed != 1 || stopped != 1 || started != 1 || !daemonRunning {
		t.Fatalf("daemon handling: res=%+v err=%v stopped=%d started=%d running=%v", res, err, stopped, started, daemonRunning)
	}

	// Per-thread official writer lock held -> skip file.
	m2 := newTestManager(t)
	origBusy := sessionLine("tid-busy", boolPtr(true), true, "", "busy", "\n")
	path2 := writeRollout(t, m2, "tid-busy", origBusy, "", 0600)
	lockPath := filepath.Join(m2.CodexHome, "thread-writer-locks", "tid-busy.lock")
	lk, err := lockfile.Acquire(lockPath, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	res, err = m2.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil {
		t.Fatalf("writer lock skip returned error: %v", err)
	}
	if res.Changed != 0 || res.Skipped != 1 || res.BackupID != "" {
		t.Fatalf("writer lock result = %+v", res)
	}
	if got, _ := os.ReadFile(path2); string(got) != string(origBusy) {
		t.Fatal("writer-locked file changed")
	}
	_ = lk.Release()
	res, err = m2.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil || res.Changed != 1 {
		t.Fatalf("unscope after releasing writer lock: res=%+v err=%v", res, err)
	}

	// Official maintenance lock held -> refuse without changes.
	m3 := newTestManager(t)
	path3 := writeRollout(t, m3, "tid-maint", orig, "", 0600)
	mlk, err := lockfile.Acquire(filepath.Join(m3.CodexHome, ".tmp", "rollout-maintenance.lock"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m3.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true}); err == nil {
		t.Fatal("expected maintenance lock error")
	}
	if got, _ := os.ReadFile(path3); string(got) != string(orig) {
		t.Fatal("maintenance-lock refusal modified file")
	}
	_ = mlk.Release()

	// File changed after planning -> abort, do not overwrite external change.
	m4 := newTestManager(t)
	pathA := writeRollout(t, m4, "tid-a", sessionLine("tid-a", boolPtr(true), true, "", "a", "\n"), "a-rest\n", 0600)
	pathB := writeRollout(t, m4, "tid-b", sessionLine("tid-b", boolPtr(true), true, "", "b", "\n"), "b-rest\n", 0600)
	m4.beforeSessionReplace = func(p string) {
		if p == pathB {
			data, _ := os.ReadFile(p)
			_ = os.WriteFile(p, append(data, []byte("external-change\n")...), 0600)
		}
	}
	if _, err := m4.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true}); err == nil {
		t.Fatal("expected abort when file changes before replace")
	}
	gotB, _ := os.ReadFile(pathB)
	if !strings.HasSuffix(string(gotB), "external-change\n") {
		t.Fatal("external change to B was overwritten")
	}
	gotA, _ := os.ReadFile(pathA)
	if !strings.HasPrefix(string(gotA), string(sessionLine("tid-a", boolPtr(true), true, "", "a", "\n"))) {
		t.Fatal("first file was not rolled back after second file changed")
	}
}

func TestSQLiteUnavailableBlockedAndExecFailureRollsBack(t *testing.T) {
	i18n.SetLanguage("en")
	defer i18n.SetLanguage("en")

	// State DB exists but sqlite3 unavailable -> dry-run blocked, real run refuses.
	m := newTestManager(t)
	m.SQLite = &fakeSQLite{available: false}
	orig := sessionLine("tid-sql", boolPtr(true), true, "", "sql", "\n")
	path := writeRollout(t, m, "tid-sql", orig, "tail\n", 0600)
	if err := os.WriteFile(filepath.Join(m.CodexHome, "config.toml"), []byte("[features]\ncli_resume_account_check = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	statePath := m.stateDBPath()
	if err := os.WriteFile(statePath, []byte("placeholder"), 0600); err != nil {
		t.Fatal(err)
	}
	dry, err := m.UnscopeSessions(context.Background(), SessionOptions{All: true, DryRun: true})
	if err != nil {
		t.Fatalf("dry-run with unavailable sqlite: %v", err)
	}
	if !dry.Blocked || dry.BlockReason == "" {
		t.Fatalf("expected dry-run blocker, got %+v", dry)
	}
	if _, err := m.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true}); err == nil {
		t.Fatal("expected refusal when state_5.sqlite cleanup cannot complete")
	}
	if got, _ := os.ReadFile(path); string(got) != string(orig)+"tail\n" {
		t.Fatal("sqlite refusal modified session file")
	}

	// Exec failure after file write rolls the file back and marks backup rolled_back.
	m2 := newTestManager(t)
	fake := &fakeSQLite{
		available:   true,
		schemaRows:  `[{"name":"id"},{"name":"creator_user_id"},{"name":"creator_account_id"}]`,
		creatorRows: `[{"id":"tid-sql","creator_user_id":"u","creator_account_id":"a"}]`,
		failClear:   true,
	}
	m2.SQLite = fake
	path2 := writeRollout(t, m2, "tid-sql", orig, "tail\n", 0600)
	if err := os.WriteFile(m2.stateDBPath(), []byte("placeholder"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m2.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true}); err == nil {
		t.Fatal("expected sqlite exec failure")
	}
	if got, _ := os.ReadFile(path2); string(got) != string(orig)+"tail\n" {
		t.Fatal("session file was not rolled back after sqlite failure")
	}
	bstore := newSessionBackupStore(m2.Store)
	mans, _, _, err := bstore.loadManifests()
	if err != nil || len(mans) != 1 || mans[0].Phase != phaseRolledBack {
		t.Fatalf("backup after rollback = %+v err=%v", mans, err)
	}

	// Real sqlite3 transaction rollback via trigger abort.
	requireSQLite(t)
	m3 := newTestManager(t)
	path3 := writeRollout(t, m3, "tid-rb", sessionLine("tid-rb", boolPtr(true), true, "", "rb", "\n"), "tail\n", 0600)
	state3 := m3.stateDBPath()
	runSQLite(t, state3, "CREATE TABLE threads(id TEXT PRIMARY KEY, rollout_path TEXT, creator_user_id TEXT, creator_account_id TEXT); INSERT INTO threads VALUES('tid-rb','r','u-rb','a-rb'); CREATE TRIGGER fail_update BEFORE UPDATE ON threads WHEN NEW.id='tid-rb' BEGIN SELECT RAISE(ABORT,'boom'); END;")
	if _, err := m3.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true}); err == nil {
		t.Fatal("expected real sqlite trigger abort error")
	}
	if got, _ := os.ReadFile(path3); string(got) != string(sessionLine("tid-rb", boolPtr(true), true, "", "rb", "\n"))+"tail\n" {
		t.Fatal("session file was not rolled back after sqlite transaction abort")
	}
	rows := sqliteJSON(t, state3, "SELECT id, creator_user_id, creator_account_id FROM threads;")
	if !strings.Contains(rows, `"u-rb"`) || !strings.Contains(rows, `"a-rb"`) {
		t.Fatalf("sqlite transaction did not roll back: %s", rows)
	}
}

func TestLegacyRepairPreservesLengthAndDetectsOldBackup(t *testing.T) {
	m := newTestManager(t)
	legacy := sessionLine("tid-old", boolPtr(false), true, "paginated", "legacy", "\n")
	rest := "{\"type\":\"response_item\",\"payload\":{\"text\":\"canary-legacy-REST\"}}\n"
	path := writeRollout(t, m, "tid-old", legacy, rest, 0600)
	historyPath := m.threadHistoryDBPath()
	runSQLite(t, historyPath, "CREATE TABLE thread_history_projection_state(thread_id TEXT PRIMARY KEY, next_rollout_byte_offset INTEGER NOT NULL, next_rollout_ordinal INTEGER NOT NULL); INSERT INTO thread_history_projection_state VALUES('tid-old',55,1);")
	historyHash := readThreadHistoryHash(t, historyPath)
	oldBackupPath := filepath.Join(m.CodexHome, "accounts", "unscope-backup.jsonl")
	if err := os.MkdirAll(filepath.Dir(oldBackupPath), 0700); err != nil {
		t.Fatal(err)
	}
	oldEntry, err := json.Marshal(map[string]any{"ts": 1, "path": path, "first_line": "canary-legacy-OLD-BACKUP"})
	if err != nil {
		t.Fatal(err)
	}
	oldBackup := append(oldEntry, '\n')
	if err := os.WriteFile(oldBackupPath, oldBackup, 0600); err != nil {
		t.Fatal(err)
	}
	st := m.SessionsStatus(context.Background())
	if st.LegacyModified != 1 || st.ProjectionRisk != 1 || !st.LegacyBackupPresent || st.LegacyBackupEntries != 1 {
		t.Fatalf("legacy status = %+v", st)
	}
	if _, err := m.RepairLegacySessions(context.Background(), SessionOptions{DryRun: true, All: true}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(legacy)+rest {
		t.Fatal("repair dry-run modified file")
	}
	res, err := m.RepairLegacySessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil {
		t.Fatalf("repair: %v", err)
	}
	if res.Changed != 1 || !res.LegacyBackup || res.BackupID == "" {
		t.Fatalf("repair result = %+v", res)
	}
	got, _ := os.ReadFile(path)
	if len(got) != len(legacy)+len(rest) {
		t.Fatalf("repair changed first line length: got %d want %d", len(got), len(legacy)+len(rest))
	}
	if string(got[len(legacy):]) != rest {
		t.Fatal("repair changed bytes after first line")
	}
	if strings.Contains(string(got[:len(legacy)]), "account_scoped") || strings.Contains(string(got[:len(legacy)]), "creator_") {
		t.Fatalf("legacy fields still present: %q", got[:len(legacy)])
	}
	if readThreadHistoryHash(t, historyPath) != historyHash {
		t.Fatal("repair modified thread_history_1.sqlite")
	}
	if gotOld, _ := os.ReadFile(oldBackupPath); string(gotOld) != string(oldBackup) {
		t.Fatal("repair modified old helper backup")
	}
	st2 := m.SessionsStatus(context.Background())
	if st2.LegacyModified != 0 || st2.CreatorFields != 0 {
		t.Fatalf("status after repair = %+v", st2)
	}
	// Ensure repair output and manifest didn't leak canary plaintext.
	resJSON, _ := json.Marshal(res)
	if strings.Contains(string(resJSON), "canary-legacy") {
		t.Fatalf("canary leaked in repair output: %s", resJSON)
	}
	manifestPath := filepath.Join(newSessionBackupStore(m.Store).manifestsDir(), res.BackupID+".json")
	manifestBytes, _ := os.ReadFile(manifestPath)
	if strings.Contains(string(manifestBytes), "canary-legacy") {
		t.Fatal("canary leaked in backup manifest plaintext")
	}
	// Restore goes back to the legacy-modification state without changing length.
	if _, err := m.RestoreSessions(context.Background(), SessionOptions{All: true, Yes: true}); err != nil {
		t.Fatal(err)
	}
	if gotRestored, _ := os.ReadFile(path); string(gotRestored) != string(legacy)+rest {
		t.Fatal("restore did not return legacy line")
	}
}

func TestSessionConfirmationTTYAndWarning(t *testing.T) {
	oldLang := i18n.GetLanguage()
	defer i18n.SetLanguage(oldLang)
	i18n.SetLanguage("zh")

	m := newTestManager(t)
	orig := sessionLine("tid-confirm", boolPtr(true), true, "", "c", "\n")
	path := writeRollout(t, m, "tid-confirm", orig, "", 0600)
	stderr := m.Stderr.(*strings.Builder)
	m.IsTTY = func() bool { return true }
	m.Stdin = strings.NewReader("no\n")
	res, err := m.UnscopeSessions(context.Background(), SessionOptions{All: true})
	if err != nil {
		t.Fatalf("interactive no: %v", err)
	}
	if !res.Canceled || res.Changed != 0 {
		t.Fatalf("interactive no result = %+v", res)
	}
	if got, _ := os.ReadFile(path); string(got) != string(orig) {
		t.Fatal("declining confirmation modified file")
	}
	if !strings.Contains(stderr.String(), "跨账号会话内容会发送到当前账号 API") {
		t.Fatalf("confirmation did not include cross-account API warning: %q", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(m.Store.Root, "session-backups")); !os.IsNotExist(err) {
		t.Fatal("declined confirmation created backups")
	}

	stderr.Reset()
	m.Stdin = strings.NewReader("yes\n")
	res, err = m.UnscopeSessions(context.Background(), SessionOptions{All: true})
	if err != nil {
		t.Fatalf("interactive yes: %v", err)
	}
	if res.Canceled || res.Changed != 1 || res.BackupID == "" {
		t.Fatalf("interactive yes result = %+v", res)
	}
	if !strings.Contains(stderr.String(), "跨账号会话内容会发送到当前账号 API") {
		t.Fatalf("interactive confirmation warning missing: %q", stderr.String())
	}
}

func TestScanUnsupportedArchivedCompressedAndSymlinks(t *testing.T) {
	m := newTestManager(t)
	valid := writeRollout(t, m, "tid-valid", sessionLine("tid-valid", boolPtr(true), true, "", "v", "\n"), "", 0600)
	zstPath := filepath.Join(m.CodexHome, "sessions", "rollout-2026-12-16T10-00-00-tid-zst.jsonl.zst")
	if err := os.WriteFile(zstPath, []byte("zstd-data"), 0600); err != nil {
		t.Fatal(err)
	}
	archivedDir := filepath.Join(m.CodexHome, "archived_sessions")
	if err := os.MkdirAll(archivedDir, 0700); err != nil {
		t.Fatal(err)
	}
	archivedPath := filepath.Join(archivedDir, "rollout-2026-12-16T10-00-00-tid-arch.jsonl")
	if err := os.WriteFile(archivedPath, sessionLine("tid-arch", boolPtr(true), true, "", "a", "\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// Symlinks are skipped; Windows may not allow creating them without privilege.
	outsideDir := filepath.Join(t.TempDir(), "outside")
	if err := os.MkdirAll(outsideDir, 0700); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outsideDir, "rollout-2026-12-16T10-00-00-tid-sym.jsonl")
	outsideData := sessionLine("tid-sym", boolPtr(true), true, "", "s", "\n")
	if err := os.WriteFile(outsideFile, outsideData, 0600); err != nil {
		t.Fatal(err)
	}
	symlinkMade := os.Symlink(outsideFile, filepath.Join(m.CodexHome, "sessions", "rollout-sym.jsonl")) == nil
	if symlinkMade {
		_ = os.Symlink(outsideDir, filepath.Join(m.CodexHome, "sessions", "linked-dir"))
	}

	st := m.SessionsStatus(context.Background())
	if st.Total != 1 || st.UnsupportedZstd != 1 || st.UnsupportedArchived != 1 {
		t.Fatalf("status unsupported = %+v", st)
	}
	if symlinkMade && st.SkippedSymlinks < 2 {
		t.Fatalf("expected skipped symlinks, got %d", st.SkippedSymlinks)
	}
	res, err := m.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil {
		t.Fatalf("unscope with unsupported: %v", err)
	}
	if res.Changed != 1 || res.Unsupported != 2 || res.Skipped < 2 {
		t.Fatalf("unsupported result = %+v", res)
	}
	if got, _ := os.ReadFile(zstPath); string(got) != "zstd-data" {
		t.Fatal("compressed file changed")
	}
	if got, _ := os.ReadFile(archivedPath); !strings.Contains(string(got), `"account_scoped":true`) {
		t.Fatal("archived file changed")
	}
	if symlinkMade {
		if got, _ := os.ReadFile(outsideFile); string(got) != string(outsideData) {
			t.Fatal("symlink target changed")
		}
	}
	if got, _ := os.ReadFile(valid); strings.Contains(string(got), `"account_scoped"`) {
		t.Fatal("valid file not unscoped")
	}
}

func TestBackupIntegrityAndCrashRecovery(t *testing.T) {
	m := newTestManager(t)
	origA := sessionLine("tid-crash-a", boolPtr(true), true, "", "a", "\n")
	pathA := writeRollout(t, m, "tid-crash-a", origA, "a\n", 0600)
	origB := sessionLine("tid-crash-b", boolPtr(true), true, "", "b", "\n")
	pathB := writeRollout(t, m, "tid-crash-b", origB, "b\n", 0600)

	resA, err := m.UnscopeSessions(context.Background(), SessionOptions{Sessions: []string{"tid-crash-a"}, Yes: true})
	if err != nil || resA.Changed != 1 {
		t.Fatalf("unscope A: res=%+v err=%v", resA, err)
	}
	bstore := newSessionBackupStore(m.Store)
	man, err := bstore.readManifest(resA.BackupID)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a crash after files were written but before commit.
	man.Phase = phaseFilesWriting
	if err := bstore.writeManifest(man); err != nil {
		t.Fatal(err)
	}
	// Run another operation: recovery restores A, then B is unscoped.
	resB, err := m.UnscopeSessions(context.Background(), SessionOptions{Sessions: []string{"tid-crash-b"}, Yes: true})
	if err != nil {
		t.Fatalf("unscope B after crash: %v", err)
	}
	if resB.PendingRecovery != 1 || resB.Changed != 1 {
		t.Fatalf("recovery result = %+v", resB)
	}
	if got, _ := os.ReadFile(pathA); string(got) != string(origA)+"a\n" {
		t.Fatal("pending file A was not restored during recovery")
	}
	if got, _ := os.ReadFile(pathB); strings.Contains(string(got), `"account_scoped"`) {
		t.Fatal("file B was not unscoped after recovery")
	}
	recovered, _ := bstore.readManifest(resA.BackupID)
	if recovered.Phase != phaseRolledBack {
		t.Fatalf("recovered manifest phase = %q", recovered.Phase)
	}

	// Corrupt manifest integrity is detected and restore does not overwrite.
	manPath := filepath.Join(bstore.manifestsDir(), resB.BackupID+".json")
	data, err := os.ReadFile(manPath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(data), `"integrity_sha256": "`, `"integrity_sha256": "0`, 1)
	if tampered == string(data) {
		t.Fatal("failed to tamper manifest")
	}
	if err := os.WriteFile(manPath, []byte(tampered), 0600); err != nil {
		t.Fatal(err)
	}
	beforeTamper, _ := os.ReadFile(pathB)
	if _, err := m.RestoreSessions(context.Background(), SessionOptions{BackupID: resB.BackupID, Yes: true}); err == nil {
		t.Fatal("expected corrupt backup error")
	}
	if got, _ := os.ReadFile(pathB); string(got) != string(beforeTamper) {
		t.Fatal("corrupt backup restore modified file")
	}
	if err := validateBackupManifest(recovered); err != nil {
		t.Fatalf("recovered manifest should still validate: %v", err)
	}

	// Invalid/missing backup ID errors cleanly.
	if _, err := m.RestoreSessions(context.Background(), SessionOptions{BackupID: "no-such-id", Yes: true}); err == nil {
		t.Fatal("expected missing backup error")
	}
	if _, err := m.RestoreSessions(context.Background(), SessionOptions{BackupID: "../escape", Yes: true}); err == nil {
		t.Fatal("expected invalid backup id error")
	}
}

func TestSessionCrashRecoveryRestoresSQLite(t *testing.T) {
	requireSQLite(t)
	m := newTestManager(t)
	origA := sessionLine("tid-dbcrash", boolPtr(true), true, "", "a", "\n")
	pathA := writeRollout(t, m, "tid-dbcrash", origA, "a\n", 0600)
	statePath := m.stateDBPath()
	createCreatorStateDB(t, statePath, map[string][2]string{"tid-dbcrash": {"u-old", "a-old"}})
	resA, err := m.UnscopeSessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil || resA.Changed != 1 || resA.SQLiteCleared != 1 {
		t.Fatalf("unscope: res=%+v err=%v", resA, err)
	}
	bstore := newSessionBackupStore(m.Store)
	man, err := bstore.readManifest(resA.BackupID)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate crash after SQLite update, before commit.
	man.Phase = phaseSQLitePending
	if err := bstore.writeManifest(man); err != nil {
		t.Fatal(err)
	}
	// Trigger recovery via restore --all (no committed backups -> no changes besides recovery).
	rec, err := m.RestoreSessions(context.Background(), SessionOptions{All: true, Yes: true})
	if err != nil {
		t.Fatalf("recovery via restore: %v", err)
	}
	if rec.PendingRecovery != 1 {
		t.Fatalf("expected pending recovery, got %+v", rec)
	}
	if got, _ := os.ReadFile(pathA); string(got) != string(origA)+"a\n" {
		t.Fatal("file not restored during sqlite phase crash recovery")
	}
	rows := sqliteJSON(t, statePath, "SELECT id, creator_user_id, creator_account_id FROM threads;")
	if !strings.Contains(rows, `"u-old"`) || !strings.Contains(rows, `"a-old"`) {
		t.Fatalf("SQLite creator rows not restored during crash recovery: %s", rows)
	}
}

func TestResumeAccountCheckParseAndStatus(t *testing.T) {
	cases := []struct {
		name string
		cfg  string
		want bool
	}{
		{"absent", "", false},
		{"enabled", "[features]\ncli_resume_account_check = true # comment\n", true},
		{"disabled", "[features]\ncli_resume_account_check = false\n", false},
		{"profile-enabled", "[profiles.work.features]\ncli_resume_account_check = true\n", true},
		{"dotted", "features.cli_resume_account_check = true\n", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			if tc.cfg != "" {
				if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(tc.cfg), 0600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := resumeAccountCheckEnabled(home)
			if err != nil || got != tc.want {
				t.Fatalf("resumeAccountCheckEnabled = %v err=%v want %v", got, err, tc.want)
			}
		})
	}
	m := newTestManager(t)
	if err := os.WriteFile(filepath.Join(m.CodexHome, "config.toml"), []byte("[features]\ncli_resume_account_check = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if st := m.SessionsStatus(context.Background()); !st.ResumeAccountCheck {
		t.Fatalf("status did not report resume check enabled: %+v", st)
	}
}

type fakeSQLite struct {
	available   bool
	schemaRows  string
	creatorRows string
	failClear   bool
}

func (f *fakeSQLite) Available() bool { return f.available }

func (f *fakeSQLite) QueryJSON(dbPath, sql string) (string, error) {
	switch {
	case strings.Contains(sql, "PRAGMA table_info"):
		if f.schemaRows == "" {
			return "[]", nil
		}
		return f.schemaRows, nil
	case strings.Contains(sql, "SELECT id, creator_user_id"):
		if f.creatorRows == "" {
			return "[]", nil
		}
		return f.creatorRows, nil
	case strings.Contains(sql, "COUNT(*)"):
		return `[{"n":1}]`, nil
	case strings.Contains(sql, "sqlite_master"):
		return "[]", nil
	default:
		return "[]", nil
	}
}

func (f *fakeSQLite) ExecScript(dbPath, script string) error {
	if f.failClear && strings.Contains(script, "SET creator_user_id = NULL") {
		return errors.New("simulated sqlite failure")
	}
	return nil
}

// Keep base64 imported for future manifest helpers and silence unused import
// if tests are trimmed.
var _ = base64.StdEncoding
