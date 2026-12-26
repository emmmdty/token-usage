// Package provider implements quota/usage queries per AI provider: local
// login reuse, API probes and official-CLI (arkcli) integration.
package provider

import (
	"time"
)

// QuotaWindow 表示一个配额窗口
type QuotaWindow struct {
	Status  string    `json:"status"`
	Percent float64   `json:"percent"`
	ResetAt time.Time `json:"resetAt"`
}

// markFullExhausted clamps the consumed percentage and turns an "ok" window
// whose raw consumed percentage actually reached 100 into the canonical
// exhausted status. It must run before any display rounding so 99.6% stays
// usable (0.4% left) while real 100% use moves to the exhausted section.
func markFullExhausted(w *QuotaWindow) {
	w.Percent = clampPercent(w.Percent)
	if w.Status == "ok" && w.Percent >= 100 {
		w.Status = StatusExhausted
		w.Percent = 100
	}
}

// StatusUnknown marks a window whose usage cannot be determined (e.g. the
// provider only exposes a validity probe). Rendered as "n/a".
const StatusUnknown = "unknown"

// Canonical window-status vocabulary. Providers map their API's own status
// strings onto these so the TUI and JSON output can treat every row alike:
//
//	"ok"        – window resolved with a percent
//	"exhausted" – limit reached; usage is blocked until ResetsAt
//	"idle"      – no active usage window right now
//	"none"      – the provider has no such window at all (e.g. Codex monthly)
//	"unknown"   – cannot be determined; rendered "n/a"
const (
	StatusExhausted = "exhausted"
	StatusNone      = "none"
)

// Plan flavors for providers that carry multiple subscription types.
const (
	PlanCoding = "coding"
	PlanAgent  = "agent"
)

// CodexResetCreditsSummary mirrors the optional reset-credit count in the
// Codex usage response. The count alone is cached with Usage.
type CodexResetCreditsSummary struct {
	AvailableCount int `json:"availableCount"`
}

// CodexResetCredit describes one rate-limit reset credit (reset card).
type CodexResetCredit struct {
	Status      string     `json:"status,omitempty"`
	ResetType   string     `json:"resetType,omitempty"`
	GrantedAt   *time.Time `json:"grantedAt,omitempty"`
	ExpiresAt   *time.Time `json:"expiresAt,omitempty"`
	Title       string     `json:"title,omitempty"`
	Description string     `json:"description,omitempty"`
}

// CodexResetCredits is the cached detail payload: currently usable reset
// credits (not redeemed and not expired) plus their nearest expiry.
type CodexResetCredits struct {
	AvailableCount int                `json:"availableCount"`
	NearestExpiry  *time.Time         `json:"nearestExpiry,omitempty"`
	Credits        []CodexResetCredit `json:"credits"`
}

// Usage 表示配额使用情况
type Usage struct {
	Provider string      `json:"provider"`
	PlanType string      `json:"planType"`
	Rolling  QuotaWindow `json:"rolling"`
	Weekly   QuotaWindow `json:"weekly"`
	Monthly  QuotaWindow `json:"monthly"`
	// Note carries human-readable context when windows cannot be fully
	// resolved (e.g. "balance: $12.34", "install arkcli for full quota").
	Note string `json:"note,omitempty"`
	// Account is the real account identity the provider could read at
	// query time (e.g. arkcli whoami name, key tail from a probe), used
	// for display; empty when nothing readable is available.
	Account string `json:"account,omitempty"`
	// ResetCredits is Codex-only summary metadata from the usage response.
	ResetCredits *CodexResetCreditsSummary `json:"resetCredits,omitempty"`
	RawData      interface{}               `json:"rawData,omitempty"`
}

// Provider 定义了获取用量数据的接口
type Provider interface {
	// Name 返回 provider 名称
	Name() string
	// GetUsage 获取当前配额使用情况
	GetUsage() (*Usage, error)
	// IsAvailable 检查认证信息是否可用
	IsAvailable() bool
}
