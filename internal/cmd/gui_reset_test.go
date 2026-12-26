package cmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/config"
)

func TestGUICodexResetCreditsEndpoint(t *testing.T) {
	_, h, cfgPath := newGUITestServer(t)
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", t.TempDir())
	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, cmdTestAuth(t, "reset@example.com", "acct-reset", "refresh-reset"), 0600); err != nil {
		t.Fatal(err)
	}
	base := time.Now().UTC().Truncate(time.Minute)
	detailRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/wham/usage":
			fmt.Fprint(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":10},"secondary_window":{"used_percent":20}},"rate_limit_reset_credits":{"available_count":2}}`)
		case "/backend-api/wham/rate-limit-reset-credits":
			detailRequests++
			fmt.Fprintf(w, `{"available_count":2,"credits":[
				{"id":"c1","reset_type":"codex_rate_limits","status":"available","granted_at":%q,"expires_at":%q,"title":"Reset\u0007 one","description":"desc"},
				{"id":"c2","reset_type":"codex_rate_limits","status":"available","granted_at":%q,"expires_at":%q}
			]}`, base.Add(-time.Hour).Format(time.RFC3339), base.Add(12*time.Hour).Format(time.RFC3339),
				base.Add(-time.Hour).Format(time.RFC3339), base.Add(36*time.Hour).Format(time.RFC3339))
		default:
			t.Errorf("unexpected request path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	cfg := config.DefaultTestConfig()
	cx := cfg.Providers["codex"]
	cx.Endpoint = server.URL
	cfg.Providers["codex"] = cx
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		t.Fatal(err)
	}

	rr := guiDo(t, h, http.MethodGet, "/api/v1/quota", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("quota status = %d body=%s", rr.Code, rr.Body.String())
	}
	var quota struct {
		Accounts []struct {
			Provider string `json:"provider"`
			Account  string `json:"account"`
			Quota    struct {
				ResetCredits *struct {
					AvailableCount int `json:"availableCount"`
				} `json:"resetCredits"`
			} `json:"quota"`
		} `json:"accounts"`
	}
	guiDecode(t, rr, &quota)
	found := false
	for _, acc := range quota.Accounts {
		if acc.Provider != "codex" || acc.Account != "reset" {
			continue
		}
		found = true
		if acc.Quota.ResetCredits == nil || acc.Quota.ResetCredits.AvailableCount != 2 {
			t.Fatalf("quota reset summary = %+v, want availableCount 2", acc.Quota.ResetCredits)
		}
	}
	if !found {
		t.Fatalf("codex active account missing from quota response: %+v", quota.Accounts)
	}
	if detailRequests != 0 {
		t.Fatalf("quota response fetched reset details: requests=%d", detailRequests)
	}

	rr = guiDo(t, h, http.MethodGet, "/api/v1/codex/reset-credits?account=reset", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("reset credits status = %d body=%s", rr.Code, rr.Body.String())
	}
	guiAssertJSONContentType(t, rr)
	var resp guiCodexResetCreditsResponse
	guiDecode(t, rr, &resp)
	if resp.AccountDisplay != "re*et" || resp.AvailableCount != 2 || len(resp.Credits) != 2 {
		t.Fatalf("reset response = %+v", resp)
	}
	if resp.NearestExpiry == "" {
		t.Error("nearest_expiry missing")
	}
	body := rr.Body.String()
	if strings.Contains(body, "\x07") {
		t.Error("control character leaked into reset response")
	}
	if strings.Contains(body, "eyJ") {
		t.Error("access token leaked into reset response")
	}
	if detailRequests != 1 {
		t.Fatalf("reset detail requests = %d, want 1", detailRequests)
	}

	rr = guiDo(t, h, http.MethodGet, "/api/v1/codex/reset-credits?account=reset", "")
	if rr.Code != http.StatusOK {
		t.Fatalf("cached reset credits status = %d", rr.Code)
	}
	if detailRequests != 1 {
		t.Fatalf("reset detail cache missed: requests=%d", detailRequests)
	}

	rr = guiDo(t, h, http.MethodGet, "/api/v1/codex/reset-credits", "")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("missing account status = %d, want 400", rr.Code)
	}
	rr = guiDo(t, h, http.MethodGet, "/api/v1/codex/reset-credits?account=missing", "")
	if rr.Code != http.StatusNotFound {
		t.Fatalf("unknown account status = %d, want 404", rr.Code)
	}
}
