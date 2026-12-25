package cmd

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/agy"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
)

func TestGUIAgyLoginJob(t *testing.T) {
	t.Run("success_with_input", func(t *testing.T) {
		_, h, _ := newGUITestServer(t)
		raw := guiAgyToken(t, "third@example.com", "refresh-third", time.Now().Add(time.Hour))
		activeRaw := guiAgyToken(t, "owner@example.com", "refresh-owner", time.Now().Add(time.Hour))
		activePath := filepath.Join(t.TempDir(), "active-unified")
		if err := os.WriteFile(activePath, activeRaw, 0600); err != nil {
			t.Fatal(err)
		}
		codeCh := make(chan string, 1)
		var mgr *agy.Manager
		mgr = &agy.Manager{
			Store:      agy.NewStore(filepath.Join(t.TempDir(), "agy-store")),
			ActivePath: activePath,
			AgyBin:     "agy",
			LoginRunner: func(ctx context.Context, home string) error {
				if mgr.Stdout != nil {
					fmt.Fprintln(mgr.Stdout, "Open https://example.test/auth")
					fmt.Fprintln(mgr.Stdout, "Signed in as third@example.com")
				}
				if mgr.Stdin == nil {
					return errors.New("stdin missing")
				}
				line, err := bufio.NewReader(mgr.Stdin).ReadString('\n')
				if err != nil {
					return err
				}
				codeCh <- strings.TrimSpace(line)
				dir := filepath.Join(home, ".gemini", "antigravity-cli")
				return os.WriteFile(filepath.Join(dir, "antigravity-oauth-token-unified"), raw, 0600)
			},
		}
		guiStubAgyManager(t, func(*config.Config) (*agy.Manager, error) { return mgr, nil })

		rr := guiPostJSON(t, h, "/api/v1/actions/agy/login", map[string]any{"name": ""})
		if rr.Code != http.StatusOK {
			t.Fatalf("login start status = %d body=%s", rr.Code, rr.Body.String())
		}
		var start guiJobStartResponse
		guiDecode(t, rr, &start)
		if start.JobID == "" || start.Job.ID != start.JobID || start.Job.Kind != "agy_login" {
			t.Fatalf("start response = %+v", start)
		}
		if start.Job.Output == nil {
			t.Error("initial job output must be [] not null")
		}

		const code = "secret-auth-code-123"
		rr = guiPostJSON(t, h, "/api/v1/jobs/"+start.JobID+"/input", map[string]any{"input": code})
		if rr.Code != http.StatusOK {
			t.Fatalf("job input status = %d body=%s", rr.Code, rr.Body.String())
		}
		if strings.Contains(rr.Body.String(), code) {
			t.Fatalf("input response echoed code: %s", rr.Body.String())
		}
		select {
		case got := <-codeCh:
			if got != code {
				t.Fatalf("runner received code %q", got)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("login runner did not receive stdin code")
		}

		view, bodyBytes := guiPollJob(t, h, start.JobID, 10*time.Second)
		if view.State != "succeeded" {
			t.Fatalf("job state = %q message=%q output=%v", view.State, view.Message, view.Output)
		}
		body := string(bodyBytes)
		for _, secret := range []string{"third@example.com", "refresh-third", "access-refresh-third", code} {
			if strings.Contains(body, secret) {
				t.Fatalf("job response leaked %q: %s", secret, body)
			}
		}
		output := strings.Join(view.Output, "\n")
		if !strings.Contains(output, "https://example.test/auth") || !strings.Contains(output, display.MaskAccount("third@example.com")) {
			t.Errorf("job output = %q", output)
		}
		var result struct {
			Result guiAgyAccountResult `json:"result"`
		}
		if err := json.Unmarshal(bodyBytes, &result); err != nil {
			t.Fatal(err)
		}
		if result.Result.Account.Name != "third" || result.Result.Account.Identity != display.MaskAccount("third@example.com") {
			t.Errorf("job result = %+v", result.Result)
		}
		stored, _, err := mgr.Store.ListAccounts()
		if err != nil || len(stored) != 1 || stored[0].Name != "third" {
			t.Fatalf("stored accounts = %+v err=%v", stored, err)
		}
		if got, err := os.ReadFile(activePath); err != nil || string(got) != string(activeRaw) {
			t.Fatalf("active login changed by GUI login: err=%v", err)
		}

		// Finished jobs reject further input without echoing it.
		rr = guiPostJSON(t, h, "/api/v1/jobs/"+start.JobID+"/input", map[string]any{"input": "late-code"})
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("finished job input status = %d body=%s", rr.Code, rr.Body.String())
		}
		env := guiDecodeError(t, rr)
		if env.Code != "job_input_unavailable" || env.Error != i18n.T("gui.api.job_input_unavailable") {
			t.Errorf("finished job error = %+v", env)
		}
		if strings.Contains(rr.Body.String(), "late-code") {
			t.Fatalf("error response echoed input: %s", rr.Body.String())
		}
	})

	t.Run("invalid_input_and_missing_job", func(t *testing.T) {
		_, h, _ := newGUITestServer(t)
		mgr := &agy.Manager{
			Store:  agy.NewStore(filepath.Join(t.TempDir(), "agy-store")),
			AgyBin: "agy",
			LoginRunner: func(ctx context.Context, home string) error {
				<-ctx.Done()
				return ctx.Err()
			},
		}
		guiStubAgyManager(t, func(*config.Config) (*agy.Manager, error) { return mgr, nil })
		rr := guiPostJSON(t, h, "/api/v1/actions/agy/login", map[string]any{"name": "work"})
		if rr.Code != http.StatusOK {
			t.Fatalf("login start status = %d body=%s", rr.Code, rr.Body.String())
		}
		var start guiJobStartResponse
		guiDecode(t, rr, &start)

		rr = guiPostJSON(t, h, "/api/v1/jobs/missing/input", map[string]any{"input": "code"})
		if rr.Code != http.StatusNotFound {
			t.Fatalf("missing job input status = %d", rr.Code)
		}
		if env := guiDecodeError(t, rr); env.Code != "job_not_found" {
			t.Errorf("missing job envelope = %+v", env)
		}
		for _, input := range []string{"   ", strings.Repeat("x", 4097), "bad\x00code"} {
			rr = guiPostJSON(t, h, "/api/v1/jobs/"+start.JobID+"/input", map[string]any{"input": input})
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("invalid input %q status = %d body=%s", input, rr.Code, rr.Body.String())
			}
			env := guiDecodeError(t, rr)
			if env.Code != "job_input_invalid" || env.Error != i18n.T("gui.api.job_input_invalid") {
				t.Errorf("invalid input envelope = %+v", env)
			}
		}
		// Cancel and ensure the job finishes cleanly.
		rr = guiDo(t, h, http.MethodPost, "/api/v1/jobs/"+start.JobID+"/cancel", "")
		if rr.Code != http.StatusOK {
			t.Fatalf("cancel status = %d body=%s", rr.Code, rr.Body.String())
		}
		var view guiJobView
		guiDecode(t, rr, &view)
		if view.State != "canceled" {
			t.Fatalf("canceled state = %q", view.State)
		}
	})

	t.Run("cli_unavailable", func(t *testing.T) {
		_, h, _ := newGUITestServer(t)
		mgr := &agy.Manager{Store: agy.NewStore(filepath.Join(t.TempDir(), "agy-store"))}
		guiStubAgyManager(t, func(*config.Config) (*agy.Manager, error) { return mgr, nil })
		rr := guiPostJSON(t, h, "/api/v1/actions/agy/login", map[string]any{"name": "work"})
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
		}
		env := guiDecodeError(t, rr)
		if env.Code != "cli_unavailable" || env.Error != i18n.T("gui.api.cli_unavailable", "agy") {
			t.Errorf("envelope = %+v", env)
		}
	})
}

func TestGUIAgyOverviewCLIAvailable(t *testing.T) {
	_, h, _ := newGUITestServer(t)
	mgr := guiTestAgyManager(t)
	mgr.AgyBin = "agy"
	guiStubAgyManager(t, func(*config.Config) (*agy.Manager, error) { return mgr, nil })
	rr := guiDo(t, h, http.MethodGet, "/api/v1/agy", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rr.Code, rr.Body.String())
	}
	var resp guiAgyResponse
	guiDecode(t, rr, &resp)
	if !resp.CLIAvailable {
		t.Fatalf("cli_available = false, want true: %+v", resp)
	}
}
