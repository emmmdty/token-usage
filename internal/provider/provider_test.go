package provider

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func isolateCodexCache(t *testing.T) {
	t.Helper()
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", t.TempDir())
	oldGap := codexRequestGap
	oldTTL := codexCacheTTL
	oldJitter := codexCacheJitter
	oldMin := codexMinRequestInterval
	codexRequestGap = 0
	t.Cleanup(func() {
		codexRequestGap = oldGap
		codexCacheTTL = oldTTL
		codexCacheJitter = oldJitter
		codexMinRequestInterval = oldMin
	})
}

func TestProviderInterface(t *testing.T) {
	var _ Provider = (*ClaudeProvider)(nil)
	var _ Provider = (*CodexProvider)(nil)
	var _ Provider = (*OpenCodeProvider)(nil)
	var _ Provider = (*AntigravityProvider)(nil)
}

// Pasted OAuth tokens are a supported way to add extra Claude/Codex
// accounts; the query registry must resolve them (previously the account
// saved but quota silently skipped it).
func TestKeyQueryRegistryIncludesManualOAuthProviders(t *testing.T) {
	for _, id := range []string{"opencode", "claude", "codex", "minimax"} {
		if _, ok := LookupKeyQuery(id); !ok {
			t.Errorf("missing key query for %q", id)
		}
	}
}

func TestClaudeProvider_GetUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 验证 OAuth header
		if r.Header.Get("anthropic-beta") != "oauth-2025-04-20" {
			t.Errorf("expected anthropic-beta header, got %s", r.Header.Get("anthropic-beta"))
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"five_hour": map[string]interface{}{
				"utilization": 35.0,
				"resets_at":   time.Now().Add(3 * time.Hour).Format(time.RFC3339),
			},
			"seven_day": map[string]interface{}{
				"utilization": 12.0,
				"resets_at":   time.Now().Add(5 * 24 * time.Hour).Format(time.RFC3339),
			},
		})
	}))
	defer server.Close()

	// 创建临时 credentials 文件
	tmpDir := t.TempDir()
	credsPath := filepath.Join(tmpDir, ".credentials.json")
	creds := map[string]interface{}{
		"claudeAiOauth": map[string]interface{}{
			"accessToken":  "sk-ant-oat01-test-token",
			"refreshToken": "sk-ant-ort01-test-refresh",
			"expiresAt":    time.Now().Add(1 * time.Hour).UnixMilli(),
		},
	}
	data, _ := json.Marshal(creds)
	_ = os.WriteFile(credsPath, data, 0600)

	provider := NewClaudeProviderWithEndpoint(credsPath, server.URL)
	provider.cachePath = filepath.Join(tmpDir, "claude_cache.json")
	usage, err := provider.GetUsage()
	if err != nil {
		t.Fatalf("failed to get usage: %v", err)
	}

	if usage.Provider != "claude" {
		t.Errorf("expected provider 'claude', got '%s'", usage.Provider)
	}

	if usage.Rolling.Percent != 35 {
		t.Errorf("expected rolling percent 35, got %v", usage.Rolling.Percent)
	}

	if usage.Weekly.Percent != 12 {
		t.Errorf("expected weekly percent 12, got %v", usage.Weekly.Percent)
	}
}

func TestClaudeProvider_HeaderFallback(t *testing.T) {
	// 模拟 API 只在响应头里返回 5h/7d 利用率（JSON body 为空），
	// 用于覆盖 JSON body 缺字段时回退到响应头的逻辑。
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// JSON body 故意只返回 seven_day，不返回 five_hour
		w.Header().Set("Content-Type", "application/json")
		// 5h 数据放在响应头里（值为 0~1 小数）
		w.Header().Set("anthropic-ratelimit-unified-5h-utilization", "0.42")
		w.Header().Set("anthropic-ratelimit-unified-5h-reset", "1893456000") // 2030-01-01
		w.Header().Set("anthropic-ratelimit-unified-5h-status", "ok")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"seven_day": map[string]interface{}{
				"utilization": 12.0,
				"resets_at":   time.Now().Add(5 * 24 * time.Hour).Format(time.RFC3339),
			},
		})
	}))
	defer server.Close()

	tmpDir := t.TempDir()
	credsPath := filepath.Join(tmpDir, ".credentials.json")
	creds := map[string]interface{}{
		"claudeAiOauth": map[string]interface{}{
			"accessToken":  "sk-ant-oat01-test-token",
			"refreshToken": "sk-ant-ort01-test-refresh",
			"expiresAt":    time.Now().Add(1 * time.Hour).UnixMilli(),
		},
	}
	data, _ := json.Marshal(creds)
	_ = os.WriteFile(credsPath, data, 0600)

	provider := NewClaudeProviderWithEndpoint(credsPath, server.URL)
	provider.cachePath = filepath.Join(tmpDir, "claude_cache.json")
	usage, err := provider.GetUsage()
	if err != nil {
		t.Fatalf("failed to get usage: %v", err)
	}

	// 5h 应来自响应头（0.42 -> 42%）
	if usage.Rolling.Percent != 42 {
		t.Errorf("expected rolling percent 42 from header fallback, got %v", usage.Rolling.Percent)
	}
	if usage.Rolling.ResetAt.IsZero() {
		t.Error("expected rolling resetAt to be parsed from header, got zero time")
	}

	// 7d 应来自 JSON body
	if usage.Weekly.Percent != 12 {
		t.Errorf("expected weekly percent 12 from body, got %v", usage.Weekly.Percent)
	}
}

// Two Claude accounts must not share the disk cache used for 429 fallback;
// otherwise one account can display the other's last quota.
func TestClaudeProviderCacheIsPerAccount(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	a := NewClaudeProviderWithToken("token-a", "")
	b := NewClaudeProviderWithToken("token-b", "")
	if a.getCachePath() == b.getCachePath() {
		t.Fatal("different Claude tokens share a cache path")
	}
}

func TestClaudeProvider_IsAvailable(t *testing.T) {
	tmpDir := t.TempDir()

	// 没有凭证文件
	provider := NewClaudeProviderWithEndpoint(filepath.Join(tmpDir, "nonexistent"), "")
	if provider.IsAvailable() {
		t.Error("expected IsAvailable to return false when no credentials")
	}

	// 有凭证文件
	credsPath := filepath.Join(tmpDir, ".credentials.json")
	creds := map[string]interface{}{
		"claudeAiOauth": map[string]interface{}{
			"accessToken":  "test",
			"refreshToken": "test",
			"expiresAt":    time.Now().Add(1 * time.Hour).UnixMilli(),
		},
	}
	data, _ := json.Marshal(creds)
	_ = os.WriteFile(credsPath, data, 0600)

	provider = NewClaudeProviderWithEndpoint(credsPath, "")
	if !provider.IsAvailable() {
		t.Error("expected IsAvailable to return true when credentials exist")
	}
}

func TestCodexAccountEmailFromIDToken(t *testing.T) {
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"emmmtjk@example.com"}`))
	token := "header." + payload + ".signature"
	if got := codexAccountEmail(token); got != "emmmtjk@example.com" {
		t.Errorf("codexAccountEmail = %q", got)
	}
	if got := codexAccountEmail("not-a-jwt"); got != "" {
		t.Errorf("invalid token = %q, want empty", got)
	}
}

func TestCodexProvider_GetUsage(t *testing.T) {
	isolateCodexCache(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"plan_type": "plus",
			"rate_limit": map[string]interface{}{
				"allowed":       true,
				"limit_reached": false,
				"primary_window": map[string]interface{}{
					"used_percent":        45,
					"reset_after_seconds": 7200,
					"reset_at":            time.Now().Add(2 * time.Hour).Unix(),
				},
				"secondary_window": map[string]interface{}{
					"used_percent":        24,
					"reset_after_seconds": 345600,
					"reset_at":            time.Now().Add(4 * 24 * time.Hour).Unix(),
				},
			},
		})
	}))
	defer server.Close()

	tmpDir := t.TempDir()
	authPath := filepath.Join(tmpDir, "auth.json")
	auth := map[string]interface{}{
		"tokens": map[string]interface{}{
			"access_token":  "test-access-token",
			"refresh_token": "test-refresh-token",
		},
	}
	data, _ := json.Marshal(auth)
	_ = os.WriteFile(authPath, data, 0600)

	provider := NewCodexProviderWithEndpoint(authPath, server.URL)
	usage, err := provider.GetUsage()
	if err != nil {
		t.Fatalf("failed to get usage: %v", err)
	}

	if usage.Provider != "codex" {
		t.Errorf("expected provider 'codex', got '%s'", usage.Provider)
	}

	if usage.PlanType != "plus" {
		t.Errorf("expected plan type 'plus', got '%s'", usage.PlanType)
	}

	if usage.Rolling.Percent != 45 {
		t.Errorf("expected rolling percent 45, got %v", usage.Rolling.Percent)
	}

	if usage.Weekly.Percent != 24 {
		t.Errorf("expected weekly percent 24, got %v", usage.Weekly.Percent)
	}
}

func TestOpenCodeProvider_GetUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-api-key" {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"usage": map[string]interface{}{
				"rolling": map[string]interface{}{
					"status":   "ok",
					"percent":  60,
					"resetsAt": time.Now().Add(3 * time.Hour).Format(time.RFC3339),
				},
				"weekly": map[string]interface{}{
					"status":   "ok",
					"percent":  25,
					"resetsAt": time.Now().Add(3 * 24 * time.Hour).Format(time.RFC3339),
				},
				"monthly": map[string]interface{}{
					"status":   "ok",
					"percent":  10,
					"resetsAt": time.Now().Add(20 * 24 * time.Hour).Format(time.RFC3339),
				},
			},
		})
	}))
	defer server.Close()

	provider := NewOpenCodeProviderWithEndpoint("test-api-key", server.URL)
	usage, err := provider.GetUsage()
	if err != nil {
		t.Fatalf("failed to get usage: %v", err)
	}

	if usage.Provider != "opencode" {
		t.Errorf("expected provider 'opencode', got '%s'", usage.Provider)
	}

	if usage.Rolling.Percent != 60 {
		t.Errorf("expected rolling percent 60, got %v", usage.Rolling.Percent)
	}
}

// Verified against the live endpoint (2026-09-16): a used-up window reports
// status "rate-limited" with percent 100 and a resetsAt. It must map onto
// the canonical exhausted status instead of falling through to n/a, and the
// reset time (what the user waits for) must survive.
func TestOpenCodeProvider_RateLimitedWindowMapsToExhausted(t *testing.T) {
	reset := time.Now().Add(17 * 24 * time.Hour).Format(time.RFC3339)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"usage": map[string]interface{}{
				"rolling": map[string]interface{}{"status": "ok", "percent": 0, "resetsAt": reset},
				"weekly":  map[string]interface{}{"status": "ok", "percent": 4, "resetsAt": reset},
				"monthly": map[string]interface{}{"status": "rate-limited", "percent": 100, "resetsAt": reset},
			},
		})
	}))
	defer server.Close()

	p := NewOpenCodeProviderWithEndpoint("test-api-key", server.URL)
	usage, err := p.GetUsage()
	if err != nil {
		t.Fatalf("failed to get usage: %v", err)
	}

	if usage.Monthly.Status != StatusExhausted || usage.Monthly.Percent != 100 {
		t.Errorf("monthly = %+v, want exhausted/100", usage.Monthly)
	}
	if usage.Monthly.ResetAt.IsZero() {
		t.Error("monthly ResetAt should be parsed when exhausted")
	}
	if usage.Rolling.Status != "ok" || usage.Weekly.Status != "ok" {
		t.Errorf("rolling/weekly status = %q/%q, want ok/ok", usage.Rolling.Status, usage.Weekly.Status)
	}
}

func TestNormalizeWindowStatus(t *testing.T) {
	tests := []struct{ in, want string }{
		{"ok", "ok"},
		{"idle", "idle"},
		{"rate-limited", StatusExhausted},
		{"exhausted", StatusExhausted},
		{StatusNone, StatusNone},
		{"", StatusUnknown},
		{"some-future-status", StatusUnknown},
	}
	for _, tt := range tests {
		if got := normalizeWindowStatus(tt.in); got != tt.want {
			t.Errorf("normalizeWindowStatus(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// A window without a reset_at timestamp must resolve to a zero time (which
// the TUI renders as "n/a"), not to 1970-01-01 (which renders as a
// misleading "expired").
func TestCodexProvider_MissingResetAtIsNot1970(t *testing.T) {
	isolateCodexCache(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"plan_type":"pro","rate_limit":{
			"primary_window":{"used_percent":42},
			"secondary_window":{"used_percent":10,"reset_at":1893456000}
		}}`)
	}))
	defer server.Close()

	p := NewCodexProviderWithToken("test-token", server.URL)
	usage, err := p.GetUsage()
	if err != nil {
		t.Fatalf("failed to get usage: %v", err)
	}

	if !usage.Rolling.ResetAt.IsZero() {
		t.Errorf("rolling ResetAt = %v, want zero time (n/a) when reset_at is absent", usage.Rolling.ResetAt)
	}
	if usage.Rolling.Percent != 42 || usage.Rolling.Status != "ok" {
		t.Errorf("rolling = %+v, want ok/42", usage.Rolling)
	}
	if usage.Weekly.ResetAt.IsZero() {
		t.Error("weekly ResetAt should be parsed when present")
	}
	if usage.Monthly.Status != StatusNone {
		t.Errorf("monthly status = %q, want none (Codex has no monthly limit)", usage.Monthly.Status)
	}
}

// A response body that dies mid-read must surface the read failure itself,
// not a confusing "failed to decode response" JSON error.
func TestClaudeProvider_TruncatedBodySurfacesReadError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		fmt.Fprint(w, `{"five_hou`)
	}))
	defer server.Close()

	p := NewClaudeProviderWithToken("test-token", server.URL)
	_, err := p.GetUsage()
	if err == nil {
		t.Fatal("expected an error for a truncated response body")
	}
	if !strings.Contains(err.Error(), "unexpected EOF") {
		t.Errorf("expected the underlying read error, got: %v", err)
	}
}

func TestCodexProvider_TruncatedBodySurfacesReadError(t *testing.T) {
	isolateCodexCache(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		fmt.Fprint(w, `{"plan_ty`)
	}))
	defer server.Close()

	p := NewCodexProviderWithToken("test-token", server.URL)
	_, err := p.GetUsage()
	if err == nil {
		t.Fatal("expected an error for a truncated response body")
	}
	if !strings.Contains(err.Error(), "unexpected EOF") {
		t.Errorf("expected the underlying read error, got: %v", err)
	}
}

// The Codex client must present the same UA family as the official CLI.
// Empirically the wham/usage endpoint does not gate on User-Agent (empty
// and curl UAs return 200 with a valid token), so the value is defensive
// camouflage; the pin forces a conscious bump instead of silent staleness.
func TestCodexProvider_UserAgent(t *testing.T) {
	isolateCodexCache(t)
	var gotUA string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		fmt.Fprint(w, `{"plan_type":"pro","rate_limit":{"primary_window":{"used_percent":1},"secondary_window":{"used_percent":1}}}`)
	}))
	defer server.Close()

	p := NewCodexProviderWithToken("test-token", server.URL)
	if _, err := p.GetUsage(); err != nil {
		t.Fatalf("failed to get usage: %v", err)
	}
	if gotUA != "codex-cli/0.177.4" {
		t.Errorf("User-Agent = %q, want codex-cli/0.177.4 (keep in sync with the installed codex CLI)", gotUA)
	}
}

// Anthropic returns five_hour.utilization=0.0 with resets_at=null when no
// Claude Code session has been active in the 5h window. That is "no active
// window" and must be reported as the dedicated "idle" status, not as a
// misleading active 0% window.
func TestClaudeProvider_IdleWindowStatus(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus string
		wantPct    float64
		wantReset  bool
	}{
		{
			name:       "idle window (zero utilization, no reset) is idle",
			body:       `{"five_hour":{"utilization":0.0,"resets_at":null},"seven_day":{"utilization":15.0,"resets_at":"2026-09-11T04:00:00.024036Z"}}`,
			wantStatus: "idle",
			wantPct:    0,
			wantReset:  false,
		},
		{
			name:       "active window with zero usage stays ok",
			body:       `{"five_hour":{"utilization":0.0,"resets_at":"2026-09-07T01:00:00Z"}}`,
			wantStatus: "ok",
			wantPct:    0,
			wantReset:  true,
		},
		{
			name:       "nonzero utilization without reset stays ok",
			body:       `{"five_hour":{"utilization":42.0,"resets_at":null}}`,
			wantStatus: "ok",
			wantPct:    42,
			wantReset:  false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, tt.body)
			}))
			defer server.Close()

			p := NewClaudeProviderWithToken("test-token", server.URL)
			p.cachePath = filepath.Join(t.TempDir(), "claude_cache.json")

			usage, err := p.GetUsage()
			if err != nil {
				t.Fatalf("failed to get usage: %v", err)
			}
			if usage.Rolling.Status != tt.wantStatus {
				t.Errorf("rolling status = %q, want %q", usage.Rolling.Status, tt.wantStatus)
			}
			if usage.Rolling.Percent != tt.wantPct {
				t.Errorf("rolling percent = %v, want %v", usage.Rolling.Percent, tt.wantPct)
			}
			if tt.wantReset && usage.Rolling.ResetAt.IsZero() {
				t.Error("rolling ResetAt should be set")
			}
		})
	}
}

func TestCodexQuotaWindowFallbackAndClamp(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	window := codexQuotaWindow(99.6, 120, nil, now)
	if window.Percent != 99.6 || window.Status != "ok" || !window.ResetAt.Equal(now.Add(2*time.Minute)) {
		t.Fatalf("fallback/clamp window = %+v", window)
	}
	window = codexQuotaWindow(-5, 0, nil, now)
	if window.Percent != 0 || window.Status != "ok" || !window.ResetAt.IsZero() {
		t.Fatalf("negative percent window = %+v", window)
	}
	resetAt := now.Add(time.Hour).Unix()
	window = codexQuotaWindow(12.4, 120, &resetAt, now)
	if window.Percent != 12.4 || window.Status != "ok" || !window.ResetAt.Equal(time.Unix(resetAt, 0)) {
		t.Fatalf("reset_at preference window = %+v", window)
	}
}

func TestClaudeProviderFullUtilizationIsExhausted(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"five_hour": map[string]interface{}{
				"utilization": 100.0,
				"resets_at":   time.Now().Add(2 * time.Hour).Format(time.RFC3339),
			},
			"seven_day": map[string]interface{}{
				"utilization": 99.6,
				"resets_at":   time.Now().Add(3 * 24 * time.Hour).Format(time.RFC3339),
			},
		})
	}))
	defer server.Close()

	p := NewClaudeProviderWithToken("test-token", server.URL)
	p.cachePath = filepath.Join(t.TempDir(), "claude_cache.json")
	usage, err := p.GetUsage()
	if err != nil {
		t.Fatal(err)
	}
	if usage.Rolling.Status != StatusExhausted || usage.Rolling.Percent != 100 {
		t.Errorf("rolling = %+v, want exhausted/100", usage.Rolling)
	}
	// 99.6% used is not truly exhausted and must keep its decimal value.
	if usage.Weekly.Status != "ok" || usage.Weekly.Percent != 99.6 {
		t.Errorf("weekly = %+v, want ok/99.6", usage.Weekly)
	}
}

func TestCodexQuotaWindowExhaustedAtFullUse(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	for _, used := range []float64{100, 100.4, 150} {
		window := codexQuotaWindow(used, 60, nil, now)
		if window.Status != StatusExhausted || window.Percent != 100 {
			t.Errorf("codexQuotaWindow(%v) = %+v, want exhausted/100", used, window)
		}
	}
	// Nearly-full windows stay usable until the raw percentage truly
	// reaches 100; their decimals must survive.
	for _, used := range []float64{99.4, 99.5, 99.6, 99.9} {
		window := codexQuotaWindow(used, 60, nil, now)
		if window.Status != "ok" || window.Percent != used {
			t.Errorf("codexQuotaWindow(%v) = %+v, want ok/%v", used, window, used)
		}
	}
}
