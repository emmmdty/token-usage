package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// MiniMax reports "remaining_percent"; the derived used percent must stay
// within 0..100 no matter what the API returns (negative or >100 values
// previously leaked straight into rendering).
func TestMinimaxQueryClampsPercent(t *testing.T) {
	tests := []struct {
		name         string
		remainingPct float64
		wantUsedPct  float64
	}{
		{"normal", 70, 30},
		{"negative remaining percent clamps to 100", -10, 100},
		{"overfull remaining percent clamps to 0", 150, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprintf(w, `{"base_resp":{"status_code":0},"model_remains":[{"model_name":"m","remaining_percent":%v}]}`, tt.remainingPct)
			}))
			defer srv.Close()

			usage, err := minimaxQuery("test-key", srv.URL)
			if err != nil {
				t.Fatalf("minimaxQuery failed: %v", err)
			}
			wantStatus := "ok"
			if tt.wantUsedPct >= 100 {
				wantStatus = StatusExhausted
			}
			if usage.Rolling.Status != wantStatus {
				t.Fatalf("rolling status = %q, want %q", usage.Rolling.Status, wantStatus)
			}
			if usage.Rolling.Percent != tt.wantUsedPct {
				t.Errorf("used percent = %v, want %v", usage.Rolling.Percent, tt.wantUsedPct)
			}
		})
	}
}

// The total/remaining fallback path is clamped the same way.
func TestMinimaxQueryClampsPercentFromTotals(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"base_resp":{"status_code":0},"model_remains":[{"model_name":"m","total":100,"remaining":150}]}`)
	}))
	defer srv.Close()

	usage, err := minimaxQuery("test-key", srv.URL)
	if err != nil {
		t.Fatalf("minimaxQuery failed: %v", err)
	}
	if usage.Rolling.Percent != 0 {
		t.Errorf("used percent = %v, want 0 (remaining above total must not produce a negative percent)", usage.Rolling.Percent)
	}
}

// The current M Plan response carries server-computed remaining
// percentages and separate "general"/"video" buckets. Only "general" is the
// text/coding quota; video must not drive the headline windows.
func TestMinimaxQueryCurrentTokenPlanShape(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		fmt.Fprint(w, `{
			"base_resp":{"status_code":0,"status_msg":"success"},
			"model_remains":[
				{"model_name":"video","current_interval_remaining_percent":100,
				 "current_weekly_remaining_percent":100,
				 "current_interval_status":3,"current_weekly_status":3},
				{"model_name":"general",
				 "start_time":1788516000000,"end_time":1788534000000,
				 "current_interval_remaining_percent":38,"current_interval_status":1,
				 "weekly_start_time":1788134400000,"weekly_end_time":1788739200000,
				 "current_weekly_remaining_percent":69,"current_weekly_status":1}
			]
		}`)
	}))
	defer srv.Close()

	usage, err := minimaxQuery("test-key", srv.URL)
	if err != nil {
		t.Fatalf("minimaxQuery failed: %v", err)
	}
	if gotPath != "/v1/token_plan/remains" {
		t.Errorf("queried %q, want /v1/token_plan/remains", gotPath)
	}
	if usage.Rolling.Status != "ok" || usage.Rolling.Percent != 62 {
		t.Errorf("rolling = %+v, want ok/62 (general, not video)", usage.Rolling)
	}
	if usage.Weekly.Status != "ok" || usage.Weekly.Percent != 31 {
		t.Errorf("weekly = %+v, want ok/31", usage.Weekly)
	}
	if usage.Rolling.ResetAt.IsZero() || usage.Weekly.ResetAt.IsZero() {
		t.Error("expected reset times from end_time/weekly_end_time (epoch ms)")
	}
}

// Older Token Plan / Coding Plan accounts only have the legacy endpoint;
// a 404 from the current endpoint must fall back instead of failing.
func TestMinimaxQueryFallsBackToLegacyEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/token_plan/remains" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"base_resp":{"status_code":0},"model_remains":[{"model_name":"m","remaining_percent":25}]}`)
	}))
	defer srv.Close()

	usage, err := minimaxQuery("test-key", srv.URL)
	if err != nil {
		t.Fatalf("minimaxQuery failed: %v", err)
	}
	if usage.Rolling.Percent != 75 {
		t.Errorf("rolling percent = %v, want 75", usage.Rolling.Percent)
	}
}

// Status 3 means the bucket does not apply (e.g. no 5-hour window on the
// Scale tier); it must render as "none", not a healthy 0% used.
func TestMinimaxQueryNoFiveHourWindow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"base_resp":{"status_code":0},"model_remains":[{
			"model_name":"general",
			"current_interval_remaining_percent":100,"current_interval_status":3,
			"current_weekly_remaining_percent":80,"current_weekly_status":1
		}]}`)
	}))
	defer srv.Close()

	usage, err := minimaxQuery("test-key", srv.URL)
	if err != nil {
		t.Fatalf("minimaxQuery failed: %v", err)
	}
	if usage.Rolling.Status != "none" {
		t.Errorf("rolling = %+v, want none", usage.Rolling)
	}
	if usage.Weekly.Status != "ok" || usage.Weekly.Percent != 20 {
		t.Errorf("weekly = %+v, want ok/20", usage.Weekly)
	}
}

// Some accounts report used percentages as strings ("19%") instead of a
// remaining percentage. Both forms must produce the same used percent.
func TestMinimaxQueryUsedPercentString(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"base_resp":{"status_code":0},"model_remains":[{
			"model_name":"general",
			"current_interval_used_percent":"19%",
			"current_weekly_used_percent":29
		}]}`)
	}))
	defer srv.Close()

	usage, err := minimaxQuery("test-key", srv.URL)
	if err != nil {
		t.Fatalf("minimaxQuery failed: %v", err)
	}
	if usage.Rolling.Percent != 19 {
		t.Errorf("rolling percent = %v, want 19", usage.Rolling.Percent)
	}
	if usage.Weekly.Percent != 29 {
		t.Errorf("weekly percent = %v, want 29", usage.Weekly.Percent)
	}
}

// MiniMax reports key/plan errors inside a 200 response.
func TestMinimaxQueryBaseRespError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"base_resp":{"status_code":2062,"status_msg":"no active token plan subscription"},"model_remains":[]}`)
	}))
	defer srv.Close()

	_, err := minimaxQuery("test-key", srv.URL)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "no active token plan subscription") {
		t.Errorf("error should include MiniMax's status message, got %q", err.Error())
	}
}

// A percentage the API returns in an unparseable form ("abc", null, ...)
// must never be rendered as a healthy 0%; unparseable windows stay unknown
// and, when nothing usable remains, the query fails loudly.
func TestZaiGLMQueryInvalidPercentageNotFakeZero(t *testing.T) {
	t.Run("single unparseable limit fails the query", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"code":200,"success":true,"data":{"limits":[{"type":"TOKENS_LIMIT","percentage":"abc"}]}}`)
		}))
		defer srv.Close()

		usage, err := zaiGLMQuery("test-key", srv.URL)
		if err == nil {
			t.Fatalf("expected an error, got usage %+v (rolling=%+v)", usage, usage.Rolling)
		}
	})

	t.Run("mixed limits keep the valid window and mark the rest unknown", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"code":200,"success":true,"data":{"limits":[{"type":"TOKENS_LIMIT","percentage":null},{"type":"CREDIT_LIMIT","percentage":42}]}}`)
		}))
		defer srv.Close()

		usage, err := zaiGLMQuery("test-key", srv.URL)
		if err != nil {
			t.Fatalf("zaiGLMQuery failed: %v", err)
		}
		if usage.Monthly.Status != "ok" || usage.Monthly.Percent != 42 {
			t.Errorf("monthly = %+v, want ok/42", usage.Monthly)
		}
		if usage.Rolling.Status == "ok" {
			t.Errorf("rolling = %+v, want unknown status (unparseable percentage must not look like 0%%)", usage.Rolling)
		}
	})
}

// Sanity: string and fractional percentages still parse ("50", 50.5).
func TestZaiGLMQueryPercentageVariants(t *testing.T) {
	tests := []struct {
		raw  string
		want float64
	}{
		{`"50"`, 50},
		{`50`, 50},
		{`50.7`, 50.7},
	}
	for _, tt := range tests {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"code":200,"success":true,"data":{"limits":[{"type":"TOKENS_LIMIT","percentage":%s}]}}`, tt.raw)
		}))
		usage, err := zaiGLMQuery("test-key", srv.URL)
		srv.Close()
		if err != nil {
			t.Fatalf("raw %s: zaiGLMQuery failed: %v", tt.raw, err)
		}
		if usage.Rolling.Percent != tt.want {
			t.Errorf("raw %s: percent = %v, want %v", tt.raw, usage.Rolling.Percent, tt.want)
		}
	}
}

func TestRawFloatRejectsNonFiniteStrings(t *testing.T) {
	for _, raw := range []string{`"NaN"`, `"Inf"`, `"-Inf"`, `"+Inf"`, `"Infinity"`, `"-Infinity"`} {
		if v, ok := rawFloat(json.RawMessage(raw)); ok {
			t.Errorf("rawFloat(%s) = (%v, true), want (_, false)", raw, v)
		}
	}
}

func TestMoonshotQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/users/me/balance" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected auth header %q", r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, `{"code":0,"status":true,"data":{"available_balance":12.5}}`)
	}))
	defer srv.Close()

	usage, err := moonshotQuery("test-key", srv.URL)
	if err != nil {
		t.Fatalf("moonshotQuery: %v", err)
	}
	if usage.PlanType != "pay-as-you-go" || !strings.Contains(usage.Note, "12.50") {
		t.Errorf("unexpected usage: %+v", usage)
	}
}

func TestSiliconFlowQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/user/info" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected auth header %q", r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, `{"code":20000,"status":true,"data":{"balance":"1.00","chargeBalance":"1.00","totalBalance":"2.50"}}`)
	}))
	defer srv.Close()

	usage, err := siliconflowQuery("test-key", srv.URL)
	if err != nil {
		t.Fatalf("siliconflowQuery: %v", err)
	}
	if usage.PlanType != "pay-as-you-go" || !strings.Contains(usage.Note, "2.50") {
		t.Errorf("unexpected usage: %+v", usage)
	}
}

func TestOpenRouterQueryCredits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/credits" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"data":{"total_credits":100.5,"total_usage":25.75}}`)
	}))
	defer srv.Close()

	usage, err := openRouterQuery("test-key", srv.URL)
	if err != nil {
		t.Fatalf("openRouterQuery: %v", err)
	}
	if !strings.Contains(usage.Note, "74.75") {
		t.Errorf("expected remaining credits in note, got %q", usage.Note)
	}
}

func TestOpenRouterQueryFallsBackToKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/credits":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"error":{"code":403,"message":"Only management keys can perform this operation"}}`)
		case "/key":
			fmt.Fprint(w, `{"data":{"usage":1.25,"limit":10,"limit_remaining":8.75}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	usage, err := openRouterQuery("test-key", srv.URL)
	if err != nil {
		t.Fatalf("openRouterQuery fallback: %v", err)
	}
	if !strings.Contains(usage.Note, "8.75") {
		t.Errorf("expected remaining key limit in note, got %q", usage.Note)
	}
}

func TestMinimaxBalanceQuery(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/account/query_balance" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("unexpected auth header %q", r.Header.Get("Authorization"))
		}
		fmt.Fprint(w, `{"available_amount":"-0.16","cash_balance":"0.00","owed_amount":"0.16","base_resp":{"status_code":0,"status_msg":"success"}}`)
	}))
	defer srv.Close()

	usage, err := minimaxBalanceQuery("test-key", srv.URL)
	if err != nil {
		t.Fatalf("minimaxBalanceQuery: %v", err)
	}
	if !strings.Contains(usage.Note, "-0.16") || !strings.Contains(usage.Note, "0.16") {
		t.Errorf("unexpected note: %q", usage.Note)
	}
}
