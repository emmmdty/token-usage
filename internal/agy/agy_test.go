package agy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testToken(t *testing.T, email, refresh string, expiry time.Time, unified bool) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"auth_method":    "consumer",
		"unified":        unified,
		"id_token_email": email,
		"token": map[string]any{
			"access_token":  "access-" + email,
			"refresh_token": refresh,
			"token_type":    "Bearer",
			"expiry":        expiry.Format(time.RFC3339Nano),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func newTestManager(t *testing.T, root string) *Manager {
	t.Helper()
	home := filepath.Join(root, "agy-home")
	agyDir := filepath.Join(home, ".gemini", "antigravity-cli")
	m := &Manager{
		Store:   NewStore(filepath.Join(root, "store")),
		AgyHome: agyDir,
		AgyBin:  "",
		Now:     time.Now,
		ServerStatus: func(context.Context) (ServerState, int, error) {
			return ServerStopped, 0, nil
		},
		ServerStop:  func(context.Context) error { return nil },
		ServerStart: func(context.Context) error { return nil },
		Processes:   func() ([]RunningProcess, error) { return nil, nil },
	}
	u, l, s := tokenPathsInDir(agyDir)
	m.ActivePath, m.LegacyPath, m.SessionPath = u, l, s
	return m
}

func TestParseAuthAndUnifiedBytes(t *testing.T) {
	raw := testToken(t, "User@Example.com", "refresh-1", time.Now().Add(time.Hour), false)
	doc, err := ParseAuth(raw)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Email != "User@Example.com" || doc.ID() == "" || !doc.HasRefreshToken() || !doc.HasExpiry {
		t.Fatalf("unexpected doc: %+v", doc)
	}
	if doc.ExpiredAt(time.Now(), time.Minute) {
		t.Fatal("fresh token must not be expired")
	}
	unified, err := doc.UnifiedBytes()
	if err != nil {
		t.Fatal(err)
	}
	udoc, err := ParseAuth(unified)
	if err != nil || !udoc.Unified {
		t.Fatalf("UnifiedBytes did not set unified: %s err=%v", unified, err)
	}
	if doc.IdentityKey() != udoc.IdentityKey() {
		t.Fatal("identity changed after UnifiedBytes")
	}
}

func TestUnifiedBytesPreservesUnknownFields(t *testing.T) {
	raw := []byte(`{"auth_method":"consumer","id_token_email":"a@example.com","extra":{"big":9007199254740993},"token":{"access_token":"a","refresh_token":"r"}}`)
	doc, err := ParseAuth(raw)
	if err != nil {
		t.Fatal(err)
	}
	data, err := doc.UnifiedBytes()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"big":9007199254740993`) {
		t.Fatalf("large numeric field was altered: %s", data)
	}
	parsed, err := ParseAuth(data)
	if err != nil || !parsed.Unified {
		t.Fatalf("unified bytes did not parse: %s err=%v", data, err)
	}
}

func TestStoreRenameAccount(t *testing.T) {
	store := NewStore(t.TempDir())
	exp := time.Now().Add(time.Hour)
	rawA := testToken(t, "a@example.com", "r-a", exp, true)
	rawB := testToken(t, "b@example.com", "r-b", exp, true)
	if _, err := store.SaveAccount(rawA, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveAccount(rawB, "bob"); err != nil {
		t.Fatal(err)
	}
	renamed, err := store.RenameAccount("alice", "alice-new")
	if err != nil {
		t.Fatalf("RenameAccount: %v", err)
	}
	if renamed.Name != "alice-new" || string(renamed.Raw) != string(rawA) {
		t.Fatalf("renamed = %+v", renamed)
	}
	if _, err := store.FindAccount("alice-new"); err != nil {
		t.Fatalf("new name not resolvable: %v", err)
	}
	if _, err := store.FindAccount("alice"); err == nil {
		t.Fatal("old name still resolves")
	}
	if _, err := store.RenameAccount("bob", "alice-new"); err == nil {
		t.Fatal("expected name conflict")
	}
}

func TestStoreSaveListUpdateRemove(t *testing.T) {
	store := NewStore(t.TempDir())
	rawA := testToken(t, "alice@example.com", "ra", time.Now().Add(time.Hour), true)
	rawB := testToken(t, "bob@example.com", "rb", time.Now().Add(time.Hour), true)
	a, err := store.SaveAccount(rawA, "a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := store.SaveAccount(rawB, "")
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "bob" {
		t.Fatalf("default name = %q, want bob", b.Name)
	}
	if _, err := store.SaveAccount(rawB, "a"); err == nil {
		t.Fatal("expected name conflict")
	}
	stored, notes, err := store.ListAccounts()
	if err != nil || len(notes) != 0 || len(stored) != 2 {
		t.Fatalf("ListAccounts = %d notes=%v err=%v", len(stored), notes, err)
	}
	if _, err := store.FindAccount("a"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(store.ProfileHome(a.ID), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RemoveAccount("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.ProfileHome(a.ID)); !os.IsNotExist(err) {
		t.Fatalf("profile home not removed: %v", err)
	}
	if _, err := store.FindAccount("a"); err == nil {
		t.Fatal("removed account still found")
	}
}

func TestManagerAdoptListAndDiscovery(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	if err := os.MkdirAll(filepath.Join(m.AgyHome, "accounts"), 0700); err != nil {
		t.Fatal(err)
	}
	rawA := testToken(t, "alice@example.com", "ra", time.Now().Add(time.Hour), true)
	rawB := testToken(t, "bob@example.com", "rb", time.Now().Add(time.Hour), false)
	rawC := testToken(t, "carol@example.com", "rc", time.Now().Add(time.Hour), true)
	if err := os.MkdirAll(filepath.Dir(m.ActivePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ActivePath, rawA, 0600); err != nil {
		t.Fatal(err)
	}
	nativeB := filepath.Join(m.AgyHome, "accounts", "bob.json")
	if err := os.WriteFile(nativeB, rawB, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.AgyHome, "accounts", "carol.json"), rawC, 0600); err != nil {
		t.Fatal(err)
	}
	acct, err := m.Adopt(nativeB, "bob-managed")
	if err != nil {
		t.Fatal(err)
	}
	if acct.Name != "bob-managed" || acct.Doc.Email != "bob@example.com" {
		t.Fatalf("adopted = %+v", acct)
	}
	report, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Accounts) != 3 {
		t.Fatalf("accounts = %+v", report.Accounts)
	}
	var sawActive, sawManaged, sawDiscovered bool
	for _, e := range report.Accounts {
		switch e.Kind {
		case "active":
			sawActive = true
			if !e.Active || e.Name != "alice" {
				t.Errorf("unexpected active entry: %+v", e)
			}
		case "managed":
			sawManaged = true
			if e.Name != "bob-managed" || e.Active {
				t.Errorf("unexpected managed entry: %+v", e)
			}
		case "discovered":
			sawDiscovered = true
		}
	}
	if !sawActive || !sawManaged || !sawDiscovered {
		t.Fatalf("kinds missing: active=%v managed=%v discovered=%v entries=%+v", sawActive, sawManaged, sawDiscovered, report.Accounts)
	}
	status := m.Status(context.Background())
	if !status.ActiveExists || status.ManagedCount != 1 || status.DiscoveryCount != 2 || status.ActiveStatus != "ok" {
		t.Fatalf("status = %+v", status)
	}
}

func TestManagerSwitchSavesActiveAndRestartsServer(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	rawA := testToken(t, "alice@example.com", "ra", time.Now().Add(time.Hour), true)
	rawB := testToken(t, "bob@example.com", "rb", time.Now().Add(time.Hour), true)
	if err := os.MkdirAll(filepath.Dir(m.ActivePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ActivePath, rawA, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawB, "bob"); err != nil {
		t.Fatal(err)
	}
	var stops, starts int
	m.ServerStatus = func(context.Context) (ServerState, int, error) { return ServerRunning, 0, nil }
	m.ServerStop = func(context.Context) error { stops++; return nil }
	m.ServerStart = func(context.Context) error { starts++; return nil }

	res, err := m.Switch(context.Background(), "bob")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Switched || !res.SavedActive || !res.ServerWasRunning || stops != 1 || starts != 1 {
		t.Fatalf("result = %+v stops=%d starts=%d", res, stops, starts)
	}
	for _, p := range []string{m.ActivePath, m.LegacyPath} {
		_, doc, err := ReadAuthFile(p)
		if err != nil || doc.Email != "bob@example.com" || !doc.Unified {
			t.Fatalf("active %s = %+v err=%v", p, doc, err)
		}
	}
	if _, err := os.Stat(m.SessionPath); err != nil {
		t.Fatalf("session marker missing: %v", err)
	}
	stored, _, err := m.Store.ListAccounts()
	if err != nil || len(stored) != 2 {
		t.Fatalf("managed accounts after switch = %d err=%v", len(stored), err)
	}
	if _, err := m.Store.FindAccount("alice"); err != nil {
		t.Fatalf("previous active was not saved: %v", err)
	}

	res, err = m.Switch(context.Background(), "bob")
	if err != nil || !res.AlreadyActive || stops != 1 || starts != 1 {
		t.Fatalf("already active switch = %+v err=%v stops=%d starts=%d", res, err, stops, starts)
	}

	// Active server turns must block switching without touching files.
	m.ServerStatus = func(context.Context) (ServerState, int, error) { return ServerRunning, 2, nil }
	if _, err := m.Switch(context.Background(), "alice"); err == nil {
		t.Fatal("expected refusal with active server turns")
	}
	if _, doc, _ := ReadAuthFile(m.ActivePath); doc.Email != "bob@example.com" {
		t.Fatalf("active token changed after refused switch: %s", doc.Email)
	}
	m.ServerStatus = func(context.Context) (ServerState, int, error) { return ServerStopped, 0, nil }
	m.Processes = func() ([]RunningProcess, error) {
		return []RunningProcess{{PID: 123, Command: "agy"}}, nil
	}
	if _, err := m.Switch(context.Background(), "alice"); err == nil {
		t.Fatal("expected refusal with running agy process")
	}
	m.Processes = func() ([]RunningProcess, error) { return nil, nil }
}

func TestSwitchRejectsSymlinkedActiveToken(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	rawA := testToken(t, "alice@example.com", "ra", time.Now().Add(time.Hour), true)
	rawB := testToken(t, "bob@example.com", "rb", time.Now().Add(time.Hour), true)
	if err := os.MkdirAll(filepath.Dir(m.ActivePath), 0700); err != nil {
		t.Fatal(err)
	}
	realActive := filepath.Join(root, "real-active.json")
	if err := os.WriteFile(realActive, rawA, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(realActive, m.ActivePath); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err := m.Store.SaveAccount(rawB, "bob"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Switch(context.Background(), "bob"); err == nil || !strings.Contains(err.Error(), "symbolic") {
		t.Fatalf("switch symlink err = %v", err)
	}
	if got, _ := os.ReadFile(realActive); string(got) != string(rawA) {
		t.Fatalf("symlink target changed after rejected switch: %s", got)
	}
	if info, err := os.Lstat(m.ActivePath); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("active symlink was replaced: info=%v err=%v", info, err)
	}
}

func TestProfilePrepareAndSyncBack(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	raw := testToken(t, "bob@example.com", "rb", time.Now().Add(time.Hour), false)
	acct, err := m.Store.SaveAccount(raw, "bob")
	if err != nil {
		t.Fatal(err)
	}
	prof, err := m.ProfileForAccount(acct)
	if err != nil {
		t.Fatal(err)
	}
	if err := prof.Prepare(); err != nil {
		t.Fatal(err)
	}
	unified, legacy, session := tokenPaths(prof.Home)
	for _, p := range []string{unified, legacy, session} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("prepared file %s missing: %v", p, err)
		}
	}
	if _, doc, err := ReadAuthFile(unified); err != nil || doc.Email != "bob@example.com" || !doc.Unified {
		t.Fatalf("prepared unified token = %+v err=%v", doc, err)
	}

	refreshed := testToken(t, "bob@example.com", "rb", time.Now().Add(2*time.Hour), true)
	if err := os.WriteFile(unified, refreshed, 0600); err != nil {
		t.Fatal(err)
	}
	if err := prof.SyncBack(); err != nil {
		t.Fatal(err)
	}
	got, err := m.Store.LoadAccountByID(acct.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Raw) != string(refreshed) {
		t.Fatalf("snapshot was not synced back: %s", got.Raw)
	}
}

func TestAdoptRejectsSymlinkAndMissingRefresh(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	target := filepath.Join(root, "token.json")
	raw := testToken(t, "bob@example.com", "rb", time.Now().Add(time.Hour), true)
	if err := os.WriteFile(target, raw, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err := m.Adopt(link, "link"); err == nil || !strings.Contains(err.Error(), "symbolic") {
		t.Fatalf("symlink adopt err = %v", err)
	}
	noRefresh := testToken(t, "norefresh@example.com", "", time.Now().Add(time.Hour), true)
	// testToken with empty refresh still writes "refresh_token":""; strip via JSON.
	var obj map[string]any
	if err := json.Unmarshal(noRefresh, &obj); err != nil {
		t.Fatal(err)
	}
	delete(obj["token"].(map[string]any), "refresh_token")
	data, _ := json.Marshal(obj)
	noRefreshPath := filepath.Join(root, "norefresh.json")
	if err := os.WriteFile(noRefreshPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Adopt(noRefreshPath, "norefresh"); err == nil {
		t.Fatal("expected missing refresh token error")
	}
}

type fakeCredEntry struct {
	username string
	raw      []byte
}

type fakeCredStore struct {
	entries      map[string]fakeCredEntry
	failWrite    map[string]error
	readOverride func(target string) ([]byte, error, bool)
}

func newFakeCredStore() *fakeCredStore {
	return &fakeCredStore{
		entries:   map[string]fakeCredEntry{},
		failWrite: map[string]error{},
	}
}

func (f *fakeCredStore) Read(target string) ([]byte, error) {
	if f.readOverride != nil {
		if raw, err, handled := f.readOverride(target); handled {
			return raw, err
		}
	}
	e, ok := f.entries[target]
	if !ok {
		return nil, os.ErrNotExist
	}
	return append([]byte(nil), e.raw...), nil
}

func (f *fakeCredStore) Write(target, username string, raw []byte) error {
	if err := f.failWrite[target]; err != nil {
		return err
	}
	f.entries[target] = fakeCredEntry{
		username: username,
		raw:      append([]byte(nil), raw...),
	}
	return nil
}

func (f *fakeCredStore) Delete(target string) error {
	delete(f.entries, target)
	return nil
}

func TestManagerCredentialStoreReadAdoptSwitchAndMirror(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	creds := newFakeCredStore()
	m.ActiveCreds = creds

	rawAliceNew := testToken(t, "alice@example.com", "ra-new", time.Now().Add(time.Hour), true)
	rawAliceOld := testToken(t, "alice@example.com", "ra-old", time.Now().Add(time.Hour), false)
	rawBob := testToken(t, "bob@example.com", "rb", time.Now().Add(time.Hour), false)

	// Seed Credential Manager with newer unified token and disk with stale legacy mirror.
	_ = creds.Write(WinCredUnifiedTarget, WinCredUnifiedUser, rawAliceNew)
	_ = creds.Write(WinCredLegacyTarget, WinCredLegacyUser, rawAliceOld)
	if err := os.MkdirAll(filepath.Dir(m.LegacyPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.LegacyPath, rawAliceOld, 0600); err != nil {
		t.Fatal(err)
	}

	raw, doc, path, err := m.ReadActive()
	if err != nil {
		t.Fatalf("ReadActive: %v", err)
	}
	if path != winCredPathPrefix+WinCredUnifiedTarget || doc.RefreshToken != "ra-new" || !bytes.Equal(raw, rawAliceNew) {
		t.Fatalf("ReadActive = path=%q refresh=%q", path, doc.RefreshToken)
	}

	status := m.Status(context.Background())
	if !status.ActiveExists || status.ActivePath != winCredPathPrefix+WinCredUnifiedTarget || status.ActiveStatus != "ok" {
		t.Fatalf("Status = %+v", status)
	}

	// Adopting active wincred entry works; arbitrary targets are rejected.
	adopted, err := m.Adopt(winCredPathPrefix+WinCredUnifiedTarget, "alice-adopted")
	if err != nil {
		t.Fatalf("Adopt wincred: %v", err)
	}
	if adopted.Doc.RefreshToken != "ra-new" {
		t.Fatalf("adopted refresh = %q, want ra-new", adopted.Doc.RefreshToken)
	}
	if _, err := m.Adopt(winCredPathPrefix+"other:secret", "bad"); err == nil {
		t.Fatal("expected arbitrary wincred target to be rejected")
	}

	if _, err := m.Store.SaveAccount(rawBob, "bob"); err != nil {
		t.Fatal(err)
	}
	var stops, starts int
	m.ServerStatus = func(context.Context) (ServerState, int, error) { return ServerRunning, 0, nil }
	m.ServerStop = func(context.Context) error { stops++; return nil }
	m.ServerStart = func(context.Context) error { starts++; return nil }

	res, err := m.Switch(context.Background(), "bob")
	if err != nil {
		t.Fatalf("Switch: %v", err)
	}
	if !res.Switched || !res.SavedActive || !res.ServerWasRunning || stops != 1 || starts != 1 {
		t.Fatalf("Switch result = %+v stops=%d starts=%d", res, stops, starts)
	}

	// Both Credential Manager targets and legacy disk mirror must contain bob's unified token.
	for _, target := range []string{WinCredUnifiedTarget, WinCredLegacyTarget} {
		gotRaw, readErr := creds.Read(target)
		if readErr != nil {
			t.Fatalf("creds.Read(%s): %v", target, readErr)
		}
		gotDoc, parseErr := ParseAuth(gotRaw)
		if parseErr != nil || gotDoc.Email != "bob@example.com" || !gotDoc.Unified {
			t.Fatalf("cred %s = %+v err=%v", target, gotDoc, parseErr)
		}
	}
	if _, diskDoc, err := ReadAuthFile(m.LegacyPath); err != nil || diskDoc.Email != "bob@example.com" || !diskDoc.Unified {
		t.Fatalf("disk legacy mirror = %+v err=%v", diskDoc, err)
	}
	if _, err := os.Stat(m.ActivePath); !os.IsNotExist(err) {
		t.Fatalf("unexpected on-disk unified file created on credential-store switch: %v", err)
	}
	if _, err := os.Stat(m.SessionPath); !os.IsNotExist(err) {
		t.Fatalf("unexpected session marker created on credential-store switch: %v", err)
	}

	// Switching again to the active account is a no-op.
	res, err = m.Switch(context.Background(), "bob")
	if err != nil || !res.AlreadyActive || stops != 1 || starts != 1 {
		t.Fatalf("already active switch = %+v err=%v stops=%d starts=%d", res, err, stops, starts)
	}
}

func TestManagerCredentialStoreSwitchRollbackOnWriteFailure(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	creds := newFakeCredStore()
	m.ActiveCreds = creds

	rawAlice := testToken(t, "alice@example.com", "ra", time.Now().Add(time.Hour), true)
	rawBob := testToken(t, "bob@example.com", "rb", time.Now().Add(time.Hour), true)
	_ = creds.Write(WinCredUnifiedTarget, WinCredUnifiedUser, rawAlice)
	if _, err := m.Store.SaveAccount(rawBob, "bob"); err != nil {
		t.Fatal(err)
	}

	// Fail when writing the legacy target after the unified target succeeded.
	creds.failWrite[WinCredLegacyTarget] = errors.New("simulated cred write failure")
	var starts int
	m.ServerStatus = func(context.Context) (ServerState, int, error) { return ServerRunning, 0, nil }
	m.ServerStop = func(context.Context) error { return nil }
	m.ServerStart = func(context.Context) error { starts++; return nil }

	if _, err := m.Switch(context.Background(), "bob"); err == nil {
		t.Fatal("expected Switch to fail on cred write error")
	}
	if starts != 1 {
		t.Fatalf("server restart count = %d, want 1", starts)
	}
	gotUnified, err := creds.Read(WinCredUnifiedTarget)
	if err != nil || !bytes.Equal(gotUnified, rawAlice) {
		t.Fatalf("unified cred was not rolled back: err=%v raw=%s", err, gotUnified)
	}
	if _, err := creds.Read(WinCredLegacyTarget); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy cred should remain absent after rollback, got err=%v", err)
	}
	if _, err := os.Stat(m.LegacyPath); !os.IsNotExist(err) {
		t.Fatalf("disk legacy file should remain absent after rollback, got err=%v", err)
	}
}

func TestManagerCredentialStoreSwitchRollbackOnVerifyMismatch(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	creds := newFakeCredStore()
	m.ActiveCreds = creds

	rawAlice := testToken(t, "alice@example.com", "ra", time.Now().Add(time.Hour), true)
	rawBob := testToken(t, "bob@example.com", "rb", time.Now().Add(time.Hour), true)
	_ = creds.Write(WinCredUnifiedTarget, WinCredUnifiedUser, rawAlice)
	_ = creds.Write(WinCredLegacyTarget, WinCredLegacyUser, rawAlice)
	if err := os.MkdirAll(filepath.Dir(m.LegacyPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.LegacyPath, rawAlice, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawBob, "bob"); err != nil {
		t.Fatal(err)
	}

	// Return stale alice bytes once bob has been written to trigger verification rollback.
	creds.readOverride = func(target string) ([]byte, error, bool) {
		if target == WinCredUnifiedTarget {
			if e, ok := creds.entries[target]; ok && strings.Contains(string(e.raw), "bob@example.com") {
				return rawAlice, nil, true
			}
		}
		return nil, nil, false
	}

	if _, err := m.Switch(context.Background(), "bob"); err == nil || !strings.Contains(err.Error(), "identity mismatch") {
		t.Fatalf("Switch err = %v, want identity mismatch", err)
	}
	creds.readOverride = nil
	for _, target := range []string{WinCredUnifiedTarget, WinCredLegacyTarget} {
		got, err := creds.Read(target)
		if err != nil || !bytes.Equal(got, rawAlice) {
			t.Fatalf("cred %s was not rolled back: err=%v", target, err)
		}
	}
	if got, err := os.ReadFile(m.LegacyPath); err != nil || !bytes.Equal(got, rawAlice) {
		t.Fatalf("disk legacy mirror was not rolled back: err=%v", err)
	}
}

func TestManagerSSHSwitchSyncsCredentialStore(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	creds := newFakeCredStore()
	m.ActiveCreds = nil
	m.MirrorCreds = creds

	rawAlice := testToken(t, "alice@example.com", "ra", time.Now().Add(time.Hour), true)
	rawBob := testToken(t, "bob@example.com", "rb", time.Now().Add(time.Hour), false)
	if err := os.MkdirAll(filepath.Dir(m.ActivePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ActivePath, rawAlice, 0600); err != nil {
		t.Fatal(err)
	}
	if err := creds.Write(WinCredUnifiedTarget, WinCredUnifiedUser, rawAlice); err != nil {
		t.Fatal(err)
	}
	if err := creds.Write(WinCredLegacyTarget, WinCredLegacyUser, rawAlice); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawBob, "bob"); err != nil {
		t.Fatal(err)
	}

	res, err := m.Switch(context.Background(), "bob")
	if err != nil {
		t.Fatalf("Switch: %v", err)
	}
	if !res.Switched || !res.SavedActive {
		t.Fatalf("Switch result = %+v", res)
	}
	for _, p := range []string{m.ActivePath, m.LegacyPath} {
		if _, doc, err := ReadAuthFile(p); err != nil || doc.Email != "bob@example.com" || !doc.Unified {
			t.Fatalf("active %s = %+v err=%v", p, doc, err)
		}
	}
	if _, err := os.Stat(m.SessionPath); err != nil {
		t.Fatalf("session marker missing: %v", err)
	}
	for _, target := range []string{WinCredUnifiedTarget, WinCredLegacyTarget} {
		gotRaw, err := creds.Read(target)
		if err != nil {
			t.Fatalf("creds.Read(%s): %v", target, err)
		}
		gotDoc, err := ParseAuth(gotRaw)
		if err != nil || gotDoc.Email != "bob@example.com" || !gotDoc.Unified {
			t.Fatalf("cred %s = %+v err=%v", target, gotDoc, err)
		}
	}
	if _, err := m.Store.FindAccount("alice"); err != nil {
		t.Fatalf("previous active was not saved: %v", err)
	}
}

func TestManagerAlreadyActiveSyncsCredentialStoreInSSH(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	creds := newFakeCredStore()
	m.ActiveCreds = nil
	m.MirrorCreds = creds

	rawOld := testToken(t, "bob@example.com", "rb", time.Now().Add(time.Hour), true)
	rawActive := testToken(t, "bob@example.com", "rb", time.Now().Add(2*time.Hour), true)
	if err := os.MkdirAll(filepath.Dir(m.ActivePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ActivePath, rawActive, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawOld, "bob"); err != nil {
		t.Fatal(err)
	}

	res, err := m.Switch(context.Background(), "bob")
	if err != nil {
		t.Fatalf("Switch: %v", err)
	}
	if !res.AlreadyActive || res.Switched {
		t.Fatalf("Switch result = %+v", res)
	}
	for _, target := range []string{WinCredUnifiedTarget, WinCredLegacyTarget} {
		raw, err := creds.Read(target)
		if err != nil || !bytes.Equal(raw, rawActive) {
			t.Fatalf("cred %s = %s err=%v, want active bytes", target, raw, err)
		}
	}
	stored, _, err := m.Store.ListAccounts()
	if err != nil || len(stored) != 1 || !bytes.Equal(stored[0].Raw, rawActive) {
		t.Fatalf("snapshot was not refreshed from active token: %+v err=%v", stored, err)
	}
}

func TestManagerAlreadyActiveSyncFailureRollsBackInSSH(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	creds := newFakeCredStore()
	creds.failWrite[WinCredLegacyTarget] = errors.New("simulated cred write failure")
	m.ActiveCreds = nil
	m.MirrorCreds = creds

	rawOld := testToken(t, "bob@example.com", "rb", time.Now().Add(time.Hour), true)
	rawActive := testToken(t, "bob@example.com", "rb", time.Now().Add(2*time.Hour), true)
	if err := os.MkdirAll(filepath.Dir(m.ActivePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.ActivePath, rawActive, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawOld, "bob"); err != nil {
		t.Fatal(err)
	}

	if _, err := m.Switch(context.Background(), "bob"); err == nil {
		t.Fatal("expected Switch to fail when syncing Credential Manager")
	}
	for _, target := range []string{WinCredUnifiedTarget, WinCredLegacyTarget} {
		if _, err := creds.Read(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("cred %s was not rolled back: err=%v", target, err)
		}
	}
	stored, _, err := m.Store.ListAccounts()
	if err != nil || len(stored) != 1 || !bytes.Equal(stored[0].Raw, rawOld) {
		t.Fatalf("snapshot changed after failed sync: %+v err=%v", stored, err)
	}
	if got, err := os.ReadFile(m.ActivePath); err != nil || !bytes.Equal(got, rawActive) {
		t.Fatalf("active file changed after failed sync: err=%v", err)
	}
}

func TestIsAgyProcessName(t *testing.T) {
	for _, name := range []string{"agy", "agy.exe", "AGY.EXE", "/usr/local/bin/agy"} {
		if !isAgyProcessName(name) {
			t.Errorf("isAgyProcessName(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"", "codex", "codex.exe", "agy-helper.exe", "myagy.exe"} {
		if isAgyProcessName(name) {
			t.Errorf("isAgyProcessName(%q) = true, want false", name)
		}
	}
}

func TestSwitchDoesNotSilentlyOverwriteDifferentMirrorAccount(t *testing.T) {
	root := t.TempDir()
	m := newTestManager(t, root)
	creds := newFakeCredStore()
	m.ActiveCreds = nil
	m.MirrorCreds = creds

	rawAlice := testToken(t, "alice@example.com", "ra", time.Now().Add(time.Hour), true)
	rawBob := testToken(t, "bob@example.com", "rb", time.Now().Add(time.Hour), true)
	if err := os.MkdirAll(filepath.Dir(m.ActivePath), 0700); err != nil {
		t.Fatal(err)
	}
	// Disk (SSH view) holds Alice, while Credential Manager (desktop view) holds Bob.
	if err := os.WriteFile(m.ActivePath, rawAlice, 0600); err != nil {
		t.Fatal(err)
	}
	if err := creds.Write(WinCredUnifiedTarget, WinCredUnifiedUser, rawBob); err != nil {
		t.Fatal(err)
	}
	if err := creds.Write(WinCredLegacyTarget, WinCredLegacyUser, rawBob); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Store.SaveAccount(rawAlice, "alice"); err != nil {
		t.Fatal(err)
	}

	// If an agy process is running, switching to Alice must refuse instead of
	// silently overwriting Bob in Credential Manager via AlreadyActive fast path.
	m.Processes = func() ([]RunningProcess, error) {
		return []RunningProcess{{PID: 42, Command: "agy.exe"}}, nil
	}
	if _, err := m.Switch(context.Background(), "alice"); err == nil {
		t.Fatal("expected Switch to refuse while agy process is running and mirror holds a different account")
	}

	// Once processes are stopped, Switch must back up Bob before syncing Alice.
	m.Processes = func() ([]RunningProcess, error) { return nil, nil }
	res, err := m.Switch(context.Background(), "alice")
	if err != nil {
		t.Fatalf("Switch: %v", err)
	}
	if !res.Switched || !res.SavedActive {
		t.Fatalf("expected full switch with Bob backed up, got %+v", res)
	}
	if _, err := m.Store.FindAccount("bob"); err != nil {
		t.Fatalf("displaced mirror account Bob was not backed up: %v", err)
	}
}
