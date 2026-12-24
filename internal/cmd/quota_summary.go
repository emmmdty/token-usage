package cmd

import (
	"fmt"
	"math"
	"runtime"
	"strings"

	"github.com/emmmdty/token-usage/internal/agy"
	"github.com/emmmdty/token-usage/internal/codex"
	"github.com/emmmdty/token-usage/internal/config"
	"github.com/emmmdty/token-usage/internal/display"
	"github.com/emmmdty/token-usage/internal/i18n"
	"github.com/emmmdty/token-usage/internal/provider"
	"github.com/mattn/go-runewidth"
)

// quotaBrief is the compact quota view shown by account pickers and switches.
// Summary holds remaining percentages only (for example "5H 82% · Wk 35%").
type quotaBrief struct {
	Summary string
	Err     error
}

// quotaPercentSummary formats known quota windows as remaining percentages.
// Windows without a percentage (none/unknown/idle) are omitted so labels stay
// short; exhausted windows are shown as 0%.
func quotaPercentSummary(usage *provider.Usage) string {
	if usage == nil {
		return ""
	}
	windows := []struct {
		labelKey string
		window   provider.QuotaWindow
	}{
		{"tui.compact.5h", usage.Rolling},
		{"tui.compact.weekly", usage.Weekly},
		{"tui.compact.monthly", usage.Monthly},
	}
	parts := make([]string, 0, len(windows))
	for _, item := range windows {
		switch item.window.Status {
		case "ok":
			parts = append(parts, fmt.Sprintf("%s %s", i18n.T(item.labelKey), display.Percent(quotaRemainingPercent(item.window.Percent))))
		case provider.StatusExhausted:
			parts = append(parts, fmt.Sprintf("%s 0%%", i18n.T(item.labelKey)))
		}
	}
	return strings.Join(parts, " · ")
}

func quotaRemainingPercent(used float64) float64 {
	if math.IsNaN(used) {
		return 0
	}
	if used < 0 {
		return 100
	}
	if used > 100 {
		return 0
	}
	return 100 - used
}

func quotaBriefLabel(brief quotaBrief) string {
	if brief.Summary != "" {
		return display.SanitizeControl(brief.Summary)
	}
	return i18n.T("output.quota.summary_unavailable")
}

// quotaBriefMeta returns the picker metadata for an account. A nil map means
// quota was not requested (for example remove pickers); a non-nil map without
// the account means the lookup failed and is shown as unavailable.
func quotaBriefMeta(briefs map[string]quotaBrief, account string) string {
	if briefs == nil {
		return ""
	}
	brief, ok := briefs[account]
	if !ok {
		return i18n.T("output.quota.summary_unavailable")
	}
	return quotaBriefLabel(brief)
}

func quotaBriefLine(brief quotaBrief) string {
	switch {
	case brief.Summary != "":
		return i18n.T("output.quota.summary_line", display.SanitizeControl(brief.Summary))
	case brief.Err != nil:
		return i18n.T("output.quota.summary_line", i18n.T("output.quota.summary_error", shortQuotaError(brief.Err)))
	default:
		return i18n.T("output.quota.summary_line", i18n.T("output.quota.summary_unavailable"))
	}
}

func shortQuotaError(err error) string {
	if err == nil {
		return ""
	}
	return runewidth.Truncate(display.SanitizeControl(err.Error()), 120, "…")
}

func fetchQuotaBriefs(cfg *config.Config, targets []queryTarget) map[string]quotaBrief {
	out := make(map[string]quotaBrief, len(targets))
	if len(targets) == 0 {
		return out
	}
	if cfg == nil {
		cfg = &config.Config{}
	}
	for _, result := range runQueryTargets(cfg, targets) {
		brief := quotaBrief{Err: result.Err}
		if result.Err == nil {
			brief.Summary = quotaPercentSummary(result.Usage)
		}
		out[result.Target.Account] = brief
	}
	return out
}

func quotaNameFilter(only []string) map[string]bool {
	if len(only) == 0 {
		return nil
	}
	filter := make(map[string]bool, len(only))
	for _, name := range only {
		filter[name] = true
	}
	return filter
}

func quotaNameAllowed(filter map[string]bool, name string) bool {
	return filter == nil || filter[name]
}

// managedCodexQuotaBriefs queries managed Codex accounts using the same auth
// paths as the quota overview (the active file for the active identity, the
// saved snapshot for the others). Pass names to query only those accounts.
func managedCodexQuotaBriefs(cfg *config.Config, mgr *codex.Manager, only ...string) map[string]quotaBrief {
	out := make(map[string]quotaBrief)
	if mgr == nil || mgr.Store == nil {
		return out
	}
	stored, _, err := mgr.Store.ListAccounts()
	if err != nil {
		return out
	}
	var activeDoc *codex.AuthDoc
	if _, doc, err := codex.ReadAuthFile(mgr.ActivePath); err == nil {
		activeDoc = doc
	}
	endpoint := ""
	if cfg != nil {
		if p, ok := cfg.Providers["codex"]; ok {
			endpoint = p.Endpoint
		}
	}
	filter := quotaNameFilter(only)
	var targets []queryTarget
	for _, sa := range stored {
		if !quotaNameAllowed(filter, sa.Name) {
			continue
		}
		path := sa.Path
		if activeDoc != nil && sa.Doc != nil && sa.Doc.IdentityKey() == activeDoc.IdentityKey() {
			path = mgr.ActivePath
		}
		authPath := path
		targets = append(targets, queryTarget{
			ProviderID: "codex",
			Account:    sa.Name,
			query: func() (*provider.Usage, error) {
				return provider.NewCodexProviderWithEndpoint(authPath, endpoint).GetUsage()
			},
		})
	}
	for name, brief := range fetchQuotaBriefs(cfg, targets) {
		out[name] = brief
	}
	return out
}

// managedAgyQuotaBriefs queries managed agy accounts through their isolated
// profiles, seeding the active identity from the current active token file.
func managedAgyQuotaBriefs(cfg *config.Config, mgr *agy.Manager, only ...string) map[string]quotaBrief {
	out := make(map[string]quotaBrief)
	if mgr == nil || mgr.Store == nil {
		return out
	}
	stored, _, err := mgr.Store.ListAccounts()
	if err != nil {
		return out
	}
	activeRaw, activeDoc, _, _ := mgr.ReadActive()
	filter := quotaNameFilter(only)
	var targets []queryTarget
	for _, sa := range stored {
		if !quotaNameAllowed(filter, sa.Name) {
			continue
		}
		isActive := activeDoc != nil && sa.Doc != nil && sa.Doc.IdentityKey() == activeDoc.IdentityKey()
		if isActive && runtime.GOOS == "windows" {
			targets = append(targets, queryTarget{
				ProviderID: "antigravity",
				Account:    sa.Name,
				query: func() (*provider.Usage, error) {
					return provider.NewAntigravityProvider().GetUsage()
				},
			})
			continue
		}
		profile, err := mgr.ProfileForAccount(sa)
		if err != nil {
			out[sa.Name] = quotaBrief{Err: err}
			continue
		}
		if isActive {
			profile.SeedRaw = activeRaw
		}
		prof := profile
		targets = append(targets, queryTarget{
			ProviderID: "antigravity",
			Account:    sa.Name,
			query: func() (*provider.Usage, error) {
				return provider.NewAntigravityProviderWithProfile(prof).GetUsage()
			},
		})
	}
	for name, brief := range fetchQuotaBriefs(cfg, targets) {
		out[name] = brief
	}
	return out
}
