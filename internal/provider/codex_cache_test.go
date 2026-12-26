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

	"github.com/emmmdty/token-usage/internal/codex"
)

func providerTestJWT(claims map[string]any) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	payload, _ := json.Marshal(claims)
	return header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".sig"
}

func writeProviderAuth(t *testing.T, dir string, exp time.Time, accountID string) string {
	t.Helper()
	access := providerTestJWT(map[string]any{"exp": exp.Unix()})
	idToken := providerTestJWT(map[string]any{
		"email": accountID + "@example.com",
		"https://api.openai.com/auth": map[string]any{
			"chatgpt_account_id": accountID,
		},
	})
	raw, _ := json.Marshal(map[string]any{
		"tokens": map[string]any{
			"access_token":  access,
			"refresh_token": "refresh-" + accountID,
			"id_token":      idToken,
		},
	})
	path := filepath.Join(dir, accountID+".json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func withFakeCodexClock(t *testing.T, start time.Time) *time.Time {
	t.Helper()
	now := start
	oldNow, oldSleep := codexNow, codexSleep
	codexNow = func() time.Time { return now }
	codexSleep = func(time.Duration) {}
	oldTTL, oldJitter := codexCacheTTL, codexCacheJitter
	oldMin, oldGap := codexMinRequestInterval, codexRequestGap
	oldRetry, oldBlocked := codexRetryAfterDefault, codexBlockedCooldown
	oldUnauth, oldErr, oldNet := codexUnauthorizedCooldown, codexErrorCooldown, codexNetworkCooldown
	codexCacheTTL = 5 * time.Minute
	codexCacheJitter = 0
	codexMinRequestInterval = 60 * time.Second
	codexRequestGap = 0
	t.Cleanup(func() {
		codexNow, codexSleep = oldNow, oldSleep
		codexCacheTTL, codexCacheJitter = oldTTL, oldJitter
		codexMinRequestInterval, codexRequestGap = oldMin, oldGap
		codexRetryAfterDefault, codexBlockedCooldown = oldRetry, oldBlocked
		codexUnauthorizedCooldown, codexErrorCooldown, codexNetworkCooldown = oldUnauth, oldErr, oldNet
		SetForceRefresh(false)
	})
	return &now
}

func TestCodexProviderCacheAndForceRefreshMinInterval(t *testing.T) {
	isolateCodexCache(t)
	now := withFakeCodexClock(t, time.Now())
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", t.TempDir())
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/wham/usage" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		requests++
		fmt.Fprint(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":10},"secondary_window":{"used_percent":20}}}`)
	}))
	defer server.Close()
	authPath := writeProviderAuth(t, t.TempDir(), now.Add(time.Hour), "acct-cache")
	p := NewCodexProviderWithEndpoint(authPath, server.URL)

	if _, err := p.GetUsage(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.GetUsage(); err != nil {
		t.Fatal(err)
	}
	if requests != 1 {
		t.Fatalf("TTL cache failed: requests=%d", requests)
	}
	// --refresh must still respect the per-account minimum interval.
	SetForceRefresh(true)
	*now = now.Add(10 * time.Second)
	if _, err := p.GetUsage(); err != nil {
		t.Fatal(err)
	}
	if requests != 1 {
		t.Fatalf("force refresh bypassed minimum interval: requests=%d", requests)
	}
	*now = now.Add(60 * time.Second)
	if _, err := p.GetUsage(); err != nil {
		t.Fatal(err)
	}
	if requests != 2 {
		t.Fatalf("force refresh after minimum interval did not request: requests=%d", requests)
	}
	// Cache files must never contain raw access tokens.
	entries, _ := os.ReadDir(os.Getenv("TOKEN_USAGE_CODEX_CACHE_DIR"))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			data, _ := os.ReadFile(filepath.Join(os.Getenv("TOKEN_USAGE_CODEX_CACHE_DIR"), e.Name()))
			if strings.Contains(string(data), "eyJ") {
				t.Errorf("cache file %s appears to contain a raw token", e.Name())
			}
		}
	}
}

func TestCodexProviderLegacyCacheFullWindowNormalizesToExhausted(t *testing.T) {
	isolateCodexCache(t)
	now := withFakeCodexClock(t, time.Now())
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		fmt.Fprint(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":1},"secondary_window":{"used_percent":1}}}`)
	}))
	defer server.Close()
	authPath := writeProviderAuth(t, t.TempDir(), now.Add(time.Hour), "acct-legacy")
	_, doc, err := codex.ReadAuthFile(authPath)
	if err != nil {
		t.Fatal(err)
	}
	key := server.URL + "|" + doc.IdentityKey()
	statePath, _, _, _, ok := codexCachePaths(key)
	if !ok {
		t.Fatal("codex cache path unavailable")
	}
	if err := saveCodexCache(statePath, codexCacheState{
		CachedAt:    *now,
		LastAttempt: *now,
		Usage: &Usage{
			Rolling: QuotaWindow{Status: "ok", Percent: 100},
			Weekly:  QuotaWindow{Status: "ok", Percent: 100},
		},
	}); err != nil {
		t.Fatal(err)
	}
	p := NewCodexProviderWithEndpoint(authPath, server.URL)
	usage, err := p.GetUsage()
	if err != nil {
		t.Fatal(err)
	}
	if requests != 0 {
		t.Fatalf("cached usage triggered a request: %d", requests)
	}
	if usage.Rolling.Status != StatusExhausted || usage.Weekly.Status != StatusExhausted {
		t.Fatalf("legacy cached windows = %+v / %+v, want exhausted", usage.Rolling, usage.Weekly)
	}
}

func TestCodexProviderExpiredJWTMakesNoRequest(t *testing.T) {
	isolateCodexCache(t)
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", t.TempDir())
	now := time.Now()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		fmt.Fprint(w, `{}`)
	}))
	defer server.Close()
	authPath := writeProviderAuth(t, t.TempDir(), now.Add(-time.Hour), "acct-expired")
	p := NewCodexProviderWithEndpoint(authPath, server.URL)
	_, err := p.GetUsage()
	if err == nil {
		t.Fatal("expected expired token error")
	}
	if requests != 0 {
		t.Fatalf("expired token made %d requests, want 0", requests)
	}
	// Token without exp claim (e.g. pasted opaque token) is still allowed.
	opaque := NewCodexProviderWithToken("opaque-token", server.URL)
	if _, err := opaque.GetUsage(); err != nil {
		t.Fatalf("opaque token should be attempted: %v", err)
	}
}

func TestCodexProvider429AndCooldown(t *testing.T) {
	isolateCodexCache(t)
	now := withFakeCodexClock(t, time.Now())
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", t.TempDir())
	requests := 0
	status := http.StatusTooManyRequests
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if status == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		fmt.Fprint(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":1},"secondary_window":{"used_percent":2}}}`)
	}))
	defer server.Close()
	authPath := writeProviderAuth(t, t.TempDir(), now.Add(time.Hour), "acct-429")
	p := NewCodexProviderWithEndpoint(authPath, server.URL)
	if _, err := p.GetUsage(); err == nil {
		t.Fatal("expected 429 error")
	}
	// Immediate retry should be served from cooldown without another request.
	*now = now.Add(30 * time.Second)
	if _, err := p.GetUsage(); err == nil {
		t.Fatal("expected cooldown error")
	}
	if requests != 1 {
		t.Fatalf("cooldown did not suppress request: requests=%d", requests)
	}
	*now = now.Add(121 * time.Second)
	status = http.StatusOK
	usage, err := p.GetUsage()
	if err != nil || usage == nil {
		t.Fatalf("after cooldown usage=%v err=%v", usage, err)
	}
	if requests != 2 {
		t.Fatalf("expected one retry after cooldown, got %d", requests)
	}
}

func TestCodexProvider403AndHTMLAreBlocked(t *testing.T) {
	isolateCodexCache(t)
	now := withFakeCodexClock(t, time.Now())
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", t.TempDir())
	for _, tc := range []struct {
		name string
		body string
		code int
	}{
		{"403", "forbidden", http.StatusForbidden},
		{"html200", "<!DOCTYPE html><html>blocked</html>", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				w.WriteHeader(tc.code)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			authPath := writeProviderAuth(t, t.TempDir(), now.Add(time.Hour), "acct-"+tc.name)
			p := NewCodexProviderWithEndpoint(authPath, server.URL)
			_, err := p.GetUsage()
			if err == nil {
				t.Fatal("expected blocked error")
			}
			if got := requests; got != 1 {
				t.Fatalf("requests=%d want 1", got)
			}
			// A second call during the long cooldown must not touch the server.
			if _, err := p.GetUsage(); err == nil {
				t.Fatal("expected cooldown error")
			}
			if requests != 1 {
				t.Fatalf("cooldown failed, requests=%d", requests)
			}
		})
	}
}

func TestCodexProviderCachePathsArePerAccount(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", dir)
	a, _, _, _, _ := codexCachePaths("https://chatgpt.com|aid:acct-a")
	b, _, _, _, _ := codexCachePaths("https://chatgpt.com|aid:acct-b")
	if a == b || a == "" {
		t.Fatalf("cache paths not distinct: %q %q", a, b)
	}
	if _, err := parseRetryAfterTest(); err != nil {
		t.Fatal(err)
	}
}

func parseRetryAfterTest() (bool, error) {
	if d := parseRetryAfter("120"); d != 120*time.Second {
		return false, fmt.Errorf("parseRetryAfter seconds = %v", d)
	}
	return true, nil
}

func TestCodexProviderCooldownWithCachedUsageReturnsError(t *testing.T) {
	isolateCodexCache(t)
	now := withFakeCodexClock(t, time.Now())
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", t.TempDir())
	requests := 0
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		fmt.Fprint(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":1},"secondary_window":{"used_percent":2}}}`)
	}))
	defer server.Close()
	authPath := writeProviderAuth(t, t.TempDir(), now.Add(2*time.Hour), "acct-stale")
	p := NewCodexProviderWithEndpoint(authPath, server.URL)
	if _, err := p.GetUsage(); err != nil {
		t.Fatal(err)
	}
	// Expire the cache, then fail with 429.
	*now = now.Add(6 * time.Minute)
	status = http.StatusTooManyRequests
	if _, err := p.GetUsage(); err == nil {
		t.Fatal("expected 429 error")
	}
	// During cooldown the old cached usage must not masquerade as success.
	if _, err := p.GetUsage(); err == nil {
		t.Fatal("cooldown returned cached success instead of an error")
	}
	if requests != 2 {
		t.Fatalf("requests=%d, want 2", requests)
	}
}

func TestParseRetryAfterCapsOverflowAndBlockedCooldownMinimum(t *testing.T) {
	oldMax := codexMaxRetryAfter
	oldNow := codexNow
	t.Cleanup(func() { codexMaxRetryAfter = oldMax; codexNow = oldNow })
	codexMaxRetryAfter = 24 * time.Hour
	now := time.Unix(1800000000, 0)
	codexNow = func() time.Time { return now }
	if got := parseRetryAfter("10000000000"); got != 24*time.Hour {
		t.Fatalf("overflowing Retry-After = %v, want cap", got)
	}
	if got := parseRetryAfter("120"); got != 120*time.Second {
		t.Fatalf("Retry-After seconds = %v", got)
	}

	isolateCodexCache(t)
	withFakeCodexClock(t, now)
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	authPath := writeProviderAuth(t, t.TempDir(), now.Add(time.Hour), "acct-403-retry")
	p := NewCodexProviderWithEndpoint(authPath, server.URL)
	if _, err := p.GetUsage(); err == nil {
		t.Fatal("expected 403 error")
	}
	// Inspect the persisted cooldown: a short Retry-After must not shrink
	// the one-hour blocked cooldown.
	statePath, _, _, _, _ := codexCachePaths(server.URL + "|aid:acct-403-retry")
	state := loadCodexCache(statePath)
	remaining := state.CooldownUntil.Sub(codexNow())
	if remaining < 55*time.Minute {
		t.Fatalf("403 cooldown too short: %v", remaining)
	}
}

func TestCodexResetCreditsParseCacheAndExpiryNormalization(t *testing.T) {
	isolateCodexCache(t)
	cacheDir := t.TempDir()
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", cacheDir)
	base := time.Date(2026, 12, 25, 6, 0, 0, 0, time.UTC)
	now := withFakeCodexClock(t, base)
	usageRequests, detailRequests := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/wham/usage":
			usageRequests++
			fmt.Fprint(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":10},"secondary_window":{"used_percent":20}},"rate_limit_reset_credits":{"available_count":2}}`)
		case "/backend-api/wham/rate-limit-reset-credits":
			detailRequests++
			fmt.Fprint(w, `{"available_count":4,"credits":[
				{"id":"c1","reset_type":"codex_rate_limits","status":"available","granted_at":"2026-12-20T00:00:00Z","expires_at":"2026-12-26T00:00:00Z","title":"One","description":"first"},
				{"id":"c2","reset_type":"codex_rate_limits","status":"available","granted_at":"2026-12-21T00:00:00Z","expires_at":"2026-12-25T12:00:00Z"},
				{"id":"c3","reset_type":"codex_rate_limits","status":"redeemed","granted_at":"2026-12-20T00:00:00Z","expires_at":"2026-12-25T07:00:00Z"},
				{"id":"c4","reset_type":"codex_rate_limits","status":"available","granted_at":"2026-12-20T00:00:00Z","expires_at":"2026-12-25T05:00:00Z"}
			]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	authPath := writeProviderAuth(t, t.TempDir(), base.Add(time.Hour), "acct-reset")
	p := NewCodexProviderWithEndpoint(authPath, server.URL)

	usage, err := p.GetUsage()
	if err != nil {
		t.Fatal(err)
	}
	if usage.ResetCredits == nil || usage.ResetCredits.AvailableCount != 2 {
		t.Fatalf("usage reset summary = %+v, want available_count 2", usage.ResetCredits)
	}
	if usageRequests != 1 || detailRequests != 0 {
		t.Fatalf("usage requests summary only = usage:%d details:%d", usageRequests, detailRequests)
	}

	details, err := p.GetResetCredits()
	if err != nil {
		t.Fatal(err)
	}
	if details.AvailableCount != 2 || len(details.Credits) != 2 {
		t.Fatalf("details = %+v, want 2 usable credits", details)
	}
	wantNearest := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	if details.NearestExpiry == nil || !details.NearestExpiry.Equal(wantNearest) {
		t.Fatalf("nearest expiry = %v, want %v", details.NearestExpiry, wantNearest)
	}
	if detailRequests != 1 {
		t.Fatalf("detail requests = %d, want 1", detailRequests)
	}
	if _, err := p.GetResetCredits(); err != nil {
		t.Fatal(err)
	}
	if detailRequests != 1 {
		t.Fatalf("reset detail cache missed: requests=%d", detailRequests)
	}

	SetForceRefresh(true)
	*now = now.Add(10 * time.Second)
	if _, err := p.GetResetCredits(); err != nil {
		t.Fatal(err)
	}
	if detailRequests != 1 {
		t.Fatalf("force refresh bypassed minimum interval: requests=%d", detailRequests)
	}
	*now = now.Add(60 * time.Second)
	if _, err := p.GetResetCredits(); err != nil {
		t.Fatal(err)
	}
	if detailRequests != 2 {
		t.Fatalf("force refresh after minimum interval did not request: requests=%d", detailRequests)
	}
	SetForceRefresh(false)
	*now = now.Add(11 * time.Minute)
	if _, err := p.GetResetCredits(); err != nil {
		t.Fatal(err)
	}
	if detailRequests != 3 {
		t.Fatalf("expired detail cache did not refresh: requests=%d", detailRequests)
	}
	entries, _ := os.ReadDir(cacheDir)
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, _ := os.ReadFile(filepath.Join(cacheDir, e.Name()))
		if strings.Contains(string(data), "eyJ") || strings.Contains(string(data), "refresh-acct-reset") {
			t.Errorf("cache file %s contains token material", e.Name())
		}
	}
}

func TestCodexResetCredits429SharesCooldownWithUsage(t *testing.T) {
	isolateCodexCache(t)
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", t.TempDir())
	base := time.Date(2026, 12, 25, 6, 0, 0, 0, time.UTC)
	now := withFakeCodexClock(t, base)
	usageRequests, detailRequests := 0, 0
	status := http.StatusTooManyRequests
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/backend-api/wham/rate-limit-reset-credits" {
			detailRequests++
			if status == http.StatusTooManyRequests {
				w.Header().Set("Retry-After", "120")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			fmt.Fprint(w, `{"available_count":0,"credits":[]}`)
			return
		}
		usageRequests++
		fmt.Fprint(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":1},"secondary_window":{"used_percent":2}}}`)
	}))
	defer server.Close()
	authPath := writeProviderAuth(t, t.TempDir(), base.Add(time.Hour), "acct-reset-429")
	p := NewCodexProviderWithEndpoint(authPath, server.URL)
	if _, err := p.GetResetCredits(); err == nil {
		t.Fatal("expected 429 error")
	}
	if _, err := p.GetUsage(); err == nil {
		t.Fatal("shared 429 cooldown did not suppress usage query")
	}
	if usageRequests != 0 || detailRequests != 1 {
		t.Fatalf("requests usage=%d details=%d, want 0/1", usageRequests, detailRequests)
	}
	*now = now.Add(121 * time.Second)
	status = http.StatusOK
	if _, err := p.GetUsage(); err != nil {
		t.Fatalf("usage after cooldown: %v", err)
	}
	if usageRequests != 1 {
		t.Fatalf("usage requests after cooldown = %d, want 1", usageRequests)
	}
}

func TestCodexResetCredits403DoesNotBlockUsage(t *testing.T) {
	isolateCodexCache(t)
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", t.TempDir())
	base := time.Date(2026, 12, 25, 6, 0, 0, 0, time.UTC)
	withFakeCodexClock(t, base)
	detailRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/backend-api/wham/rate-limit-reset-credits" {
			detailRequests++
			w.WriteHeader(http.StatusForbidden)
			return
		}
		fmt.Fprint(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":1},"secondary_window":{"used_percent":2}}}`)
	}))
	defer server.Close()
	authPath := writeProviderAuth(t, t.TempDir(), base.Add(time.Hour), "acct-reset-403")
	p := NewCodexProviderWithEndpoint(authPath, server.URL)
	if _, err := p.GetResetCredits(); err == nil {
		t.Fatal("expected 403 error")
	}
	usage, err := p.GetUsage()
	if err != nil || usage == nil {
		t.Fatalf("detail 403 blocked usage: usage=%v err=%v", usage, err)
	}
	if _, err := p.GetResetCredits(); err == nil {
		t.Fatal("expected reset cooldown")
	}
	if detailRequests != 1 {
		t.Fatalf("reset cooldown did not suppress retry: requests=%d", detailRequests)
	}
}
