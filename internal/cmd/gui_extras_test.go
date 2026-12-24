package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/agy"
	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
)

type guiErrorEnvelope struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func guiPostJSON(t *testing.T, h http.Handler, path string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	return guiDo(t, h, http.MethodPost, path, string(data))
}

func guiStubCodexManager(t *testing.T, fn func(*config.Config) (*codex.Manager, error)) {
	t.Helper()
	orig := newCodexManager
	newCodexManager = fn
	t.Cleanup(func() { newCodexManager = orig })
}

func guiStubAgyManager(t *testing.T, fn func(*config.Config) (*agy.Manager, error)) {
	t.Helper()
	orig := newAgyManager
	newAgyManager = fn
	t.Cleanup(func() { newAgyManager = orig })
}

func guiDecodeError(t *testing.T, rr *httptest.ResponseRecorder) guiErrorEnvelope {
	t.Helper()
	var env guiErrorEnvelope
	guiDecode(t, rr, &env)
	return env
}

func guiTestCodexManager(t *testing.T, authPath, codexBin string) *codex.Manager {
	t.Helper()
	return &codex.Manager{
		Store:           codex.NewStore(filepath.Join(t.TempDir(), "codex-store")),
		ActivePath:      authPath,
		CodexHome:       filepath.Dir(authPath),
		CodexBin:        codexBin,
		Processes:       func() ([]codex.RunningProcess, error) { return nil, nil },
		DaemonProcesses: func() ([]codex.RunningProcess, error) { return nil, nil },
		DaemonStatus:    func(context.Context) (codex.DaemonState, error) { return codex.DaemonStopped, nil },
		DaemonStop:      func(context.Context) error { return nil },
		DaemonStart:     func(context.Context) error { return nil },
		Now:             time.Now,
	}
}

func guiTestAgyManager(t *testing.T) *agy.Manager {
	t.Helper()
	root := t.TempDir()
	agyDir := filepath.Join(root, ".gemini", "antigravity-cli")
	m := &agy.Manager{
		Store:        agy.NewStore(filepath.Join(root, "agy-store")),
		AgyHome:      agyDir,
		AgyBin:       "",
		Now:          time.Now,
		ServerStatus: func(context.Context) (agy.ServerState, int, error) { return agy.ServerStopped, 0, nil },
		ServerStop:   func(context.Context) error { return nil },
		ServerStart:  func(context.Context) error { return nil },
		Processes:    func() ([]agy.RunningProcess, error) { return nil, nil },
	}
	m.ActivePath = filepath.Join(agyDir, "antigravity-oauth-token-unified")
	m.LegacyPath = filepath.Join(agyDir, "antigravity-oauth-token")
	m.SessionPath = filepath.Join(agyDir, "antigravity-oauth-token-unified-session")
	return m
}

func guiAgyToken(t *testing.T, email, refresh string, exp time.Time) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"auth_method":    "consumer",
		"unified":        true,
		"id_token_email": email,
		"token": map[string]any{
			"access_token":  "access-" + refresh,
			"refresh_token": refresh,
			"token_type":    "Bearer",
			"expiry":        exp.UTC().Format(time.RFC3339Nano),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func guiPollJob(t *testing.T, h http.Handler, id string, timeout time.Duration) (guiJobView, []byte) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		rr := guiDo(t, h, http.MethodGet, "/api/v1/jobs/"+id, "")
		if rr.Code != http.StatusOK {
			t.Fatalf("GET job %s status=%d body=%s", id, rr.Code, rr.Body.String())
		}
		var view guiJobView
		guiDecode(t, rr, &view)
		if view.State != "running" {
			return view, append([]byte(nil), rr.Body.Bytes()...)
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %s did not finish within %s: %s", id, timeout, rr.Body.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// --- Codex ------------------------------------------------------------------

func TestGUICodexOverview(t *testing.T) {
	t.Run("empty_read_only", func(t *testing.T) {
		_, h, cfgPath := newGUITestServer(t)
		home, _ := os.UserHomeDir()
		mgr := guiTestCodexManager(t, filepath.Join(home, ".codex", "auth.json"), "")
		guiStubCodexManager(t, func(*config.Config) (*codex.Manager, error) { return mgr, nil })

		rr := guiDo(t, h, http.MethodGet, "/api/v1/codex", "")
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		guiAssertJSONContentType(t, rr)
		var resp guiCodexResponse
		guiDecode(t, rr, &resp)
		if resp.CLIAvailable || resp.ActiveExists || resp.ActiveStatus != "missing" {
			t.Errorf("empty overview = %+v", resp)
		}
		if resp.Daemon != "stopped" {
			t.Errorf("daemon = %q, want stopped", resp.Daemon)
		}
		if resp.Accounts == nil || resp.Processes == nil || resp.Warnings == nil || resp.Notes == nil {
			t.Errorf("arrays must be [] not null: %s", rr.Body.String())
		}
		if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
			t.Fatalf("GET /codex must not create config (stat err=%v)", err)
		}
	})

	t.Run("with_active_and_managed", func(t *testing.T) {
		_, h, _ := newGUITestServer(t)
		home, _ := os.UserHomeDir()
		authPath := filepath.Join(home, ".codex", "auth.json")
		if err := os.MkdirAll(filepath.Dir(authPath), 0700); err != nil {
			t.Fatal(err)
		}
		activeRaw := cmdTestAuth(t, "owner@example.com", "acct-owner", "refresh-owner")
		if err := os.WriteFile(authPath, activeRaw, 0600); err != nil {
			t.Fatal(err)
		}
		mgr := guiTestCodexManager(t, authPath, "codex")
		managedRaw := cmdTestAuth(t, "work@example.com", "acct-work", "refresh-work")
		if _, err := mgr.Store.SaveAccount(managedRaw, "work"); err != nil {
			t.Fatal(err)
		}
		guiStubCodexManager(t, func(*config.Config) (*codex.Manager, error) { return mgr, nil })

		rr := guiDo(t, h, http.MethodGet, "/api/v1/codex", "")
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		for _, secret := range []string{
			"owner@example.com", "acct-owner", "refresh-owner",
			"work@example.com", "acct-work", "refresh-work",
		} {
			if strings.Contains(body, secret) {
				t.Fatalf("codex overview leaked %q: %s", secret, body)
			}
		}
		var resp guiCodexResponse
		guiDecode(t, rr, &resp)
		if !resp.CLIAvailable || !resp.ActiveExists || resp.ActivePlan != "plus" || resp.ActiveStatus != "ok" {
			t.Errorf("active overview = %+v", resp)
		}
		if resp.ActiveAccount != display.MaskAccount("owner@example.com") {
			t.Errorf("active_account = %q", resp.ActiveAccount)
		}
		if resp.ManagedCount != 1 || len(resp.Accounts) != 2 {
			t.Errorf("counts = managed:%d accounts:%d", resp.ManagedCount, len(resp.Accounts))
		}
		kinds := map[string]bool{}
		for _, acct := range resp.Accounts {
			kinds[acct.Kind] = true
			if acct.Identity == "" || strings.Contains(acct.Identity, "@") {
				t.Errorf("account identity not masked: %+v", acct)
			}
			if acct.ConflictPaths == nil {
				t.Errorf("conflict_paths must be [] not null: %+v", acct)
			}
		}
		if !kinds["active"] || !kinds["managed"] {
			t.Errorf("account kinds = %v", kinds)
		}
	})
}

func TestGUICodexAdopt(t *testing.T) {
	_, h, _ := newGUITestServer(t)
	home, _ := os.UserHomeDir()
	mgr := guiTestCodexManager(t, filepath.Join(home, ".codex", "auth.json"), "codex")
	guiStubCodexManager(t, func(*config.Config) (*codex.Manager, error) { return mgr, nil })

	sourcePath := filepath.Join(t.TempDir(), "source-auth.json")
	raw := cmdTestAuth(t, "adopt@example.com", "acct-adopt", "refresh-adopt")
	if err := os.WriteFile(sourcePath, raw, 0600); err != nil {
		t.Fatal(err)
	}

	rr := guiPostJSON(t, h, "/api/v1/actions/codex/adopt", map[string]string{"path": "   ", "name": "work"})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("empty path status = %d body=%s", rr.Code, rr.Body.String())
	}

	rr = guiPostJSON(t, h, "/api/v1/actions/codex/adopt", map[string]string{"path": sourcePath, "name": "work"})
	if rr.Code != http.StatusOK {
		t.Fatalf("adopt status = %d body=%s", rr.Code, rr.Body.String())
	}
	guiAssertJSONContentType(t, rr)
	body := rr.Body.String()
	for _, secret := range []string{"adopt@example.com", "acct-adopt", "refresh-adopt"} {
		if strings.Contains(body, secret) {
			t.Fatalf("adopt response leaked %q: %s", secret, body)
		}
	}
	var resp guiCodexAdoptResponse
	guiDecode(t, rr, &resp)
	if !resp.OK || resp.Account.Name != "work" || resp.Account.Plan != "plus" ||
		resp.Account.Identity != display.MaskAccount("adopt@example.com") {
		t.Errorf("adopt response = %+v", resp)
	}
	after, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, raw) {
		t.Fatal("adopt modified the source auth file")
	}
	stored, _, err := mgr.Store.ListAccounts()
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || stored[0].Name != "work" {
		t.Fatalf("stored accounts = %+v", stored)
	}

	missing := filepath.Join(t.TempDir(), "missing-auth.json")
	rr = guiPostJSON(t, h, "/api/v1/actions/codex/adopt", map[string]string{"path": missing, "name": "x"})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("missing source status = %d body=%s", rr.Code, rr.Body.String())
	}
}

func TestGUICodexLoginJob(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		_, h, _ := newGUITestServer(t)
		raw := cmdTestAuth(t, "login@example.com", "acct-login", "refresh-login")
		var mgr *codex.Manager
		mgr = &codex.Manager{
			Store:    codex.NewStore(filepath.Join(t.TempDir(), "codex-store")),
			CodexBin: "codex",
			LoginRunner: func(_ context.Context, home string, deviceAuth bool) error {
				if !deviceAuth {
					return errors.New("expected device auth")
				}
				if mgr.Stdout != nil {
					fmt.Fprintln(mgr.Stdout, "open https://example.test/device \x1b[31m")
				}
				if mgr.Stderr != nil {
					fmt.Fprintln(mgr.Stderr, "device code: ABCD-1234")
				}
				return os.WriteFile(filepath.Join(home, "auth.json"), raw, 0600)
			},
		}
		guiStubCodexManager(t, func(*config.Config) (*codex.Manager, error) { return mgr, nil })

		rr := guiPostJSON(t, h, "/api/v1/actions/codex/login", map[string]any{"name": "work", "device_auth": true})
		if rr.Code != http.StatusOK {
			t.Fatalf("login start status = %d body=%s", rr.Code, rr.Body.String())
		}
		var start guiJobStartResponse
		guiDecode(t, rr, &start)
		if start.JobID == "" || start.Job.ID != start.JobID || start.Job.Kind != "codex_login" {
			t.Fatalf("start response = %+v", start)
		}
		if start.Job.Output == nil {
			t.Error("initial job output must be [] not null")
		}

		view, bodyBytes := guiPollJob(t, h, start.JobID, 10*time.Second)
		if view.State != "succeeded" {
			t.Fatalf("job state = %q message=%q output=%v", view.State, view.Message, view.Output)
		}
		if _, err := time.Parse(time.RFC3339, view.FinishedAt); err != nil {
			t.Errorf("finished_at = %q (%v)", view.FinishedAt, err)
		}
		if len(view.Output) < 2 {
			t.Fatalf("output lines = %v", view.Output)
		}
		foundDevice := false
		for _, line := range view.Output {
			if strings.Contains(line, "\x1b") {
				t.Fatalf("job output kept control chars: %q", line)
			}
			if strings.Contains(line, "device code: ABCD-1234") {
				foundDevice = true
			}
		}
		if !foundDevice {
			t.Errorf("captured output missing device code: %v", view.Output)
		}
		body := string(bodyBytes)
		for _, secret := range []string{"login@example.com", "acct-login", "refresh-login"} {
			if strings.Contains(body, secret) {
				t.Fatalf("job response leaked %q: %s", secret, body)
			}
		}
		var result struct {
			Result guiCodexAccountResult `json:"result"`
		}
		if err := json.Unmarshal(bodyBytes, &result); err != nil {
			t.Fatal(err)
		}
		if result.Result.Account.Name != "work" ||
			result.Result.Account.Identity != display.MaskAccount("login@example.com") ||
			result.Result.Account.Plan != "plus" {
			t.Errorf("job result = %+v", result.Result)
		}
		stored, _, err := mgr.Store.ListAccounts()
		if err != nil {
			t.Fatal(err)
		}
		if len(stored) != 1 || stored[0].Name != "work" {
			t.Errorf("stored accounts = %+v", stored)
		}

		// Unknown job ids return the localized 404 envelope.
		rr = guiDo(t, h, http.MethodGet, "/api/v1/jobs/missing", "")
		if rr.Code != http.StatusNotFound {
			t.Fatalf("unknown job GET status = %d", rr.Code)
		}
		env := guiDecodeError(t, rr)
		if env.Code != "job_not_found" || env.Error != i18n.T("gui.api.job_not_found") {
			t.Errorf("unknown job envelope = %+v", env)
		}
		rr = guiDo(t, h, http.MethodPost, "/api/v1/jobs/missing/cancel", "")
		if rr.Code != http.StatusNotFound {
			t.Fatalf("unknown job cancel status = %d", rr.Code)
		}
		if env = guiDecodeError(t, rr); env.Code != "job_not_found" {
			t.Errorf("unknown cancel envelope = %+v", env)
		}
	})

	t.Run("failure_sanitized", func(t *testing.T) {
		_, h, _ := newGUITestServer(t)
		mgr := &codex.Manager{
			Store:    codex.NewStore(filepath.Join(t.TempDir(), "codex-store")),
			CodexBin: "codex",
			LoginRunner: func(context.Context, string, bool) error {
				return errors.New("boom \x1b[31m")
			},
		}
		guiStubCodexManager(t, func(*config.Config) (*codex.Manager, error) { return mgr, nil })
		rr := guiPostJSON(t, h, "/api/v1/actions/codex/login", map[string]any{"name": ""})
		if rr.Code != http.StatusOK {
			t.Fatalf("login start status = %d body=%s", rr.Code, rr.Body.String())
		}
		var start guiJobStartResponse
		guiDecode(t, rr, &start)
		view, _ := guiPollJob(t, h, start.JobID, 10*time.Second)
		if view.State != "failed" {
			t.Fatalf("state = %q, want failed", view.State)
		}
		if !strings.Contains(view.Message, "boom") || strings.ContainsRune(view.Message, '\x1b') {
			t.Errorf("failure message = %q", view.Message)
		}
	})

	t.Run("cancel", func(t *testing.T) {
		_, h, _ := newGUITestServer(t)
		started := make(chan struct{})
		mgr := &codex.Manager{
			Store:    codex.NewStore(filepath.Join(t.TempDir(), "codex-store")),
			CodexBin: "codex",
			LoginRunner: func(ctx context.Context, _ string, _ bool) error {
				close(started)
				<-ctx.Done()
				return ctx.Err()
			},
		}
		guiStubCodexManager(t, func(*config.Config) (*codex.Manager, error) { return mgr, nil })
		rr := guiPostJSON(t, h, "/api/v1/actions/codex/login", map[string]any{"name": "cancel-me"})
		if rr.Code != http.StatusOK {
			t.Fatalf("login start status = %d body=%s", rr.Code, rr.Body.String())
		}
		var start guiJobStartResponse
		guiDecode(t, rr, &start)
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("login runner did not start")
		}
		rr = guiDo(t, h, http.MethodPost, "/api/v1/jobs/"+start.JobID+"/cancel", "")
		if rr.Code != http.StatusOK {
			t.Fatalf("cancel status = %d body=%s", rr.Code, rr.Body.String())
		}
		var view guiJobView
		guiDecode(t, rr, &view)
		if view.State != "canceled" {
			t.Fatalf("canceled job state = %q", view.State)
		}
		rr = guiDo(t, h, http.MethodGet, "/api/v1/jobs/"+start.JobID, "")
		guiDecode(t, rr, &view)
		if view.State != "canceled" {
			t.Errorf("job state after cancel = %q", view.State)
		}
	})

	t.Run("cli_unavailable", func(t *testing.T) {
		_, h, _ := newGUITestServer(t)
		mgr := &codex.Manager{Store: codex.NewStore(filepath.Join(t.TempDir(), "codex-store"))}
		guiStubCodexManager(t, func(*config.Config) (*codex.Manager, error) { return mgr, nil })
		rr := guiPostJSON(t, h, "/api/v1/actions/codex/login", map[string]any{"name": "work"})
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		env := guiDecodeError(t, rr)
		if env.Code != "cli_unavailable" || env.Error != i18n.T("gui.api.cli_unavailable", "codex") {
			t.Errorf("envelope = %+v", env)
		}
	})
}

func guiSetupCodexEval(t *testing.T, serverURL string, authRaw []byte) http.Handler {
	t.Helper()
	_, h, cfgPath := newGUITestServer(t)
	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0700); err != nil {
		t.Fatal(err)
	}
	if authRaw != nil {
		if err := os.WriteFile(authPath, authRaw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.DefaultTestConfig()
	cx := cfg.Providers["codex"]
	cx.Endpoint = serverURL
	cfg.Providers["codex"] = cx
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestGUICodexEvalValidation(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "should not be called", http.StatusInternalServerError)
	}))
	defer server.Close()

	t.Run("confirm_required", func(t *testing.T) {
		calls.Store(0)
		h := guiSetupCodexEval(t, server.URL, cmdTestAuth(t, "a@example.com", "acct", "refresh"))
		rr := guiPostJSON(t, h, "/api/v1/actions/codex/eval", map[string]any{"model": "", "deep": false, "confirm": false})
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		if env := guiDecodeError(t, rr); env.Code != "confirm_required" {
			t.Errorf("envelope = %+v", env)
		}
		if calls.Load() != 0 {
			t.Fatalf("server called %d times", calls.Load())
		}
	})

	t.Run("expired_token_zero_requests", func(t *testing.T) {
		calls.Store(0)
		raw := cmdTestAuthAt(t, "a@example.com", "acct", "refresh", time.Now().Add(-time.Hour))
		h := guiSetupCodexEval(t, server.URL, raw)
		rr := guiPostJSON(t, h, "/api/v1/actions/codex/eval", map[string]any{"confirm": true})
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		env := guiDecodeError(t, rr)
		if env.Error != i18n.T("codex.error.eval_expired") {
			t.Errorf("error = %q, want %q", env.Error, i18n.T("codex.error.eval_expired"))
		}
		if calls.Load() != 0 {
			t.Fatalf("server called %d times", calls.Load())
		}
	})

	t.Run("missing_refresh_zero_requests", func(t *testing.T) {
		calls.Store(0)
		h := guiSetupCodexEval(t, server.URL, cmdTestAuth(t, "a@example.com", "acct", ""))
		rr := guiPostJSON(t, h, "/api/v1/actions/codex/eval", map[string]any{"confirm": true})
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		if env := guiDecodeError(t, rr); env.Error != i18n.T("codex.error.eval_oauth_required") {
			t.Errorf("error = %q", env.Error)
		}
		if calls.Load() != 0 {
			t.Fatalf("server called %d times", calls.Load())
		}
	})

	t.Run("missing_account_id_zero_requests", func(t *testing.T) {
		calls.Store(0)
		h := guiSetupCodexEval(t, server.URL, cmdTestAuth(t, "a@example.com", "", "refresh"))
		rr := guiPostJSON(t, h, "/api/v1/actions/codex/eval", map[string]any{"confirm": true})
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		if env := guiDecodeError(t, rr); env.Error != i18n.T("codex.error.eval_account_id") {
			t.Errorf("error = %q", env.Error)
		}
		if calls.Load() != 0 {
			t.Fatalf("server called %d times", calls.Load())
		}
	})

	t.Run("missing_auth_zero_requests", func(t *testing.T) {
		calls.Store(0)
		h := guiSetupCodexEval(t, server.URL, nil)
		rr := guiPostJSON(t, h, "/api/v1/actions/codex/eval", map[string]any{"confirm": true})
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		if calls.Load() != 0 {
			t.Fatalf("server called %d times", calls.Load())
		}
	})
}

func TestGUICodexEvalSuccess(t *testing.T) {
	server := codexEvalFakeServer(t)
	defer server.Close()
	authRaw := cmdTestAuth(t, "0b8r40a@example.com", "acct-secret-id", "refresh-secret")
	h := guiSetupCodexEval(t, server.URL, authRaw)
	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")

	rr := guiPostJSON(t, h, "/api/v1/actions/codex/eval", map[string]any{"model": "", "deep": false, "confirm": true})
	if rr.Code != http.StatusOK {
		t.Fatalf("eval start status = %d body=%s", rr.Code, rr.Body.String())
	}
	var start guiJobStartResponse
	guiDecode(t, rr, &start)
	if start.JobID == "" || start.Job.Kind != "codex_eval" {
		t.Fatalf("start response = %+v", start)
	}
	view, bodyBytes := guiPollJob(t, h, start.JobID, 15*time.Second)
	if view.State != "succeeded" {
		t.Fatalf("job state = %q message=%q", view.State, view.Message)
	}
	body := string(bodyBytes)
	for _, secret := range []string{"0b8r40a@example.com", "acct-secret-id", "refresh-secret"} {
		if strings.Contains(body, secret) {
			t.Fatalf("eval job leaked %q: %s", secret, body)
		}
	}
	var result struct {
		Result provider.CodexEvalReport `json:"result"`
	}
	if err := json.Unmarshal(bodyBytes, &result); err != nil {
		t.Fatalf("decode report: %v\n%s", err, body)
	}
	report := result.Result
	if report.Account != display.MaskAccount("0b8r40a@example.com") {
		t.Errorf("report account = %q", report.Account)
	}
	if report.Verdict != "degraded" || report.Requests != 1 {
		t.Errorf("report verdict=%q requests=%d", report.Verdict, report.Requests)
	}
	after, err := os.ReadFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, authRaw) {
		t.Fatal("eval modified active auth.json")
	}
}

func TestGUICodexSessions(t *testing.T) {
	t.Run("status_read_only", func(t *testing.T) {
		_, h, cfgPath := newGUITestServer(t)
		home, _ := os.UserHomeDir()
		mgr := guiTestCodexManager(t, filepath.Join(home, ".codex", "auth.json"), "codex")
		mgr.CodexHome = filepath.Join(t.TempDir(), "codex-home")
		guiStubCodexManager(t, func(*config.Config) (*codex.Manager, error) { return mgr, nil })

		rr := guiDo(t, h, http.MethodGet, "/api/v1/codex/sessions", "")
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		guiAssertJSONContentType(t, rr)
		var resp guiCodexSessionsStatus
		guiDecode(t, rr, &resp)
		if resp.CodexHome != mgr.CodexHome || resp.Daemon != "stopped" {
			t.Errorf("sessions status = %+v", resp)
		}
		if resp.Processes == nil || resp.Warnings == nil {
			t.Errorf("arrays must be [] not null: %s", rr.Body.String())
		}
		if resp.Backups.LatestCreatedAt != "" {
			t.Errorf("latest_created_at = %q, want empty", resp.Backups.LatestCreatedAt)
		}
		if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
			t.Fatalf("GET sessions must not create config (stat err=%v)", err)
		}
	})

	t.Run("confirm_required", func(t *testing.T) {
		_, h, _ := newGUITestServer(t)
		called := false
		guiStubCodexManager(t, func(*config.Config) (*codex.Manager, error) {
			called = true
			return guiTestCodexManager(t, filepath.Join(t.TempDir(), "auth.json"), "codex"), nil
		})
		for _, path := range []string{
			"/api/v1/actions/codex/sessions/unscope",
			"/api/v1/actions/codex/sessions/repair",
			"/api/v1/actions/codex/sessions/restore",
		} {
			rr := guiPostJSON(t, h, path, map[string]any{"dry_run": false, "all": true, "confirm": false})
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("%s status = %d body=%s", path, rr.Code, rr.Body.String())
			}
			if env := guiDecodeError(t, rr); env.Code != "confirm_required" {
				t.Errorf("%s envelope = %+v", path, env)
			}
		}
		if called {
			t.Error("manager was created despite missing confirmation")
		}
	})

	t.Run("dry_run_fixture", func(t *testing.T) {
		_, h, _ := newGUITestServer(t)
		codexHome := filepath.Join(t.TempDir(), "codex-home")
		mgr := &codex.Manager{
			Store:           codex.NewStore(filepath.Join(t.TempDir(), "codex-store")),
			CodexHome:       codexHome,
			CodexBin:        "codex",
			Processes:       func() ([]codex.RunningProcess, error) { return nil, nil },
			DaemonProcesses: func() ([]codex.RunningProcess, error) { return nil, nil },
			DaemonStatus:    func(context.Context) (codex.DaemonState, error) { return codex.DaemonStopped, nil },
			DaemonStop:      func(context.Context) error { return nil },
			DaemonStart:     func(context.Context) error { return nil },
			IsTTY:           func() bool { return false },
			Now:             time.Now,
		}
		guiStubCodexManager(t, func(*config.Config) (*codex.Manager, error) { return mgr, nil })

		line := `{"timestamp":"2026-12-16T10:00:00Z","type":"session_meta","payload":{"id":"tid-1","session_id":"tid-1","cwd":"/tmp","originator":"cli","cli_version":"0.177.4","source":"cli","model_provider":"openai","account_scoped":true,"creator_user_id":"user-tid-1","creator_account_id":"acct-tid-1"}}` + "\n"
		rolloutPath := filepath.Join(codexHome, "sessions", "2026", "12", "16", "rollout-2026-12-16T10-00-00-tid-1.jsonl")
		if err := os.MkdirAll(filepath.Dir(rolloutPath), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(rolloutPath, []byte(line), 0600); err != nil {
			t.Fatal(err)
		}

		rr := guiPostJSON(t, h, "/api/v1/actions/codex/sessions/unscope", map[string]any{"dry_run": true, "all": true})
		if rr.Code != http.StatusOK {
			t.Fatalf("dry-run status = %d body=%s", rr.Code, rr.Body.String())
		}
		var res guiSessionOperationResult
		guiDecode(t, rr, &res)
		if !res.DryRun || res.WouldChange != 1 || res.Changed != 0 || res.Command != "unscope" {
			t.Errorf("dry-run result = %+v", res)
		}
		if len(res.Files) != 1 || res.Files[0].ThreadID != "tid-1" || res.Files[0].Status != "would_change" {
			t.Errorf("dry-run files = %+v", res.Files)
		}
		if res.BackupIDs == nil || res.Notes == nil || res.Warnings == nil || res.Files == nil {
			t.Errorf("arrays must be [] not null: %+v", res)
		}
		after, err := os.ReadFile(rolloutPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != line {
			t.Fatal("dry-run modified rollout file")
		}

		rr = guiPostJSON(t, h, "/api/v1/actions/codex/sessions/restore", map[string]any{"dry_run": true, "all": true})
		if rr.Code != http.StatusOK {
			t.Fatalf("restore dry-run status = %d body=%s", rr.Code, rr.Body.String())
		}
		guiDecode(t, rr, &res)
		if !res.DryRun || res.Command != "restore" {
			t.Errorf("restore dry-run result = %+v", res)
		}
	})

	t.Run("non_dry_run_requires_nothing_for_empty_store", func(t *testing.T) {
		_, h, _ := newGUITestServer(t)
		mgr := &codex.Manager{
			Store:           codex.NewStore(filepath.Join(t.TempDir(), "codex-store")),
			CodexHome:       filepath.Join(t.TempDir(), "codex-home"),
			CodexBin:        "codex",
			Processes:       func() ([]codex.RunningProcess, error) { return nil, nil },
			DaemonProcesses: func() ([]codex.RunningProcess, error) { return nil, nil },
			DaemonStatus:    func(context.Context) (codex.DaemonState, error) { return codex.DaemonStopped, nil },
			DaemonStop:      func(context.Context) error { return nil },
			DaemonStart:     func(context.Context) error { return nil },
			IsTTY:           func() bool { return false },
			Now:             time.Now,
		}
		guiStubCodexManager(t, func(*config.Config) (*codex.Manager, error) { return mgr, nil })
		rr := guiPostJSON(t, h, "/api/v1/actions/codex/sessions/unscope", map[string]any{"dry_run": false, "all": true, "confirm": true})
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		var res guiSessionOperationResult
		guiDecode(t, rr, &res)
		if res.DryRun || res.Command != "unscope" {
			t.Errorf("result = %+v", res)
		}
	})
}

// --- Agy --------------------------------------------------------------------

func TestGUIAgyOverviewAndAdopt(t *testing.T) {
	t.Run("empty_read_only", func(t *testing.T) {
		_, h, cfgPath := newGUITestServer(t)
		mgr := guiTestAgyManager(t)
		guiStubAgyManager(t, func(*config.Config) (*agy.Manager, error) { return mgr, nil })
		rr := guiDo(t, h, http.MethodGet, "/api/v1/agy", "")
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		guiAssertJSONContentType(t, rr)
		var resp guiAgyResponse
		guiDecode(t, rr, &resp)
		if resp.ActiveExists || resp.ActiveStatus != "missing" || resp.Server != "stopped" {
			t.Errorf("empty agy overview = %+v", resp)
		}
		if resp.Accounts == nil || resp.Warnings == nil || resp.Notes == nil {
			t.Errorf("arrays must be [] not null: %s", rr.Body.String())
		}
		if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
			t.Fatalf("GET /agy must not create config (stat err=%v)", err)
		}
	})

	t.Run("active_and_managed", func(t *testing.T) {
		_, h, _ := newGUITestServer(t)
		mgr := guiTestAgyManager(t)
		if err := os.MkdirAll(filepath.Dir(mgr.ActivePath), 0700); err != nil {
			t.Fatal(err)
		}
		activeRaw := guiAgyToken(t, "agy-active@example.com", "refresh-agy-active", time.Now().Add(time.Hour))
		if err := os.WriteFile(mgr.ActivePath, activeRaw, 0600); err != nil {
			t.Fatal(err)
		}
		managedRaw := guiAgyToken(t, "agy-work@example.com", "refresh-agy-work", time.Now().Add(time.Hour))
		if _, err := mgr.Store.SaveAccount(managedRaw, "work"); err != nil {
			t.Fatal(err)
		}
		guiStubAgyManager(t, func(*config.Config) (*agy.Manager, error) { return mgr, nil })

		rr := guiDo(t, h, http.MethodGet, "/api/v1/agy", "")
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		for _, secret := range []string{
			"agy-active@example.com", "refresh-agy-active", "access-refresh-agy-active",
			"agy-work@example.com", "refresh-agy-work", "access-refresh-agy-work",
		} {
			if strings.Contains(body, secret) {
				t.Fatalf("agy overview leaked %q: %s", secret, body)
			}
		}
		var resp guiAgyResponse
		guiDecode(t, rr, &resp)
		if !resp.ActiveExists || resp.ActiveStatus != "ok" || resp.ActiveAccount != display.MaskAccount("agy-active@example.com") {
			t.Errorf("active agy overview = %+v", resp)
		}
		if resp.ManagedCount != 1 || len(resp.Accounts) != 2 {
			t.Errorf("counts = managed:%d accounts:%d", resp.ManagedCount, len(resp.Accounts))
		}
		kinds := map[string]bool{}
		for _, acct := range resp.Accounts {
			kinds[acct.Kind] = true
			if acct.Identity == "" || strings.Contains(acct.Identity, "@") || acct.ConflictPaths == nil {
				t.Errorf("agy account view = %+v", acct)
			}
		}
		if !kinds["active"] || !kinds["managed"] {
			t.Errorf("kinds = %v", kinds)
		}
	})

	t.Run("adopt", func(t *testing.T) {
		_, h, _ := newGUITestServer(t)
		mgr := guiTestAgyManager(t)
		guiStubAgyManager(t, func(*config.Config) (*agy.Manager, error) { return mgr, nil })
		sourcePath := filepath.Join(t.TempDir(), "agy-source.json")
		raw := guiAgyToken(t, "agy-adopt@example.com", "refresh-agy-adopt", time.Now().Add(time.Hour))
		if err := os.WriteFile(sourcePath, raw, 0600); err != nil {
			t.Fatal(err)
		}
		rr := guiPostJSON(t, h, "/api/v1/actions/agy/adopt", map[string]string{"path": "", "name": "work"})
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("empty path status = %d", rr.Code)
		}
		rr = guiPostJSON(t, h, "/api/v1/actions/agy/adopt", map[string]string{"path": sourcePath, "name": "work"})
		if rr.Code != http.StatusOK {
			t.Fatalf("adopt status = %d body=%s", rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		for _, secret := range []string{"agy-adopt@example.com", "refresh-agy-adopt", "access-refresh-agy-adopt"} {
			if strings.Contains(body, secret) {
				t.Fatalf("agy adopt leaked %q: %s", secret, body)
			}
		}
		var resp guiAgyAdoptResponse
		guiDecode(t, rr, &resp)
		if !resp.OK || resp.Account.Name != "work" ||
			resp.Account.Identity != display.MaskAccount("agy-adopt@example.com") {
			t.Errorf("adopt response = %+v", resp)
		}
		after, err := os.ReadFile(sourcePath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(after, raw) {
			t.Fatal("agy adopt modified source file")
		}
		stored, _, err := mgr.Store.ListAccounts()
		if err != nil {
			t.Fatal(err)
		}
		if len(stored) != 1 || stored[0].Name != "work" {
			t.Errorf("stored agy accounts = %+v", stored)
		}
	})
}

// --- Update -----------------------------------------------------------------

func TestGUIUpdateCheckAndInstall(t *testing.T) {
	_, h, _ := newGUITestServer(t)
	origCheck, origInstall := guiUpdateCheck, guiUpdateInstall
	t.Cleanup(func() {
		guiUpdateCheck, guiUpdateInstall = origCheck, origInstall
	})

	checkCalls, installCalls := 0, 0
	var checkInfo updateInfo
	var checkErr, installErr error
	var installArg updateInfo
	guiUpdateCheck = func() (updateInfo, error) {
		checkCalls++
		return checkInfo, checkErr
	}
	guiUpdateInstall = func(info updateInfo) error {
		installCalls++
		installArg = info
		return installErr
	}

	// GET /update/check states.
	checkInfo = updateInfo{Current: "0.16.0", Latest: "0.17.0", ReleaseTag: "v0.17.0", UpdateAvailable: true}
	rr := guiDo(t, h, http.MethodGet, "/api/v1/update/check", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("check available status = %d body=%s", rr.Code, rr.Body.String())
	}
	guiAssertJSONContentType(t, rr)
	var checkResp guiUpdateCheckResponse
	guiDecode(t, rr, &checkResp)
	if checkResp.Current != "0.16.0" || checkResp.Latest != "0.17.0" || !checkResp.UpdateAvailable || checkResp.UpToDate || checkResp.SkippedNewer || checkResp.ReleaseTag != "v0.17.0" {
		t.Errorf("check available response = %+v", checkResp)
	}

	checkInfo = updateInfo{Current: "0.17.0", Latest: "0.17.0", ReleaseTag: "v0.17.0", UpToDate: true}
	rr = guiDo(t, h, http.MethodGet, "/api/v1/update/check", "")
	guiDecode(t, rr, &checkResp)
	if !checkResp.UpToDate || checkResp.UpdateAvailable || checkResp.SkippedNewer {
		t.Errorf("check up-to-date response = %+v", checkResp)
	}

	checkInfo = updateInfo{Current: "0.18.0", Latest: "0.17.0", ReleaseTag: "v0.17.0", SkippedNewer: true}
	rr = guiDo(t, h, http.MethodGet, "/api/v1/update/check", "")
	guiDecode(t, rr, &checkResp)
	if !checkResp.SkippedNewer || checkResp.UpdateAvailable || checkResp.UpToDate {
		t.Errorf("check skipped response = %+v", checkResp)
	}

	checkErr = errors.New("offline \x1b[31m")
	rr = guiDo(t, h, http.MethodGet, "/api/v1/update/check", "")
	if rr.Code != http.StatusBadGateway {
		t.Fatalf("check error status = %d body=%s", rr.Code, rr.Body.String())
	}
	env := guiDecodeError(t, rr)
	if env.Code != "update_check_failed" || !strings.Contains(env.Error, "offline") || strings.ContainsRune(env.Error, '\x1b') {
		t.Errorf("check error envelope = %+v", env)
	}
	checkErr = nil

	// Install confirmation is required before any check/install call.
	checkCalls, installCalls = 0, 0
	rr = guiPostJSON(t, h, "/api/v1/actions/update/install", map[string]any{"confirm": false})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("install no confirm status = %d body=%s", rr.Code, rr.Body.String())
	}
	if env = guiDecodeError(t, rr); env.Code != "confirm_required" {
		t.Errorf("install no confirm envelope = %+v", env)
	}
	if installCalls != 0 || checkCalls != 0 {
		t.Errorf("no-confirm install called check=%d install=%d", checkCalls, installCalls)
	}

	// No update available: no install.
	checkInfo = updateInfo{Current: "0.17.0", Latest: "0.17.0", ReleaseTag: "v0.17.0", UpToDate: true}
	rr = guiPostJSON(t, h, "/api/v1/actions/update/install", map[string]any{"confirm": true})
	if rr.Code != http.StatusOK {
		t.Fatalf("install no update status = %d body=%s", rr.Code, rr.Body.String())
	}
	var installResp guiUpdateInstallResponse
	guiDecode(t, rr, &installResp)
	if !installResp.OK || installResp.Updated || installResp.RestartRequired || installResp.Current != "0.17.0" || installResp.Message != "" {
		t.Errorf("install no update response = %+v", installResp)
	}
	if installCalls != 0 {
		t.Errorf("install called %d times when up to date", installCalls)
	}

	// Available update: install called once, restart required, no auto-quit.
	checkInfo = updateInfo{Current: "0.16.0", Latest: "0.17.0", ReleaseTag: "v0.17.0", UpdateAvailable: true}
	installCalls = 0
	rr = guiPostJSON(t, h, "/api/v1/actions/update/install", map[string]any{"confirm": true})
	if rr.Code != http.StatusOK {
		t.Fatalf("install available status = %d body=%s", rr.Code, rr.Body.String())
	}
	guiDecode(t, rr, &installResp)
	if !installResp.OK || !installResp.Updated || !installResp.RestartRequired || installResp.Current != "0.16.0" || installResp.Latest != "0.17.0" {
		t.Errorf("install available response = %+v", installResp)
	}
	if installCalls != 1 || installArg.Latest != "0.17.0" {
		t.Errorf("install calls=%d arg=%+v", installCalls, installArg)
	}

	// Install error is sanitized and mapped to 502.
	installErr = errors.New("checksum \x1b[0mfailed")
	rr = guiPostJSON(t, h, "/api/v1/actions/update/install", map[string]any{"confirm": true})
	if rr.Code != http.StatusBadGateway {
		t.Fatalf("install error status = %d body=%s", rr.Code, rr.Body.String())
	}
	env = guiDecodeError(t, rr)
	if env.Code != "update_install_failed" || !strings.Contains(env.Error, "checksum") || strings.ContainsRune(env.Error, '\x1b') {
		t.Errorf("install error envelope = %+v", env)
	}
	installErr = nil

	// Re-check failure during install returns 502 and does not install.
	checkErr = errors.New("offline")
	installCalls = 0
	rr = guiPostJSON(t, h, "/api/v1/actions/update/install", map[string]any{"confirm": true})
	if rr.Code != http.StatusBadGateway {
		t.Fatalf("install recheck error status = %d", rr.Code)
	}
	if env = guiDecodeError(t, rr); env.Code != "update_check_failed" {
		t.Errorf("install recheck envelope = %+v", env)
	}
	if installCalls != 0 {
		t.Errorf("install called %d times after check failure", installCalls)
	}
}

// --- Alias ------------------------------------------------------------------

func TestGUIAliasExtras(t *testing.T) {
	_, h, _ := newGUITestServer(t)
	origGOOS := goos
	goos = "linux"
	t.Cleanup(func() { goos = origGOOS })
	t.Setenv("SHELL", "/bin/zsh")
	home, _ := os.UserHomeDir()
	rcFile := filepath.Join(home, ".zshrc")

	rr := guiDo(t, h, http.MethodGet, "/api/v1/alias", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("alias GET status = %d body=%s", rr.Code, rr.Body.String())
	}
	guiAssertJSONContentType(t, rr)
	var aliasResp guiAliasResponse
	guiDecode(t, rr, &aliasResp)
	if !aliasResp.Supported || aliasResp.Shell != "/bin/zsh" || aliasResp.RCFile != rcFile ||
		aliasResp.Installed || aliasResp.ForeignAlias || aliasResp.PlatformError != "" {
		t.Errorf("alias initial = %+v", aliasResp)
	}

	// Not-installed uninstall reports removed=false without creating the rc file.
	rr = guiPostJSON(t, h, "/api/v1/actions/alias/uninstall", map[string]any{"confirm": true})
	if rr.Code != http.StatusOK {
		t.Fatalf("uninstall absent status = %d body=%s", rr.Code, rr.Body.String())
	}
	var uninstallResp guiAliasUninstallResponse
	guiDecode(t, rr, &uninstallResp)
	if !uninstallResp.OK || uninstallResp.Removed || uninstallResp.RCFile != rcFile {
		t.Errorf("uninstall absent response = %+v", uninstallResp)
	}
	if _, err := os.Stat(rcFile); !os.IsNotExist(err) {
		t.Fatalf("uninstall absent created rc file (stat err=%v)", err)
	}

	// Install requires confirmation.
	rr = guiPostJSON(t, h, "/api/v1/actions/alias/install", map[string]any{"confirm": false})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("install no confirm status = %d", rr.Code)
	}
	if env := guiDecodeError(t, rr); env.Code != "confirm_required" {
		t.Errorf("install no confirm envelope = %+v", env)
	}

	rr = guiPostJSON(t, h, "/api/v1/actions/alias/install", map[string]any{"confirm": true})
	if rr.Code != http.StatusOK {
		t.Fatalf("install status = %d body=%s", rr.Code, rr.Body.String())
	}
	var installResp guiAliasInstallResponse
	guiDecode(t, rr, &installResp)
	if !installResp.OK || !installResp.Installed || installResp.Overwritten || installResp.RCFile != rcFile {
		t.Errorf("install response = %+v", installResp)
	}
	content, err := os.ReadFile(rcFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "# token-usage alias\nalias tu='token-usage'") {
		t.Errorf("rc file missing alias block: %q", string(content))
	}
	if count := strings.Count(string(content), "alias tu='token-usage'"); count != 1 {
		t.Errorf("alias line count = %d, want 1", count)
	}

	rr = guiDo(t, h, http.MethodGet, "/api/v1/alias", "")
	guiDecode(t, rr, &aliasResp)
	if !aliasResp.Installed || aliasResp.ForeignAlias {
		t.Errorf("alias after install = %+v", aliasResp)
	}

	// Re-install overwrites without duplicating lines and creates a backup.
	rr = guiPostJSON(t, h, "/api/v1/actions/alias/install", map[string]any{"confirm": true})
	if rr.Code != http.StatusOK {
		t.Fatalf("reinstall status = %d body=%s", rr.Code, rr.Body.String())
	}
	guiDecode(t, rr, &installResp)
	if !installResp.Overwritten {
		t.Errorf("reinstall response = %+v", installResp)
	}
	content, err = os.ReadFile(rcFile)
	if err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(string(content), "alias tu='token-usage'"); count != 1 {
		t.Errorf("alias line count after overwrite = %d, want 1", count)
	}
	if _, err := os.Stat(rcFile + ".tu-bak"); err != nil {
		t.Errorf("overwrite did not keep backup: %v", err)
	}

	// Uninstall removes the alias and reports removed=true.
	rr = guiPostJSON(t, h, "/api/v1/actions/alias/uninstall", map[string]any{"confirm": true})
	if rr.Code != http.StatusOK {
		t.Fatalf("uninstall status = %d body=%s", rr.Code, rr.Body.String())
	}
	guiDecode(t, rr, &uninstallResp)
	if !uninstallResp.OK || !uninstallResp.Removed {
		t.Errorf("uninstall response = %+v", uninstallResp)
	}
	content, err = os.ReadFile(rcFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(content), "alias tu='token-usage'") {
		t.Errorf("alias still present after uninstall: %q", string(content))
	}

	// Foreign user alias must never be overwritten.
	t.Setenv("SHELL", "/bin/bash")
	bashRC := filepath.Join(home, ".bashrc")
	foreign := "alias tu='my-other-tool'\n"
	if err := os.WriteFile(bashRC, []byte(foreign), 0644); err != nil {
		t.Fatal(err)
	}
	rr = guiDo(t, h, http.MethodGet, "/api/v1/alias", "")
	guiDecode(t, rr, &aliasResp)
	if !aliasResp.Supported || aliasResp.Installed || !aliasResp.ForeignAlias || aliasResp.RCFile != bashRC {
		t.Errorf("foreign alias status = %+v", aliasResp)
	}
	rr = guiPostJSON(t, h, "/api/v1/actions/alias/install", map[string]any{"confirm": true})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("foreign install status = %d body=%s", rr.Code, rr.Body.String())
	}
	if env := guiDecodeError(t, rr); env.Error != i18n.T("error.alias.foreign_exists", bashRC) {
		t.Errorf("foreign install envelope = %+v", env)
	}
	content, err = os.ReadFile(bashRC)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != foreign {
		t.Fatalf("foreign alias file changed: %q", string(content))
	}
	rr = guiPostJSON(t, h, "/api/v1/actions/alias/uninstall", map[string]any{"confirm": true})
	if rr.Code != http.StatusOK {
		t.Fatalf("foreign uninstall status = %d", rr.Code)
	}
	guiDecode(t, rr, &uninstallResp)
	if uninstallResp.Removed {
		t.Error("foreign alias must not be removed")
	}

	// Windows reports unsupported without a JSON error on GET.
	goos = "windows"
	rr = guiDo(t, h, http.MethodGet, "/api/v1/alias", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("windows alias GET status = %d body=%s", rr.Code, rr.Body.String())
	}
	guiDecode(t, rr, &aliasResp)
	if aliasResp.Supported || aliasResp.PlatformError != i18n.T("error.alias.windows") {
		t.Errorf("windows alias GET = %+v", aliasResp)
	}
	for _, path := range []string{"/api/v1/actions/alias/install", "/api/v1/actions/alias/uninstall"} {
		rr = guiPostJSON(t, h, path, map[string]any{"confirm": true})
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("windows %s status = %d body=%s", path, rr.Code, rr.Body.String())
		}
		if env := guiDecodeError(t, rr); env.Error != i18n.T("error.alias.windows") {
			t.Errorf("windows %s envelope = %+v", path, env)
		}
	}
}

// --- Completion -------------------------------------------------------------

func TestGUICompletionExtras(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		rr := guiDo(t, h, http.MethodGet, "/api/v1/completion?shell="+shell, "")
		if rr.Code != http.StatusOK {
			t.Fatalf("%s status = %d body=%s", shell, rr.Code, rr.Body.String())
		}
		guiAssertJSONContentType(t, rr)
		var resp guiCompletionResponse
		guiDecode(t, rr, &resp)
		if resp.Shell != shell || !strings.Contains(resp.Script, "token-usage") || len(resp.Script) < 100 {
			t.Errorf("%s completion response malformed: shell=%q len=%d", shell, resp.Shell, len(resp.Script))
		}
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("completion created config (stat err=%v)", err)
	}
	rr := guiDo(t, h, http.MethodGet, "/api/v1/completion?shell=tcsh", "")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid shell status = %d body=%s", rr.Code, rr.Body.String())
	}
	if env := guiDecodeError(t, rr); env.Error != i18n.T("error.completion.unsupported", "tcsh") {
		t.Errorf("invalid shell envelope = %+v", env)
	}
	rr = guiDo(t, h, http.MethodGet, "/api/v1/completion", "")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("missing shell status = %d", rr.Code)
	}
	if env := guiDecodeError(t, rr); env.Error != i18n.T("error.completion.unsupported", "") {
		t.Errorf("missing shell envelope = %+v", env)
	}
}

// --- Export / import / provider add -----------------------------------------

func TestGUIExportImportExtras(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)

	// Empty config exports an empty array with 200.
	emptyCfg := &config.Config{
		Version:   config.CurrentVersion,
		Providers: map[string]config.PresetProvider{},
		Custom:    map[string]config.CustomProvider{},
	}
	if err := config.SaveConfig(emptyCfg, cfgPath); err != nil {
		t.Fatal(err)
	}
	rr := guiDo(t, h, http.MethodGet, "/api/v1/accounts/export", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("empty export status = %d body=%s", rr.Code, rr.Body.String())
	}
	guiAssertJSONContentType(t, rr)
	var exportResp guiExportResponse
	guiDecode(t, rr, &exportResp)
	if exportResp.Accounts == nil || len(exportResp.Accounts) != 0 {
		t.Errorf("empty export = %+v", exportResp)
	}

	// Configured accounts export metadata only and do not mutate config.
	cfg := &config.Config{
		Version: config.CurrentVersion,
		Providers: map[string]config.PresetProvider{
			"opencode": {Enabled: true, Accounts: map[string]config.Account{}},
		},
		Custom: map[string]config.CustomProvider{
			"my-ai": {
				QueryType: "openai-compatible",
				BaseURL:   "https://example.invalid",
				Enabled:   true,
				Accounts: map[string]config.Account{
					"alice@example.com": {Source: config.SourceManual, KeyID: auth.ExtractKeyID("sk-secret-1234567890")},
					"dup":               {Source: config.SourceManual, KeyID: auth.ExtractKeyID("sk-old-123456")},
				},
			},
		},
	}
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		t.Fatal(err)
	}
	cfgBefore, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	rr = guiDo(t, h, http.MethodGet, "/api/v1/accounts/export", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("export status = %d body=%s", rr.Code, rr.Body.String())
	}
	exportBody := rr.Body.String()
	for _, secret := range []string{"sk-secret-1234567890", "sk-old-123456"} {
		if strings.Contains(exportBody, secret) {
			t.Fatalf("export leaked %q: %s", secret, exportBody)
		}
	}
	guiDecode(t, rr, &exportResp)
	var foundAlice bool
	for _, a := range exportResp.Accounts {
		if a.Provider == "my-ai" && a.Name == "alice@example.com" {
			foundAlice = true
			if a.KeyID != auth.ExtractKeyID("sk-secret-1234567890") {
				t.Errorf("export key_id = %q", a.KeyID)
			}
		}
	}
	if !foundAlice {
		t.Errorf("export missing alice: %+v", exportResp.Accounts)
	}
	cfgAfter, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(cfgBefore, cfgAfter) {
		t.Error("export mutated config file")
	}

	importData, err := json.Marshal(map[string]any{
		"accounts": []map[string]any{
			{"provider": "my-ai", "name": "alice-import@example.com", "api_key": "sk-import-secret-111111"},
			{"provider": "my-ai", "name": "dup", "api_key": "sk-import-secret-222222"},
			{"provider": "my-ai", "name": "bad:name", "api_key": "sk-import-secret-333333"},
			{"provider": "my-ai", "name": "nokey", "api_key": ""},
			{"provider": "missing", "name": "x", "api_key": "sk-import-secret-444444"},
			{"name": "legacy", "api_key": "sk-import-secret-555555"},
			{"provider": "my-ai", "name": "alice-import@example.com", "api_key": "sk-import-secret-666666"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	rr = guiPostJSON(t, h, "/api/v1/actions/accounts/import-json", map[string]any{"data": string(importData)})
	if rr.Code != http.StatusOK {
		t.Fatalf("import status = %d body=%s", rr.Code, rr.Body.String())
	}
	importBody := rr.Body.String()
	for _, secret := range []string{
		"sk-import-secret-111111", "sk-import-secret-222222", "sk-import-secret-333333",
		"sk-import-secret-444444", "sk-import-secret-555555", "sk-import-secret-666666",
		"sk-secret-1234567890", "sk-old-123456",
	} {
		if strings.Contains(importBody, secret) {
			t.Fatalf("import response leaked %q: %s", secret, importBody)
		}
	}
	var importResp guiImportJSONResponse
	guiDecode(t, rr, &importResp)
	if importResp.Imported != 2 || importResp.Skipped != 5 || len(importResp.Results) != 7 {
		t.Fatalf("import response = %+v", importResp)
	}
	if importResp.Results == nil {
		t.Error("results must be [] not null")
	}
	var importedSeen, skippedSeen, legacySeen int
	for _, res := range importResp.Results {
		switch res.Status {
		case "imported":
			importedSeen++
			if res.Message != "" {
				t.Errorf("imported result should have empty message: %+v", res)
			}
			if res.AccountDisplay == "" || strings.Contains(res.AccountDisplay, "@") {
				t.Errorf("account_display not masked: %+v", res)
			}
			if res.Provider == "opencode" {
				legacySeen++
			}
		case "skipped":
			skippedSeen++
			if res.Message == "" {
				t.Errorf("skipped result missing localized message: %+v", res)
			}
		default:
			t.Errorf("unexpected import status %q", res.Status)
		}
	}
	if importedSeen != 2 || skippedSeen != 5 || legacySeen != 1 {
		t.Errorf("result status counts imported=%d skipped=%d legacy=%d", importedSeen, skippedSeen, legacySeen)
	}
	loaded, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	acc, ok := loaded.Custom["my-ai"].Accounts["alice-import@example.com"]
	if !ok || acc.Source != config.SourceManual || acc.KeyID != auth.ExtractKeyID("sk-import-secret-111111") {
		t.Errorf("imported custom account = %+v (ok=%v)", acc, ok)
	}
	if _, ok := loaded.Providers["opencode"].Accounts["legacy"]; !ok {
		t.Error("legacy no-provider entry was not imported to opencode")
	}
	if got, err := auth.GetAPIKey("token-usage", "my-ai/alice-import@example.com"); err != nil || got != "sk-import-secret-111111" {
		t.Errorf("stored key = %q, %v", got, err)
	}
	if got, err := auth.GetAPIKey("token-usage", "opencode/legacy"); err != nil || got != "sk-import-secret-555555" {
		t.Errorf("legacy stored key = %q, %v", got, err)
	}
	cfgBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"sk-import-secret-111111", "sk-import-secret-555555"} {
		if bytes.Contains(cfgBytes, []byte(secret)) {
			t.Fatalf("config file contains raw API key %q", secret)
		}
	}

	// Malformed and empty imports return localized parse/no-accounts errors.
	rr = guiPostJSON(t, h, "/api/v1/actions/accounts/import-json", map[string]any{"data": "{"})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("malformed import status = %d", rr.Code)
	}
	if env := guiDecodeError(t, rr); env.Code != "import_parse" || env.Error == "" {
		t.Errorf("malformed import envelope = %+v", env)
	}
	rr = guiPostJSON(t, h, "/api/v1/actions/accounts/import-json", map[string]any{"data": `{"accounts":[]}`})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("empty import status = %d", rr.Code)
	}
	if env := guiDecodeError(t, rr); env.Code != "import_no_accounts" || env.Error != i18n.T("error.account.import_no_accounts") {
		t.Errorf("empty import envelope = %+v", env)
	}
}

func TestGUIProviderAddExtras(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)

	rr := guiPostJSON(t, h, "/api/v1/actions/providers/add", map[string]any{
		"provider_id":  "my-glm",
		"query_type":   "zai-glm",
		"base_url":     "https://api.z.ai/",
		"display_name": "My GLM",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("add provider status = %d body=%s", rr.Code, rr.Body.String())
	}
	guiAssertJSONContentType(t, rr)
	var resp guiProviderAddResponse
	guiDecode(t, rr, &resp)
	if !resp.OK || resp.ProviderID != "my-glm" || resp.Display != "My GLM" {
		t.Errorf("add provider response = %+v", resp)
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := cfg.Custom["my-glm"]
	if !ok || !c.Enabled || c.QueryType != "zai-glm" || c.BaseURL != "https://api.z.ai" || c.DisplayName != "My GLM" || len(c.Accounts) != 0 {
		t.Errorf("stored custom provider = %+v (ok=%v)", c, ok)
	}

	cases := []struct {
		name string
		body map[string]any
		code string
	}{
		{
			name: "duplicate custom",
			body: map[string]any{"provider_id": "my-glm", "query_type": "zai-glm", "base_url": "https://other.invalid"},
			code: "custom_exists",
		},
		{
			name: "preset conflict",
			body: map[string]any{"provider_id": "claude", "query_type": "zai-glm", "base_url": "https://other.invalid"},
			code: "name_conflicts",
		},
		{
			name: "invalid id",
			body: map[string]any{"provider_id": "bad id", "query_type": "zai-glm", "base_url": "https://other.invalid"},
			code: "provider_id_invalid",
		},
		{
			name: "unknown query",
			body: map[string]any{"provider_id": "my-x", "query_type": "nope", "base_url": "https://other.invalid"},
			code: "unknown_query_type",
		},
		{
			name: "missing base url",
			body: map[string]any{"provider_id": "my-x", "query_type": "zai-glm", "base_url": ""},
			code: "base_url_required",
		},
		{
			name: "equivalent provider",
			body: map[string]any{"provider_id": "my-glm-2", "query_type": "zai-glm", "base_url": "https://api.z.ai"},
			code: "equivalent_exists",
		},
	}
	for _, tc := range cases {
		rr := guiPostJSON(t, h, "/api/v1/actions/providers/add", tc.body)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d body=%s", tc.name, rr.Code, rr.Body.String())
		}
		if env := guiDecodeError(t, rr); env.Code != tc.code || env.Error == "" {
			t.Errorf("%s envelope = %+v, want code %q", tc.name, env, tc.code)
		}
	}

	// Display name is optional for custom providers.
	rr = guiPostJSON(t, h, "/api/v1/actions/providers/add", map[string]any{
		"provider_id": "my-ds",
		"query_type":  "deepseek",
		"base_url":    "https://api.deepseek.com",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("add optional display status = %d body=%s", rr.Code, rr.Body.String())
	}
	guiDecode(t, rr, &resp)
	if !resp.OK || resp.ProviderID != "my-ds" || resp.Display == "" {
		t.Errorf("optional display response = %+v", resp)
	}
}

func TestGUIJobOutputBoundedAndSanitized(t *testing.T) {
	out := newGUIJobOutput()
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(out, "line-%d-\x1b[31mxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx\n", i)
	}
	lines := out.Lines()
	if len(lines) == 0 {
		t.Fatal("expected retained output lines")
	}
	total := 0
	foundLast := false
	for _, line := range lines {
		if strings.ContainsRune(line, '\x1b') {
			t.Fatalf("output line kept control char: %q", line)
		}
		total += len(line)
		if strings.HasPrefix(line, "line-1999-") {
			foundLast = true
		}
	}
	if total > guiJobOutputMaxByte {
		t.Fatalf("retained output = %d bytes, want <= %d", total, guiJobOutputMaxByte)
	}
	if !foundLast {
		t.Fatal("latest output line was not retained")
	}

	partial := newGUIJobOutput()
	if _, err := partial.Write([]byte(strings.Repeat("y", guiJobOutputMaxByte*2))); err != nil {
		t.Fatal(err)
	}
	lines = partial.Lines()
	if len(lines) != 1 || len(lines[0]) > guiJobOutputMaxByte {
		t.Fatalf("partial output not bounded: lines=%d len=%d", len(lines), len(lines[0]))
	}
}

func TestGUIAddAccountFromOpenCodeAuth(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)
	mock := newMockOpenAICompat(t)
	defer mock.Close()

	rr := guiPostJSON(t, h, "/api/v1/actions/accounts/add-key", map[string]any{
		"provider_id": "custom-oc",
		"query_type":  "openai-compatible",
		"base_url":    mock.URL,
		"account":     "main",
		"api_key":     "key-main-123456",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("seed add-key status = %d, body=%s", rr.Code, rr.Body.String())
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	authDir := filepath.Join(home, ".local", "share", "opencode")
	if err := os.MkdirAll(authDir, 0700); err != nil {
		t.Fatal(err)
	}
	const localSecret = "sk-opencode-local-987654321"
	authJSON := `{"opencode-go":{"type":"api_key","key":"` + localSecret + `"}}`
	if err := os.WriteFile(filepath.Join(authDir, "auth.json"), []byte(authJSON), 0600); err != nil {
		t.Fatal(err)
	}

	rr = guiPostJSON(t, h, "/api/v1/actions/accounts/add-from-opencode", map[string]any{
		"provider_id":    "custom-oc",
		"account":        "fromoc",
		"opencode_entry": "opencode-go",
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("add-from-opencode status = %d, body=%s", rr.Code, rr.Body.String())
	}
	if strings.Contains(rr.Body.String(), localSecret) || strings.Contains(rr.Body.String(), "987654321") {
		t.Fatalf("response leaked key material: %s", rr.Body.String())
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	acc, ok := cfg.Custom["custom-oc"].Accounts["fromoc"]
	if !ok {
		t.Fatal("account was not added to config")
	}
	if acc.Source != config.SourceLocal || acc.OpencodeAuth != "opencode-go" || acc.KeyID != "654321" {
		t.Fatalf("stored account = %+v", acc)
	}
	raw, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(raw), localSecret) {
		t.Fatal("config file contains the reused local secret")
	}
	if _, err := auth.GetAPIKey("token-usage", "custom-oc/fromoc"); !errors.Is(err, auth.ErrKeyNotFound) {
		t.Fatalf("local pointer account unexpectedly stored a secret key: %v", err)
	}

	// Preset providers cannot reuse OpenCode custom entries.
	rr = guiPostJSON(t, h, "/api/v1/actions/accounts/add-from-opencode", map[string]any{
		"provider_id":    "claude",
		"account":        "x",
		"opencode_entry": "opencode-go",
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("preset add-from-opencode status = %d, want 400", rr.Code)
	}
}

func TestGUISecretRedactedFromUpstreamErrors(t *testing.T) {
	_, h, _ := newGUITestServer(t)

	// Upstream echoes the submitted bearer token in its 401 error body.
	echoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		http.Error(w, "invalid key: "+key, http.StatusUnauthorized)
	}))
	defer echoSrv.Close()

	const submittedKey = "sk-echo-secret-99887766"
	rr := guiPostJSON(t, h, "/api/v1/actions/accounts/add-key", map[string]any{
		"provider_id": "echo-prov",
		"query_type":  "openai-compatible",
		"base_url":    echoSrv.URL,
		"account":     "main",
		"api_key":     submittedKey,
	})
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("add-key status = %d, want 400", rr.Code)
	}
	if strings.Contains(rr.Body.String(), submittedKey) {
		t.Fatalf("add-key error leaked secret: %s", rr.Body.String())
	}
}

func TestGUIImportJSONMasksEmailsInSkipMessages(t *testing.T) {
	_, h, _ := newGUITestServer(t)
	const email = "private.user@example.com"
	const secret = "sk-import-mask-secret-12345"
	raw := `{"accounts":[{"provider":"unknown-provider","name":"` + email + `","api_key":"` + secret + `"}]}`
	rr := guiPostJSON(t, h, "/api/v1/actions/accounts/import-json", map[string]any{"data": raw})
	if rr.Code != http.StatusOK {
		t.Fatalf("import-json status = %d body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if strings.Contains(body, email) || strings.Contains(body, secret) {
		t.Fatalf("import-json response leaked raw email or secret: %s", body)
	}
}

func TestGUIJobViewCapPanicRecoveryAndShutdown(t *testing.T) {
	baseCtx, baseCancel := context.WithCancel(context.Background())
	defer baseCancel()
	b := &guiBackend{baseCtx: baseCtx}

	// Panic inside a job must mark it failed instead of crashing the server.
	panicView := b.startJob("codex_eval", time.Minute, func(ctx context.Context, out *guiJobOutput) (any, error) {
		panic("boom")
	})
	deadline := time.Now().Add(2 * time.Second)
	for {
		v, ok := b.jobView(panicView.ID)
		if !ok {
			t.Fatal("panic job disappeared")
		}
		if v.State != "running" {
			if v.State != "failed" || !strings.Contains(v.Message, "boom") {
				t.Fatalf("panic job view = %+v, want failed/boom", v)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for panic job")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Fill up to guiMaxJobs running jobs and verify read-only jobView does
	// not evict or cancel the oldest running job.
	b2 := &guiBackend{baseCtx: baseCtx}
	ids := make([]string, 0, guiMaxJobs)
	for i := 0; i < guiMaxJobs; i++ {
		v := b2.startJob("codex_login", time.Minute, func(ctx context.Context, out *guiJobOutput) (any, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		})
		ids = append(ids, v.ID)
	}
	firstView, ok := b2.jobView(ids[0])
	if !ok || firstView.State != "running" {
		t.Fatalf("first job evicted or canceled by jobView at cap: ok=%v view=%+v", ok, firstView)
	}

	// Shutdown cancels all running jobs cleanly.
	b2.shutdown()
	afterShutdown, ok := b2.jobView(ids[0])
	if !ok || afterShutdown.State != "canceled" {
		t.Fatalf("after shutdown first job = (ok=%v, %+v), want canceled", ok, afterShutdown)
	}
}

func TestGUIAliasFreshInstallCreatesBackup(t *testing.T) {
	_, h, _ := newGUITestServer(t)
	origGOOS := goos
	goos = "linux"
	t.Cleanup(func() { goos = origGOOS })
	t.Setenv("SHELL", "/bin/zsh")

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	rcFile := filepath.Join(home, ".zshrc")
	origContent := "export FOO=bar\n"
	if err := os.WriteFile(rcFile, []byte(origContent), 0644); err != nil {
		t.Fatal(err)
	}

	rr := guiPostJSON(t, h, "/api/v1/actions/alias/install", map[string]any{"confirm": true})
	if rr.Code != http.StatusOK {
		t.Fatalf("fresh alias install status = %d body=%s", rr.Code, rr.Body.String())
	}
	bak, err := os.ReadFile(rcFile + ".tu-bak")
	if err != nil {
		t.Fatalf("expected backup %s.tu-bak on fresh install: %v", rcFile, err)
	}
	if string(bak) != origContent {
		t.Errorf("backup content = %q, want %q", string(bak), origContent)
	}
}

func TestGUIImportApplyRespectsMarkDoneFalse(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)
	rr := guiPostJSON(t, h, "/api/v1/actions/import/apply", map[string]any{
		"ids":       []string{},
		"mark_done": false,
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("import/apply status = %d body=%s", rr.Code, rr.Body.String())
	}
	var resp guiImportApplyResponse
	guiDecode(t, rr, &resp)
	if resp.Done {
		t.Fatalf("expected Done=false when mark_done=false, got %+v", resp)
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("config should not be written for empty apply with mark_done=false (stat err=%v)", err)
	}
}
