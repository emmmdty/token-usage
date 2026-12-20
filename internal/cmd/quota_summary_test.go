package cmd

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/emmmdty/token-usage/internal/agy"
	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
)

func TestQuotaPercentSummary(t *testing.T) {
	oldLang := i18n.GetLanguage()
	defer i18n.SetLanguage(oldLang)
	i18n.SetLanguage("en")

	if got := quotaPercentSummary(nil); got != "" {
		t.Fatalf("nil usage summary = %q, want empty", got)
	}
	usage := &provider.Usage{
		Rolling: provider.QuotaWindow{Status: "ok", Percent: 35},
		Weekly:  provider.QuotaWindow{Status: "ok", Percent: 65},
		Monthly: provider.QuotaWindow{Status: provider.StatusNone},
	}
	if got, want := quotaPercentSummary(usage), "5H 65% · Wk 35%"; got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
	usage.Rolling = provider.QuotaWindow{Status: provider.StatusExhausted, Percent: 100}
	usage.Weekly = provider.QuotaWindow{Status: "ok", Percent: 150}
	if got, want := quotaPercentSummary(usage), "5H 0% · Wk 0%"; got != want {
		t.Fatalf("exhausted/clamped summary = %q, want %q", got, want)
	}
	unknown := &provider.Usage{
		Rolling: provider.QuotaWindow{Status: "idle"},
		Weekly:  provider.QuotaWindow{Status: provider.StatusUnknown},
		Monthly: provider.QuotaWindow{Status: provider.StatusNone},
	}
	if got := quotaPercentSummary(unknown); got != "" {
		t.Fatalf("unknown summary = %q, want empty", got)
	}

	i18n.SetLanguage("zh")
	usage.Rolling = provider.QuotaWindow{Status: "ok", Percent: 35}
	usage.Weekly = provider.QuotaWindow{Status: "ok", Percent: 65}
	if got, want := quotaPercentSummary(usage), "5H 65% · 周 35%"; got != want {
		t.Fatalf("zh summary = %q, want %q", got, want)
	}
}

func TestManagedPickerLabelShowsQuotaInsteadOfOKStatus(t *testing.T) {
	oldLang := i18n.GetLanguage()
	defer i18n.SetLanguage(oldLang)
	i18n.SetLanguage("en")

	ref := accountRef{
		Account:  "work",
		Identity: "w***@example.com",
		Status:   tokenStatusLabel("ok"),
		Active:   true,
	}
	label := codexRefLabelWithQuota(ref, "5H 65% · Wk 35%")
	if !strings.Contains(label, "[5H 65% · Wk 35%, active]") {
		t.Fatalf("label = %q", label)
	}
	if strings.Contains(label, "ok") {
		t.Fatalf("picker label should not show redundant ok status: %q", label)
	}
	if old := codexRefLabel(ref); !strings.Contains(old, "[ok, active]") {
		t.Fatalf("legacy label without quota = %q", old)
	}

	expired := ref
	expired.Status = tokenStatusLabel("expired")
	expired.Active = false
	label = agyRefLabelWithQuota(expired, quotaBriefLabel(quotaBrief{}))
	if !strings.Contains(label, "[expired, quota unavailable]") {
		t.Fatalf("expired label = %q", label)
	}

	if got := quotaBriefMeta(nil, "work"); got != "" {
		t.Fatalf("nil briefs meta = %q", got)
	}
	if got := quotaBriefMeta(map[string]quotaBrief{}, "work"); got != i18n.T("output.quota.summary_unavailable") {
		t.Fatalf("missing brief meta = %q", got)
	}
}

func TestQuotaBriefLine(t *testing.T) {
	oldLang := i18n.GetLanguage()
	defer i18n.SetLanguage(oldLang)
	i18n.SetLanguage("en")

	if got, want := quotaBriefLine(quotaBrief{Summary: "5H 65%"}), "Quota: 5H 65%"; got != want {
		t.Fatalf("summary line = %q, want %q", got, want)
	}
	if got, want := quotaBriefLine(quotaBrief{}), "Quota: quota unavailable"; got != want {
		t.Fatalf("unavailable line = %q, want %q", got, want)
	}
	if got := quotaBriefLine(quotaBrief{Err: fmt.Errorf("bad\x1b[31m stuff")}); strings.Contains(got, "\x1b") || !strings.Contains(got, "quota unavailable (bad") {
		t.Fatalf("error line was not sanitized: %q", got)
	}

	i18n.SetLanguage("zh")
	if got, want := quotaBriefLine(quotaBrief{Summary: "5H 65% · 周 35%"}), "额度：5H 65% · 周 35%"; got != want {
		t.Fatalf("zh summary line = %q, want %q", got, want)
	}
}

func TestManagedCodexQuotaBriefsUseActiveFileAndSnapshots(t *testing.T) {
	isolateHome(t)
	oldLang := i18n.GetLanguage()
	defer i18n.SetLanguage(oldLang)
	i18n.SetLanguage("en")
	t.Setenv("TOKEN_USAGE_CODEX_CACHE_DIR", t.TempDir())

	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		fmt.Fprint(w, `{"plan_type":"plus","rate_limit":{"primary_window":{"used_percent":5},"secondary_window":{"used_percent":6}}}`)
	}))
	defer server.Close()
	cfg := config.DefaultTestConfig()
	cx := cfg.Providers["codex"]
	cx.Endpoint = server.URL
	cfg.Providers["codex"] = cx

	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(authPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authPath, cmdTestAuth(t, "alice@example.com", "acct-alice", "refresh-alice"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := codex.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	stale := cmdTestAuthAt(t, "alice@example.com", "acct-alice", "refresh-alice", time.Now().Add(-time.Hour))
	if _, err := store.SaveAccount(stale, "alice"); err != nil {
		t.Fatal(err)
	}
	bob := cmdTestAuth(t, "bob@example.com", "acct-bob", "refresh-bob")
	if _, err := store.SaveAccount(bob, "bob"); err != nil {
		t.Fatal(err)
	}
	mgr, err := newCodexManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	briefs := managedCodexQuotaBriefs(cfg, mgr)
	if len(briefs) != 2 {
		t.Fatalf("briefs = %+v", briefs)
	}
	for _, name := range []string{"alice", "bob"} {
		brief, ok := briefs[name]
		if !ok || brief.Err != nil || brief.Summary != "5H 95% · Wk 94%" {
			t.Fatalf("brief[%s] = %+v (err=%v)", name, brief, brief.Err)
		}
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want 2", requests)
	}
	filtered := managedCodexQuotaBriefs(cfg, mgr, "bob")
	if len(filtered) != 1 {
		t.Fatalf("filtered briefs = %+v", filtered)
	}
	if _, ok := filtered["bob"]; !ok {
		t.Fatalf("filtered briefs missing bob: %+v", filtered)
	}
}

func TestManagedAgyQuotaBriefsQueryManagedAccounts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("managed agy profiles use file isolation on WSL/Linux")
	}
	isolateHome(t)
	oldLang := i18n.GetLanguage()
	defer i18n.SetLanguage(oldLang)
	i18n.SetLanguage("en")

	bin := filepath.Join(t.TempDir(), "agy")
	script := "#!/bin/sh\ncat <<'EOF'\n" + `{
  "status": "SUCCESS",
  "command": {"name": "usage", "data": {"groups": [
    {"name": "Gemini Models", "buckets": [
      {"id": "gemini-5h", "window": "5h", "remaining_fraction": 0.8, "reset_time": "2026-12-07T13:17:58Z"},
      {"id": "gemini-weekly", "window": "weekly", "remaining_fraction": 0.4, "reset_time": "2026-12-14T08:17:58Z"}
    ]}
  ]}}
}` + "\nEOF\n"
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOKEN_USAGE_AGY_BIN", bin)

	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	activeRaw := cmdTestAgyToken(t, "alice@example.com", "ra")
	if err := os.WriteFile(filepath.Join(dir, "antigravity-oauth-token-unified"), activeRaw, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := agy.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveAccount(activeRaw, "alice"); err != nil {
		t.Fatal(err)
	}
	bobRaw := cmdTestAgyToken(t, "bob@example.com", "rb")
	if _, err := store.SaveAccount(bobRaw, "bob"); err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultTestConfig()
	mgr, err := newAgyManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	briefs := managedAgyQuotaBriefs(cfg, mgr)
	if len(briefs) != 2 {
		t.Fatalf("briefs = %+v", briefs)
	}
	for _, name := range []string{"alice", "bob"} {
		brief, ok := briefs[name]
		if !ok || brief.Err != nil || brief.Summary != "5H 80% · Wk 40%" {
			t.Fatalf("brief[%s] = %+v (err=%v)", name, brief, brief.Err)
		}
	}
	filtered := managedAgyQuotaBriefs(cfg, mgr, "bob")
	if len(filtered) != 1 {
		t.Fatalf("filtered briefs = %+v", filtered)
	}
}
