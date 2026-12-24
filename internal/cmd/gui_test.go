package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/auth"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
)

func newGUITestServer(t *testing.T) (*guiBackend, http.Handler, string) {
	t.Helper()
	isolateHome(t)
	t.Setenv("WSL_DISTRO_NAME", "")
	t.Setenv("WSL_INTEROP", "")
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	origGetConfigPath := getConfigPath
	getConfigPath = func() (string, error) { return cfgPath, nil }
	oldLang := i18n.GetLanguage()
	i18n.SetLanguage("en")
	t.Cleanup(func() {
		getConfigPath = origGetConfigPath
		i18n.SetLanguage(oldLang)
	})
	backend := &guiBackend{}
	return backend, backend.routes(), cfgPath
}

func guiDo(t *testing.T, h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func guiDecode(t *testing.T, rr *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.Unmarshal(rr.Body.Bytes(), dst); err != nil {
		t.Fatalf("decode response (status %d): %v\nbody: %s", rr.Code, err, rr.Body.String())
	}
}

func guiAssertJSONContentType(t *testing.T, rr *httptest.ResponseRecorder) {
	t.Helper()
	if ct := rr.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
}

func newMockOpenAICompat(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if key == "sk-bad-1234567890" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/dashboard/billing/subscription" {
			http.NotFound(w, r)
			return
		}
		used := 996.0
		if key == "sk-full-1234567890" {
			used = 1000.0
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]float64{
			"total_granted": 1000,
			"total_used":    used,
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func guiAddKey(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	return guiDo(t, h, http.MethodPost, "/api/v1/actions/accounts/add-key", body)
}

func TestGUICommandRegistered(t *testing.T) {
	c, _, err := rootCmd.Find([]string{"gui"})
	if err != nil || c.Name() != "gui" {
		t.Fatalf("gui command not registered: cmd=%v err=%v", c, err)
	}
	c, _, err = rootCmd.Find([]string{"web"})
	if err != nil || c.Name() != "gui" {
		t.Fatalf("web alias not registered: cmd=%v err=%v", c, err)
	}
	if f := guiCmd.Flags().Lookup("port"); f == nil {
		t.Error("gui --port flag missing")
	}
	if f := guiCmd.Flags().Lookup("no-open"); f == nil {
		t.Error("gui --no-open flag missing")
	}
}

func TestGUIRunInvalidPort(t *testing.T) {
	oldPort := guiPort
	oldNoOpen := guiNoOpen
	guiPort = 70000
	guiNoOpen = true
	t.Cleanup(func() {
		guiPort = oldPort
		guiNoOpen = oldNoOpen
	})
	err := runGUI()
	if err == nil {
		t.Fatal("runGUI with out-of-range port should fail")
	}
	if !strings.Contains(err.Error(), i18n.T("gui.api.listen_failed")) {
		t.Errorf("error %q does not include localized listen failure %q", err.Error(), i18n.T("gui.api.listen_failed"))
	}
	if strings.Contains(err.Error(), "%!") || strings.Contains(err.Error(), "%s") {
		t.Errorf("error contains formatting artifact: %q", err.Error())
	}
}

func TestGUIMetaAndAccountsReadOnly(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)

	rr := guiDo(t, h, http.MethodGet, "/api/v1/meta", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("meta status = %d, body=%s", rr.Code, rr.Body.String())
	}
	guiAssertJSONContentType(t, rr)
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("GET /meta must not create config file (stat err=%v)", err)
	}
	var meta struct {
		Version                string            `json:"version"`
		Language               string            `json:"language"`
		Languages              []string          `json:"languages"`
		Platform               string            `json:"platform"`
		IsWSL                  bool              `json:"is_wsl"`
		ConfigPath             string            `json:"config_path"`
		ConfigExists           bool              `json:"config_exists"`
		KeyringAvailable       bool              `json:"keyring_available"`
		MasterPasswordRequired bool              `json:"master_password_required"`
		Locked                 bool              `json:"locked"`
		FirstScanDone          bool              `json:"first_scan_done"`
		AccountCount           int               `json:"account_count"`
		Thresholds             guiThresholds     `json:"thresholds"`
		Messages               map[string]string `json:"messages"`
	}
	guiDecode(t, rr, &meta)
	if meta.Language != "en" {
		t.Errorf("language = %q, want en", meta.Language)
	}
	if len(meta.Languages) != 2 || meta.Languages[0] != "en" || meta.Languages[1] != "zh" {
		t.Errorf("languages = %v", meta.Languages)
	}
	if meta.Platform != runtime.GOOS {
		t.Errorf("platform = %q, want %q", meta.Platform, runtime.GOOS)
	}
	if meta.ConfigPath != cfgPath || meta.ConfigExists {
		t.Errorf("config path/exists = %q/%v, want %q/false", meta.ConfigPath, meta.ConfigExists, cfgPath)
	}
	if meta.MasterPasswordRequired || meta.Locked {
		t.Errorf("master password flags = required:%v locked:%v", meta.MasterPasswordRequired, meta.Locked)
	}
	if meta.FirstScanDone || meta.AccountCount != 0 {
		t.Errorf("first_scan_done/account_count = %v/%d", meta.FirstScanDone, meta.AccountCount)
	}
	if meta.Thresholds.Warning != 50 || meta.Thresholds.Danger != 80 {
		t.Errorf("thresholds = %+v", meta.Thresholds)
	}
	if meta.Messages == nil {
		t.Error("messages must be an object, not null")
	}

	rr = guiDo(t, h, http.MethodGet, "/api/v1/accounts", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("accounts status = %d, body=%s", rr.Code, rr.Body.String())
	}
	guiAssertJSONContentType(t, rr)
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("GET /accounts must not create config file (stat err=%v)", err)
	}
	var accounts struct {
		Providers     []map[string]any `json:"providers"`
		TotalAccounts int              `json:"total_accounts"`
	}
	guiDecode(t, rr, &accounts)
	if accounts.Providers == nil {
		t.Error("providers must be an array, not null")
	}
	if accounts.TotalAccounts != 0 {
		t.Errorf("total_accounts = %d, want 0", accounts.TotalAccounts)
	}
}

func TestGUIAPIErrorEnvelopes(t *testing.T) {
	_, h, _ := newGUITestServer(t)

	// Malformed JSON -> 400.
	rr := guiAddKey(t, h, "{")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("malformed JSON status = %d", rr.Code)
	}
	guiAssertJSONContentType(t, rr)
	var env struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	guiDecode(t, rr, &env)
	if env.Error == "" || env.Code != "bad_request" {
		t.Errorf("malformed JSON envelope = %+v", env)
	}

	// Wrong method -> 405 JSON.
	rr = guiDo(t, h, http.MethodGet, "/api/v1/actions/accounts/add-key", "")
	if rr.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method status = %d", rr.Code)
	}
	guiAssertJSONContentType(t, rr)

	// Unknown route -> 404 JSON.
	rr = guiDo(t, h, http.MethodGet, "/api/v1/nope", "")
	if rr.Code != http.StatusNotFound {
		t.Fatalf("unknown route status = %d", rr.Code)
	}
	guiAssertJSONContentType(t, rr)

	// Empty key -> localized key_empty error.
	rr = guiAddKey(t, h, `{"provider_id":"x","query_type":"openai-compatible","base_url":"http://127.0.0.1:1","account":"main","api_key":""}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("empty key status = %d, body=%s", rr.Code, rr.Body.String())
	}
	guiDecode(t, rr, &env)
	if env.Code != "key_empty" || env.Error == "" {
		t.Errorf("empty key envelope = %+v", env)
	}
}

func TestGUIAddKeyValidationFailureDoesNotWrite(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)
	mock := newMockOpenAICompat(t)

	body := `{"provider_id":"bad-prov","query_type":"openai-compatible","base_url":"` + mock.URL + `","display_name":"Bad","account":"main","api_key":"sk-bad-1234567890"}`
	rr := guiAddKey(t, h, body)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid key status = %d, body=%s", rr.Code, rr.Body.String())
	}
	var env struct {
		Error string `json:"error"`
	}
	guiDecode(t, rr, &env)
	if env.Error == "" {
		t.Error("validation error must not be empty")
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("failed add-key created config file (stat err=%v)", err)
	}
	if _, err := auth.GetAPIKey("token-usage", "bad-prov/main"); !errors.Is(err, auth.ErrKeyNotFound) {
		t.Fatalf("failed add-key stored a secret: %v", err)
	}
}

func TestGUIAddKeyAccountsAndQuota(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)
	mock := newMockOpenAICompat(t)

	rr := guiAddKey(t, h, `{"provider_id":"my-ai","query_type":"openai-compatible","base_url":"`+mock.URL+`","display_name":"My AI","account":"alice@example.com","api_key":"sk-ok-1234567890"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("add-key status = %d, body=%s", rr.Code, rr.Body.String())
	}
	var added guiAddAccountResponse
	guiDecode(t, rr, &added)
	if !added.OK || added.ProviderID != "my-ai" || added.ProviderDisplay != "My AI" {
		t.Errorf("add-key response = %+v", added)
	}
	if added.Account != "alice@example.com" || added.AccountDisplay != "al***ce" {
		t.Errorf("add-key account = %q/%q", added.Account, added.AccountDisplay)
	}
	cfgBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("config was not written: %v", err)
	}
	if bytes.Contains(cfgBytes, []byte("sk-ok-1234567890")) {
		t.Fatal("config file contains raw API key")
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	acc := cfg.Custom["my-ai"].Accounts["alice@example.com"]
	if acc.Source != config.SourceManual || acc.KeyID != auth.ExtractKeyID("sk-ok-1234567890") {
		t.Errorf("stored account = %+v", acc)
	}
	if acc.LastVerified.IsZero() || acc.CreatedAt.IsZero() {
		t.Error("stored account timestamps missing")
	}
	if got, err := auth.GetAPIKey("token-usage", "my-ai/alice@example.com"); err != nil || got != "sk-ok-1234567890" {
		t.Fatalf("stored key = %q, %v", got, err)
	}

	// Second account on the same existing custom provider; key maps to a full window.
	rr = guiAddKey(t, h, `{"provider_id":"my-ai","account":"full","api_key":"sk-full-1234567890"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("second add-key status = %d, body=%s", rr.Code, rr.Body.String())
	}

	// Duplicate and invalid account names are rejected without writing.
	rr = guiAddKey(t, h, `{"provider_id":"my-ai","account":"full","api_key":"sk-ok-1234567890"}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("duplicate account status = %d", rr.Code)
	}
	var env struct {
		Code string `json:"code"`
	}
	guiDecode(t, rr, &env)
	if env.Code != "account_exists" {
		t.Errorf("duplicate code = %q", env.Code)
	}
	rr = guiAddKey(t, h, `{"provider_id":"my-ai","account":"bad/name","api_key":"sk-ok-1234567890"}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid account status = %d", rr.Code)
	}
	guiDecode(t, rr, &env)
	if env.Code != "account_name_invalid" {
		t.Errorf("invalid name code = %q", env.Code)
	}

	// Accounts endpoint masks displays and never leaks raw keys.
	rr = guiDo(t, h, http.MethodGet, "/api/v1/accounts", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("accounts status = %d, body=%s", rr.Code, rr.Body.String())
	}
	if bytes.Contains(rr.Body.Bytes(), []byte("sk-ok-1234567890")) || bytes.Contains(rr.Body.Bytes(), []byte("sk-full-1234567890")) {
		t.Fatal("accounts response leaked a raw API key")
	}
	var accountsResp guiAccountsResponse
	guiDecode(t, rr, &accountsResp)
	if accountsResp.TotalAccounts != 2 {
		t.Fatalf("total_accounts = %d, want 2", accountsResp.TotalAccounts)
	}
	var myAI *guiAccountProvider
	for i := range accountsResp.Providers {
		if accountsResp.Providers[i].ID == "my-ai" {
			myAI = &accountsResp.Providers[i]
		}
	}
	if myAI == nil {
		t.Fatal("my-ai provider missing from accounts response")
	}
	if myAI.Display != "My AI" || !myAI.Custom || !myAI.Enabled || !myAI.AcceptsKey || myAI.CLILogin {
		t.Errorf("provider metadata = %+v", *myAI)
	}
	var alice, full *guiAccount
	for i := range myAI.Accounts {
		switch myAI.Accounts[i].Account {
		case "alice@example.com":
			alice = &myAI.Accounts[i]
		case "full":
			full = &myAI.Accounts[i]
		}
	}
	if alice == nil || full == nil {
		t.Fatalf("accounts missing: %+v", myAI.Accounts)
	}
	if alice.AccountDisplay != "al***ce" || alice.Source != config.SourceManual || alice.Status != "ok" {
		t.Errorf("alice account = %+v", *alice)
	}
	if alice.SourceLabel == "" || alice.StatusLabel == "" || alice.LastVerified == "" || alice.LastVerifiedLabel == "" {
		t.Errorf("alice labels incomplete: %+v", *alice)
	}
	if _, err := time.Parse(time.RFC3339, alice.LastVerified); err != nil {
		t.Errorf("last_verified not RFC3339: %q (%v)", alice.LastVerified, err)
	}
	if alice.KeyID != auth.ExtractKeyID("sk-ok-1234567890") || !alice.Default || alice.Identity != "" {
		t.Errorf("alice fields = %+v", *alice)
	}
	if full.Default {
		t.Error("second account should not be default")
	}

	// Quota endpoint returns raw decimal percentages and exhausted status,
	// with no raw keys in the payload.
	rr = guiDo(t, h, http.MethodGet, "/api/v1/quota?refresh=1", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("quota status = %d, body=%s", rr.Code, rr.Body.String())
	}
	if bytes.Contains(rr.Body.Bytes(), []byte("sk-ok-1234567890")) || bytes.Contains(rr.Body.Bytes(), []byte("sk-full-1234567890")) {
		t.Fatal("quota response leaked a raw API key")
	}
	var quota struct {
		Version   string `json:"version"`
		FetchedAt string `json:"fetched_at"`
		Accounts  []struct {
			Provider        string `json:"provider"`
			Account         string `json:"account"`
			AccountDisplay  string `json:"account_display"`
			ProviderDisplay string `json:"provider_display"`
			Error           string `json:"error"`
			Usage           struct {
				Rolling struct {
					Status    string   `json:"status"`
					Percent   float64  `json:"percent"`
					Remaining *float64 `json:"remaining"`
				} `json:"rolling"`
			} `json:"quota"`
		} `json:"accounts"`
	}
	guiDecode(t, rr, &quota)
	if quota.Version != "2" {
		t.Errorf("quota version = %q", quota.Version)
	}
	if _, err := time.Parse(time.RFC3339, quota.FetchedAt); err != nil {
		t.Errorf("fetched_at = %q (%v)", quota.FetchedAt, err)
	}
	if len(quota.Accounts) != 2 {
		t.Fatalf("quota accounts = %d, want 2: %s", len(quota.Accounts), rr.Body.String())
	}
	for _, qa := range quota.Accounts {
		if qa.Error != "" {
			t.Fatalf("quota error for %s: %s", qa.Account, qa.Error)
		}
		switch qa.Account {
		case "alice@example.com":
			if qa.AccountDisplay != "al***ce" || qa.ProviderDisplay != "My AI" {
				t.Errorf("alice quota metadata = %+v", qa)
			}
			if qa.Usage.Rolling.Status != "ok" || qa.Usage.Rolling.Remaining == nil {
				t.Fatalf("alice rolling = %+v", qa.Usage.Rolling)
			}
			if diff := qa.Usage.Rolling.Percent - 99.6; diff > 1e-9 || diff < -1e-9 {
				t.Errorf("alice percent = %v, want 99.6", qa.Usage.Rolling.Percent)
			}
			if diff := *qa.Usage.Rolling.Remaining - 0.4; diff > 1e-9 || diff < -1e-9 {
				t.Errorf("alice remaining = %v, want 0.4", *qa.Usage.Rolling.Remaining)
			}
		case "full":
			if qa.Usage.Rolling.Status != "exhausted" || qa.Usage.Rolling.Percent != 100 {
				t.Errorf("full rolling = %+v", qa.Usage.Rolling)
			}
			if qa.Usage.Rolling.Remaining == nil || *qa.Usage.Rolling.Remaining != 0 {
				t.Errorf("full remaining = %v", qa.Usage.Rolling.Remaining)
			}
		default:
			t.Errorf("unexpected quota account %q", qa.Account)
		}
	}
}

func TestGUIWriteOps(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)
	mock := newMockOpenAICompat(t)

	if rr := guiAddKey(t, h, `{"provider_id":"my-ai","query_type":"openai-compatible","base_url":"`+mock.URL+`","display_name":"My AI","account":"alice@example.com","api_key":"sk-ok-1234567890"}`); rr.Code != http.StatusOK {
		t.Fatalf("add first: %d %s", rr.Code, rr.Body.String())
	}
	if rr := guiAddKey(t, h, `{"provider_id":"my-ai","account":"full","api_key":"sk-full-1234567890"}`); rr.Code != http.StatusOK {
		t.Fatalf("add second: %d %s", rr.Code, rr.Body.String())
	}

	// Rename moves the manual key and updates the config account name.
	rr := guiDo(t, h, http.MethodPost, "/api/v1/actions/accounts/rename", `{"provider":"my-ai","account":"alice@example.com","new_name":"renamed"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rr.Code, rr.Body.String())
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Custom["my-ai"].Accounts["alice@example.com"]; ok {
		t.Error("old account still present after rename")
	}
	if _, ok := cfg.Custom["my-ai"].Accounts["renamed"]; !ok {
		t.Error("renamed account missing")
	}
	if _, err := auth.GetAPIKey("token-usage", "my-ai/alice@example.com"); !errors.Is(err, auth.ErrKeyNotFound) {
		t.Errorf("old key still readable after rename: %v", err)
	}
	if got, err := auth.GetAPIKey("token-usage", "my-ai/renamed"); err != nil || got != "sk-ok-1234567890" {
		t.Errorf("renamed key = %q, %v", got, err)
	}

	// Rename validation errors.
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/accounts/rename", `{"provider":"my-ai","account":"renamed","new_name":""}`)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("rename empty name status = %d", rr.Code)
	}
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/accounts/rename", `{"provider":"my-ai","account":"renamed","new_name":"full"}`)
	if rr.Code != http.StatusBadRequest {
		t.Errorf("rename duplicate status = %d", rr.Code)
	}
	var env struct {
		Code string `json:"code"`
	}
	guiDecode(t, rr, &env)
	if env.Code != "account_exists" {
		t.Errorf("rename duplicate code = %q", env.Code)
	}
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/accounts/rename", `{"provider":"my-ai","account":"missing","new_name":"x"}`)
	if rr.Code != http.StatusNotFound {
		t.Errorf("rename missing status = %d", rr.Code)
	}
	guiDecode(t, rr, &env)
	if env.Code != "account_not_found" {
		t.Errorf("rename missing code = %q", env.Code)
	}

	// Default account update.
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/accounts/default", `{"provider":"my-ai","account":"full"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("set default: %d %s", rr.Code, rr.Body.String())
	}
	cfg, _ = config.LoadConfig(cfgPath)
	if cfg.Custom["my-ai"].DefaultAccount != "full" {
		t.Errorf("default account = %q, want full", cfg.Custom["my-ai"].DefaultAccount)
	}

	// Account removal requires confirm: true.
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/accounts/remove", `{"provider":"my-ai","account":"full","confirm":false}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("remove without confirm status = %d", rr.Code)
	}
	guiDecode(t, rr, &env)
	if env.Code != "confirm_required" {
		t.Errorf("remove confirm code = %q", env.Code)
	}
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/accounts/remove", `{"provider":"my-ai","account":"full","confirm":true}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("remove with confirm: %d %s", rr.Code, rr.Body.String())
	}
	var removeResp struct {
		OK              bool `json:"ok"`
		ProviderRemoved bool `json:"provider_removed"`
	}
	guiDecode(t, rr, &removeResp)
	if !removeResp.OK || removeResp.ProviderRemoved {
		t.Errorf("remove response = %+v", removeResp)
	}
	cfg, _ = config.LoadConfig(cfgPath)
	if _, ok := cfg.Custom["my-ai"].Accounts["full"]; ok {
		t.Error("removed account still in config")
	}
	if _, err := auth.GetAPIKey("token-usage", "my-ai/full"); !errors.Is(err, auth.ErrKeyNotFound) {
		t.Errorf("removed account key still stored: %v", err)
	}

	// Provider enable/disable.
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/providers/enable", `{"provider":"my-ai","enabled":false}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("disable provider: %d %s", rr.Code, rr.Body.String())
	}
	cfg, _ = config.LoadConfig(cfgPath)
	if cfg.Custom["my-ai"].Enabled {
		t.Error("provider should be disabled")
	}
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/providers/enable", `{"provider":"my-ai","enabled":true}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("enable provider: %d %s", rr.Code, rr.Body.String())
	}
	cfg, _ = config.LoadConfig(cfgPath)
	if !cfg.Custom["my-ai"].Enabled {
		t.Error("provider should be enabled")
	}

	// Provider removal requires confirmation and deletes stored keys.
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/providers/remove", `{"provider":"my-ai","confirm":false}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("provider remove without confirm status = %d", rr.Code)
	}
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/providers/remove", `{"provider":"my-ai","confirm":true}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("provider remove: %d %s", rr.Code, rr.Body.String())
	}
	var providerResp guiProviderRemoveResponse
	guiDecode(t, rr, &providerResp)
	if !providerResp.OK || !providerResp.ProviderRemoved || providerResp.Disabled {
		t.Errorf("provider remove response = %+v", providerResp)
	}
	cfg, _ = config.LoadConfig(cfgPath)
	if _, ok := cfg.Custom["my-ai"]; ok {
		t.Error("custom provider still present after removal")
	}
	if _, err := auth.GetAPIKey("token-usage", "my-ai/renamed"); !errors.Is(err, auth.ErrKeyNotFound) {
		t.Errorf("provider account key still stored after removal: %v", err)
	}

	// Missing provider -> 404 provider_not_found.
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/providers/enable", `{"provider":"missing","enabled":true}`)
	if rr.Code != http.StatusNotFound {
		t.Errorf("missing provider enable status = %d", rr.Code)
	}
	guiDecode(t, rr, &env)
	if env.Code != "provider_not_found" {
		t.Errorf("missing provider code = %q", env.Code)
	}
}

func TestGUIAddCLIValidation(t *testing.T) {
	_, h, _ := newGUITestServer(t)

	// TestMain stubs the CLI probes to unavailable.
	rr := guiDo(t, h, http.MethodPost, "/api/v1/actions/accounts/add-cli", `{"provider_id":"antigravity"}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("unavailable cli status = %d, body=%s", rr.Code, rr.Body.String())
	}
	var env struct {
		Code string `json:"code"`
	}
	guiDecode(t, rr, &env)
	if env.Code != "cli_unavailable" {
		t.Errorf("cli unavailable code = %q", env.Code)
	}
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/accounts/add-cli", `{"provider_id":"opencode"}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("unsupported cli provider status = %d", rr.Code)
	}
	guiDecode(t, rr, &env)
	if env.Code != "not_supported" {
		t.Errorf("unsupported cli code = %q", env.Code)
	}
}

func TestGUIImportScanAndApply(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)
	// Keep discovery away from host-installed CLIs so the isolated HOME stays empty.
	emptyBin := t.TempDir()
	t.Setenv("PATH", emptyBin)

	rr := guiDo(t, h, http.MethodPost, "/api/v1/actions/import/scan", `{"include_windows":false}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("scan status = %d, body=%s", rr.Code, rr.Body.String())
	}
	guiAssertJSONContentType(t, rr)
	var scan struct {
		IsWSL          bool              `json:"is_wsl"`
		IncludeWindows bool              `json:"include_windows"`
		Candidates     []json.RawMessage `json:"candidates"`
		Notes          []json.RawMessage `json:"notes"`
	}
	guiDecode(t, rr, &scan)
	if scan.Candidates == nil || scan.Notes == nil {
		t.Fatalf("scan arrays must be [] not null: %s", rr.Body.String())
	}
	if scan.IncludeWindows {
		t.Error("include_windows should default false")
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("scan created config file (stat err=%v)", err)
	}

	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/import/scan", `{"include_windows":true}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("scan windows status = %d", rr.Code)
	}
	guiDecode(t, rr, &scan)
	if !scan.IncludeWindows {
		t.Error("explicit include_windows=true was not honoured")
	}

	// Empty selection still marks the first scan done and creates config.
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/import/apply", `{"include_windows":false,"ids":[],"mark_done":true}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("apply empty status = %d, body=%s", rr.Code, rr.Body.String())
	}
	var applied guiImportApplyResponse
	guiDecode(t, rr, &applied)
	if !applied.Done || applied.Added != 0 || applied.Refreshed != 0 || applied.Skipped != 0 || applied.Failed != 0 {
		t.Errorf("apply empty response = %+v", applied)
	}
	if applied.Results == nil {
		t.Error("apply results must be [] not null")
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("apply did not create config: %v", err)
	}
	if !cfg.FirstScanDone || cfg.FirstScanPending {
		t.Errorf("scan flags = done:%v pending:%v", cfg.FirstScanDone, cfg.FirstScanPending)
	}

	// Unknown IDs are reported as stale skipped results.
	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/import/apply", `{"include_windows":false,"ids":["missing-id"],"mark_done":true}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("apply stale status = %d, body=%s", rr.Code, rr.Body.String())
	}
	guiDecode(t, rr, &applied)
	if applied.Skipped != 1 || len(applied.Results) != 1 {
		t.Fatalf("stale apply response = %+v", applied)
	}
	if applied.Results[0].Status != "skipped" || applied.Results[0].Message == "" {
		t.Errorf("stale result = %+v", applied.Results[0])
	}
}

func TestGUILanguageSetting(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)
	oldLang := i18n.GetLanguage()
	t.Cleanup(func() { i18n.SetLanguage(oldLang) })
	i18n.SetLanguage("en")

	rr := guiDo(t, h, http.MethodPost, "/api/v1/actions/settings/language", `{"language":"fr"}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("invalid language status = %d", rr.Code)
	}
	var env struct {
		Code string `json:"code"`
	}
	guiDecode(t, rr, &env)
	if env.Code != "bad_request" {
		t.Errorf("invalid language code = %q", env.Code)
	}

	rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/settings/language", `{"language":"zh"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("set language status = %d, body=%s", rr.Code, rr.Body.String())
	}
	var resp struct {
		OK       bool   `json:"ok"`
		Language string `json:"language"`
	}
	guiDecode(t, rr, &resp)
	if !resp.OK || resp.Language != "zh" {
		t.Errorf("language response = %+v", resp)
	}
	if i18n.GetLanguage() != "zh" {
		t.Errorf("i18n language = %q, want zh", i18n.GetLanguage())
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Language != "zh" {
		t.Errorf("config language = %q, want zh", cfg.Language)
	}
}

func TestGUIDoctor(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)
	origProbe := doctorNetworkProbe
	t.Cleanup(func() { doctorNetworkProbe = origProbe })
	doctorNetworkProbe = func() error { return nil }

	rr := guiDo(t, h, http.MethodGet, "/api/v1/doctor", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("doctor status = %d, body=%s", rr.Code, rr.Body.String())
	}
	guiAssertJSONContentType(t, rr)
	var resp guiDoctorResponse
	guiDecode(t, rr, &resp)
	if len(resp.Checks) == 0 {
		t.Fatal("doctor returned no checks")
	}
	if resp.OK != (resp.Failed == 0) {
		t.Errorf("doctor ok/failed = %v/%d", resp.OK, resp.Failed)
	}
	for _, c := range resp.Checks {
		if c.Name == "" || c.Detail == "" {
			t.Errorf("incomplete doctor check: %+v", c)
		}
		switch c.Status {
		case "OK", "WARN", "FAIL":
		default:
			t.Errorf("unexpected doctor status %q", c.Status)
		}
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatalf("doctor created config file (stat err=%v)", err)
	}

	doctorNetworkProbe = func() error { return errors.New("offline") }
	rr = guiDo(t, h, http.MethodGet, "/api/v1/doctor", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("doctor failing check status = %d, want 200", rr.Code)
	}
	guiDecode(t, rr, &resp)
	if resp.OK || resp.Failed == 0 {
		t.Errorf("doctor failing response = %+v", resp)
	}
}

func guiEnvWithout(env []string, keys ...string) []string {
	skip := make(map[string]bool, len(keys))
	for _, k := range keys {
		skip[k] = true
	}
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			name = kv[:i]
		}
		if skip[name] {
			continue
		}
		out = append(out, kv)
	}
	return out
}

func TestGUIMasterPasswordGate(t *testing.T) {
	home := t.TempDir()
	enabled := true
	cfg := config.DefaultTestConfig()
	cfg.UseMasterPassword = &enabled
	cfgPath := filepath.Join(home, ".config", "token-usage", "config.yaml")
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		t.Fatalf("save config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "token-usage", "secrets.enc"), []byte("not-base64!!!"), 0600); err != nil {
		t.Fatalf("write fake secrets: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestGUIMasterPasswordGateHelper$", "-test.v")
	env := guiEnvWithout(os.Environ(),
		"HOME", "USERPROFILE", "TOKEN_USAGE_MASTER_PASSWORD", "TU_GUI_LOCK_HELPER", "TOKEN_USAGE_KEYRING_DISABLED")
	env = append(env,
		"HOME="+home,
		"USERPROFILE="+home,
		"TOKEN_USAGE_MASTER_PASSWORD=",
		"TOKEN_USAGE_KEYRING_DISABLED=1",
		"TU_GUI_LOCK_HELPER=1",
	)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("locked helper failed: %v\n%s", err, out)
	}
}

func TestGUIMasterPasswordGateHelper(t *testing.T) {
	if os.Getenv("TU_GUI_LOCK_HELPER") != "1" {
		t.Skip("helper process for TestGUIMasterPasswordGate")
	}
	backend := &guiBackend{}
	h := backend.routes()

	rr := guiDo(t, h, http.MethodGet, "/api/v1/meta", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("meta while locked: %d %s", rr.Code, rr.Body.String())
	}
	var meta struct {
		Locked                 bool `json:"locked"`
		MasterPasswordRequired bool `json:"master_password_required"`
	}
	guiDecode(t, rr, &meta)
	if !meta.MasterPasswordRequired || !meta.Locked {
		t.Fatalf("meta lock state = %+v, want required+locked", meta)
	}

	rr = guiDo(t, h, http.MethodGet, "/api/v1/accounts", "")
	if rr.Code != http.StatusLocked {
		t.Fatalf("accounts while locked status = %d, want 423; body=%s", rr.Code, rr.Body.String())
	}
	var env struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	guiDecode(t, rr, &env)
	if env.Error == "" || env.Code != "master_password_locked" {
		t.Errorf("locked envelope = %+v", env)
	}

	// Extra parity routes must also be gated by 423 while locked.
	lockedRoutes := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/codex", ""},
		{http.MethodGet, "/api/v1/agy", ""},
		{http.MethodGet, "/api/v1/codex/sessions", ""},
		{http.MethodGet, "/api/v1/jobs/j1", ""},
		{http.MethodGet, "/api/v1/update/check", ""},
		{http.MethodGet, "/api/v1/alias", ""},
		{http.MethodGet, "/api/v1/completion?shell=bash", ""},
		{http.MethodGet, "/api/v1/accounts/export", ""},
		{http.MethodPost, "/api/v1/actions/accounts/import-json", `{"data":"{}"}`},
		{http.MethodPost, "/api/v1/actions/providers/add", `{}`},
		{http.MethodPost, "/api/v1/actions/accounts/add-from-opencode", `{}`},
	}
	for _, rt := range lockedRoutes {
		rr = guiDo(t, h, rt.method, rt.path, rt.body)
		if rr.Code != http.StatusLocked {
			t.Errorf("%s %s while locked = %d, want 423 (body=%s)", rt.method, rt.path, rr.Code, rr.Body.String())
		}
	}

	// Whitelisted endpoints stay available while locked.
	if rr = guiDo(t, h, http.MethodGet, "/api/v1/catalog", ""); rr.Code != http.StatusOK {
		t.Fatalf("catalog while locked status = %d, body=%s", rr.Code, rr.Body.String())
	}
	origProbe := doctorNetworkProbe
	doctorNetworkProbe = func() error { return nil }
	if rr = guiDo(t, h, http.MethodGet, "/api/v1/doctor", ""); rr.Code != http.StatusOK {
		t.Fatalf("doctor while locked status = %d, body=%s", rr.Code, rr.Body.String())
	}
	doctorNetworkProbe = origProbe
	if rr = guiDo(t, h, http.MethodPost, "/api/v1/actions/settings/language", `{"language":"en"}`); rr.Code != http.StatusOK {
		t.Fatalf("language while locked status = %d, body=%s", rr.Code, rr.Body.String())
	}

	// Empty password and failed unlock stay locked.
	rr = guiDo(t, h, http.MethodPost, "/api/v1/session/unlock", `{"password":""}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("empty unlock status = %d", rr.Code)
	}
	guiDecode(t, rr, &env)
	if env.Code != "master_password_empty" {
		t.Errorf("empty unlock code = %q", env.Code)
	}
	rr = guiDo(t, h, http.MethodPost, "/api/v1/session/unlock", `{"password":"wrong-password"}`)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("failed unlock status = %d, body=%s", rr.Code, rr.Body.String())
	}
	guiDecode(t, rr, &env)
	if env.Code != "master_password_invalid" {
		t.Errorf("failed unlock code = %q", env.Code)
	}
	if rr = guiDo(t, h, http.MethodGet, "/api/v1/accounts", ""); rr.Code != http.StatusLocked {
		t.Fatalf("accounts still should be locked, got %d", rr.Code)
	}

	// With no secrets file, any non-empty password unlocks in-memory.
	secretsPath := filepath.Join(os.Getenv("HOME"), ".config", "token-usage", "secrets.enc")
	if err := os.Remove(secretsPath); err != nil && !os.IsNotExist(err) {
		t.Fatalf("remove fake secrets: %v", err)
	}
	rr = guiDo(t, h, http.MethodPost, "/api/v1/session/unlock", `{"password":"fresh-password"}`)
	if rr.Code != http.StatusOK {
		t.Fatalf("unlock status = %d, body=%s", rr.Code, rr.Body.String())
	}
	var unlocked struct {
		OK     bool `json:"ok"`
		Locked bool `json:"locked"`
	}
	guiDecode(t, rr, &unlocked)
	if !unlocked.OK || unlocked.Locked {
		t.Errorf("unlock response = %+v", unlocked)
	}
	if rr = guiDo(t, h, http.MethodGet, "/api/v1/accounts", ""); rr.Code != http.StatusOK {
		t.Fatalf("accounts after unlock status = %d, body=%s", rr.Code, rr.Body.String())
	}
	rr = guiDo(t, h, http.MethodGet, "/api/v1/meta", "")
	guiDecode(t, rr, &meta)
	if meta.Locked {
		t.Error("meta should report unlocked after unlock")
	}
}
