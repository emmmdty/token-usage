package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/localtools"
	"github.com/emmmdty/token-usage/internal/provider"
)

func TestGUIThresholdsEndpoint(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKEN_USAGE_KEYRING_DISABLED", "1")
	t.Setenv("TOKEN_USAGE_MASTER_PASSWORD", "test-pw")

	cfgPath := filepath.Join(home, ".config", "token-usage", "config.yaml")
	cfg := config.DefaultTestConfig()
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	b := &guiBackend{baseCtx: context.Background()}
	h := b.routes()

	// Invalid thresholds (warning >= danger)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/actions/settings/thresholds", strings.NewReader(`{"warning":80,"danger":80}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for warning>=danger, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Valid thresholds
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/actions/settings/thresholds", strings.NewReader(`{"warning":40,"danger":85}`))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	loaded, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if loaded.ColorThresholds.Warning != 40 || loaded.ColorThresholds.Danger != 85 {
		t.Fatalf("unexpected persisted thresholds: %+v", loaded.ColorThresholds)
	}
}

func TestGUIBindingsReadOnlyAndCRUDAndApply(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKEN_USAGE_KEYRING_DISABLED", "1")
	t.Setenv("TOKEN_USAGE_MASTER_PASSWORD", "test-pw")

	b := &guiBackend{baseCtx: context.Background()}
	h := b.routes()

	// GET /api/v1/bindings on fresh HOME must remain strictly read-only.
	cfgPath := filepath.Join(home, ".config", "token-usage", "config.yaml")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/bindings", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/bindings status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("GET /api/v1/bindings created config file")
	}

	// Seed config and managed Codex accounts.
	cfg := config.DefaultTestConfig()
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(codexDir, 0o700); err != nil {
		t.Fatalf("mkdir .codex: %v", err)
	}
	rawWork := `{"auth_mode":"chatgpt","tokens":{"access_token":"eyJhbGciOiJub25lIn0.eyJleHAiOjQ3MDAwMDAwMDB9.","refresh_token":"rt-w","id_token":"eyJhbGciOiJub25lIn0.eyJlbWFpbCI6IndvcmtAZXhhbXBsZS5jb20iLCJodHRwczovL2FwaS5vcGVuYWkuY29tL2F1dGgiOnsiY2hhdGdwdF9hY2NvdW50X2lkIjoiYWNjdF93IiwiY2hhdGdwdF9wbGFuX3R5cGUiOiJwbHVzIn19.","account_id":"acct_w"}}`
	rawPersonal := `{"auth_mode":"chatgpt","tokens":{"access_token":"eyJhbGciOiJub25lIn0.eyJleHAiOjQ3MDAwMDAwMDB9.","refresh_token":"rt-p","id_token":"eyJhbGciOiJub25lIn0.eyJlbWFpbCI6InBlcnNvbmFsQGV4YW1wbGUuY29tIiwiaHR0cHM6Ly9hcGkub3BlbmFpLmNvbS9hdXRoIjp7ImNoYXRncHRfYWNjb3VudF9pZCI6ImFjY3RfcCIsImNoYXRncHRfcGxhbl90eXBlIjoicGx1cyJ9fQ.","account_id":"acct_p"}}`
	activePath := filepath.Join(codexDir, "auth.json")
	if err := os.WriteFile(activePath, []byte(rawWork), 0o600); err != nil {
		t.Fatalf("write auth.json: %v", err)
	}
	personalSrc := filepath.Join(t.TempDir(), "personal.json")
	if err := os.WriteFile(personalSrc, []byte(rawPersonal), 0o600); err != nil {
		t.Fatalf("write personal.json: %v", err)
	}

	store := codex.NewStore(filepath.Join(home, ".config", "token-usage", "codex"))
	procsAlive := true
	mgr := &codex.Manager{
		Store:           store,
		ActivePath:      activePath,
		CodexHome:       codexDir,
		DaemonProcesses: func() ([]codex.RunningProcess, error) { return nil, nil },
		DaemonStatus:    func(context.Context) (codex.DaemonState, error) { return codex.DaemonStopped, nil },
		DaemonStop:      func(context.Context) error { return nil },
		DaemonStart:     func(context.Context) error { return nil },
		Now:             time.Now,
		Processes: func() ([]codex.RunningProcess, error) {
			if procsAlive {
				return []codex.RunningProcess{{PID: 7777, Command: "codex --test"}}, nil
			}
			return nil, nil
		},
		StopProcess: func(pid int) error {
			if pid == 7777 {
				procsAlive = false
			}
			return nil
		},
	}
	if _, err := mgr.Adopt(activePath, "work"); err != nil {
		t.Fatalf("Adopt work: %v", err)
	}
	if _, err := mgr.Adopt(personalSrc, "personal"); err != nil {
		t.Fatalf("Adopt personal: %v", err)
	}

	origFactory := newCodexManager
	t.Cleanup(func() { newCodexManager = origFactory })
	newCodexManager = func(*config.Config) (*codex.Manager, error) { return mgr, nil }

	projDir := filepath.Join(home, "workspace", "app")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir proj: %v", err)
	}

	// Set binding
	setPayload, _ := json.Marshal(map[string]any{
		"path":     projDir,
		"provider": "codex",
		"account":  "personal",
	})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/actions/bindings/set", strings.NewReader(string(setPayload)))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bindings/set status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Apply without confirm -> 400 confirm_required
	applyNoConfirm, _ := json.Marshal(map[string]any{"path": projDir})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/actions/bindings/apply", strings.NewReader(string(applyNoConfirm)))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without confirm, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Apply with confirm=true while running -> 409 processes_running
	applyConfirm, _ := json.Marshal(map[string]any{"path": projDir, "confirm": true})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/actions/bindings/apply", strings.NewReader(string(applyConfirm)))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 processes_running, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Apply with confirm=true + stop_processes=true -> 200 OK
	applyStop, _ := json.Marshal(map[string]any{"path": projDir, "confirm": true, "stop_processes": true})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/actions/bindings/apply", strings.NewReader(string(applyStop)))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after stop_processes, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Remove binding
	rmPayload, _ := json.Marshal(map[string]any{"path": projDir})
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/actions/bindings/remove", strings.NewReader(string(rmPayload)))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bindings/remove status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestDesktopSessionMetaFlagAndTraySupported(t *testing.T) {
	prevLang := i18n.GetLanguage()
	t.Cleanup(func() {
		i18n.SetLanguage(prevLang)
		refreshCmd(rootCmd)
	})

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKEN_USAGE_KEYRING_DISABLED", "1")

	sess, err := NewDesktopSession(context.Background(), DesktopSessionOptions{})
	if err != nil {
		t.Fatalf("NewDesktopSession: %v", err)
	}
	defer sess.Close()

	// Windows attaches a native Win32 system tray; other platforms use headlessTray.
	wantTray := runtime.GOOS == "windows"
	if sess.TraySupported() != wantTray {
		t.Fatalf("TraySupported() = %v, want %v on %s", sess.TraySupported(), wantTray, runtime.GOOS)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil)
	req.Header.Set("Authorization", "Bearer "+sess.Token())
	sess.APIHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("meta status=%d body=%s", rec.Code, rec.Body.String())
	}
	var payload struct {
		DesktopApp bool `json:"desktop_app"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal meta: %v", err)
	}
	if !payload.DesktopApp {
		t.Fatalf("expected desktop_app=true in desktop session meta")
	}
}

func TestAccountResultPreservesActiveAndDefaultAndLocalToolsIsActive(t *testing.T) {
	ar := accountResultFromQuery(queryResult{
		Target: queryTarget{
			ProviderID: "opencode",
			Account:    "main",
			Name:       "OpenCode · main",
			Mode:       providerModeTokenPlan,
			Active:     true,
			Default:    true,
		},
		Usage: &provider.Usage{PlanType: "Go"},
	})
	san := sanitizeGUIQuotaResult(ar)
	if !san.Active || !san.Default {
		t.Fatalf("expected Active=true, Default=true preserved, got %+v", san)
	}

	if !localtools.IsActive(config.Account{Source: config.SourceLocal, LocalTool: "opencode", LocalRef: "auth:opencode-go"}) {
		t.Fatalf("expected opencode auth: local account to report active")
	}
	if localtools.IsActive(config.Account{Source: config.SourceManual, LocalTool: "opencode", LocalRef: "auth:opencode-go"}) {
		t.Fatalf("expected manual account not to report local active")
	}
}
