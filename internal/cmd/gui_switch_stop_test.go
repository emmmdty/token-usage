package cmd

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
)

func TestGUISwitchProcessStopAssistRequiresConfirm(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)

	cfg := config.DefaultTestConfig()
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		t.Fatal(err)
	}

	activeDir := t.TempDir()
	activePath := filepath.Join(activeDir, "auth.json")
	rawA := `{"auth_mode":"chatgpt","tokens":{"access_token":"eyJhbGciOiJub25lIn0.eyJleHAiOjQ3MDAwMDAwMDB9.","refresh_token":"rt-a","id_token":"eyJhbGciOiJub25lIn0.eyJlbWFpbCI6ImFAZXhhbXBsZS5jb20iLCJodHRwczovL2FwaS5vcGVuYWkuY29tL2F1dGgiOnsiY2hhdGdwdF9hY2NvdW50X2lkIjoiYWNjdF9hIiwiY2hhdGdwdF9wbGFuX3R5cGUiOiJwbHVzIn19.","account_id":"acct_a"}}`
	rawB := `{"auth_mode":"chatgpt","tokens":{"access_token":"eyJhbGciOiJub25lIn0.eyJleHAiOjQ3MDAwMDAwMDB9.","refresh_token":"rt-b","id_token":"eyJhbGciOiJub25lIn0.eyJlbWFpbCI6ImJAZXhhbXBsZS5jb20iLCJodHRwczovL2FwaS5vcGVuYWkuY29tL2F1dGgiOnsiY2hhdGdwdF9hY2NvdW50X2lkIjoiYWNjdF9iIiwiY2hhdGdwdF9wbGFuX3R5cGUiOiJwbHVzIn19.","account_id":"acct_b"}}`
	if err := os.WriteFile(activePath, []byte(rawA), 0600); err != nil {
		t.Fatal(err)
	}
	bPath := filepath.Join(t.TempDir(), "b.json")
	if err := os.WriteFile(bPath, []byte(rawB), 0600); err != nil {
		t.Fatal(err)
	}

	store := codex.NewStore(filepath.Join(t.TempDir(), "codex-store"))
	procsAlive := true
	mgr := &codex.Manager{
		Store:           store,
		ActivePath:      activePath,
		CodexHome:       activeDir,
		DaemonProcesses: func() ([]codex.RunningProcess, error) { return nil, nil },
		DaemonStatus:    func(context.Context) (codex.DaemonState, error) { return codex.DaemonStopped, nil },
		DaemonStop:      func(context.Context) error { return nil },
		DaemonStart:     func(context.Context) error { return nil },
		Now:             time.Now,
		Processes: func() ([]codex.RunningProcess, error) {
			if procsAlive {
				return []codex.RunningProcess{{PID: 7777, Command: "codex\x1b[31m chat"}}, nil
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
	if _, err := mgr.Adopt(bPath, "beta"); err != nil {
		t.Fatalf("Adopt beta: %v", err)
	}

	origNewCodex := newCodexManager
	newCodexManager = func(_ *config.Config) (*codex.Manager, error) { return mgr, nil }
	t.Cleanup(func() { newCodexManager = origNewCodex })

	// 1. Default switch returns 409 processes_running with sanitized command.
	rr1 := guiDo(t, h, http.MethodPost, "/api/v1/actions/accounts/switch", `{"provider":"codex","account":"beta"}`)
	if rr1.Code != http.StatusConflict {
		t.Fatalf("expected 409 conflict, got %d body=%s", rr1.Code, rr1.Body.String())
	}
	var conflict struct {
		Code      string `json:"code"`
		Processes []struct {
			PID     int    `json:"pid"`
			Command string `json:"command"`
		} `json:"processes"`
	}
	guiDecode(t, rr1, &conflict)
	if conflict.Code != "processes_running" || len(conflict.Processes) != 1 || conflict.Processes[0].PID != 7777 {
		t.Fatalf("unexpected conflict payload: %+v", conflict)
	}
	if conflict.Processes[0].Command != "codex[31m chat" && conflict.Processes[0].Command != "codex chat" {
		// SanitizeControl strips ESC; ensure raw ESC byte is never returned.
		for _, r := range conflict.Processes[0].Command {
			if r == 0x1b {
				t.Fatalf("raw ESC byte leaked in command: %q", conflict.Processes[0].Command)
			}
		}
	}

	// 2. stop_processes without confirm=true must be rejected with 400 confirm_required.
	rr2 := guiDo(t, h, http.MethodPost, "/api/v1/actions/accounts/switch", `{"provider":"codex","account":"beta","stop_processes":true}`)
	if rr2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without confirm, got %d body=%s", rr2.Code, rr2.Body.String())
	}

	// 3. stop_processes with confirm=true stops process and completes switch.
	rr3 := guiDo(t, h, http.MethodPost, "/api/v1/actions/accounts/switch", `{"provider":"codex","account":"beta","stop_processes":true,"confirm":true}`)
	if rr3.Code != http.StatusOK {
		t.Fatalf("expected 200 after confirmed stop, got %d body=%s", rr3.Code, rr3.Body.String())
	}
	if procsAlive {
		t.Error("expected StopProcess to have been called")
	}
}
