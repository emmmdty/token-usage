package provider

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/emmmdty/token-usage/internal/i18n"
)

func TestTruncateMsgPreservesUTF8(t *testing.T) {
	out := truncateMsg(strings.Repeat("火山引擎", 10), 4)
	if !utf8.ValidString(out) {
		t.Fatalf("truncateMsg produced invalid UTF-8: %q", out)
	}
}

func TestOpenAICompatibleUsesCreditGrantsFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dashboard/billing/subscription":
			http.NotFound(w, r)
		case "/dashboard/billing/credit_grants":
			_, _ = w.Write([]byte(`{"total_granted":100,"total_used":25}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	usage, err := openAICompatibleQuery("sk-test", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if usage.Rolling.Percent != 25 {
		t.Fatalf("percent = %v, want 25", usage.Rolling.Percent)
	}
}

func TestOpenAICompatibleProbesModelsAndReportsAuthError(t *testing.T) {
	i18n.SetLanguage("en")
	t.Cleanup(func() { i18n.SetLanguage("en") })

	var modelsHit, subscriptionHit, grantsHit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/models":
			modelsHit = true
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		case "/dashboard/billing/subscription":
			subscriptionHit = true
			http.NotFound(w, r)
		case "/dashboard/billing/credit_grants":
			grantsHit = true
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if _, err := openAICompatibleQuery("sk-test", srv.URL); err == nil || !strings.Contains(err.Error(), "API key rejected") {
		t.Fatalf("err = %v, want API key rejected", err)
	}
	if !modelsHit || !subscriptionHit || !grantsHit {
		t.Fatalf("expected billing fallbacks and /models probe, got models=%v subscription=%v grants=%v", modelsHit, subscriptionHit, grantsHit)
	}

	// Valid key without billing data must fail with the no-endpoint message
	// after the /models probe succeeds.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/models" {
			_, _ = w.Write([]byte(`{"data":[]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv2.Close()
	if _, err := openAICompatibleQuery("sk-test", srv2.URL); err == nil || !strings.Contains(err.Error(), "no quota endpoint") {
		t.Fatalf("err = %v, want no quota endpoint", err)
	}
}
