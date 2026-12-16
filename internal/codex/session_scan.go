package codex

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/emmmdty/token-usage/internal/fsutil"
)

const (
	maxSessionFirstLine = 64 << 20
	sessionMetaType     = "session_meta"
)

var (
	errEmptySession    = errors.New("empty session file")
	errInvalidJSON     = errors.New("invalid session JSON")
	errNotSessionMeta  = errors.New("not a session_meta line")
	errFirstLineTooBig = errors.New("session metadata line is too large")
	threadIDPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	uuidPattern        = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
)

// SessionMeta is the account-related subset of a rollout session_meta payload.
type SessionMeta struct {
	ThreadID      string `json:"thread_id"`
	SessionID     string `json:"session_id,omitempty"`
	RolloutID     string `json:"rollout_id,omitempty"`
	AccountScoped bool   `json:"account_scoped"`
	ScopedPresent bool   `json:"-"`
	CreatorUser   bool   `json:"-"`
	CreatorAcct   bool   `json:"-"`
	HistoryMode   string `json:"history_mode,omitempty"`
}

// HasCreator reports whether either creator field is present (non-null).
func (m SessionMeta) HasCreator() bool { return m.CreatorUser || m.CreatorAcct }

// LegacyModified reports whether the file carries the old helper's explicit
// account_scoped=false marker. Codex 0.177.4 omits the field when false.
func (m SessionMeta) LegacyModified() bool { return m.ScopedPresent && !m.AccountScoped }

// NeedsUnscope reports whether the first line still isolates the session.
func (m SessionMeta) NeedsUnscope() bool {
	return (m.ScopedPresent && m.AccountScoped) || m.HasCreator()
}

// SessionFile is one parsed rollout-*.jsonl file under sessions/.
type SessionFile struct {
	Path      string
	Size      int64
	ModTime   time.Time
	Mode      os.FileMode
	Info      os.FileInfo
	FirstLine []byte
	Meta      SessionMeta
	Err       string
	Legacy    bool
}

// UnsupportedSession is an archived or zstd-compressed session that TU
// explicitly refuses to rewrite.
type UnsupportedSession struct {
	Path      string
	Kind      string // archived | zstd | archived_zstd
	ThreadID  string
	RolloutID string
}

// SessionScan is a read-only scan of a Codex home.
type SessionScan struct {
	Sessions        []SessionFile
	Unsupported     []UnsupportedSession
	SkippedSymlinks int
	Warnings        []string
}

func firstLineHash(line []byte) string {
	sum := sha256.Sum256(line)
	return hex.EncodeToString(sum[:])
}

func splitLineEnding(raw []byte) (content, ending []byte) {
	if len(raw) >= 2 && raw[len(raw)-2] == '\r' && raw[len(raw)-1] == '\n' {
		return raw[:len(raw)-2], raw[len(raw)-2:]
	}
	if len(raw) >= 1 && raw[len(raw)-1] == '\n' {
		return raw[:len(raw)-1], raw[len(raw)-1:]
	}
	return raw, nil
}

func readFirstLine(r *bufio.Reader, limit int) ([]byte, error) {
	var out []byte
	for {
		frag, err := r.ReadSlice('\n')
		out = append(out, frag...)
		if len(out) > limit {
			return nil, errFirstLineTooBig
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		return out, nil
	}
}

func parseSessionMetaRaw(raw []byte) (SessionMeta, error) {
	content, _ := splitLineEnding(raw)
	if len(bytes.TrimSpace(content)) == 0 {
		return SessionMeta{}, errEmptySession
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(content, &top); err != nil {
		return SessionMeta{}, errInvalidJSON
	}
	var typ string
	if err := json.Unmarshal(top["type"], &typ); err != nil || typ != sessionMetaType {
		return SessionMeta{}, errNotSessionMeta
	}
	payloadRaw, ok := top["payload"]
	if !ok || len(payloadRaw) == 0 || payloadRaw[0] != '{' {
		return SessionMeta{}, errNotSessionMeta
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(payloadRaw, &payload); err != nil {
		return SessionMeta{}, errInvalidJSON
	}
	var meta SessionMeta
	if err := json.Unmarshal(payload["id"], &meta.ThreadID); err != nil || strings.TrimSpace(meta.ThreadID) == "" {
		return SessionMeta{}, errNotSessionMeta
	}
	if rawSession, ok := payload["session_id"]; ok {
		_ = json.Unmarshal(rawSession, &meta.SessionID)
	}
	if rawScoped, ok := payload["account_scoped"]; ok {
		meta.ScopedPresent = true
		if !bytes.Equal(bytes.TrimSpace(rawScoped), []byte("null")) {
			if err := json.Unmarshal(rawScoped, &meta.AccountScoped); err != nil {
				return SessionMeta{}, errInvalidJSON
			}
		}
	}
	meta.CreatorUser = rawNonEmptyStringField(payload, "creator_user_id")
	meta.CreatorAcct = rawNonEmptyStringField(payload, "creator_account_id")
	if rawHistory, ok := payload["history_mode"]; ok {
		_ = json.Unmarshal(rawHistory, &meta.HistoryMode)
	}
	return meta, nil
}

func rawNonEmptyStringField(payload map[string]json.RawMessage, key string) bool {
	raw, ok := payload[key]
	if !ok {
		return false
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		// A malformed creator value still needs cleanup, so treat non-null as
		// present and let the surgical editor remove it.
		return true
	}
	return s != ""
}

func parseRolloutFileName(name string) (threadID, rolloutID string, compressed bool) {
	base := name
	base = strings.TrimSuffix(base, ".zst")
	compressed = base != name
	base = strings.TrimSuffix(base, ".jsonl")
	base = strings.TrimPrefix(base, "rollout-")
	base = strings.TrimSuffix(base, ".jsonl")
	var before, after string
	if idx := strings.LastIndexByte(base, '_'); idx >= 0 {
		before, after = base[:idx], base[idx+1:]
	} else {
		before = base
	}
	matches := uuidPattern.FindAllString(before, -1)
	switch {
	case len(matches) > 0:
		threadID = matches[len(matches)-1]
	case len(before) > 20 && before[4] == '-' && before[10] == 'T' && before[19] == '-':
		// rollout-<YYYY-MM-DDTHH-MM-SS>-<thread-id>; the thread id may itself
		// contain hyphens when it is not a UUID.
		threadID = before[20:]
	case strings.ContainsRune(before, '-'):
		if idx := strings.LastIndexByte(before, '-'); idx >= 0 && idx < len(before)-1 {
			threadID = before[idx+1:]
		} else {
			threadID = before
		}
	default:
		threadID = before
	}
	if after != "" {
		rolloutID = after
	} else {
		rolloutID = threadID
	}
	if threadID == "" {
		threadID = strings.TrimSuffix(name, filepath.Ext(name))
		rolloutID = threadID
	}
	return threadID, rolloutID, compressed
}

func openVerifiedRegular(path string) (*os.File, os.FileInfo, error) {
	linfo, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, nil, ErrSymlink
	}
	if !linfo.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("not a regular file: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	finfo, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		_ = f.Close()
		return nil, nil, ErrSymlink
	}
	return f, linfo, nil
}

func readSessionFile(path string) (SessionFile, error) {
	f, info, err := openVerifiedRegular(path)
	if err != nil {
		return SessionFile{}, err
	}
	first, readErr := readFirstLine(bufio.NewReaderSize(f, 64*1024), maxSessionFirstLine)
	closeErr := f.Close()
	if readErr != nil {
		return SessionFile{}, readErr
	}
	if closeErr != nil {
		return SessionFile{}, closeErr
	}
	sf := SessionFile{
		Path:      path,
		Size:      info.Size(),
		ModTime:   info.ModTime(),
		Mode:      info.Mode(),
		Info:      info,
		FirstLine: first,
	}
	if len(first) == 0 {
		sf.Err = "empty_file"
		return sf, nil
	}
	meta, err := parseSessionMetaRaw(first)
	if err != nil {
		switch {
		case errors.Is(err, errEmptySession):
			sf.Err = "empty_file"
		case errors.Is(err, errNotSessionMeta):
			sf.Err = "not_session_meta"
		case errors.Is(err, errFirstLineTooBig):
			sf.Err = "first_line_too_large"
		default:
			sf.Err = "invalid_json"
		}
		return sf, nil
	}
	meta.RolloutID = meta.ThreadID
	baseName := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	if _, rid, _ := parseRolloutFileName(filepath.Base(path)); rid != "" && strings.Contains(baseName, "_"+rid) {
		meta.RolloutID = rid
	}
	if !threadIDPattern.MatchString(meta.RolloutID) {
		meta.RolloutID = meta.ThreadID
	}
	sf.Meta = meta
	sf.Legacy = meta.LegacyModified()
	return sf, nil
}

// ScanSessions walks $CODEX_HOME/sessions read-only and parses rollout first
// lines. Directory symlinks are never followed and file symlinks are skipped.
func ScanSessions(codexHome string) SessionScan {
	var scan SessionScan
	if strings.TrimSpace(codexHome) == "" {
		return scan
	}
	codexHome = cleanAbs(codexHome)
	sessionsDir := filepath.Join(codexHome, "sessions")
	scan.walkSessionsRoot(sessionsDir, false)
	archivedDir := filepath.Join(codexHome, "archived_sessions")
	scan.walkSessionsRoot(archivedDir, true)
	sort.Slice(scan.Sessions, func(i, j int) bool { return scan.Sessions[i].Path < scan.Sessions[j].Path })
	sort.Slice(scan.Unsupported, func(i, j int) bool { return scan.Unsupported[i].Path < scan.Unsupported[j].Path })
	return scan
}

func (s *SessionScan) walkSessionsRoot(root string, archived bool) {
	info, err := os.Lstat(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			s.Warnings = append(s.Warnings, fmt.Sprintf("%s: %v", root, err))
		}
		return
	}
	if info.Mode()&os.ModeSymlink != 0 {
		s.SkippedSymlinks++
		return
	}
	if !info.IsDir() {
		return
	}
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			s.Warnings = append(s.Warnings, fmt.Sprintf("%s: %v", path, walkErr))
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if path == root {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			s.SkippedSymlinks++
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		name := d.Name()
		if !strings.HasPrefix(name, "rollout-") {
			return nil
		}
		if strings.HasSuffix(name, ".zst") || strings.HasSuffix(name, ".jsonl.zst") {
			tid, rid, _ := parseRolloutFileName(name)
			kind := "zstd"
			if archived {
				kind = "archived_zstd"
			}
			s.Unsupported = append(s.Unsupported, UnsupportedSession{Path: path, Kind: kind, ThreadID: tid, RolloutID: rid})
			return nil
		}
		if !strings.HasSuffix(name, ".jsonl") {
			return nil
		}
		tid, rid, _ := parseRolloutFileName(name)
		if archived {
			s.Unsupported = append(s.Unsupported, UnsupportedSession{Path: path, Kind: "archived", ThreadID: tid, RolloutID: rid})
			return nil
		}
		sf, err := readSessionFile(path)
		if err != nil {
			if errors.Is(err, ErrSymlink) {
				s.SkippedSymlinks++
				return nil
			}
			s.Warnings = append(s.Warnings, fmt.Sprintf("%s: %v", path, err))
			return nil
		}
		if sf.Meta.ThreadID == "" {
			sf.Meta.ThreadID = tid
			sf.Meta.RolloutID = rid
		}
		s.Sessions = append(s.Sessions, sf)
		return nil
	})
}

func matchIDScore(q string, ids []string, path string) int {
	best := 0
	for _, candidate := range ids {
		if candidate == "" {
			continue
		}
		c := strings.ToLower(candidate)
		if c == q {
			best = 2
			break
		}
		if strings.HasPrefix(c, q) && best < 1 {
			best = 1
		}
	}
	if best == 0 && path != "" {
		base := strings.ToLower(filepath.Base(path))
		if base == q || strings.EqualFold(path, q) {
			best = 2
		}
	}
	return best
}

// MatchSessionScore returns 2 for an exact ID/filename match, 1 for a unique
// ID prefix candidate, and 0 when the selector does not identify the file.
func MatchSessionScore(sf SessionFile, selector string) int {
	q := strings.ToLower(strings.TrimSpace(selector))
	if q == "" {
		return 0
	}
	return matchIDScore(q, []string{sf.Meta.ThreadID, sf.Meta.SessionID, sf.Meta.RolloutID}, sf.Path)
}

// MatchUnsupportedScore scores an unsupported file selector match.
func MatchUnsupportedScore(u UnsupportedSession, selector string) int {
	q := strings.ToLower(strings.TrimSpace(selector))
	if q == "" {
		return 0
	}
	return matchIDScore(q, []string{u.ThreadID, u.RolloutID}, u.Path)
}

// ---- surgical JSON object member editing ----

type jsonMember struct {
	key        string
	start, end int
}

type jsonDeletion struct {
	start, end int
}

func skipJSONSpace(b []byte, i int) int {
	for i < len(b) {
		switch b[i] {
		case ' ', '\t', '\r', '\n':
			i++
		default:
			return i
		}
	}
	return i
}

func scanJSONStringEnd(b []byte, i int) (int, error) {
	if i >= len(b) || b[i] != '"' {
		return 0, errInvalidJSON
	}
	i++
	for i < len(b) {
		switch b[i] {
		case '\\':
			i += 2
			if i > len(b) {
				return 0, errInvalidJSON
			}
		case '"':
			return i + 1, nil
		default:
			i++
		}
	}
	return 0, errInvalidJSON
}

func scanJSONValueEnd(b []byte, i int) (int, error) {
	i = skipJSONSpace(b, i)
	if i >= len(b) {
		return 0, errInvalidJSON
	}
	switch b[i] {
	case '"':
		return scanJSONStringEnd(b, i)
	case '{':
		i++
		i = skipJSONSpace(b, i)
		if i < len(b) && b[i] == '}' {
			return i + 1, nil
		}
		for {
			keyEnd, err := scanJSONStringEnd(b, i)
			if err != nil {
				return 0, err
			}
			i = skipJSONSpace(b, keyEnd)
			if i >= len(b) || b[i] != ':' {
				return 0, errInvalidJSON
			}
			i = skipJSONSpace(b, i+1)
			i, err = scanJSONValueEnd(b, i)
			if err != nil {
				return 0, err
			}
			i = skipJSONSpace(b, i)
			if i >= len(b) {
				return 0, errInvalidJSON
			}
			if b[i] == ',' {
				i = skipJSONSpace(b, i+1)
				continue
			}
			if b[i] == '}' {
				return i + 1, nil
			}
			return 0, errInvalidJSON
		}
	case '[':
		i++
		i = skipJSONSpace(b, i)
		if i < len(b) && b[i] == ']' {
			return i + 1, nil
		}
		for {
			var err error
			i, err = scanJSONValueEnd(b, i)
			if err != nil {
				return 0, err
			}
			i = skipJSONSpace(b, i)
			if i >= len(b) {
				return 0, errInvalidJSON
			}
			if b[i] == ',' {
				i = skipJSONSpace(b, i+1)
				continue
			}
			if b[i] == ']' {
				return i + 1, nil
			}
			return 0, errInvalidJSON
		}
	default:
		start := i
		for i < len(b) && !isJSONDelimiter(b[i]) {
			i++
		}
		if i == start {
			return 0, errInvalidJSON
		}
		return i, nil
	}
}

func isJSONDelimiter(c byte) bool {
	switch c {
	case ' ', '\t', '\r', '\n', ',', ']', '}':
		return true
	}
	return false
}

func parseObjectMembers(b []byte, objStart, objEnd int) ([]jsonMember, error) {
	if objStart >= len(b) || b[objStart] != '{' || objEnd > len(b) || b[objEnd-1] != '}' {
		return nil, errInvalidJSON
	}
	var members []jsonMember
	i := skipJSONSpace(b, objStart+1)
	if i == objEnd-1 && b[i] == '}' {
		return members, nil
	}
	for {
		if i >= objEnd || b[i] != '"' {
			return nil, errInvalidJSON
		}
		keyStart := i
		keyEnd, err := scanJSONStringEnd(b, i)
		if err != nil {
			return nil, err
		}
		var key string
		if err := json.Unmarshal(b[keyStart:keyEnd], &key); err != nil {
			return nil, errInvalidJSON
		}
		i = skipJSONSpace(b, keyEnd)
		if i >= objEnd || b[i] != ':' {
			return nil, errInvalidJSON
		}
		i = skipJSONSpace(b, i+1)
		valEnd, err := scanJSONValueEnd(b, i)
		if err != nil {
			return nil, err
		}
		members = append(members, jsonMember{key: key, start: keyStart, end: valEnd})
		i = skipJSONSpace(b, valEnd)
		if i >= objEnd {
			return nil, errInvalidJSON
		}
		if b[i] == ',' {
			i = skipJSONSpace(b, i+1)
			continue
		}
		if b[i] == '}' {
			return members, nil
		}
		return nil, errInvalidJSON
	}
}

func removePayloadKeys(content []byte, keys map[string]bool) ([]byte, bool, error) {
	i := skipJSONSpace(content, 0)
	if i >= len(content) || content[i] != '{' {
		return nil, false, errInvalidJSON
	}
	topEnd, err := scanJSONValueEnd(content, i)
	if err != nil {
		return nil, false, err
	}
	topMembers, err := parseObjectMembers(content, i, topEnd)
	if err != nil {
		return nil, false, err
	}
	var payloadMember *jsonMember
	for idx := range topMembers {
		if topMembers[idx].key == "payload" {
			payloadMember = &topMembers[idx]
			break
		}
	}
	if payloadMember == nil {
		return nil, false, errNotSessionMeta
	}
	// payloadMember.start points at the key, so locate its value after the colon.
	colon := bytes.IndexByte(content[payloadMember.start:payloadMember.end], ':')
	if colon < 0 {
		return nil, false, errInvalidJSON
	}
	pStart := skipJSONSpace(content, payloadMember.start+colon+1)
	pEnd, err := scanJSONValueEnd(content, pStart)
	if err != nil {
		return nil, false, err
	}
	if content[pStart] != '{' {
		return nil, false, errNotSessionMeta
	}
	members, err := parseObjectMembers(content, pStart, pEnd)
	if err != nil {
		return nil, false, err
	}
	removed := make([]bool, len(members))
	any := false
	for idx := range members {
		if keys[members[idx].key] {
			removed[idx] = true
			any = true
		}
	}
	if !any {
		return content, false, nil
	}
	var deletions []jsonDeletion
	for idx := 0; idx < len(members); {
		if !removed[idx] {
			idx++
			continue
		}
		r0 := idx
		for idx < len(members) && removed[idx] {
			idx++
		}
		r1 := idx - 1
		switch {
		case r0 == 0 && r1 == len(members)-1:
			deletions = append(deletions, jsonDeletion{members[r0].start, members[r1].end})
		case r1 == len(members)-1:
			deletions = append(deletions, jsonDeletion{members[r0-1].end, members[r1].end})
		default:
			deletions = append(deletions, jsonDeletion{members[r0].start, members[r1+1].start})
		}
	}
	out := make([]byte, 0, len(content))
	last := 0
	for _, d := range deletions {
		if d.start < last || d.end < d.start || d.end > len(content) {
			return nil, false, errInvalidJSON
		}
		out = append(out, content[last:d.start]...)
		last = d.end
	}
	out = append(out, content[last:]...)
	return out, true, nil
}

// buildCleanedFirstLine removes account_scoped, creator_user_id and
// creator_account_id from session_meta.payload while preserving every other
// byte of the first line. Spaces are appended before the original line ending
// so the total first-line length is exactly unchanged.
func buildCleanedFirstLine(original []byte, meta SessionMeta) ([]byte, bool, error) {
	content, ending := splitLineEnding(original)
	keys := map[string]bool{
		"account_scoped":     true,
		"creator_user_id":    true,
		"creator_account_id": true,
	}
	newContent, changed, err := removePayloadKeys(content, keys)
	if err != nil {
		return nil, false, err
	}
	if !changed {
		return original, false, nil
	}
	if len(newContent) > len(content) {
		return nil, false, errors.New("rewritten first line became longer")
	}
	var out bytes.Buffer
	out.Grow(len(original))
	out.Write(newContent)
	out.Write(bytes.Repeat([]byte(" "), len(content)-len(newContent)))
	out.Write(ending)
	cleaned := out.Bytes()
	if len(cleaned) != len(original) {
		return nil, false, errors.New("first line length changed")
	}
	parsed, err := parseSessionMetaRaw(cleaned)
	if err != nil {
		return nil, false, err
	}
	if parsed.ThreadID != meta.ThreadID || parsed.ScopedPresent || parsed.HasCreator() {
		return nil, false, errors.New("rewritten metadata failed verification")
	}
	return cleaned, true, nil
}

// replaceFirstLineVerified streams the file to a same-directory temp file,
// replacing only the first line. It verifies the old first line hash/length
// immediately before rename when expectHash is non-empty.
func replaceFirstLineVerified(path string, newFirstLine []byte, expectHash string, expectLen int) error {
	src, info, err := openVerifiedRegular(path)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	br := bufio.NewReaderSize(src, 64*1024)
	oldFirst, err := readFirstLine(br, maxSessionFirstLine)
	if err != nil {
		return err
	}
	if expectHash != "" {
		if len(oldFirst) != expectLen || firstLineHash(oldFirst) != expectHash {
			return errors.New("session file changed before rewrite")
		}
	}
	if expectLen > 0 && len(oldFirst) != expectLen {
		return errors.New("session file first line shrank or grew")
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".rollout-tu-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(newFirstLine); err != nil {
		cleanup()
		return err
	}
	if _, err := io.Copy(tmp, br); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	_ = src.Close()
	if err := os.Chmod(tmpName, info.Mode().Perm()); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	cur, err := os.Lstat(path)
	if err != nil || cur.Mode()&os.ModeSymlink != 0 || !os.SameFile(info, cur) {
		_ = os.Remove(tmpName)
		if err != nil {
			return err
		}
		return errors.New("session file changed before rename")
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	fsutil.SyncDir(dir)
	return nil
}
