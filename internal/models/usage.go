// Package models holds the shared usage/quota data shapes used for output.
package models

import (
	"math"
	"time"

	"github.com/emmmdty/token-usage/internal/provider"
)

// QuotaWindow 表示一个配额窗口
type QuotaWindow struct {
	Status  string  `json:"status"`
	Percent float64 `json:"percent"` // percentage consumed
	// Remaining is the percentage left. It is present for resolved and
	// exhausted windows; none/idle/unknown windows omit it.
	Remaining *float64  `json:"remaining,omitempty"`
	ResetsAt  time.Time `json:"resetsAt"`
}

// CodexResetCreditsSummary is Codex's optional reset-credit count from the
// usage response (camelCase JSON to match the rest of models.Usage).
type CodexResetCreditsSummary struct {
	AvailableCount int `json:"availableCount"`
}

// Usage 表示配额使用情况
type Usage struct {
	Rolling QuotaWindow `json:"rolling"`
	Weekly  QuotaWindow `json:"weekly"`
	Monthly QuotaWindow `json:"monthly"`
	Note    string      `json:"note,omitempty"`
	// Account is the provider-readable account identity (display only).
	Account      string                    `json:"account,omitempty"`
	ResetCredits *CodexResetCreditsSummary `json:"resetCredits,omitempty"`
}

// FromProviderUsage 将 provider.Usage 转换为 models.Usage
func FromProviderUsage(p *provider.Usage) *Usage {
	out := &Usage{
		Rolling: fromProviderWindow(p.Rolling),
		Weekly:  fromProviderWindow(p.Weekly),
		Monthly: fromProviderWindow(p.Monthly),
		Note:    p.Note,
		Account: p.Account,
	}
	if p.ResetCredits != nil {
		out.ResetCredits = &CodexResetCreditsSummary{AvailableCount: p.ResetCredits.AvailableCount}
	}
	return out
}

func fromProviderWindow(w provider.QuotaWindow) QuotaWindow {
	status := w.Status
	// An "ok" window at or above 100% is genuinely exhausted. Keep this as a
	// boundary guard for providers whose raw API has no status field.
	if status == "ok" && !math.IsNaN(w.Percent) && w.Percent >= 100 {
		status = provider.StatusExhausted
	}
	rawPct := clamp(w.Percent)
	pct := cleanPercent(rawPct)
	if status == "ok" && pct >= 100 {
		// Never round a genuinely non-exhausted (<100%) window up to 100.
		pct = rawPct
	}
	out := QuotaWindow{
		Status:   status,
		Percent:  pct,
		ResetsAt: w.ResetAt,
	}
	switch status {
	case "ok":
		rawRem := 100 - rawPct
		remaining := cleanPercent(rawRem)
		if rawRem > 0 && remaining == 0 {
			// Keep a strictly positive remainder so consumers show "<0.01%"
			// rather than "0%" for an almost-full non-exhausted window.
			remaining = rawRem
		}
		out.Remaining = &remaining
	case provider.StatusExhausted:
		remaining := 0.0
		out.Remaining = &remaining
	}
	return out
}

// cleanPercent removes binary floating-point noise (for example
// 100 - 99.6 = 0.4000000000000057) while keeping six decimal places of real
// precision.
func cleanPercent(p float64) float64 {
	if math.IsNaN(p) || math.IsInf(p, 0) {
		return 0
	}
	return math.Round(p*1e6) / 1e6
}

func clamp(p float64) float64 {
	if math.IsNaN(p) || p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return p
}
