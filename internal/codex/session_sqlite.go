package codex

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/envutil"
)

const (
	stateDBFileName         = "state_5.sqlite"
	threadHistoryDBFileName = "thread_history_1.sqlite"
	sqliteTimeout           = 30 * time.Second
)

// SQLiteRunner is the narrow SQLite surface used by session maintenance.
// The default implementation shells out to the sqlite3 CLI, keeping TU free
// of CGO and large embedded SQLite dependencies.
type SQLiteRunner interface {
	Available() bool
	QueryJSON(dbPath, sql string) (string, error)
	ExecScript(dbPath, script string) error
}

type sqliteCLI struct {
	path string
}

// NewSQLiteCLI resolves the sqlite3 CLI from PATH. If it is missing,
// Available returns false and the session commands report an explicit error
// instead of silently doing a half cleanup.
func NewSQLiteCLI() SQLiteRunner {
	path, _ := exec.LookPath("sqlite3")
	return &sqliteCLI{path: path}
}

func (s *sqliteCLI) Available() bool { return s != nil && s.path != "" }

func copyFileForRead(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func (s *sqliteCLI) runQueryJSON(target, sql string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sqliteTimeout)
	defer cancel()
	// target is always a disposable temporary copy; do not pass -readonly or
	// -nofollow here: macOS /var is a symlink and some system sqlite3 builds
	// reject -nofollow paths under it.
	cmd := exec.CommandContext(ctx, s.path, "-batch", "-json", target, sql)
	cmd.Env = envutil.SanitizedEnv(nil)
	data, err := cmd.Output()
	if err != nil {
		msg := ""
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			msg = strings.TrimSpace(string(exitErr.Stderr))
		}
		if msg == "" {
			msg = err.Error()
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			msg = "sqlite3 query timed out"
		}
		return "", fmt.Errorf("sqlite3 query failed: %s", msg)
	}
	out := strings.TrimSpace(string(data))
	if out == "" {
		return "[]", nil
	}
	return out, nil
}

func (s *sqliteCLI) QueryJSON(dbPath, sql string) (string, error) {
	if !s.Available() {
		return "", errors.New("sqlite3 CLI not found")
	}
	// Always query a temporary copy of the database (and a non-empty WAL).
	// Some platform sqlite3 builds do not enable file: URI filenames, while
	// opening the original DB read-only can create -shm/-wal side files next
	// to the user's database during dry-run/status. The copy keeps both WAL
	// visibility and strict read-only behavior portable.
	tmp, err := os.MkdirTemp("", "token-usage-sqlite-*")
	if err != nil {
		return "", fmt.Errorf("sqlite3 snapshot failed: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	dbCopy := filepath.Join(tmp, filepath.Base(dbPath))
	if err := copyFileForRead(dbPath, dbCopy); err != nil {
		return "", fmt.Errorf("sqlite3 snapshot failed: %w", err)
	}
	if info, err := os.Stat(dbPath + "-wal"); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
		if err := copyFileForRead(dbPath+"-wal", dbCopy+"-wal"); err != nil {
			return "", fmt.Errorf("sqlite3 snapshot failed: %w", err)
		}
	}
	return s.runQueryJSON(dbCopy, sql)
}

// resolveSQLiteTarget resolves symlinks in the parent directory while leaving
// the final component intact, then verifies that component is a regular file
// (not a symlink). sqlite3 -nofollow rejects symlinked path components, and
// macOS temp directories live under /var -> /private/var.
func resolveSQLiteTarget(dbPath string) (string, error) {
	dir, err := filepath.EvalSymlinks(filepath.Dir(dbPath))
	if err != nil {
		return "", err
	}
	target := filepath.Join(dir, filepath.Base(dbPath))
	if _, exists, err := fileExistsRegular(target); err != nil {
		return "", err
	} else if !exists {
		return "", fmt.Errorf("file not found: %s", target)
	}
	return target, nil
}

func (s *sqliteCLI) ExecScript(dbPath, script string) error {
	if !s.Available() {
		return errors.New("sqlite3 CLI not found")
	}
	target, err := resolveSQLiteTarget(dbPath)
	if err != nil {
		return fmt.Errorf("sqlite3 update failed: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), sqliteTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.path, "-batch", "-bail", "-nofollow", target)
	cmd.Env = envutil.SanitizedEnv(nil)
	cmd.Stdin = strings.NewReader(script)
	data, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(data))
		if msg == "" {
			msg = err.Error()
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			msg = "sqlite3 update timed out"
		}
		return fmt.Errorf("sqlite3 update failed: %s", msg)
	}
	return nil
}

// CreatorRecord is one threads row's creator identity, with pointers so NULL
// and empty strings stay distinguishable during backup/restore. JSON
// marshaling base64-encodes the creator values so manifests never store
// them in plaintext.
type CreatorRecord struct {
	ThreadID    string  `json:"thread_id"`
	CreatorUser *string `json:"creator_user_id"`
	CreatorAcct *string `json:"creator_account_id"`
}

func encodeOptionalString(v *string) *string {
	if v == nil {
		return nil
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(*v))
	return &encoded
}

func decodeOptionalString(v *string) (*string, error) {
	if v == nil {
		return nil, nil
	}
	data, err := base64.StdEncoding.DecodeString(*v)
	if err != nil {
		return nil, err
	}
	s := string(data)
	return &s, nil
}

func (c CreatorRecord) MarshalJSON() ([]byte, error) {
	type wireRecord struct {
		ThreadID    string  `json:"thread_id"`
		CreatorUser *string `json:"creator_user_id"`
		CreatorAcct *string `json:"creator_account_id"`
	}
	return json.Marshal(wireRecord{
		ThreadID:    c.ThreadID,
		CreatorUser: encodeOptionalString(c.CreatorUser),
		CreatorAcct: encodeOptionalString(c.CreatorAcct),
	})
}

func (c *CreatorRecord) UnmarshalJSON(data []byte) error {
	var wire struct {
		ThreadID    string  `json:"thread_id"`
		CreatorUser *string `json:"creator_user_id"`
		CreatorAcct *string `json:"creator_account_id"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	user, err := decodeOptionalString(wire.CreatorUser)
	if err != nil {
		return err
	}
	acct, err := decodeOptionalString(wire.CreatorAcct)
	if err != nil {
		return err
	}
	c.ThreadID = wire.ThreadID
	c.CreatorUser = user
	c.CreatorAcct = acct
	return nil
}

func (c CreatorRecord) hasValue() bool {
	return (c.CreatorUser != nil && *c.CreatorUser != "") ||
		(c.CreatorAcct != nil && *c.CreatorAcct != "")
}

func sqlQuoteText(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func sqlTextExpr(s string) string {
	return "CAST(X'" + hex.EncodeToString([]byte(s)) + "' AS TEXT)"
}

func sqlTextOrNull(s *string) string {
	if s == nil {
		return "NULL"
	}
	return sqlTextExpr(*s)
}

func sqlIDList(ids []string) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, sqlQuoteText(id))
	}
	return strings.Join(parts, ",")
}

func queryJSONArray(r SQLiteRunner, dbPath, sql string, out any) error {
	raw, err := r.QueryJSON(dbPath, sql)
	if err != nil {
		return err
	}
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(raw), out); err != nil {
		return fmt.Errorf("cannot parse sqlite3 JSON output: %w", err)
	}
	return nil
}

type sqliteSchema struct {
	hasTable          bool
	hasID             bool
	hasCreatorCol     bool
	hasPartialCreator bool
	hasStateCols      bool
}

func readThreadsSchema(r SQLiteRunner, dbPath string) (sqliteSchema, error) {
	var rows []struct {
		Name string `json:"name"`
	}
	if err := queryJSONArray(r, dbPath, "PRAGMA table_info(threads);", &rows); err != nil {
		return sqliteSchema{}, err
	}
	schema := sqliteSchema{hasTable: len(rows) > 0}
	hasUser := false
	hasAcct := false
	for _, row := range rows {
		switch row.Name {
		case "id":
			schema.hasID = true
		case "creator_user_id":
			hasUser = true
		case "creator_account_id":
			hasAcct = true
		}
	}
	schema.hasCreatorCol = hasUser && hasAcct
	schema.hasPartialCreator = (hasUser || hasAcct) && !schema.hasCreatorCol
	schema.hasStateCols = schema.hasID && schema.hasCreatorCol
	return schema, nil
}

func chunkStrings(items []string, size int) [][]string {
	if size <= 0 {
		size = 400
	}
	var out [][]string
	for len(items) > size {
		out = append(out, items[:size])
		items = items[size:]
	}
	if len(items) > 0 {
		out = append(out, items)
	}
	return out
}

func readCreatorRecords(r SQLiteRunner, dbPath string, ids []string) (map[string]CreatorRecord, error) {
	out := map[string]CreatorRecord{}
	for _, batch := range chunkStrings(ids, 400) {
		sql := "SELECT id, creator_user_id, creator_account_id FROM threads WHERE id IN (" + sqlIDList(batch) + ");"
		var rows []struct {
			ID          string  `json:"id"`
			CreatorUser *string `json:"creator_user_id"`
			CreatorAcct *string `json:"creator_account_id"`
		}
		if err := queryJSONArray(r, dbPath, sql, &rows); err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.ID] = CreatorRecord{ThreadID: row.ID, CreatorUser: row.CreatorUser, CreatorAcct: row.CreatorAcct}
		}
	}
	return out, nil
}

func countCreatorRows(r SQLiteRunner, dbPath string) (int, error) {
	var rows []struct {
		N int `json:"n"`
	}
	sql := "SELECT COUNT(*) AS n FROM threads WHERE COALESCE(creator_user_id,'') <> '' OR COALESCE(creator_account_id,'') <> '';"
	if err := queryJSONArray(r, dbPath, sql, &rows); err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return rows[0].N, nil
}

func clearCreatorRows(r SQLiteRunner, dbPath string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString("PRAGMA busy_timeout=5000;\nBEGIN IMMEDIATE;\n")
	for _, batch := range chunkStrings(ids, 400) {
		b.WriteString("UPDATE threads SET creator_user_id = NULL, creator_account_id = NULL WHERE id IN (" + sqlIDList(batch) + ");\n")
	}
	b.WriteString("COMMIT;\n")
	return r.ExecScript(dbPath, b.String())
}

func restoreCreatorRows(r SQLiteRunner, dbPath string, records []CreatorRecord) error {
	var b strings.Builder
	b.WriteString("PRAGMA busy_timeout=5000;\n")
	b.WriteString("BEGIN IMMEDIATE;\n")
	for _, rec := range records {
		if !rec.hasValue() {
			continue
		}
		fmt.Fprintf(&b, "UPDATE threads SET creator_user_id = %s, creator_account_id = %s WHERE id = %s;\n",
			sqlTextOrNull(rec.CreatorUser), sqlTextOrNull(rec.CreatorAcct), sqlQuoteText(rec.ThreadID))
	}
	b.WriteString("COMMIT;\n")
	return r.ExecScript(dbPath, b.String())
}

func readThreadHistoryOffsets(r SQLiteRunner, dbPath string) (map[string]int64, error) {
	out := map[string]int64{}
	if _, err := os.Lstat(dbPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return out, nil
		}
		return nil, err
	}
	var names []struct {
		Name string `json:"name"`
	}
	if err := queryJSONArray(r, dbPath, "SELECT name FROM sqlite_master WHERE type='table' AND name='thread_history_projection_state';", &names); err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return out, nil
	}
	var rows []struct {
		ThreadID string `json:"thread_id"`
		Offset   int64  `json:"next_rollout_byte_offset"`
	}
	if err := queryJSONArray(r, dbPath, "SELECT thread_id, next_rollout_byte_offset FROM thread_history_projection_state;", &rows); err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.ThreadID != "" {
			out[row.ThreadID] = row.Offset
		}
	}
	return out, nil
}

func (m *Manager) sqliteHome() string {
	if env := strings.TrimSpace(os.Getenv("CODEX_SQLITE_HOME")); env != "" {
		return cleanAbs(ExpandPath(env))
	}
	return m.CodexHome
}

func (m *Manager) stateDBPath() string {
	return filepath.Join(m.sqliteHome(), stateDBFileName)
}

func (m *Manager) threadHistoryDBPath() string {
	return filepath.Join(m.sqliteHome(), threadHistoryDBFileName)
}
