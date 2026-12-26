package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func f(v float64) *float64 { return &v }

func TestBLWindow(t *testing.T) {
	w := blWindow(&blQuota{UsedQuota: f(30), TotalQuota: f(100), Percentage: f(0.3)})
	if w.Status != "ok" || w.Percent != 30 {
		t.Fatalf("blWindow = %+v", w)
	}
	w = blWindow(&blQuota{Percentage: f(42)})
	if w.Percent != 42 {
		t.Fatalf("blWindow percent = %+v", w)
	}
	// resetTime may arrive as a JSON number or a quoted numeric string.
	w = blWindow(&blQuota{Percentage: f(5), ResetTime: json.RawMessage(`"1788000000"`)})
	if w.ResetAt.IsZero() {
		t.Fatalf("quoted resetTime not parsed: %+v", w)
	}
}

func TestMmOAuthWindow(t *testing.T) {
	w := mmOAuthWindow(json.RawMessage(`"36%"`), json.RawMessage(`"100%"`), nil, nil, nil)
	if w.Status != "ok" || w.Percent != 36 {
		t.Fatalf("mmOAuthWindow = %+v", w)
	}
	status := 3
	w = mmOAuthWindow(nil, nil, nil, &status, nil)
	if w.Status != StatusNone {
		t.Fatalf("unlimited status = %+v", w)
	}
	end := int64(1788000000) // seconds, not milliseconds
	w = mmOAuthWindow(json.RawMessage(`"10%"`), nil, nil, nil, &end)
	if w.ResetAt.IsZero() {
		t.Fatalf("second-based end_time not parsed: %+v", w)
	}
}

func TestKimiCodeWindow(t *testing.T) {
	w := kimiCodeWindow(&kimiCodeQuota{UsedRatio: json.RawMessage(`0.25`)})
	if w.Status != "ok" || w.Percent != 25 {
		t.Fatalf("kimiCodeWindow = %+v", w)
	}
}

func TestKimiQueryParsesLiveResponseShape(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/coding/v1/usages" {
			t.Errorf("path = %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"usage": {"limit":"100","used":"26","remaining":"74","resetTime":"2026-08-11T15:53:05.519605Z"},
			"limits": [{
				"window": {"duration":300,"timeUnit":"TIME_UNIT_MINUTE"},
				"detail": {"limit":"100","used":"10","remaining":"90","resetTime":"2026-08-11T10:00:00.123456Z"}
			}]
		}`))
	}))
	defer server.Close()

	usage, err := kimiQuery("test-key", server.URL)
	if err != nil {
		t.Fatalf("kimiQuery: %v", err)
	}
	if usage.Rolling.Status != "ok" || usage.Rolling.Percent != 10 {
		t.Fatalf("rolling = %+v", usage.Rolling)
	}
	if usage.Weekly.Status != "ok" || usage.Weekly.Percent != 26 {
		t.Fatalf("weekly = %+v", usage.Weekly)
	}
	if usage.Rolling.ResetAt.IsZero() || usage.Weekly.ResetAt.IsZero() {
		t.Fatalf("fractional resetTime not parsed: %+v", usage)
	}
}

func TestMmOAuthWindowExhaustedStatus(t *testing.T) {
	status := 2
	w := mmOAuthWindow(json.RawMessage(`"8%"`), nil, nil, &status, nil)
	if w.Status != StatusExhausted || w.Percent != 100 {
		t.Fatalf("status 2 should be exhausted: %+v", w)
	}
	status = 3
	w = mmOAuthWindow(nil, nil, nil, &status, nil)
	if w.Status != StatusNone {
		t.Fatalf("status 3 should be none: %+v", w)
	}
}

func TestDSHBalanceNote(t *testing.T) {
	note := dshBalanceNote(
		[]dshWallet{{Currency: "CNY", Balance: "10.7049"}},
		[]dshWallet{{Currency: "CNY", Balance: "1.0051"}},
	)
	if !strings.Contains(note, "¥10.70") || !strings.Contains(note, "¥1.01") {
		t.Fatalf("dshBalanceNote = %q, want rounded 2-decimal amounts", note)
	}
	if strings.Contains(note, "10.7049") || strings.Contains(note, "1.0051") {
		t.Fatalf("dshBalanceNote leaked raw multi-decimal balance: %q", note)
	}
}

func TestFormatBalanceAmountAndDeepSeekRounding(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"12.345678", "12.35"},
		{"10.7", "10.70"},
		{"0.004", "0.00"},
		{"-0.0001", "0.00"},
		{"100", "100.00"},
		{"n/a", "n/a"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := formatBalanceAmount(tc.in); got != tc.want {
			t.Errorf("formatBalanceAmount(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"18.99612345"}]}`))
	}))
	defer srv.Close()

	usage, err := deepseekQuery("sk-test", srv.URL)
	if err != nil {
		t.Fatalf("deepseekQuery: %v", err)
	}
	if !strings.Contains(usage.Note, "19.00 CNY") || strings.Contains(usage.Note, "18.99612345") {
		t.Fatalf("deepseek note = %q, want rounded 19.00 CNY", usage.Note)
	}
}

func TestBLWindowOnePercentNotExhausted(t *testing.T) {
	// 1% used on 0..100 scale must stay "ok" at 1%, never scaled to 100% exhausted.
	w := blWindow(&blQuota{Percentage: f(1)})
	if w.Status != "ok" || w.Percent != 1 {
		t.Fatalf("blWindow(1%%) = %+v, want ok 1%%", w)
	}
	// When UsedQuota/TotalQuota are present, ratio is authoritative (even for 0.5%).
	w2 := blWindow(&blQuota{UsedQuota: f(1), TotalQuota: f(200), Percentage: f(0.5)})
	if w2.Status != "ok" || w2.Percent != 0.5 {
		t.Fatalf("blWindow(1/200) = %+v, want ok 0.5%%", w2)
	}
}

func TestProviderHTTPBlocksRedirectsAndScrubsSecrets(t *testing.T) {
	const secret = "sk-super-secret-token-999999"
	targetHit := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirector.Close()

	dsh := &DSHDeepSeekProvider{token: secret, base: redirector.URL}
	if _, err := dsh.GetUsage(); err == nil {
		t.Fatal("expected redirect response to fail")
	}
	if targetHit {
		t.Fatal("provider HTTP client followed redirect and leaked credentials")
	}

	echoErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("Invalid API key: " + secret))
	}))
	defer echoErr.Close()

	var out map[string]any
	_, err := getJSON(echoErr.URL, "Bearer "+secret, &out)
	if err == nil {
		t.Fatal("expected error from 401")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked API key: %v", err)
	}
}

func TestKimiWindowZeroLimitReturnsNil(t *testing.T) {
	if w := kimiWindowFromDetail(kimiDetail{Used: json.RawMessage(`10`)}); w != nil {
		t.Fatalf("missing limit should return nil, got %+v", w)
	}
	if w := kimiWindowFromDetail(kimiDetail{Limit: json.RawMessage(`0`), Used: json.RawMessage(`0`)}); w != nil {
		t.Fatalf("zero limit should return nil, got %+v", w)
	}
}

func TestParseClaudeHeaderWindowRejectsNaNAndInf(t *testing.T) {
	for _, bad := range []string{"NaN", "+Inf", "-Inf"} {
		h := http.Header{}
		h.Set("anthropic-ratelimit-unified-5h-utilization", bad)
		if w := parseClaudeHeaderWindow(h, "5h"); w != nil {
			t.Errorf("parseClaudeHeaderWindow(%q) = %+v, want nil", bad, w)
		}
	}
}
